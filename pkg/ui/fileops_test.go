package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/sftpx"
)

// TestRenameKeepsOthers: renaming onto an existing file or folder is refused
// on both sides; SFTP and Linux would replace it silently.
func TestRenameKeepsOthers(t *testing.T) {
	e, s, _, _ := desktopEnv(t)
	u := e.u
	dir := t.TempDir()
	check := func(b *Browser) {
		t.Helper()
		for _, n := range []string{"a.txt", "b.txt"} {
			if err := os.WriteFile(filepath.Join(dir, n), []byte(n), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		b.open(dir)
		pump(t, u, 5*time.Second, func() bool { return !b.loading })
		var a sftpx.Entry
		for _, en := range b.entries {
			if en.Name == "a.txt" {
				a = en
			}
		}
		do := func(name string) {
			t.Helper()
			gen := b.gen
			b.rename(a, name)
			if !pump(t, u, 5*time.Second, func() bool { return b.gen != gen && !b.loading }) {
				t.Fatal("no answer")
			}
		}
		do("b.txt")
		if got, _ := os.ReadFile(filepath.Join(dir, "b.txt")); string(got) != "b.txt" {
			t.Fatalf("b.txt was replaced by %q", got)
		}
		if _, err := os.Stat(filepath.Join(dir, "a.txt")); err != nil {
			t.Fatal("a.txt is gone")
		}
		do("c.txt")
		if _, err := os.Stat(filepath.Join(dir, "c.txt")); err != nil {
			t.Error("an ordinary rename failed")
		}
		os.Remove(filepath.Join(dir, "c.txt"))
	}
	check(u.local)
	check(s.Remote)
}
