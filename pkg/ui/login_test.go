package ui

import (
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// A server without a saved password asks for it, keeps it for reconnects only
// and asks again when the server refuses it.
func TestLoginAsksForPassword(t *testing.T) {
	e, srv := newShotEnv(t, t.TempDir(), "en", "light", 1)
	u := e.u
	v, err := store.Open(u.plat.DataDir, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	u.unlocked(v)
	t.Cleanup(u.Shutdown)
	h, _ := u.data.Host("h1")
	h.Password = ""
	u.data.PutHost(h)
	u.data.KnownHosts = nil

	wait := func(what string, ok func() bool) {
		t.Helper()
		if !pump(t, u, 20*time.Second, func() bool { e.frame(1280, 820); return ok() }) {
			t.Fatalf("no %s; modal %T, sessions %+v", what, u.modal, u.sessions[0].Err)
		}
	}
	ask := func(what string) *Dialog {
		t.Helper()
		wait(what, func() bool { d, ok := u.modal.(*Dialog); return ok && len(d.Fields) == 1 && d == u.keyAsk })
		return u.modal.(*Dialog)
	}
	typePw := func(pw string) {
		d := u.modal.(*Dialog)
		d.Fields[0].Editor.SetText(pw)
		if d.Buttons[1].Action(d) {
			u.modal = nil
		}
	}

	s := u.connect(h, nil)
	// Locking in the middle of a question keeps it for later.
	wait("host key question", func() bool { return u.modal != nil })
	u.lock()
	if u.modal != nil {
		t.Fatal("a question over the lock screen")
	}
	e.frame(1280, 820)
	u.unlocked(v)
	d, ok := u.modal.(*Dialog)
	if !ok || d.Title != i18n.T("hostkey.new.title") {
		t.Fatalf("the question didn't come back: %T", u.modal)
	}
	d.Buttons[1].Action(d)
	u.modal = nil

	ask("password question")
	typePw("wrong")
	if d := ask("second question"); d.Fields[0].Err == "" {
		t.Error("doesn't say that it was wrong")
	}
	typePw(srv.Password)
	wait("connection", s.connected)
	if h, _ := u.data.Host("h1"); h.Password != "" || s.Host.Password != "" {
		t.Error("the password was saved")
	}

	s.Conn.Close()
	wait("drop", func() bool { return !s.connected() })
	wait("reconnect without a question", func() bool {
		if u.modal != nil {
			t.Fatal("asked again after a drop")
		}
		return s.connected()
	})

	old := srv.Password
	srv.Password = "changed"
	s.Conn.Close()
	wait("refused login", func() bool { return s.State == sFailed && !s.retrying })
	if s.typedPw != "" {
		t.Error("keeps a password the server refuses")
	}
	srv.Password = old
	s.reconnect()
	ask("question after a refused login")
	u.closeModal()
	wait("failure", func() bool { return s.State == sFailed })
	if s.Err != i18n.T("err.nopassword") {
		t.Errorf("says %q", s.Err)
	}
}
