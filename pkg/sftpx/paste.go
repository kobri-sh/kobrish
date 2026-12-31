package sftpx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var (
	// ErrSame means that the source and the target are the same file.
	ErrSame = errors.New("source and target are the same")
	// ErrInside means that a folder would go into itself.
	ErrInside = errors.New("a folder can't be put into itself")
	// ErrOtherKind means that a file would replace a folder or the other way round.
	ErrOtherKind = errors.New("a file and a folder have the same name")
	// ErrSpecial means a device, pipe or socket: reading one may never end.
	ErrSpecial = errors.New("not a file or folder")
	// ErrBadName means a name that this computer would take for something else.
	ErrBadName = errors.New("this name can't be used here")
)

const maxDepth = 200

// CheckName refuses names that would lead out of the folder on this computer:
// the server chooses them, and "..\\x" is a plain name there but a path on Windows.
func CheckName(dst FS, name string) error {
	if !ValidName(name) || !dst.Remote() && (!filepath.IsLocal(name) || filepath.Base(name) != name) {
		return ErrBadName
	}
	return nil
}

// CopyTree copies a file or directory recursively from src to dst.
func CopyTree(ctx context.Context, j *Job, src FS, srcPath string, dst FS, dstPath string) error {
	return (&Transfer{Src: src, From: srcPath, Dst: dst, To: dstPath}).Run(ctx, j)
}

// Transfer copies or moves one file or folder. Running it again after a failure
// goes on where it stopped.
type Transfer struct {
	Src  FS
	From string
	Dst  FS
	To   string

	// Replace writes over files of the same name; folders are merged. The old
	// file stays until the new one is complete.
	Replace bool
	// Move deletes the source at the end: only what was copied and hasn't
	// changed since, and nothing at all if something had to be left out.
	Move bool
	// Same means that both sides are one machine: links are copied as links and
	// a move is a rename.
	Same bool
	// Copy copies on the server itself (with Same); its target doesn't exist.
	// It returns ErrUnsupported where that isn't possible.
	Copy func(ctx context.Context, from, to string) error

	part string // a name nobody can guess, for files that aren't complete yet
	done map[string]stamp
	dirs []string
}

type stamp struct {
	size int64
	mod  time.Time
}

func stampOf(fi fs.FileInfo) stamp { return stamp{fi.Size(), fi.ModTime()} }

// ErrUnsupported is what Transfer.Copy returns when the server can't do it.
var ErrUnsupported = errors.ErrUnsupported

// Run does the work.
func (t *Transfer) Run(ctx context.Context, j *Job) error {
	if t.part == "" {
		var r [8]byte
		if _, err := rand.Read(r[:]); err != nil {
			return err
		}
		t.part = ".kobrish-" + hex.EncodeToString(r[:]) + ".part"
		t.done = map[string]stamp{}
	}
	if t.Same {
		if t.From == t.To {
			return ErrSame
		}
		fi, err := t.Src.Lstat(t.From)
		if err != nil {
			return err
		}
		if fi.IsDir() && Inside(t.Dst, t.Dst.Dir(t.To), t.From) {
			return ErrInside
		}
		if t.Move {
			return t.move(ctx, j, t.From, t.To, 0)
		}
		if t.Copy != nil {
			err := t.serverCopy(ctx, j, fi, t.From, t.To, 0)
			if !errors.Is(err, ErrUnsupported) {
				return err
			}
			t.Copy = nil
		}
	}
	return t.stream(ctx, j, t.From, t.To)
}

// stream copies through this device, and deletes the source when moving.
func (t *Transfer) stream(ctx context.Context, j *Job, from, to string) error {
	top, err := t.Src.Lstat(from)
	if err != nil {
		return err
	}
	link := top.Mode()&fs.ModeSymlink != 0
	if !link || !t.Same { // a link alone has no size, and what it points to may have moved already
		size, err := TreeSize(ctx, t.Src, from)
		if err != nil {
			return err
		}
		j.AddTotal(size)
	}
	if link && !t.Same { // the user chose it: copy what it points to
		if top, err = t.Src.Stat(from); err != nil {
			return err
		}
	}
	if top.IsDir() && !t.Same {
		if err := t.intoItself(from, to); err != nil {
			return err
		}
	}
	t.dirs = t.dirs[:0]
	if err := t.tree(ctx, j, top, from, to, 0); err != nil {
		return err
	}
	if !t.Move || j.skipped.Load() > 0 {
		return nil
	}
	if link {
		return t.Src.Remove(from)
	}
	return t.removeCopied(ctx, j)
}

// intoItself refuses to put a folder into or onto itself when both sides turn
// out to be one machine: a server saved twice, or two of its addresses. The paths
// raise the question, and a file made on one side that shows up on the other
// answers it, so nothing is asked in the usual case.
func (t *Transfer) intoItself(from, to string) error {
	dir := t.Dst.Dir(to)
	no := ErrInside
	switch {
	case from == to:
		no = ErrSame
	case !Inside(t.Src, dir, from):
		return nil
	}
	probe := t.Dst.Join(dir, t.part)
	f, err := t.Dst.OpenWrite(probe, false)
	if err != nil {
		return err
	}
	f.Close()
	defer t.Dst.Remove(probe)
	if Exists(t.Src, t.Src.Join(dir, t.part)) {
		return no
	}
	return nil
}

func (t *Transfer) tree(ctx context.Context, j *Job, fi fs.FileInfo, from, to string, depth int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s, ok := t.done[from]; ok && s == stampOf(fi) {
		j.Progress(fi.Size())
		return nil
	}
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		if !t.Same { // it would point to nothing there, or to something else
			j.Skip()
			return nil
		}
		if err := t.link(from, to); err != nil {
			return err
		}
		t.done[from] = stampOf(fi)
		return nil
	case fi.IsDir():
	case !fi.Mode().IsRegular():
		if depth == 0 {
			return ErrSpecial
		}
		j.Skip()
		return nil
	default:
		if err := t.file(ctx, j, from, to); err != nil {
			return err
		}
		t.done[from] = stampOf(fi)
		return nil
	}
	if depth > maxDepth {
		return ErrInside
	}
	if have, err := t.Dst.Stat(to); err == nil && !have.IsDir() {
		return ErrOtherKind
	}
	kids, err := t.Src.ReadDir(from) // before the target is made, which may be in it
	if err != nil {
		return err
	}
	if err := t.Dst.MkdirAll(to); err != nil {
		return err
	}
	t.dirs = append(t.dirs, from)
	for _, k := range kids {
		if err := CheckName(t.Dst, k.Name()); err != nil {
			return err
		}
		if err := t.tree(ctx, j, k, t.Src.Join(from, k.Name()), t.Dst.Join(to, k.Name()), depth+1); err != nil {
			return err
		}
	}
	return nil
}

// file copies a regular file.
func (t *Transfer) file(ctx context.Context, j *Job, from, to string) error {
	if !t.Replace {
		return CopyFile(ctx, j, t.Src, from, t.Dst, to)
	}
	if have, err := t.Dst.Lstat(to); err == nil && have.IsDir() {
		return ErrOtherKind
	}
	part := t.Dst.Join(t.Dst.Dir(to), t.part)
	if err := CopyFile(ctx, j, t.Src, from, t.Dst, part); err != nil {
		if errors.Is(err, context.Canceled) {
			t.Dst.Remove(part)
		}
		return err
	}
	// The part shows up beside the source: both paths are one folder (a computer
	// connected to itself, two logins to one server). Replacing the file with its
	// own copy is no use, and moving it would then delete it.
	if t.Src.Base(from) == t.Dst.Base(to) && Exists(t.Src, t.Src.Join(t.Src.Dir(from), t.part)) {
		t.Dst.Remove(part)
		return ErrSame
	}
	if err := t.Dst.Rename(part, to); err != nil {
		t.Dst.Remove(part)
		return err
	}
	return nil
}

type linker interface {
	ReadLink(p string) (string, error)
	Symlink(target, p string) error
}

func (t *Transfer) link(from, to string) error {
	l, ok := t.Dst.(linker)
	if !ok {
		return errors.ErrUnsupported
	}
	target, err := l.ReadLink(from)
	if err != nil {
		return err
	}
	if have, err := t.Dst.Lstat(to); err == nil {
		if have.IsDir() {
			return ErrOtherKind
		}
		if !t.Replace {
			if old, err := l.ReadLink(to); err == nil && old == target {
				return nil // made before this was run again
			}
			return fs.ErrExist
		}
		if err := t.Dst.Remove(to); err != nil {
			return err
		}
	}
	return l.Symlink(target, to)
}

// removeCopied deletes what was copied. What changed or was added meanwhile stays.
func (t *Transfer) removeCopied(ctx context.Context, j *Job) error {
	for p, s := range t.done {
		if err := ctx.Err(); err != nil {
			return err
		}
		fi, err := t.Src.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if stampOf(fi) != s {
			j.Skip()
			continue
		}
		if err := t.Src.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	for i := len(t.dirs) - 1; i >= 0; i-- { // the deepest first
		if err := t.Src.RemoveDir(t.dirs[i]); err != nil && !errors.Is(err, fs.ErrNotExist) {
			if kids, e := t.Src.ReadDir(t.dirs[i]); e == nil && len(kids) > 0 {
				j.Skip()
				continue
			}
			return err
		}
	}
	return nil
}

// move renames on one machine, and merges folders when replacing.
func (t *Transfer) move(ctx context.Context, j *Job, from, to string, depth int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	fi, err := t.Src.Lstat(from)
	if err != nil {
		return err
	}
	if have, err := t.Dst.Lstat(to); err == nil {
		if !t.Replace {
			return fs.ErrExist
		}
		if have.IsDir() != fi.IsDir() {
			return ErrOtherKind
		}
		if fi.IsDir() {
			kids, err := t.Src.ReadDir(from)
			if err != nil {
				return err
			}
			for _, k := range kids {
				if err := t.move(ctx, j, t.Src.Join(from, k.Name()), t.Dst.Join(to, k.Name()), depth+1); err != nil {
					return err
				}
			}
			return t.Src.RemoveDir(from)
		}
	}
	err = t.Src.Rename(from, to)
	if err == nil || errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// Another disk, most likely: copy, then delete.
	if t.Copy != nil {
		err := t.serverCopy(ctx, j, fi, from, to, depth)
		if err == nil {
			return RemoveAll(t.Src, from)
		}
		if !errors.Is(err, ErrUnsupported) {
			return err
		}
		t.Copy = nil
	}
	return t.stream(ctx, j, from, to)
}

// serverCopy copies without the data passing through this device.
func (t *Transfer) serverCopy(ctx context.Context, j *Job, fi fs.FileInfo, from, to string, depth int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if have, err := t.Dst.Lstat(to); err == nil {
		if !t.Replace {
			return fs.ErrExist
		}
		if have.IsDir() != fi.IsDir() {
			return ErrOtherKind
		}
		if fi.IsDir() {
			if depth > maxDepth {
				return ErrInside
			}
			kids, err := t.Src.ReadDir(from)
			if err != nil {
				return err
			}
			for _, k := range kids {
				if err := t.serverCopy(ctx, j, k, t.Src.Join(from, k.Name()), t.Dst.Join(to, k.Name()), depth+1); err != nil {
					return err
				}
			}
			return nil
		}
	}
	part := t.Dst.Join(t.Dst.Dir(to), t.part)
	var watch func()
	if fi.Mode().IsRegular() {
		j.AddTotal(fi.Size())
		watch = t.watchPart(j, part, fi.Size())
	}
	err := t.Copy(ctx, from, part)
	if watch != nil {
		watch()
	}
	if err != nil {
		return err
	}
	if err := t.Dst.Rename(part, to); err != nil {
		RemoveAll(t.Dst, part)
		return err
	}
	return nil
}

// watchPart shows how far a big file has come, by its size once a second.
func (t *Transfer) watchPart(j *Job, part string, size int64) (stop func()) {
	if size < 64<<20 {
		return func() { j.Progress(size) }
	}
	quit, ended := make(chan struct{}), make(chan struct{})
	var at int64
	go func() {
		defer close(ended)
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-quit:
				return
			case <-tick.C:
				if fi, err := t.Dst.Lstat(part); err == nil && fi.Size() > at && fi.Size() <= size {
					j.Progress(fi.Size() - at)
					at = fi.Size()
				}
			}
		}
	}()
	return func() { close(quit); <-ended; j.Progress(size - at) }
}

// Inside reports whether dir is the folder top or lies in it, also through links.
func Inside(f FS, dir, top string) bool {
	if r, ok := f.(interface{ RealPath(string) (string, error) }); ok {
		a, err1 := r.RealPath(dir)
		b, err2 := r.RealPath(top)
		if err1 == nil && err2 == nil {
			dir, top = a, b
		}
		return dir == top || strings.HasPrefix(dir, strings.TrimSuffix(top, "/")+"/")
	}
	ti, err := f.Stat(top)
	if err != nil {
		return false
	}
	if l, ok := f.(Local); ok {
		if real, err := l.real(dir); err == nil {
			dir = real
		}
	}
	for {
		if fi, err := f.Stat(dir); err == nil && os.SameFile(fi, ti) {
			return true
		}
		up := f.Dir(dir)
		if up == dir {
			return false
		}
		dir = up
	}
}

// Properties are the totals of a file or folder.
type Properties struct {
	Size           int64
	Files, Folders int
}

// Measure adds up everything under p and calls step now and then.
func Measure(ctx context.Context, f FS, p string, step func(Properties)) (Properties, error) {
	var t Properties
	last := time.Now()
	var walk func(dir string, depth int) error
	walk = func(dir string, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		kids, err := f.ReadDir(dir)
		if err != nil {
			if depth > 0 && errors.Is(err, fs.ErrPermission) {
				return nil
			}
			return err
		}
		for _, k := range kids {
			if k.IsDir() {
				t.Folders++
				if depth < maxDepth {
					if err := walk(f.Join(dir, k.Name()), depth+1); err != nil {
						return err
					}
				}
				continue
			}
			t.Files++
			if k.Mode().IsRegular() {
				t.Size += k.Size()
			}
		}
		if now := time.Now(); step != nil && now.Sub(last) > 300*time.Millisecond {
			last = now
			step(t)
		}
		return nil
	}
	err := walk(p, 0)
	return t, err
}
