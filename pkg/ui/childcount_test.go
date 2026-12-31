package ui

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/sftpx"
	"github.com/kobri-sh/kobrish/pkg/store"
)

type countingFS struct {
	sftpx.FS
	reads atomic.Int64
}

func (c *countingFS) ReadDir(p string) ([]fs.FileInfo, error) {
	c.reads.Add(1)
	return c.FS.ReadDir(p)
}

// TestChildCountCache checks that folder item counts are only re-listed
// when a folder changed, and all of them on a user refresh.
func TestChildCountCache(t *testing.T) {
	e, _ := newShotEnv(t, t.TempDir(), "en", "light", 1)
	u := e.u
	if runtime.GOOS == "windows" {
		t.Skip("folders get their time later there")
	}
	root := t.TempDir()
	for _, d := range []string{"a", "b", "c"} {
		os.MkdirAll(filepath.Join(root, d), 0o755)
		os.WriteFile(filepath.Join(root, d, "x"), nil, 0o644)
	}
	cfs := &countingFS{FS: sftpx.Local{}}
	b := newBrowser(u, cfs, nil)

	step := func(name string, act func(), want int64) {
		t.Helper()
		r0 := cfs.reads.Load()
		act()
		if !pump(t, u, 3*time.Second, func() bool { return !b.loading }) {
			t.Fatalf("%s: no listing", name)
		}
		time.Sleep(50 * time.Millisecond)
		if got := cfs.reads.Load() - r0; got != 1 {
			t.Errorf("%s: %d directory reads before a folder is drawn, want 1", name, got)
		}
		b.itemsLabel(sftpx.Entry{Path: filepath.Join(root, "a"), IsDir: true}) // drawn
		if !pump(t, u, 3*time.Second, func() bool { return len(b.children) == 3 && cfs.reads.Load()-r0 >= want }) {
			t.Fatalf("%s: listing not done (children %v)", name, b.children)
		}
		time.Sleep(50 * time.Millisecond)
		u.drain()
		if got := cfs.reads.Load() - r0; got != want {
			t.Errorf("%s: %d directory reads, want %d", name, got, want)
		}
	}
	step("first visit", func() { b.open(root) }, 1+3)
	step("revisit", func() { b.load() }, 1)

	os.WriteFile(filepath.Join(root, "b", "y"), nil, 0o644)
	future := time.Now().Add(2 * time.Second) // beat coarse mtime clocks
	os.Chtimes(filepath.Join(root, "b"), future, future)
	step("one folder changed", func() { b.load() }, 1+1)
	if b.children[filepath.Join(root, "b")].n != 2 {
		t.Errorf("count for b = %d, want 2", b.children[filepath.Join(root, "b")].n)
	}
	step("user refresh", func() { b.reload() }, 1+3)

	// Hidden files count only while they are shown.
	os.WriteFile(filepath.Join(root, "c", ".h"), nil, 0o644)
	step("hidden file", func() { b.reload() }, 1+3)
	c := sftpx.Entry{Path: filepath.Join(root, "c"), IsDir: true}
	u.data = new(store.Data)
	for shown, want := range map[bool]string{false: "1 item", true: "2 items"} {
		u.data.Settings.ShowHidden = shown
		if got := b.itemsLabel(c); got != want {
			t.Errorf("hidden files shown=%v: %q, want %q", shown, got, want)
		}
	}
}
