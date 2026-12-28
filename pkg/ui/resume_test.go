package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/assets"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// startAgain is the app started once more on the data of e, and unlocked.
func startAgain(t *testing.T, e *shotEnv) (*shotEnv, func(string, func() bool)) {
	t.Helper()
	coll, err := assets.Collection()
	if err != nil {
		t.Fatal(err)
	}
	plat := e.u.plat
	u := New(plat, coll)
	n := &shotEnv{t: t, u: u, out: e.out, scale: e.scale}
	w, h := 1280, 800
	if plat.Mobile {
		u.th.Touch, w, h = true, 360, 740
	}
	n.frame(w, h)
	u.unlocked(otherWindow(t, u))
	t.Cleanup(u.Shutdown)
	return n, func(what string, ok func() bool) {
		t.Helper()
		if !pump(t, u, 15*time.Second, func() bool { n.frame(w, h); return ok() }) {
			t.Fatalf("%s: page %v modal %#v toast %q sessions %d", what, u.page, u.modal, u.toast.msg, len(u.sessions))
		}
	}
}

func TestResume(t *testing.T) {
	for _, mobile := range []bool{false, true} {
		e, _, s, wait := criticalEnv(t, mobile)
		u := e.u
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "a.txt"), nil, 0o644)
		s.Remote.open(dir)
		wait("folder", func() bool { return len(s.Remote.view) == 1 })
		wait("shells", func() bool { return s.opening == 0 })
		for len(s.Terms) < 3 {
			n := len(s.Terms)
			s.startShell(dir, "", nil)
			wait("a shell", func() bool { return len(s.Terms) == n+1 })
		}
		s.Terms[1].name, s.ActiveTerm, s.pinned = "logs", 1, true
		// One that asks for its password, and one nobody answers at.
		ask, _ := u.data.Host("h1")
		ask.ID, ask.Name, ask.Password = "ask", "asks", ""
		u.data.PutHost(ask)
		dead := ask
		dead.ID, dead.Name, dead.Password, dead.Port = "dead", "dead", "x", 1
		u.data.PutHost(dead)
		for _, h := range []store.Host{ask, dead} {
			u.sessions = append(u.sessions, &Session{u: u, Host: h, State: sFailed})
		}
		u.active, u.page = s, PageFiles
		u.Shutdown()

		n, wait := startAgain(t, e)
		u = n.u
		if len(u.sessions) != 3 || u.active == nil || u.active.Host.ID != "h1" || u.page != PageFiles {
			t.Fatalf("mobile %v: %d sessions, front %v, page %v", mobile, len(u.sessions), u.active, u.page)
		}
		s = u.active
		wait("back again", func() bool { return s.want == nil && len(s.Terms) == 3 && s.Remote != nil && len(s.Remote.view) == 1 })
		if s.Remote.Path != dir || s.Terms[1].name != "logs" || s.Terms[1].dir != dir || s.ActiveTerm != 1 || !s.pinned {
			t.Fatalf("folder %q tab %+v active %d pinned %v", s.Remote.Path, s.Terms[1], s.ActiveTerm, s.pinned)
		}
		if u.modal != nil || u.sessions[1].State != sClosed || !u.sessions[2].retrying {
			t.Fatalf("modal %#v, asks %v, dead retrying %v", u.modal, u.sessions[1].State, u.sessions[2].retrying)
		}
		u.switchTo(u.sessions[1])
		wait("the question", func() bool { return u.modal != nil })
	}
}

// TestResumeOneWindow: a second window starts empty and leaves the first one's note alone.
func TestResumeOneWindow(t *testing.T) {
	e, _, _, _ := criticalEnv(t, false)
	n, _ := startAgain(t, e)
	if len(n.u.sessions) != 0 {
		t.Fatal("the second window opened the first one's servers")
	}
	n.u.noteOpen()
	if n.u.data.Open != nil && len(n.u.data.Open.Servers) == 0 {
		t.Fatal("the second window took over")
	}
	n.u.Shutdown()
	e.u.Shutdown()
	if n, _ = startAgain(t, e); len(n.u.sessions) != 1 {
		t.Fatalf("%d sessions", len(n.u.sessions))
	}
	// Closed by the user: nothing to go back to.
	n.u.sessions[0].close()
	n.u.Shutdown()
	if n, _ = startAgain(t, e); len(n.u.sessions) != 0 {
		t.Fatal("a closed server came back")
	}
}

func TestResumeOff(t *testing.T) {
	e, _, _, wait := criticalEnv(t, false)
	u := e.u
	u.noteOpen()
	if u.data.Open == nil {
		t.Fatal("not noted")
	}
	u.navigateRoot(PageSettings)
	wait("settings", func() bool { return true })
	u.setScr.reopen.Value = true
	u.data.Settings.StartFresh = true
	u.noteOpen()
	if u.data.Open != nil {
		t.Fatal("still kept")
	}
	u.Shutdown()
	if n, _ := startAgain(t, e); len(n.u.sessions) != 0 {
		t.Fatal("opened all the same")
	}
}

// TestNoted: what is open is noted after input, for when the app is killed.
func TestNoted(t *testing.T) {
	defer func(d time.Duration) { noteAfter = d }(noteAfter)
	noteAfter = 20 * time.Millisecond
	e, _, _, wait := criticalEnv(t, true)
	// Without a click after it connected.
	wait("noted", func() bool { return e.u.data.Open != nil && !e.u.saveDue })
	if v := otherWindow(t, e.u); v.Data.Open == nil || v.Data.Open.Front != "h1" || v.Data.Open.Page != "files" {
		t.Fatalf("%+v", v.Data.Open)
	}
}

// TestResumeFreeLimit: a phone without Pro goes back to as many as it may have.
func TestResumeFreeLimit(t *testing.T) {
	e, _, s, _ := criticalEnv(t, true)
	u := e.u
	u.plat.ProState = func() ProState { return ProState{} }
	for _, id := range []string{"a", "b", "c", "d", "e", "f"} {
		h := s.Host
		h.ID, h.Port = id, 1
		u.data.PutHost(h)
		u.sessions = append(u.sessions, &Session{u: u, Host: h, State: sFailed})
	}
	u.Shutdown()
	if n, _ := startAgain(t, e); len(n.u.sessions) != freeConns {
		t.Fatalf("%d sessions", len(n.u.sessions))
	}
}

func TestResumeShots(t *testing.T) {
	out := os.Getenv("FEATURE_SHOTS")
	if out == "" {
		t.Skip("set FEATURE_SHOTS=dir")
	}
	e, _, _, wait := criticalEnv(t, false)
	e.out = out
	e.u.navigateRoot(PageSettings)
	wait("settings", func() bool { return true })
	e.u.setScr.list.Position.First = 14
	e.shoot("resume-settings", 1280, 800)
}
