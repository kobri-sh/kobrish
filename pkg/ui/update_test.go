package ui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/assets"
	"github.com/kobri-sh/kobrish/pkg/store"
	"github.com/kobri-sh/kobrish/pkg/version"
)

// TestUpdateNotice walks the update notice: found while locked, announced
// once after unlock, not announced again on the next start, cleared when
// this build is current, and silent when turned off.
func TestUpdateNotice(t *testing.T) {
	oldBuild, oldDelay := version.Build, firstUpdateDelay
	version.Build, firstUpdateDelay = "3", 10*time.Millisecond
	t.Cleanup(func() { version.Build, firstUpdateDelay = oldBuild, oldDelay })

	var tag atomic.Value
	tag.Store("v1.0.1-b5")
	var requests atomic.Int64
	var opened atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Write([]byte(`{"tag_name":"` + tag.Load().(string) + `","body":"Faster transfers","html_url":"https://example.com/rel"}`))
	}))
	defer srv.Close()

	e, _ := newShotEnv(t, t.TempDir(), "en", "light", 1)
	u := e.u
	coll, err := assets.Collection()
	if err != nil {
		t.Fatal(err)
	}
	start := func(u *UI) {
		u.plat.UpdateURL = srv.URL
		u.plat.OpenURL = func(url string) error { opened.Store(url); return nil }
		u.startUpdateChecks()
		t.Cleanup(u.Shutdown)
	}
	start(u)

	// Found while the vault is locked: no toast yet.
	if !pump(t, u, 3*time.Second, func() bool { return u.upd.release != nil }) {
		t.Fatal("update not found")
	}
	if u.upd.release.Build != 5 || u.toast.msg != "" || !u.upd.pending {
		t.Fatalf("locked: release=%+v toast=%q pending=%v", u.upd.release, u.toast.msg, u.upd.pending)
	}
	// Unlock: the toast shows once and the build is remembered.
	v, err := store.Open(u.plat.DataDir, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	u.unlocked(v)
	if !strings.Contains(u.toast.msg, "1.0.1") || u.prefs.UpdateSeenBuild != 5 {
		t.Fatalf("after unlock: toast=%q seen=%d", u.toast.msg, u.prefs.UpdateSeenBuild)
	}
	// Settings shows the row; the dialog links to the release page.
	u.navigateRoot(PageSettings)
	e.frame(1280, 900)
	u.updateDialog(*u.upd.release)
	e.frame(1280, 900)
	if u.upd.release.URL != "https://example.com/rel" {
		t.Fatalf("release URL %q", u.upd.release.URL)
	}
	u.closeModal()

	// Next start with the same data folder: still listed, no second toast.
	u2 := New(Platform{DataDir: u.plat.DataDir, SystemLanguage: func() string { return "en" }}, coll)
	start(u2)
	if !pump(t, u2, 3*time.Second, func() bool { return u2.upd.release != nil }) {
		t.Fatal("restart: update not found")
	}
	u2.unlocked(v)
	if u2.toast.msg != "" {
		t.Fatalf("restart: toast shown again: %q", u2.toast.msg)
	}

	// This build is the latest: the notice goes away, and a manual check
	// says so.
	tag.Store("v1.0.0-b3")
	u2.checkForUpdate()
	if !pump(t, u2, 3*time.Second, func() bool { return u2.upd.release == nil }) {
		t.Fatal("notice not cleared")
	}
	if !pump(t, u2, time.Second, func() bool { return strings.Contains(u2.toast.msg, "latest") }) {
		t.Fatalf("manual check toast = %q", u2.toast.msg)
	}

	// Turned off: the automatic check sends nothing.
	u3 := New(Platform{DataDir: u.plat.DataDir, SystemLanguage: func() string { return "en" }}, coll)
	u3.prefs.UpdateCheckOff = true
	n := requests.Load()
	start(u3)
	time.Sleep(200 * time.Millisecond)
	if requests.Load() != n {
		t.Fatal("checked although turned off")
	}
}

// TestNoUpdateChecksWithoutURL: phones, dev builds and builds without a
// repository never start the loop.
func TestNoUpdateChecksWithoutURL(t *testing.T) {
	e, _ := newShotEnv(t, t.TempDir(), "en", "light", 1)
	if e.u.upd.checkNow != nil || e.u.upd.stop != nil {
		t.Fatal("update loop started without a URL")
	}
	e.u.checkForUpdate() // must not block or panic
}
