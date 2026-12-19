package sftpx

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestLocalModes: permissions are copied, except from systems that only make them up.
func TestLocalModes(t *testing.T) {
	defer func(v bool) { localModes = v }(localModes)
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	if err := os.WriteFile(src, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Chmod(src, 0o666)
	for real, want := range map[bool]os.FileMode{true: 0o666, false: 0o644} {
		localModes = real
		dst := filepath.Join(dir, "dst", map[bool]string{true: "a", false: "b"}[real])
		os.MkdirAll(filepath.Dir(dst), 0o755)
		if err := CopyTree(context.Background(), &Job{}, Local{}, src, Local{}, dst); err != nil {
			t.Fatal(err)
		}
		fi, err := os.Stat(dst)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm() &^ 0o022; real && fi.Mode().Perm() != want || !real && got != 0o644 {
			t.Errorf("real modes %v: copy is %v", real, fi.Mode().Perm())
		}
	}
}
