package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

const build1Password = "fixture password 1"

// oldVaultEnv is an app at the lock screen of a vault written by build 1.
func oldVaultEnv(t *testing.T) (*shotEnv, *UI) {
	t.Helper()
	raw, err := os.ReadFile("../store/testdata/build1/vault.bin")
	if err != nil {
		t.Skip("needs the source tree")
	}
	e, _ := newShotEnv(t, t.TempDir(), "en", "light", 1)
	e.u.plat.DataDir = t.TempDir()
	if err := os.WriteFile(filepath.Join(e.u.plat.DataDir, "vault.bin"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	e.u.lockScr.init(e.u)
	return e, e.u
}

func TestStrengthensOldVault(t *testing.T) {
	e, u := oldVaultEnv(t)
	other, err := store.Open(u.plat.DataDir, build1Password)
	if err != nil {
		t.Fatal(err)
	}
	u.lockScr.pw.Editor.SetText(build1Password)
	u.lockScr.doSubmit(u)
	if !pump(t, u, 30*time.Second, func() bool { e.frame(360, 740); return !u.locked && !u.vault.Weak() }) {
		t.Fatalf("locked %v, %q", u.locked, u.lockScr.err)
	}
	if u.modal != nil {
		t.Fatal("asked something")
	}
	// Seen from a window that was open too.
	if _, err := other.Reload(); err != store.ErrStrengthened {
		t.Fatalf("other window: %v", err)
	}
	u.storeGone(store.ErrStrengthened)
	if !u.locked || u.lockScr.err != i18n.T("lock.stronger") {
		t.Fatalf("locked %v, %q", u.locked, u.lockScr.err)
	}
}

// TestStrengthenKeepsFingerprint: the fingerprint opens the old key, so
// nothing changes before the user agrees to seal the new one.
func TestStrengthenKeepsFingerprint(t *testing.T) {
	e, u := oldVaultEnv(t)
	f := &fakeBio{}
	u.plat.Bio = f.platform()
	u.prefs.BioOffered = true
	u.checkBio()
	wait := func(what string, ok func() bool) {
		t.Helper()
		if !pump(t, u, 30*time.Second, func() bool { e.frame(360, 740); return ok() }) {
			t.Fatalf("%s: locked %v, bio %+v, modal %T, %q", what, u.locked, u.bio, u.modal, u.lockScr.err)
		}
	}
	wait("ready", func() bool { return u.bio.ready })
	v, err := store.Open(u.plat.DataDir, build1Password)
	if err != nil {
		t.Fatal(err)
	}
	u.unlocked(v)
	u.enableBio()
	wait("on", func() bool { return u.bio.on })

	byPassword := func() *Dialog {
		t.Helper()
		u.lock()
		u.lockScr.pw.Editor.SetText(build1Password)
		u.lockScr.doSubmit(u)
		wait("asked", func() bool { return !u.locked && u.modal != nil })
		d := u.modal.(*Dialog)
		if d.Title != i18n.T("stronger.title") {
			t.Fatalf("asked %q", d.Title)
		}
		return d
	}
	byFinger := func() {
		t.Helper()
		u.lock()
		u.lockScr.askBio(u)
		wait("fingerprint", func() bool { return !u.locked })
	}

	byPassword().press(u, 0) // not now
	if !u.vault.Weak() || !u.bio.on {
		t.Fatal("\"Not now\" changed something")
	}
	byFinger()
	byPassword().press(u, 1)
	wait("strengthened", func() bool { return !u.vault.Weak() && u.bio.on && !u.bio.busy })
	u.lock()
	u.vault, u.data = nil, nil // a new start of the app
	u.lockScr.askBio(u)
	wait("cold start", func() bool { return !u.locked && u.vault != nil })
}
