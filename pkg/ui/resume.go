package ui

import (
	"cmp"
	"reflect"
	"slices"
	"time"

	"github.com/kobri-sh/kobrish/pkg/store"
	"github.com/kobri-sh/kobrish/pkg/term"
)

// Going back at the start to the servers that were open when the app was
// closed: the same tabs, folders and terminals. What was open is kept in the
// vault, so it is known only after unlocking. Commands are not part of it.

// noteAfter is how long after the user did something what is open is noted, so
// that a crash or a phone ending the app loses little (a var for tests).
var noteAfter = 10 * time.Second

type resumeState struct {
	free  func() // lets another window keep Data.Open; nil = this one doesn't
	armed bool   // noteOpen is on its way
	done  bool   // shutting down: what gets closed now was open
}

func (r *resumeState) release() {
	if r.free != nil {
		r.free()
		r.free = nil
	}
}

func (r *resumeState) claim(dir string) bool {
	if r.free == nil {
		r.free, _ = store.ClaimSession(dir)
	}
	return r.free != nil
}

// noteSoon notes what is open in a while.
func (u *UI) noteSoon() {
	if u.resume.armed || u.vault == nil || len(u.sessions) == 0 && u.data.Open == nil {
		return
	}
	u.resume.armed = true
	time.AfterFunc(noteAfter, func() {
		u.post(func() {
			u.resume.armed = false
			u.noteOpen()
		})
	})
}

// noteOpen saves what is open now, if that has changed.
func (u *UI) noteOpen() {
	if u.vault == nil || u.resume.done {
		return
	}
	var now *store.OpenState
	if !u.data.Settings.StartFresh {
		if u.resume.free == nil && (len(u.sessions) == 0 || !u.resume.claim(u.plat.DataDir)) {
			return // another window keeps it
		}
		now = u.openState()
	}
	if !reflect.DeepEqual(now, u.data.Open) {
		u.data.Open = now
		u.save()
	}
}

func (u *UI) openState() *store.OpenState {
	if len(u.sessions) == 0 {
		return nil
	}
	o := &store.OpenState{}
	for _, s := range u.sessions {
		o.Servers = append(o.Servers, s.openState())
	}
	if u.active != nil {
		o.Front = u.active.Host.ID
	}
	switch u.page {
	case PageFiles, PageEditor:
		o.Page = "files"
	case PageTerminal:
		o.Page = "terminal"
	}
	return o
}

func (s *Session) openState() store.OpenServer {
	o := store.OpenServer{Host: s.Host.ID, Pinned: s.pinned}
	active := s.activeTerm()
	for _, g := range s.groups() {
		for i, tab := range g.root.parts() {
			_, dir := tab.t.LeftOff()
			ot := store.OpenTerm{Dir: cmp.Or(dir, s.termDir(tab.t)), Name: tab.name}
			if i == 0 {
				ot.Split = g.root.saved()
			}
			if tab.t == active {
				o.Term = len(o.Terms)
			}
			o.Terms = append(o.Terms, ot)
		}
	}
	if s.want != nil { // not all of it is open again
		o.Dir, o.Term = s.want.Dir, s.want.Term
		o.Terms = append(o.Terms, s.want.Terms...)
	}
	if s.Remote != nil {
		o.Dir = s.Remote.Path
	}
	return o
}

// resumeOpen connects to the servers that were open at the last use.
func (u *UI) resumeOpen() {
	was := u.data.Open
	if !u.resume.claim(u.plat.DataDir) || was == nil || u.data.Settings.StartFresh {
		return
	}
	most := len(was.Servers)
	if !u.proFeatures() {
		most = min(most, freeConns)
	}
	var front *Session
	via := false // one is behind a gateway
	for _, o := range was.Servers {
		h, ok := u.data.Host(o.Host)
		if !ok || len(u.sessions) >= most || h.Net != "" && via && !u.proFeatures() {
			continue
		}
		o.Terms = slices.Clone(o.Terms)
		u.nextSID++
		s := &Session{u: u, ID: u.nextSID, Host: h, State: sClosed, panes: minLocal, pinned: o.Pinned, want: &o}
		// One that has to ask for its password waits until it is shown, rather
		// than greet the user with a row of questions.
		asks := func(h store.Host) bool {
			return h.Password == "" && h.Auth != store.AuthKey && h.Auth != store.AuthAgent
		}
		s.later = asks(h)
		if h.Net != "" {
			via = true
			if n, _ := u.data.Network(h.Net); len(n.Gates) > 0 {
				gate, ok := u.data.Host(n.Gates[0])
				s.later = s.later || ok && asks(gate)
			}
		}
		u.sessions = append(u.sessions, s)
		if h.ID == was.Front {
			front = s
		}
	}
	if len(u.sessions) == 0 {
		return
	}
	u.active = cmp.Or(front, u.sessions[0])
	switch was.Page {
	case "files":
		u.page = PageFiles
	case "terminal":
		u.page = PageTerminal
	}
	for _, s := range u.byFront() {
		if !s.later {
			// As after a drop: the network or the VPN may not be up yet.
			s.retries, s.retrying = 1, true
			s.dial()
		}
	}
}

// byFront is the open servers, the one in front first.
func (u *UI) byFront() []*Session {
	out := []*Session{u.active}
	for _, s := range u.sessions {
		if s != u.active {
			out = append(out, s)
		}
	}
	return out
}

// resumeShown goes on with the server on screen: it connects to one that
// waited for that and opens its terminals again, one after the other. Those of
// servers nobody looks at cost nothing yet.
func (u *UI) resumeShown() {
	s := u.active
	if s == nil || s.want == nil || u.locked || u.page != PageFiles && u.page != PageTerminal {
		return
	}
	if s.later {
		s.later = false
		s.reopen()
		return
	}
	if !s.connected() || s.Remote == nil && !s.noFiles || s.opening > 0 {
		return
	}
	s.regroup.finish(s)
	if len(s.want.Terms) == 0 {
		s.want = nil
		return
	}
	next, first := s.want.Terms[0], !s.shellAsked
	s.want.Terms = s.want.Terms[1:]
	part := s.regroup.next(next)
	s.startShell(next.Dir, "", func(*term.Terminal) {
		tab := s.Terms[len(s.Terms)-1]
		tab.name = next.Name
		if part {
			s.regroup.parts = append(s.regroup.parts, tab)
		}
		if s.want != nil && len(s.want.Terms) == 0 {
			s.ActiveTerm = min(s.want.Term, len(s.Terms)-1)
		}
	})
	if first && s.Remote != nil && !u.mobile() && u.page == PageFiles {
		s.Remote.focusPane()
	}
}
