package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

const testPassword = "correct horse battery"

// otherWindow opens the vault of u again, like a second window does.
func otherWindow(t *testing.T, u *UI) *store.Vault {
	t.Helper()
	v, err := store.Open(u.plat.DataDir, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func sharedEnv(t *testing.T) *UI {
	e, _ := newShotEnv(t, t.TempDir(), "en", "light", 1)
	e.u.unlocked(otherWindow(t, e.u))
	t.Cleanup(e.u.Shutdown)
	return e.u
}

// TestFollowsOtherWindow: changes saved by another window show up here by
// themselves, and neither window loses anything.
func TestFollowsOtherWindow(t *testing.T) {
	u := sharedEnv(t)
	other := otherWindow(t, u)
	other.Data.PutHost(store.Host{ID: "new", Name: "new server", Addr: "x", User: "u"})
	other.Data.Settings.Parallel = 7
	if err := other.Save(); err != nil {
		t.Fatal(err)
	}
	u.data.PutHost(store.Host{ID: "mine", Name: "mine", Addr: "y", User: "u"})
	u.save()
	if !pump(t, u, 5*time.Second, func() bool { _, ok := u.data.Host("new"); return ok }) {
		t.Fatal("the other window's server never appeared")
	}
	if u.data.Settings.Parallel != 7 {
		t.Error("settings not merged")
	}
	if _, err := other.Reload(); err != nil {
		t.Fatal(err)
	}
	if _, ok := other.Data.Host("mine"); !ok {
		t.Error("this window's server was not saved")
	}

	p := store.LoadPrefs(u.plat.DataDir)
	q := p
	q.Language, q.Theme = "ar", "dark"
	store.SavePrefs(u.plat.DataDir, p, q)
	if !pump(t, u, 5*time.Second, func() bool { return i18n.Lang() == "ar" && u.dark() && u.th.RTL }) {
		t.Error("language and theme not followed")
	}
	i18n.Set("en")
}

func TestLocksWhenPasswordChangedElsewhere(t *testing.T) {
	u := sharedEnv(t)
	other := otherWindow(t, u)
	if err := other.ChangePassword(testPassword, "another password"); err != nil {
		t.Fatal(err)
	}
	if !pump(t, u, 5*time.Second, func() bool { return u.locked }) {
		t.Fatal("did not lock")
	}
	if u.lockScr.err != i18n.T("lock.pwchanged") {
		t.Errorf("message = %q", u.lockScr.err)
	}
	u.data.PutHost(store.Host{ID: "late", Addr: "z", User: "u"}) // say, a transfer ending now
	u.save()
	u.drain()
	try := func(pw string) {
		u.lockScr.pw.Editor.SetText(pw)
		u.lockScr.doSubmit(u)
		if !pump(t, u, 20*time.Second, func() bool { return !u.lockScr.busy }) {
			t.Fatal("unlocking hangs")
		}
	}
	if try(testPassword); !u.locked || u.lockScr.err != i18n.T("lock.wrong") {
		t.Fatalf("the old password: locked %v, %q", u.locked, u.lockScr.err)
	}
	if try("another password"); u.locked {
		t.Fatalf("the new password doesn't unlock: %q", u.lockScr.err)
	}
	if v, err := store.Open(u.plat.DataDir, "another password"); err != nil {
		t.Fatal(err)
	} else if _, ok := v.Data.Host("late"); !ok {
		t.Error("what changed while locked out was not saved")
	}
}

// TestVaultDeletedElsewhere: "reset app" in one window ends the others too,
// and a vault created afterwards is offered for unlocking.
func TestVaultDeletedElsewhere(t *testing.T) {
	u := sharedEnv(t)
	host, _ := u.data.Host("h1")
	s := u.connect(host, nil)
	if !pump(t, u, 5*time.Second, s.connected) {
		t.Fatal("no connection")
	}
	if err := store.Remove(u.plat.DataDir); err != nil {
		t.Fatal(err)
	}
	if !pump(t, u, 5*time.Second, func() bool { return u.vault == nil }) {
		t.Fatal("not noticed")
	}
	if !u.locked || !u.lockScr.create || len(u.sessions) != 0 || store.Exists(u.plat.DataDir) {
		t.Fatalf("locked %v create %v sessions %d", u.locked, u.lockScr.create, len(u.sessions))
	}
	if _, err := store.Create(u.plat.DataDir, testPassword); err != nil {
		t.Fatal(err)
	}
	if !pump(t, u, 5*time.Second, func() bool { return !u.lockScr.create }) {
		t.Fatal("new vault not noticed")
	}
}

// TestEditorKeepsOtherWindowsEdit: saving the server form changes only what
// was edited in it.
func TestEditorKeepsOtherWindowsEdit(t *testing.T) {
	u := sharedEnv(t)
	host, _ := u.data.Host("h1")
	u.editHost(host)
	e := &u.hostEdit
	other := otherWindow(t, u)
	h := host
	h.StartDir = "/from/other"
	other.Data.PutHost(h)
	if err := other.Save(); err != nil {
		t.Fatal(err)
	}
	if !pump(t, u, 5*time.Second, func() bool { h, _ := u.data.Host("h1"); return h.StartDir == "/from/other" }) {
		t.Fatal("not merged")
	}
	e.name.Editor.SetText("renamed here")
	edited, ok := e.collect(u)
	if !ok {
		t.Fatal("form refused")
	}
	if got := u.data.EditHost(e.orig, edited); got.Name != "renamed here" || got.StartDir != "/from/other" {
		t.Errorf("%+v", got)
	}
}

// TestResetDeletesEverything: after "reset app" nothing of the app is left on
// the device but downloads, and this and other windows start from scratch.
func TestResetDeletesEverything(t *testing.T) {
	u := sharedEnv(t)
	t.Cleanup(func() { i18n.Set("en") })
	root := filepath.Join(t.TempDir(), "cache")
	u.plat.CacheDir = filepath.Join(root, "123")
	u.plat.OpenFile = func(string) error { return nil }
	if err := os.MkdirAll(filepath.Join(u.openDir(), "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	u.prefs.Language, u.prefs.Theme = "ar", "dark"
	u.savePrefs()
	u.drain()
	other := New(Platform{DataDir: u.plat.DataDir, SystemLanguage: func() string { return "en" }}, nil)
	t.Cleanup(other.Shutdown)
	u.resetApp()
	u.drain()
	for _, d := range []string{u.plat.DataDir, root} {
		if _, err := os.Stat(d); !os.IsNotExist(err) {
			left, _ := os.ReadDir(d)
			t.Errorf("%s stayed: %v", d, left)
		}
	}
	if i18n.Lang() != "en" || u.dark() || !u.lockScr.create {
		t.Errorf("language %s, dark %v, create %v", i18n.Lang(), u.dark(), u.lockScr.create)
	}
	if !pump(t, other, 5*time.Second, func() bool { return !other.dark() && other.lockScr.create }) {
		t.Error("the other window did not follow")
	}
	// What ends late must not bring the folder back.
	u.save()
	u.drain()
	time.Sleep(1200 * time.Millisecond)
	u.drain()
	if _, err := os.Stat(u.plat.DataDir); !os.IsNotExist(err) {
		t.Error("the folder came back")
	}
	// The app goes on working.
	u.prefs.Theme = "dark"
	u.savePrefs()
	if _, err := store.Create(u.plat.DataDir, testPassword); err != nil {
		t.Error(err)
	}
}
