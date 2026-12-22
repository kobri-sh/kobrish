package store

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestQuickKey(t *testing.T) {
	dir := t.TempDir()
	v, err := Create(dir, "password one")
	if err != nil {
		t.Fatal(err)
	}
	v.Data.PutHost(Host{Name: "a", Addr: "a"})
	if err := v.Save(); err != nil {
		t.Fatal(err)
	}
	quick := v.QuickKey()

	// It opens the vault, which can then be saved and still takes the password.
	w, err := OpenQuick(dir, quick)
	if err != nil || len(w.Data.Hosts) != 1 {
		t.Fatalf("OpenQuick: %v", err)
	}
	w.Data.PutHost(Host{Name: "b", Addr: "b"})
	if err := w.Save(); err != nil {
		t.Fatal(err)
	}
	if v, err = Open(dir, "password one"); err != nil || len(v.Data.Hosts) != 2 {
		t.Fatalf("Open after a quick save: %v", err)
	}
	if finish, err := v.UnlockQuick(quick); err != nil || finish() != nil {
		t.Fatalf("UnlockQuick: %v", err)
	}

	// Nothing else does.
	for name, k := range map[string][]byte{"nil": nil, "short": quick[1:], "changed": append(bytes.Clone(quick[:47]), quick[47]^1),
		"other salt": append([]byte{quick[0] ^ 1}, quick[1:]...)} {
		if _, err := OpenQuick(dir, k); err != ErrWrongPassword {
			t.Errorf("OpenQuick, %s key: %v", name, err)
		}
		if _, err := v.UnlockQuick(k); err != ErrWrongPassword {
			t.Errorf("UnlockQuick, %s key: %v", name, err)
		}
	}

	// A new master password ends it.
	if err := v.ChangePassword("password one", "password two"); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenQuick(dir, quick); err != ErrWrongPassword {
		t.Errorf("old key after a new password: %v", err)
	}
	if _, err := v.UnlockQuick(quick); err != ErrWrongPassword {
		t.Errorf("old key after a new password, open vault: %v", err)
	}

	// A closed vault has no key to give, and an empty one doesn't match it.
	v.Close()
	if v.QuickKey() != nil {
		t.Error("a closed vault gave a key")
	}
	if _, err := v.UnlockQuick(nil); err != ErrWrongPassword {
		t.Errorf("closed vault: %v", err)
	}
}

func TestSealedFile(t *testing.T) {
	dir := t.TempDir()
	if LoadSealed(dir) != nil {
		t.Fatal("something from nothing")
	}
	if _, err := Create(dir, "password one"); err != nil {
		t.Fatal(err)
	}
	if err := SaveSealed(dir, []byte("sealed")); err != nil || string(LoadSealed(dir)) != "sealed" {
		t.Fatalf("not kept: %v", err)
	}
	if err := SaveSealed(dir, nil); err != nil || LoadSealed(dir) != nil {
		t.Fatalf("not removed: %v", err)
	}
	if err := SaveSealed(dir, nil); err != nil {
		t.Fatalf("removing nothing: %v", err)
	}
	SaveSealed(dir, []byte("sealed"))
	if err := Remove(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, quickFile)); err == nil {
		t.Error("a reset leaves it")
	}
}
