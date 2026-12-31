package sftpx_test

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/sftpx"
)

// farServer answers every Stat late, like a server abroad.
type farServer struct{ sftpx.FS }

func (f farServer) Stat(p string) (fs.FileInfo, error) {
	time.Sleep(20 * time.Millisecond)
	return f.FS.Stat(p)
}

// TestListLinks: links are followed side by side, and look and act like what
// they point to.
func TestListLinks(t *testing.T) {
	dir := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Skip(err) // no links on this system
		}
	}
	must(os.WriteFile(filepath.Join(dir, "notes.md"), []byte("hello\n"), 0o644))
	must(os.WriteFile(filepath.Join(dir, "prog"), []byte("#!/bin/sh\n"), 0o755))
	must(os.Mkdir(filepath.Join(dir, "sub"), 0o755))
	for name, to := range map[string]string{"to-notes": "notes.md", "to-prog": "prog", "to-sub": "sub", "broken": "nothing"} {
		must(os.Symlink(to, filepath.Join(dir, name)))
	}
	for i := range 200 {
		must(os.Symlink("notes.md", filepath.Join(dir, fmt.Sprintf("link%03d", i))))
	}
	start := time.Now()
	es, err := sftpx.List(farServer{sftpx.Local{}}, dir)
	if err != nil || len(es) != 207 {
		t.Fatal(len(es), err)
	}
	if d := time.Since(start); d > 2*time.Second { // 4 s one by one
		t.Errorf("took %v", d)
	}
	by := map[string]sftpx.Entry{}
	for _, e := range es {
		by[e.Name] = e
	}
	if e := by["to-notes"]; e.Exec || e.Kind == sftpx.KindScript || e.Size != 6 || !e.IsLink {
		t.Errorf("link to a text file: %+v", e)
	}
	if e := by["to-prog"]; runtime.GOOS != "windows" && (!e.Exec || e.Kind != sftpx.KindScript) {
		t.Errorf("link to a program: %+v", e)
	}
	if !by["to-sub"].IsDir || by["broken"].IsDir || by["broken"].Exec || !by["broken"].Broken || by["to-sub"].Broken {
		t.Error("link to a folder, or a broken one")
	}
}
