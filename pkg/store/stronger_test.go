package store

import (
	"os"
	"path/filepath"
	"testing"
)

// weakVault makes a vault as builds before 6 did.
func weakVault(t *testing.T, password string) string {
	t.Helper()
	dir := t.TempDir()
	now := defMemory
	defMemory = 64 * 1024
	defer func() { defMemory = now }()
	v, err := Create(dir, password)
	if err != nil {
		t.Fatal(err)
	}
	v.Data.PutHost(Host{ID: "h1", Addr: "a", User: "u"})
	if err := v.Save(); err != nil {
		t.Fatal(err)
	}
	return dir
}

func fileParams(t *testing.T, dir string) kdfParams {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, vaultFile))
	if err != nil {
		t.Fatal(err)
	}
	p, _, _, err := parseFile(raw)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestStrengthen(t *testing.T) {
	dir := weakVault(t, "pw")
	v, err := Open(dir, "pw")
	if err != nil {
		t.Fatal(err)
	}
	other, err := Open(dir, "pw") // a second window
	if err != nil {
		t.Fatal(err)
	}
	quick := v.QuickKey()
	if !v.Weak() {
		t.Fatal("an old vault counts as strong")
	}
	if _, err := v.PrepareStronger("typo"); err != ErrWrongPassword {
		t.Fatalf("wrong password: %v", err)
	}
	finish, err := v.PrepareStronger("pw")
	if err != nil {
		t.Fatal(err)
	}
	if fileParams(t, dir).Memory != 64*1024 {
		t.Fatal("written before finish")
	}
	v.Data.PutHost(Host{ID: "h2", Addr: "b", User: "u"}) // not saved yet
	if err := finish(); err != nil {
		t.Fatal(err)
	}
	if p := fileParams(t, dir); p.Memory != defMemory || v.Weak() {
		t.Fatalf("still weak: %+v", p)
	}
	if finish, err := v.PrepareStronger("pw"); finish != nil || err != nil {
		t.Fatal("strengthened twice")
	}

	// The other window is told apart from a changed password, and goes on
	// with the same one without losing its changes.
	other.Data.PutHost(Host{ID: "h3", Addr: "c", User: "u"})
	if err := other.Save(); err != ErrStrengthened {
		t.Fatalf("other window: %v", err)
	}
	again, err := other.Unlock("pw")
	if err != nil {
		t.Fatal(err)
	}
	if err := again(); err != nil {
		t.Fatal(err)
	}

	if _, err := OpenQuick(dir, quick); err != ErrWrongPassword {
		t.Fatalf("the old quick key: %v", err)
	}
	if _, err := Open(dir, "typo"); err != ErrWrongPassword {
		t.Fatalf("wrong password: %v", err)
	}
	w, err := Open(dir, "pw")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"h1", "h2", "h3"} {
		if _, ok := w.Data.Host(id); !ok {
			t.Errorf("%s is lost", id)
		}
	}
}

// TestStrengthenAfterNewPassword: a password changed while the stronger key
// was being derived must win.
func TestStrengthenAfterNewPassword(t *testing.T) {
	dir := weakVault(t, "old")
	v, err := Open(dir, "old")
	if err != nil {
		t.Fatal(err)
	}
	finish, err := v.PrepareStronger("old")
	if err != nil {
		t.Fatal(err)
	}
	if err := v.ChangePassword("old", "new"); err != nil {
		t.Fatal(err)
	}
	if err := finish(); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, "new"); err != nil {
		t.Fatalf("the new password: %v", err)
	}
	if v.Weak() {
		t.Fatal("a new password must be strong")
	}
}
