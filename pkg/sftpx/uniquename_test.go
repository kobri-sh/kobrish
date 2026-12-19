package sftpx

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUniqueNameAmongBatch(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	taken := map[string]bool{}
	var got []string
	for _, n := range []string{"a.txt", "a.txt", "b.tar.gz", "b.tar.gz", "c"} {
		got = append(got, UniqueNameAmong(Local{}, dir, n, taken))
	}
	want := []string{"a (2).txt", "a (3).txt", "b.tar.gz", "b (2).tar.gz", "c"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("name %d = %q, want %q", i, got[i], want[i])
		}
	}
}
