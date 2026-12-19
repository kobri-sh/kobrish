package ui

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/store"
)

// TestSyncOverSFTP: one device starts a sync on a server, another joins it
// with the code, and changes go both ways through the encrypted file.
func TestSyncOverSFTP(t *testing.T) {
	e, srv := newShotEnv(t, t.TempDir(), "en", "light", 1)
	a := e.u
	v, err := store.Open(a.plat.DataDir, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	a.unlocked(v)
	t.Cleanup(a.Shutdown)

	// Device B has its own password and the same server under another ID.
	dirB := t.TempDir()
	vb, err := store.Create(dirB, "another password")
	if err != nil {
		t.Fatal(err)
	}
	vb.Data.PutHost(store.Host{ID: "hb", Name: "mine", Addr: srv.Addr, Port: srv.Port, User: srv.User,
		Auth: store.AuthPassword, Password: srv.Password})
	pub := srv.HostKey.PublicKey()
	sum := sha256.Sum256(pub.Marshal())
	vb.Data.PutKnownHost(store.KnownHost{Host: net.JoinHostPort(srv.Addr, strconv.Itoa(srv.Port)), Type: pub.Type(),
		Key: base64.StdEncoding.EncodeToString(pub.Marshal()), Fingerprint: "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:]), Added: time.Now()})
	vb.Data.Settings.Parallel = 9
	if err := vb.Save(); err != nil {
		t.Fatal(err)
	}
	b := New(Platform{DataDir: dirB, SystemLanguage: func() string { return "en" }}, nil)
	b.unlocked(vb)
	t.Cleanup(b.Shutdown)

	setup := func(u *UI, h store.Host, code string) error {
		t.Helper()
		var got error
		finished := false
		if err := u.syncSetup(h, "", code, func(err error) { got, finished = err, true }); err != nil {
			return err
		}
		if !pump(t, u, 10*time.Second, func() bool { return finished }) {
			t.Fatal("sync setup never finished")
		}
		return got
	}

	if err := setup(b, store.Host{ID: "hb"}, "not a code"); !errors.Is(err, store.ErrSyncCode) {
		t.Fatalf("bad code: %v", err)
	}
	hostA, _ := a.data.Host("h1")
	if err := setup(a, hostA, ""); err != nil {
		t.Fatal(err)
	}
	if !a.data.Sync.On() || a.data.Sync.Gen != 1 {
		t.Fatalf("A not set up: %+v", a.data.Sync)
	}
	raw, err := os.ReadFile(filepath.Join(srv.Root, store.DefaultSyncPath))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("prod-api")) || bytes.Contains(raw, []byte(srv.Password)) {
		t.Fatal("sync file not encrypted")
	}
	if fi, _ := os.Stat(filepath.Join(srv.Root, store.DefaultSyncPath)); fi.Mode().Perm() != 0o600 {
		t.Errorf("sync file mode %v", fi.Mode().Perm())
	}
	if m, _ := filepath.Glob(filepath.Join(srv.Root, ".kobrish", "*.tmp")); len(m) != 0 {
		t.Errorf("temporary files left: %v", m)
	}
	// Starting again on the same file is refused.
	b2 := b.data.Sync
	if err := setup(b, store.Host{ID: "hb", Addr: srv.Addr, Port: srv.Port, User: srv.User, Auth: store.AuthPassword, Password: srv.Password}, ""); !errors.Is(err, store.ErrSyncExists) {
		t.Fatalf("second start: %v", err)
	}
	if b.data.Sync != b2 {
		t.Fatal("a failed setup changed the config")
	}

	// B joins: A's servers arrive, its own copy of the server is merged in,
	// settings come from A.
	hb, _ := b.data.Host("hb")
	if err := setup(b, hb, a.data.Sync.Code()); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.data.Host("h3"); !ok {
		t.Fatal("A's servers didn't arrive")
	}
	if _, ok := b.data.Host("hb"); ok || b.data.Sync.HostID != "h1" {
		t.Errorf("the shared server wasn't merged: sync host %q", b.data.Sync.HostID)
	}
	if b.data.Settings.Parallel != a.data.Settings.Parallel {
		t.Errorf("settings: %d, want %d", b.data.Settings.Parallel, a.data.Settings.Parallel)
	}
	b.flushSave()
	if !b.vault.Data.Sync.On() {
		t.Fatal("the sync setup wasn't saved")
	}

	// A change on B goes out by itself after a save, and A fetches it.
	b.data.PutHost(store.Host{ID: "fromb", Name: "from B", Addr: "b.example", User: "u"})
	b.save()
	b.flushSave()
	if !pump(t, b, 10*time.Second, func() bool { return !b.data.SyncPending() && !b.vsync.running }) {
		t.Fatalf("B's change never went out: %q", b.vsync.err)
	}
	a.startSync(true)
	if !pump(t, a, 10*time.Second, func() bool { _, ok := a.data.Host("fromb"); return ok }) {
		t.Fatalf("A never got B's server: %q", a.vsync.err)
	}

	// Turning it off on one device leaves the file alone.
	a.data.Sync = nil
	a.save()
	a.flushSave()
	if _, err := os.Stat(filepath.Join(srv.Root, store.DefaultSyncPath)); err != nil {
		t.Fatal(err)
	}
}

// TestSyncAddServerLater: devices that sync over Wi-Fi only add a server
// from the menu; the first writes the file, the second takes it over, and
// both keep the same key and their Wi-Fi peers.
func TestSyncAddServerLater(t *testing.T) {
	e, srv := newShotEnv(t, t.TempDir(), "en", "light", 1)
	a := e.u
	v, err := store.Open(a.plat.DataDir, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	a.unlocked(v)
	t.Cleanup(a.Shutdown)
	cfg, err := store.NewLANSyncConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Peers = map[string]string{"phone": "{}"}
	a.data.Sync = &cfg

	add := func(u *UI, h store.Host) {
		t.Helper()
		u.syncAddServerDialog(h)
		d := u.modal.(*Dialog)
		press(t, u, "Start")
		if !pump(t, u, 10*time.Second, func() bool { return u.modal != Modal(d) || d.Fields[0].Err != "" }) {
			t.Fatalf("never finished: %q", u.vsync.err)
		}
		if d.Fields[0].Err != "" {
			t.Fatal(d.Fields[0].Err)
		}
	}
	hostA, _ := a.data.Host("h1")
	add(a, hostA)
	if !a.data.Sync.Server() || a.data.Sync.Key != cfg.Key || a.data.Sync.Peers["phone"] != "{}" {
		t.Fatalf("A: %+v", a.data.Sync)
	}
	if _, err := os.Stat(filepath.Join(srv.Root, store.DefaultSyncPath)); err != nil {
		t.Fatal(err)
	}

	// B was paired over Wi-Fi: same key, its own copy of the server.
	dirB := t.TempDir()
	vb, err := store.Create(dirB, "another password")
	if err != nil {
		t.Fatal(err)
	}
	vb.Data.PutHost(store.Host{ID: "hb", Name: "mine", Addr: srv.Addr, Port: srv.Port, User: srv.User,
		Auth: store.AuthPassword, Password: srv.Password})
	pub := srv.HostKey.PublicKey()
	sum := sha256.Sum256(pub.Marshal())
	vb.Data.PutKnownHost(store.KnownHost{Host: net.JoinHostPort(srv.Addr, strconv.Itoa(srv.Port)), Type: pub.Type(),
		Key: base64.StdEncoding.EncodeToString(pub.Marshal()), Fingerprint: "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:]), Added: time.Now()})
	key, _ := cfg.KeyBytes()
	bc := store.PairedSyncConfig(key, "", "")
	vb.Data.Sync = &bc
	if err := vb.Save(); err != nil {
		t.Fatal(err)
	}
	b := New(Platform{DataDir: dirB, SystemLanguage: func() string { return "en" }}, nil)
	b.unlocked(vb)
	t.Cleanup(b.Shutdown)
	hb, _ := b.data.Host("hb")
	add(b, hb)
	if !b.data.Sync.Server() || b.data.Sync.Group != a.data.Sync.Group || b.data.Sync.Device != bc.Device {
		t.Fatalf("B: %+v", b.data.Sync)
	}
	if _, ok := b.data.Host("h3"); !ok {
		t.Fatal("A's servers didn't arrive")
	}
}
