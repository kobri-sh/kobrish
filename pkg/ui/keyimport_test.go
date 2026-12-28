package ui

import (
	"crypto/ed25519"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/sshx/sshtest"
	"github.com/kobri-sh/kobrish/pkg/store"
	"golang.org/x/crypto/ssh"
)

// A pasted key isn't left on the screen; only its kind and fingerprint are.
func TestImportKeyHidden(t *testing.T) {
	e, _, w, h := desktopEnv(t)
	u := e.u
	dir := t.TempDir()
	mine, _, _ := sshx.GenerateKey(sshx.KeyEd25519, "")
	os.WriteFile(filepath.Join(dir, "id_ed25519"), []byte(mine), 0o600)
	u.plat.SSHDir = dir
	plain, info, _ := sshx.GenerateKey(sshx.KeyEd25519, "")
	_, k, _ := ed25519.GenerateKey(nil)
	block, _ := ssh.MarshalPrivateKeyWithPassphrase(k, "", []byte("pw"))
	locked := string(pem.EncodeToMemory(block))

	u.importKeyDialog(nil)
	d := u.modal.(*Dialog)
	pemF := d.Fields[1]
	shown := func() bool { return len(d.Fields) == 2 && d.Fields[1] == pemF }
	e.frame(w, h)

	// Text that isn't a key stays, with an error.
	pemF.Editor.SetText("hello")
	d.press(u, 1)
	if u.modal != Modal(d) || pemF.Err == "" || !shown() {
		t.Fatal("rubbish was imported")
	}
	// Half a key is still being typed or pasted.
	pemF.Editor.SetText(plain[:80])
	e.frame(w, h)
	if !shown() {
		t.Error("half a key was taken")
	}

	// A key with a passphrase asks for it.
	pemF.Editor.SetText(locked)
	e.frame(w, h)
	if len(d.Fields) != 2 || !d.Fields[1].Secret || pemF.Editor.Text() != "" {
		t.Fatal("the key is still shown, or no passphrase asked")
	}
	pass := d.Fields[1]
	pass.Editor.SetText("no")
	d.press(u, 1)
	if u.modal != Modal(d) || pass.Err == "" {
		t.Fatal("wrong passphrase taken")
	}
	pass.Editor.SetText("pw")
	d.press(u, 1)
	e.frame(w, h)
	n := len(u.data.Keys)
	if u.modal != nil || u.data.Keys[n-1].PrivatePEM+"\n" != locked || u.data.Keys[n-1].Passphrase != "pw" {
		t.Fatal("not imported as it was")
	}

	// One without: neither text nor passphrase.
	u.importKeyDialog(nil)
	d = u.modal.(*Dialog)
	pemF = d.Fields[1]
	pemF.Editor.SetText(plain)
	e.frame(w, h)
	if len(d.Fields) != 1 || pemF.Editor.Text() != "" {
		t.Error("the key is still shown")
	}
	d.press(u, 1)
	if _, ok := u.keyByFingerprint(info.Fingerprint); !ok {
		t.Error("not imported")
	}
}

// installEnv installs a new key on a server that is saved with its password.
// Commands run there in an empty home folder.
func installEnv(t *testing.T) (*shotEnv, store.Key, store.Host, func(string, func() bool)) {
	t.Setenv("HOME", t.TempDir())
	e, _, w, h := desktopEnv(t)
	u := e.u
	srv := sshtest.Start(t, t.TempDir())
	priv, info, _ := sshx.GenerateKey(sshx.KeyEd25519, "")
	k := u.data.PutKey(store.Key{Name: "new", Type: info.Type, PrivatePEM: priv, Public: info.Authorized, Fingerprint: info.Fingerprint})
	host := u.data.PutHost(store.Host{Name: "install", Addr: srv.Addr, Port: srv.Port, User: srv.User, Auth: store.AuthPassword, Password: srv.Password})
	wait := func(what string, cond func() bool) {
		t.Helper()
		if !pump(t, u, 10*time.Second, func() bool { e.frame(w, h); return cond() }) {
			t.Fatal("waited for ", what)
		}
	}
	if t.Name() == "TestInstalledKeyUsed" {
		s, _ := sshx.ParseSigner(priv, "")
		srv.Authorize(s.PublicKey())
	}
	u.installKey(k)
	pick := u.modal.(*Menu)
	for _, it := range pick.Items {
		if it.Label == hostLabel(host) {
			u.modal = nil
			it.Action()
		}
	}
	return e, k, host, wait
}

// After installing a key the app tries it, and only then offers to use it.
func TestInstalledKeyUsed(t *testing.T) {
	e, k, host, wait := installEnv(t)
	u := e.u
	offer := func() bool {
		d, ok := u.modal.(*Dialog)
		if ok && len(d.Buttons) == 2 && d.Icon == Icon(icFingerpr) {
			d.press(u, 1) // the server's key
			return false
		}
		return ok && d.Icon == Icon(icKey)
	}
	wait("the offer", offer)
	u.modal.(*Dialog).press(u, 1)
	h, _ := u.data.Host(host.ID)
	if h.Auth != store.AuthKey || h.KeyID != k.ID || h.Password != host.Password {
		t.Errorf("saved as %+v", h)
	}
	if s := u.active; s.Host.KeyID != k.ID || !s.connected() {
		t.Error("the open session doesn't know")
	}
	// In use already: nothing to ask.
	u.tryKey(k, h)
	if u.modal != nil {
		t.Error("asked again")
	}
}

// A server that refuses the key goes on with the password.
func TestInstalledKeyRefused(t *testing.T) {
	e, _, host, wait := installEnv(t)
	u := e.u
	wait("the refusal", func() bool {
		if d, ok := u.modal.(*Dialog); ok && d.Icon == Icon(icFingerpr) {
			d.press(u, 1)
		} else if ok {
			t.Fatal("offered a key that doesn't work")
		}
		return u.toast.msg != "" && u.toast.err
	})
	if h, _ := u.data.Host(host.ID); h.Auth != store.AuthPassword {
		t.Error("the login was changed")
	}
}
