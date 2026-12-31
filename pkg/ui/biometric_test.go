package ui

import (
	"bytes"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// fakeBio stands in for the phone: err is what the user or the sensor does.
type fakeBio struct {
	key   byte // changes with every Seal; 0 = none
	err   error
	asked int
}

func (f *fakeBio) platform() *Biometrics {
	xor := func(b []byte) []byte {
		out := bytes.Clone(b)
		for i := range out {
			out[i] ^= f.key
		}
		return out
	}
	return &Biometrics{
		Ready: func() bool { return true },
		Seal: func(secret []byte, _ BioText, done func([]byte, error)) {
			f.asked++
			f.key++
			if f.err != nil {
				done(nil, f.err)
				return
			}
			done(xor(secret), nil)
		},
		Open: func(sealed []byte, _ BioText, done func([]byte, error)) {
			f.asked++
			if f.err != nil {
				done(nil, f.err)
				return
			}
			done(xor(sealed), nil)
		},
		Forget: func() { f.key = 0 },
	}
}

// TestBiometricOffer: making the master password is followed by the question
// whether to use the fingerprint, once.
func TestBiometricOffer(t *testing.T) {
	const pass = "correct horse battery"
	e, _ := newShotEnv(t, t.TempDir(), "en", "light", 1)
	u, dir := e.u, t.TempDir()
	u.plat.DataDir = dir // nothing there: a first start
	f := &fakeBio{}
	u.plat.Bio = f.platform()
	u.lockScr.init(u)
	wait := func(what string, ok func() bool) {
		t.Helper()
		if !pump(t, u, 30*time.Second, func() bool { e.frame(360, 740); return ok() }) {
			t.Fatalf("%s: locked %v, bio %+v, modal %T", what, u.locked, u.bio, u.modal)
		}
	}

	// No fingerprint on the phone yet: nothing to ask, now or in the way later.
	u.lockScr.pw.Editor.SetText(pass)
	u.lockScr.pw2.Editor.SetText(pass)
	u.lockScr.doSubmit(u)
	wait("created", func() bool { return !u.locked })
	if u.modal != nil || u.prefs.BioOffered {
		t.Fatal("asked without a sensor")
	}
	unlock := func() {
		t.Helper()
		u.lock()
		u.lockScr.pw.Editor.SetText(pass)
		u.lockScr.doSubmit(u)
		wait("unlock", func() bool { return !u.locked })
	}

	u.checkBio()
	wait("ready", func() bool { return u.bio.ready })
	unlock()
	d, ok := u.modal.(*Dialog)
	if !ok || d.Title != i18n.T("bio.offer") || !store.LoadPrefs(dir).BioOffered {
		t.Fatalf("not asked: %T", u.modal)
	}
	if u.bio.on || f.asked != 0 {
		t.Fatal("on before the answer")
	}
	d.press(u, 0) // not now
	if u.modal != nil || u.bio.on || f.asked != 0 {
		t.Fatal("\"Not now\" did something")
	}
	unlock()
	if u.modal != nil {
		t.Fatal("asked again")
	}

	// Saying yes goes on to the fingerprint.
	u.prefs.BioOffered = false
	unlock()
	u.modal.(*Dialog).press(u, 1)
	wait("on", func() bool { return u.bio.on && u.modal == nil })
}

func TestBiometricUnlock(t *testing.T) {
	const pass = "correct horse battery"
	e, _ := newShotEnv(t, t.TempDir(), "en", "light", 1)
	const w, h = 360, 740
	u := e.u
	f := &fakeBio{}
	u.plat.Bio = f.platform()
	u.prefs.BioOffered = true // TestBiometricOffer
	u.checkBio()
	wait := func(what string, ok func() bool) {
		t.Helper()
		if !pump(t, u, 30*time.Second, func() bool { e.frame(w, h); return ok() }) {
			t.Fatalf("%s: locked %v, bio %+v, lock error %q", what, u.locked, u.bio, u.lockScr.err)
		}
	}
	wait("ready", func() bool { return u.bio.ready })
	if u.lockScr.bioOffered(u) {
		t.Fatal("offered before it was turned on")
	}
	v, err := store.Open(u.plat.DataDir, pass)
	if err != nil {
		t.Fatal(err)
	}
	u.unlocked(v)

	// Turning it on needs the fingerprint; refusing leaves it off.
	f.err = ErrBioCanceled
	u.enableBio()
	wait("canceled", func() bool { return !u.bio.busy })
	if u.bio.on || store.LoadSealed(u.plat.DataDir) != nil {
		t.Fatal("on without a fingerprint")
	}
	f.err = nil
	u.enableBio()
	wait("on", func() bool { return u.bio.on })
	quick := v.QuickKey()
	if sealed := store.LoadSealed(u.plat.DataDir); sealed == nil || bytes.Contains(sealed, quick[16:]) {
		t.Fatal("the key is missing or kept in the open")
	}

	// The user locked it: the button is there, but nothing pops up.
	f.asked = 0
	u.lock()
	e.frame(w, h)
	e.frame(w, h)
	if f.asked != 0 || !u.lockScr.bioOffered(u) {
		t.Fatalf("asked %d times, offered %v", f.asked, u.lockScr.bioOffered(u))
	}
	u.lockScr.askBio(u)
	wait("unlock", func() bool { return !u.locked })

	// It locked itself: it asks at once. Canceling leaves the password.
	u.data.Settings.AutoLockMin = 1
	f.err = ErrBioCanceled
	u.lastActivity = time.Now().Add(-time.Hour)
	wait("asked by itself", func() bool { return u.locked && f.asked == 2 })
	e.frame(w, h)
	if f.asked != 2 || !u.locked || u.lockScr.err != "" {
		t.Fatalf("after canceling: asked %d, locked %v, error %q", f.asked, u.locked, u.lockScr.err)
	}
	u.lockScr.pw.Editor.SetText(pass)
	u.lockScr.doSubmit(u)
	wait("password", func() bool { return !u.locked })
	u.data.Settings.AutoLockMin = 0

	// A new password renews it.
	f.err = nil
	if err := v.ChangePassword(pass, "another password"); err != nil {
		t.Fatal(err)
	}
	u.enableBio()
	wait("renewed", func() bool { return !u.bio.busy && u.bio.on })

	// A new start of the app, with the vault closed.
	u.lock()
	u.vault, u.data = nil, nil
	u.lockScr.askBio(u)
	wait("cold start", func() bool { return !u.locked && u.vault != nil })

	// Too many tries: it stays on. Other fingerprints on the phone end it.
	u.lock()
	f.err = ErrBioLockout
	u.lockScr.askBio(u)
	wait("lockout", func() bool { return u.lockScr.err == i18n.T("bio.lockout") })
	if !u.bio.on {
		t.Fatal("a lockout turned it off")
	}
	f.err = ErrBioChanged
	u.lockScr.askBio(u)
	wait("changed", func() bool { return u.lockScr.err == i18n.T("bio.changed") })
	if u.bio.on || store.LoadSealed(u.plat.DataDir) != nil || f.key != 0 {
		t.Fatal("still on after the fingerprints changed")
	}

	// Sealed for another password: off, with a word about it.
	f.err, f.key = nil, 1
	sealed := bytes.Clone(quick)
	for i := range sealed {
		sealed[i] ^= 1
	}
	store.SaveSealed(u.plat.DataDir, sealed)
	u.bio.on = true
	u.lockScr.askBio(u)
	wait("stale", func() bool { return u.lockScr.err == i18n.T("bio.failed") })
	if !u.locked || u.bio.on {
		t.Fatal("a stale key was taken or kept")
	}
}
