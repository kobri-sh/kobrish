package store

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestRemoveDeletesAllData(t *testing.T) {
	for _, extra := range []bool{false, true} {
		dir := filepath.Join(t.TempDir(), "kobrish")
		if _, err := Create(dir, "password one"); err != nil {
			t.Fatal(err)
		}
		if _, err := SavePrefs(dir, Prefs{}, Prefs{Language: "ar"}); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(dir, ".tmp-123"), nil, 0o600)
		if extra { // not ours, like a download that went here
			os.Mkdir(filepath.Join(dir, "Downloads"), 0o700)
		}
		if err := Remove(dir); err != nil {
			t.Fatal(err)
		}
		left, err := os.ReadDir(dir)
		if extra && (len(left) != 1 || left[0].Name() != "Downloads") {
			t.Errorf("left: %v", left)
		}
		if !extra && !os.IsNotExist(err) {
			t.Errorf("the folder stayed: %v", left)
		}
		if err := Remove(dir); err != nil {
			t.Errorf("nothing to remove: %v", err)
		}
		if _, err := Create(dir, "password two"); err != nil {
			t.Errorf("starting again: %v", err)
		}
	}
}

// TestLockAfterRemove: who waited for the lock while the file was deleted
// must not end up with a lock that others don't see.
func TestLockAfterRemove(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("an open file can't be deleted")
	}
	dir := t.TempDir()
	unlock, _ := lockDir(dir)
	got := make(chan func())
	go func() { u, _ := lockDir(dir); got <- u }()
	time.Sleep(30 * time.Millisecond)
	os.Remove(filepath.Join(dir, lockFile))
	unlock()
	second := <-got
	done := make(chan func())
	go func() { u, _ := lockDir(dir); done <- u }()
	select {
	case <-done:
		t.Fatal("two holders")
	case <-time.After(100 * time.Millisecond):
	}
	second()
	(<-done)()
}
