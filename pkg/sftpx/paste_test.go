package sftpx_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/sftpx"
)

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func run(tr *sftpx.Transfer) error { return tr.Run(context.Background(), &sftpx.Job{}) }

// needsShell skips tests of what a Linux server does on Windows, where the
// test server has no such commands and file names.
func needsShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the test server is this computer")
	}
}

func noParts(t *testing.T, dir string) {
	t.Helper()
	filepath.WalkDir(dir, func(p string, _ fs.DirEntry, _ error) error {
		if strings.HasSuffix(p, ".part") {
			t.Errorf("left behind: %s", p)
		}
		return nil
	})
}

// cutFS breaks writing after a few bytes, like a lost connection.
type cutFS struct {
	sftpx.FS
	cut bool
}

type cutFile struct{ sftpx.File }

func (f cutFile) Write(b []byte) (int, error) {
	n, _ := f.File.Write(b[:min(3, len(b))])
	return n, errors.New("cut")
}

func (c *cutFS) OpenWrite(p string, app bool) (sftpx.File, error) {
	f, err := c.FS.OpenWrite(p, app)
	if err == nil && c.cut {
		return cutFile{f}, nil
	}
	return f, err
}

func TestReplaceKeepsOldUntilComplete(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "a.txt"), "new content")
	write(t, filepath.Join(dst, "a.txt"), "old")
	c := &cutFS{FS: sftpx.Local{}, cut: true}
	tr := &sftpx.Transfer{Src: sftpx.Local{}, From: filepath.Join(src, "a.txt"), Dst: c, To: filepath.Join(dst, "a.txt"), Replace: true, Move: true}
	if err := run(tr); err == nil {
		t.Fatal("no error")
	}
	if got := read(t, filepath.Join(dst, "a.txt")); got != "old" {
		t.Fatalf("the old file is %q", got)
	}
	if !sftpx.Exists(sftpx.Local{}, tr.From) {
		t.Fatal("the source is gone")
	}
	c.cut = false
	if err := run(tr); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dst, "a.txt")); got != "new content" {
		t.Fatalf("got %q", got)
	}
	if sftpx.Exists(sftpx.Local{}, tr.From) {
		t.Fatal("the source is still there")
	}
	noParts(t, dst)
}

func TestMoveBetweenMachines(t *testing.T) {
	root, local := t.TempDir(), t.TempDir()
	r := connect(t, root)
	write(t, filepath.Join(root, "d/x/1.txt"), "one")
	write(t, filepath.Join(root, "d/2.txt"), "two")
	write(t, filepath.Join(local, "d/2.txt"), "old two")
	write(t, filepath.Join(local, "d/mine.txt"), "mine")
	tr := &sftpx.Transfer{Src: r, From: filepath.Join(root, "d"), Dst: sftpx.Local{}, To: filepath.Join(local, "d"), Replace: true, Move: true}
	if err := run(tr); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(local, "d/x/1.txt"))+read(t, filepath.Join(local, "d/2.txt"))+read(t, filepath.Join(local, "d/mine.txt")) != "onetwomine" {
		t.Fatal("wrong content")
	}
	if sftpx.Exists(sftpx.Local{}, filepath.Join(root, "d")) {
		t.Fatal("the source is still there")
	}
	noParts(t, local)
}

// TestMoveKeepsWhatWasLeftOut: a link can't be copied to another machine, so the source stays.
func TestMoveKeepsWhatWasLeftOut(t *testing.T) {
	root, local := t.TempDir(), t.TempDir()
	r := connect(t, root)
	write(t, filepath.Join(root, "d/1.txt"), "one")
	if err := os.Symlink("1.txt", filepath.Join(root, "d/link")); err != nil {
		t.Skip(err)
	}
	j := &sftpx.Job{}
	tr := &sftpx.Transfer{Src: r, From: filepath.Join(root, "d"), Dst: sftpx.Local{}, To: filepath.Join(local, "d"), Move: true}
	if err := tr.Run(context.Background(), j); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(local, "d/1.txt")) != "one" || read(t, filepath.Join(root, "d/1.txt")) != "one" {
		t.Fatal("a file is missing")
	}
	if !sftpx.Exists(sftpx.Local{}, filepath.Join(root, "d/link")) {
		t.Fatal("the link is gone")
	}
}

// TestMoveOntoItself: this computer connected to itself. Replacing a file with
// itself and deleting the source would lose it.
func TestMoveOntoItself(t *testing.T) {
	root := t.TempDir()
	r := connect(t, root)
	p := filepath.Join(root, "f.txt")
	write(t, p, "precious")
	err := run(&sftpx.Transfer{Src: r, From: p, Dst: sftpx.Local{}, To: p, Replace: true, Move: true})
	if !errors.Is(err, sftpx.ErrSame) || read(t, p) != "precious" {
		t.Fatalf("err %v", err)
	}
	noParts(t, root)
}

// otherDisk can't rename, like a move to another file system.
// TestSavedTwice: one server under two names. A folder doesn't go into or onto
// itself; the same paths on two machines are no reason to refuse.
func TestSavedTwice(t *testing.T) {
	root := t.TempDir()
	a, b := connect(t, root), connect(t, root)
	write(t, filepath.Join(root, "site/css/a.css"), "a")
	if err := os.MkdirAll(filepath.Join(root, "empty/sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	site, empty := filepath.Join(root, "site"), filepath.Join(root, "empty")
	for _, move := range []bool{false, true} {
		err := run(&sftpx.Transfer{Src: a, From: site, Dst: b, To: filepath.Join(site, "css/site"), Move: move})
		if !errors.Is(err, sftpx.ErrInside) {
			t.Errorf("into itself (move %v): %v", move, err)
		}
		if err := run(&sftpx.Transfer{Src: a, From: empty, Dst: b, To: empty, Replace: true, Move: move}); !errors.Is(err, sftpx.ErrSame) {
			t.Errorf("onto itself (move %v): %v", move, err)
		}
	}
	if kids, err := os.ReadDir(filepath.Join(site, "css")); err != nil || len(kids) != 1 {
		t.Errorf("left behind: %v %v", kids, err)
	}
	if read(t, filepath.Join(site, "css/a.css")) != "a" || !sftpx.Exists(sftpx.Local{}, filepath.Join(empty, "sub")) {
		t.Error("something is gone")
	}
	// Another machine that has the same paths.
	other := elsewhere{server(a), t.TempDir()}
	if err := run(&sftpx.Transfer{Src: a, From: site, Dst: other, To: filepath.Join(site, "css/site")}); err != nil {
		t.Errorf("refused between two machines: %v", err)
	}
}

// elsewhere is another machine with its own files under the same paths.
type elsewhere struct {
	server
	root string
}

func (e elsewhere) Stat(p string) (fs.FileInfo, error)  { return os.Stat(filepath.Join(e.root, p)) }
func (e elsewhere) Lstat(p string) (fs.FileInfo, error) { return os.Lstat(filepath.Join(e.root, p)) }
func (e elsewhere) MkdirAll(p string) error             { return os.MkdirAll(filepath.Join(e.root, p), 0o755) }
func (e elsewhere) Remove(p string) error               { return os.Remove(filepath.Join(e.root, p)) }
func (e elsewhere) Chmod(string, fs.FileMode) error     { return nil }
func (e elsewhere) OpenWrite(p string, _ bool) (sftpx.File, error) {
	p = filepath.Join(e.root, p)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return nil, err
	}
	return os.Create(p)
}

type otherDisk struct{ server }

type server = sftpx.Remote

func (o otherDisk) Rename(a, b string) error {
	if strings.HasSuffix(a, ".part") {
		return o.server.Rename(a, b)
	}
	return syscall.EXDEV
}

func TestSameServer(t *testing.T) {
	needsShell(t)
	copied := 0
	for _, way := range []string{"cp", "stream", "otherdisk", "otherdisk-stream"} {
		t.Run(way, func(t *testing.T) {
			root := t.TempDir()
			c := connectConn(t, root)
			cl, err := c.SFTP()
			if err != nil {
				t.Fatal(err)
			}
			var f sftpx.FS = sftpx.NewRemote(cl)
			move := strings.HasPrefix(way, "otherdisk")
			if move {
				f = otherDisk{f.(sftpx.Remote)}
			}
			name := "it's $(touch pwned) `x` ;&*"
			write(t, filepath.Join(root, "src", name, "a.txt"), "aaa")
			write(t, filepath.Join(root, "src", name, "-rf"), "dash")
			os.Symlink("a.txt", filepath.Join(root, "src", name, "ln"))
			os.Symlink("gone", filepath.Join(root, "src", name, "broken"))
			write(t, filepath.Join(root, "dst", name, "a.txt"), "old")
			write(t, filepath.Join(root, "dst", name, "keep"), "keep")
			tr := &sftpx.Transfer{Src: f, From: filepath.Join(root, "src", name), Dst: f, To: filepath.Join(root, "dst", name), Same: true, Replace: true, Move: move}
			if way == "cp" || way == "otherdisk" {
				tr.Copy = func(ctx context.Context, a, b string) error { copied++; return c.CopyPath(ctx, a, b) }
			}
			if err := run(tr); err != nil {
				t.Fatal(err)
			}
			to := filepath.Join(root, "dst", name)
			if read(t, to+"/a.txt")+read(t, to+"/-rf")+read(t, to+"/keep") != "aaadashkeep" {
				t.Fatal("wrong content")
			}
			if l, err := os.Readlink(to + "/ln"); err != nil || l != "a.txt" {
				t.Fatalf("link %q %v", l, err)
			}
			if l, err := os.Readlink(to + "/broken"); err != nil || l != "gone" {
				t.Fatalf("broken link %q %v", l, err)
			}
			if sftpx.Exists(sftpx.Local{}, tr.From) == move {
				t.Fatalf("source there: %v", !move)
			}
			if sftpx.Exists(sftpx.Local{}, filepath.Join(root, "pwned")) || sftpx.Exists(sftpx.Local{}, "pwned") {
				t.Fatal("a file name ran as a command")
			}
			noParts(t, root)

			if err := run(&sftpx.Transfer{Src: f, From: filepath.Join(root, "dst"), Dst: f, To: filepath.Join(to, "dst"), Same: true}); !errors.Is(err, sftpx.ErrInside) {
				t.Fatalf("into itself: %v", err)
			}
		})
	}
	if copied == 0 {
		t.Error("cp was never used")
	}
}

// TestCopyCanceled: giving up stops cp and leaves nothing.
func TestCopyCanceled(t *testing.T) {
	needsShell(t)
	root := t.TempDir()
	c := connectConn(t, root)
	out := filepath.Join(root, "out")
	bin := filepath.Join(root, "bin")
	os.Mkdir(bin, 0o755)
	os.WriteFile(filepath.Join(bin, "cp"), []byte("#!/bin/sh\necho half > \"$4\"\nexec sleep 60\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for !sftpx.Exists(sftpx.Local{}, out) {
			time.Sleep(5 * time.Millisecond)
		}
		cancel()
	}()
	start := time.Now()
	if err := c.CopyPath(ctx, filepath.Join(root, "big"), out); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("cp went on")
	}
	if sftpx.Exists(sftpx.Local{}, out) {
		t.Fatal("half a copy stayed")
	}
}

func TestInside(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "a/b"), 0o755)
	os.MkdirAll(filepath.Join(d, "ab"), 0o755)
	os.Symlink(filepath.Join(d, "a/b"), filepath.Join(d, "ln"))
	for _, f := range []sftpx.FS{sftpx.Local{}, connect(t, d)} {
		for dir, want := range map[string]bool{"a": true, "a/b": true, "ab": false, "ln": true, ".": false} {
			if f.Remote() && dir == "ln" {
				continue // the test server doesn't follow links in realpath, as OpenSSH does
			}
			if got := sftpx.Inside(f, filepath.Join(d, dir), filepath.Join(d, "a")); got != want {
				t.Errorf("%T %s: %v", f, dir, got)
			}
		}
	}
}

func TestMeasure(t *testing.T) {
	d := t.TempDir()
	write(t, filepath.Join(d, "a/1"), "123")
	write(t, filepath.Join(d, "2"), "45")
	p, err := sftpx.Measure(context.Background(), connect(t, d), d, nil)
	if err != nil || p != (sftpx.Properties{Size: 5, Files: 2, Folders: 1}) {
		t.Fatal(p, err)
	}
}
