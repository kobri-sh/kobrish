// Package sftpx provides a single file-system interface over SFTP and the
// local disk, file categorization for the filter chips, and the transfer
// queue.
package sftpx

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pkg/sftp"
)

// File is an open file on either side.
type File interface {
	io.Reader
	io.Writer
	io.Closer
	io.Seeker
}

// FS abstracts remote (SFTP) and local file systems. Paths are absolute in
// the FS's own syntax (always "/" for remote).
type FS interface {
	ReadDir(dir string) ([]fs.FileInfo, error)
	Stat(p string) (fs.FileInfo, error)
	Lstat(p string) (fs.FileInfo, error)
	Open(p string) (File, error)
	// OpenWrite opens for writing; append continues at the end.
	OpenWrite(p string, appendTo bool) (File, error)
	Mkdir(p string) error
	MkdirAll(p string) error
	Remove(p string) error
	RemoveDir(p string) error
	Rename(from, to string) error
	Chmod(p string, mode fs.FileMode) error
	Join(elem ...string) string
	Dir(p string) string
	Base(p string) string
	Home() (string, error)
	Remote() bool
}

// Remote wraps an SFTP client.
//
// Everything that holds one (a listing, an open file, a transfer to retry)
// goes on with the new connection after Use.
type Remote struct{ c *atomic.Pointer[sftp.Client] }

func NewRemote(c *sftp.Client) Remote {
	r := Remote{new(atomic.Pointer[sftp.Client])}
	r.c.Store(c)
	return r
}

// Use replaces the client, after a reconnect to the same server.
func (r Remote) Use(c *sftp.Client) { r.c.Store(c) }

func (r Remote) ReadDir(d string) ([]fs.FileInfo, error) { return r.c.Load().ReadDir(d) }
func (r Remote) Stat(p string) (fs.FileInfo, error)      { return r.c.Load().Stat(p) }
func (r Remote) Lstat(p string) (fs.FileInfo, error)     { return r.c.Load().Lstat(p) }
func (r Remote) Open(p string) (File, error)             { return r.c.Load().Open(p) }
func (r Remote) OpenWrite(p string, appendTo bool) (File, error) {
	flags := os.O_WRONLY | os.O_CREATE
	if appendTo {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	f, err := r.c.Load().OpenFile(p, flags)
	if err != nil {
		return nil, err
	}
	if appendTo {
		// Some servers ignore O_APPEND; seek explicitly.
		if _, err := f.Seek(0, io.SeekEnd); err != nil {
			f.Close()
			return nil, err
		}
	}
	return f, nil
}
func (r Remote) Mkdir(p string) error                { return r.c.Load().Mkdir(p) }
func (r Remote) MkdirAll(p string) error             { return r.c.Load().MkdirAll(p) }
func (r Remote) Remove(p string) error               { return r.c.Load().Remove(p) }
func (r Remote) RemoveDir(p string) error            { return r.c.Load().RemoveDirectory(p) }
func (r Remote) Rename(a, b string) error            { return r.c.Load().PosixRename(a, b) }
func (r Remote) Chmod(p string, m fs.FileMode) error { return r.c.Load().Chmod(p, m) }
func (r Remote) Join(e ...string) string             { return path.Join(e...) }
func (r Remote) Dir(p string) string                 { return path.Dir(p) }
func (r Remote) Base(p string) string                { return path.Base(p) }
func (r Remote) Home() (string, error)               { return r.c.Load().Getwd() }
func (r Remote) Remote() bool                        { return true }

// ReadLink, Symlink and RealPath are for copies within the server (paste.go).
func (r Remote) ReadLink(p string) (string, error) { return r.c.Load().ReadLink(p) }
func (r Remote) Symlink(target, p string) error    { return r.c.Load().Symlink(target, p) }
func (r Remote) RealPath(p string) (string, error) { return r.c.Load().RealPath(p) }

// Local is the device file system.
type Local struct{}

func (Local) ReadDir(d string) ([]fs.FileInfo, error) {
	ents, err := os.ReadDir(d)
	if err != nil && len(ents) == 0 {
		return nil, err
	}
	out := make([]fs.FileInfo, 0, len(ents))
	for _, e := range ents {
		if fi, err := e.Info(); err == nil {
			out = append(out, fi)
		}
	}
	return out, nil
}
func (Local) Stat(p string) (fs.FileInfo, error)  { return os.Stat(p) }
func (Local) Lstat(p string) (fs.FileInfo, error) { return os.Lstat(p) }
func (Local) Open(p string) (File, error)         { return os.Open(p) }
func (Local) OpenWrite(p string, appendTo bool) (File, error) {
	flags := os.O_WRONLY | os.O_CREATE
	if appendTo {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	return os.OpenFile(p, flags, 0o644)
}
func (Local) Mkdir(p string) error                { return os.Mkdir(p, 0o755) }
func (Local) MkdirAll(p string) error             { return os.MkdirAll(p, 0o755) }
func (Local) Remove(p string) error               { return os.Remove(p) }
func (Local) RemoveDir(p string) error            { return os.Remove(p) }
func (Local) Rename(a, b string) error            { return os.Rename(a, b) }
func (Local) Chmod(p string, m fs.FileMode) error { return os.Chmod(p, m) }
func (Local) Join(e ...string) string             { return filepath.Join(e...) }
func (Local) Dir(p string) string                 { return filepath.Dir(p) }
func (Local) Base(p string) string                { return filepath.Base(p) }
func (Local) Home() (string, error)               { return os.UserHomeDir() }
func (Local) Remote() bool                        { return false }

func (Local) ReadLink(p string) (string, error) { return os.Readlink(p) }
func (Local) Symlink(target, p string) error    { return os.Symlink(target, p) }
func (Local) real(p string) (string, error)     { return filepath.EvalSymlinks(p) }

// Category groups kinds of files.
type Category int

const (
	CatAll Category = iota
	CatFolders
	CatScripts
	CatConfig
	CatLogs
	CatMedia
	CatArchives
	CatDocs
	CatOther
	NumCategories
)

// Kind is the icon to show for an entry (finer than Category).
type Kind int

const (
	KindFile Kind = iota
	KindFolder
	KindScript
	KindCode
	KindConfig
	KindSecret
	KindLog
	KindImage
	KindVideo
	KindAudio
	KindArchive
	KindDoc
	KindLink
)

// Entry is a directory listing row.
type Entry struct {
	Name     string
	Path     string
	Size     int64
	Mode     fs.FileMode
	ModTime  time.Time
	IsDir    bool
	IsLink   bool
	Broken   bool // a link to something that isn't there
	Exec     bool // a program or script (of a link: what it points to)
	Children int  // -1 until counted
	Kind     Kind
	Cat      Category
}

// Hidden reports dotfiles.
func (e Entry) Hidden() bool { return hiddenName(e.Name) }

func hiddenName(name string) bool { return strings.HasPrefix(name, ".") }

var extKinds = map[string]Kind{
	".sh": KindScript, ".bash": KindScript, ".zsh": KindScript, ".fish": KindScript, ".ps1": KindScript,
	".bat": KindScript, ".cmd": KindScript, ".py": KindScript, ".rb": KindScript, ".pl": KindScript, ".php": KindScript,
	".go": KindCode, ".js": KindCode, ".ts": KindCode, ".jsx": KindCode, ".tsx": KindCode, ".c": KindCode,
	".h": KindCode, ".cpp": KindCode, ".rs": KindCode, ".java": KindCode, ".kt": KindCode, ".swift": KindCode,
	".html": KindCode, ".css": KindCode, ".scss": KindCode, ".sql": KindCode, ".lua": KindCode, ".vue": KindCode,
	".yml": KindConfig, ".yaml": KindConfig, ".json": KindConfig, ".toml": KindConfig, ".ini": KindConfig,
	".conf": KindConfig, ".cfg": KindConfig, ".xml": KindConfig, ".properties": KindConfig, ".service": KindConfig,
	".env": KindSecret, ".pem": KindSecret, ".key": KindSecret, ".crt": KindSecret, ".pub": KindSecret, ".p12": KindSecret,
	".log": KindLog, ".out": KindLog, ".err": KindLog,
	".png": KindImage, ".jpg": KindImage, ".jpeg": KindImage, ".gif": KindImage, ".svg": KindImage, ".webp": KindImage, ".ico": KindImage, ".bmp": KindImage,
	".mp4": KindVideo, ".mkv": KindVideo, ".mov": KindVideo, ".avi": KindVideo, ".webm": KindVideo,
	".mp3": KindAudio, ".wav": KindAudio, ".flac": KindAudio, ".ogg": KindAudio, ".m4a": KindAudio,
	".zip": KindArchive, ".tar": KindArchive, ".gz": KindArchive, ".tgz": KindArchive, ".xz": KindArchive,
	".bz2": KindArchive, ".7z": KindArchive, ".rar": KindArchive, ".zst": KindArchive, ".deb": KindArchive, ".rpm": KindArchive,
	".md": KindDoc, ".txt": KindDoc, ".pdf": KindDoc, ".doc": KindDoc, ".docx": KindDoc, ".csv": KindDoc, ".rst": KindDoc,
}

var nameKinds = map[string]Kind{
	"dockerfile": KindConfig, "makefile": KindScript, "nginx.conf": KindConfig, ".bashrc": KindScript,
	".profile": KindScript, ".zshrc": KindScript, ".gitignore": KindConfig, ".htaccess": KindConfig,
	"authorized_keys": KindSecret, "known_hosts": KindSecret, "id_rsa": KindSecret, "id_ed25519": KindSecret,
	"readme": KindDoc, "license": KindDoc, "crontab": KindConfig, "hosts": KindConfig,
}

// Classify sets Kind and Category from name and mode.
func Classify(name string, mode fs.FileMode, isDir bool) (Kind, Category) {
	if isDir {
		return KindFolder, CatFolders
	}
	lower := strings.ToLower(name)
	k, ok := nameKinds[lower]
	if !ok {
		ext := path.Ext(lower)
		// Rotated logs: app.log.1, syslog.2.gz
		if strings.Contains(lower, ".log.") || strings.HasPrefix(lower, "syslog") {
			k, ok = KindLog, true
		} else if strings.HasPrefix(lower, ".env") {
			k, ok = KindSecret, true
		} else {
			k, ok = extKinds[ext]
		}
	}
	if !ok {
		if mode&0o111 != 0 {
			k = KindScript
		} else if strings.HasPrefix(lower, ".") {
			k = KindConfig
		} else {
			k = KindFile
		}
	}
	return k, kindCategory(k)
}

func kindCategory(k Kind) Category {
	switch k {
	case KindFolder:
		return CatFolders
	case KindScript, KindCode:
		return CatScripts
	case KindConfig, KindSecret:
		return CatConfig
	case KindLog:
		return CatLogs
	case KindImage, KindVideo, KindAudio:
		return CatMedia
	case KindArchive:
		return CatArchives
	case KindDoc:
		return CatDocs
	}
	return CatOther
}

// List reads dir, resolving symlinks so links to folders browse as folders.
func List(f FS, dir string) ([]Entry, error) {
	infos, err := f.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	// Every link costs a round trip: follow them side by side, or a folder
	// with hundreds (/etc/alternatives) takes many seconds on a far server.
	targets := make([]fs.FileInfo, len(infos)) // nil for a link that can't be followed
	errs := make([]error, len(infos))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 32)
	for i, fi := range infos {
		if fi.Mode()&fs.ModeSymlink == 0 {
			continue
		}
		slots <- struct{}{}
		wg.Go(func() {
			targets[i], errs[i] = f.Stat(f.Join(dir, fi.Name()))
			<-slots
		})
	}
	wg.Wait()
	out := make([]Entry, 0, len(infos))
	for i, fi := range infos {
		mode := fi.Mode()
		p := f.Join(dir, fi.Name())
		e := Entry{Name: fi.Name(), Path: p, Size: fi.Size(), Mode: fi.Mode(), ModTime: fi.ModTime(), Children: -1}
		if fi.Mode()&fs.ModeSymlink != 0 {
			e.IsLink = true
			mode = 0
			if errs[i] != nil {
				e.Broken = !errors.Is(errs[i], fs.ErrPermission)
			} else if t := targets[i]; t != nil {
				mode = t.Mode()
				e.IsDir = t.IsDir()
				if !e.IsDir {
					e.Size = t.Size()
				}
			}
		} else {
			e.IsDir = fi.IsDir()
		}
		e.Kind, e.Cat = Classify(e.Name, mode, e.IsDir)
		e.Exec = mode&0o111 != 0
		out = append(out, e)
	}
	return out, nil
}

// Sort orders.
const (
	SortName = iota
	SortSize
	SortDate
	SortType
)

// SortEntries sorts with folders first.
func SortEntries(es []Entry, by int, desc bool) {
	sort.SliceStable(es, func(i, j int) bool {
		a, b := es[i], es[j]
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		var less bool
		switch by {
		case SortSize:
			if a.Size == b.Size {
				less = strings.ToLower(a.Name) < strings.ToLower(b.Name)
			} else {
				less = a.Size < b.Size
			}
		case SortDate:
			less = a.ModTime.Before(b.ModTime)
		case SortType:
			ea, eb := path.Ext(strings.ToLower(a.Name)), path.Ext(strings.ToLower(b.Name))
			if ea == eb {
				less = strings.ToLower(a.Name) < strings.ToLower(b.Name)
			} else {
				less = ea < eb
			}
		default:
			less = naturalLess(strings.ToLower(a.Name), strings.ToLower(b.Name))
		}
		if desc {
			return !less
		}
		return less
	})
}

// naturalLess compares strings treating digit runs as numbers (file2 < file10).
func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		ca, cb := a[0], b[0]
		if isDigit(ca) && isDigit(cb) {
			na, ra := digits(a)
			nb, rb := digits(b)
			ta, tb := strings.TrimLeft(na, "0"), strings.TrimLeft(nb, "0")
			if len(ta) != len(tb) {
				return len(ta) < len(tb)
			}
			if ta != tb {
				return ta < tb
			}
			a, b = ra, rb
			continue
		}
		if ca != cb {
			return ca < cb
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func digits(s string) (string, string) {
	i := 0
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	return s[:i], s[i:]
}

// CountChildren returns the number of entries in dir, and how many of them are hidden.
func CountChildren(f FS, dir string) (all, hidden int, err error) {
	infos, err := f.ReadDir(dir)
	for _, fi := range infos {
		if hiddenName(fi.Name()) {
			hidden++
		}
	}
	return len(infos), hidden, err
}

// RemoveAll deletes p recursively (without following symlinks).
func RemoveAll(f FS, p string) error {
	fi, err := f.Lstat(p)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	if !fi.IsDir() {
		return f.Remove(p)
	}
	kids, err := f.ReadDir(p)
	if err != nil {
		return err
	}
	for _, k := range kids {
		if err := RemoveAll(f, f.Join(p, k.Name())); err != nil {
			return err
		}
	}
	return f.RemoveDir(p)
}

// Exists reports whether p exists.
func Exists(f FS, p string) bool {
	_, err := f.Lstat(p)
	return err == nil
}

// SameLocal reports whether a and b are one local file under two spellings:
// "Notes" and "notes" on Windows and macOS.
func SameLocal(f FS, a, b string) bool {
	if f.Remote() {
		return false
	}
	x, err1 := f.Lstat(a)
	y, err2 := f.Lstat(b)
	return err1 == nil && err2 == nil && strings.EqualFold(a, b) && os.SameFile(x, y)
}

// UniqueName returns name, or "name (2).ext" etc. if it exists in dir.
func UniqueName(f FS, dir, name string) string {
	return UniqueNameAmong(f, dir, name, nil)
}

// UniqueNameAmong is UniqueName that also avoids the names in taken (names
// already given out to a batch that has not reached dir yet), and adds the
// result to taken when it is not nil.
func UniqueNameAmong(f FS, dir, name string, taken map[string]bool) string {
	free := func(n string) bool { return !taken[n] && !Exists(f, f.Join(dir, n)) }
	pick := name
	if !free(name) {
		ext := path.Ext(name)
		stem := strings.TrimSuffix(name, ext)
		if strings.HasSuffix(strings.ToLower(stem), ".tar") {
			ext = stem[len(stem)-4:] + ext
			stem = stem[:len(stem)-4]
		}
		for i := 2; i < 1000; i++ {
			if n := stem + " (" + itoa(i) + ")" + ext; free(n) {
				pick = n
				break
			}
		}
	}
	if taken != nil {
		taken[pick] = true
	}
	return pick
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b [20]byte
	n := len(b)
	for i > 0 {
		n--
		b[n] = byte('0' + i%10)
		i /= 10
	}
	return string(b[n:])
}

// ValidName rejects names that would escape the current directory.
func ValidName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\x00")
}
