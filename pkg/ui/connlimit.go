package ui

import (
	"slices"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// freeConns is how many servers a phone without Pro stays connected to at
// once (decided 2026-12-22). A server counts once, whatever its terminals and
// tunnels; sync's own connection doesn't count.
const freeConns = 5

// freeHosts is how many servers can be saved on a phone without Pro (decided
// 2026-12-29). Only adding stops there: more that are there already, or that
// sync brings, stay and work like the others.
const freeHosts = 7

// roomToSave reports whether one more server may be added, or offers Pro.
func (u *UI) roomToSave() bool {
	if u.proFeatures() || len(u.data.Hosts) < freeHosts {
		return true
	}
	u.proFor(i18n.F("limit.hosts", freeHosts))
	return false
}

// otherConns lists the open sessions that count, but for the one to hostID.
func (u *UI) otherConns(hostID string) []*Session {
	var out []*Session
	for _, s := range u.sessions {
		if s.Host.ID != hostID && (s.State == sConnecting || s.State == sConnected) {
			out = append(out, s)
		}
	}
	return out
}

// roomFor reports whether one more server may be connected to. If not, it
// lets the user close one, which connects by calling again, or unlock Pro.
// Nothing that is open is ever closed by itself, and what was open comes back
// without asking (automatic reconnects, the return from the background).
func (u *UI) roomFor(h store.Host, again func()) bool {
	if u.proFeatures() {
		return true
	}
	open := u.otherConns(h.ID)
	title, msg := i18n.F("limit.title", freeConns), i18n.F("limit.msg", h.Title())
	if len(open) < freeConns {
		if h.Net == "" {
			return true
		}
		// One at a time behind a gateway (decided 2026-12-30).
		open = slices.DeleteFunc(open, func(s *Session) bool { return s.Host.Net == "" })
		if len(open) == 0 {
			return true
		}
		title, msg = i18n.T("via.limit.title"), i18n.F("via.limit.msg", h.Title())
	}
	m := &Menu{Title: title, Subtitle: msg}
	if u.plat.BuyPro != nil {
		m.Items = append(m.Items, MenuItem{Icon: icStar, Label: i18n.T("pro.get"), Selected: true, Action: u.proMenu})
	}
	for _, s := range open {
		m.Items = append(m.Items, MenuItem{Icon: icPower, Label: i18n.F("sess.disconnect", s.Host.Title()), Action: func() {
			s.close()
			again()
		}})
	}
	u.openModal(m)
	return false
}

// reopen connects a dropped or failed session again because the user asked.
func (s *Session) reopen() {
	if s.waiting() {
		s.giveUp()
		return
	}
	if s.u.roomFor(s.Host, s.reopen) {
		s.reconnect()
	}
}

// browse connects to a server and shows its files, in dir if it isn't "".
func (u *UI) browse(h store.Host, dir string) {
	var then func(*Session)
	if dir != "" {
		then = func(s *Session) {
			if s.Remote != nil {
				s.Remote.open(dir)
				s.termTo(dir)
			}
		}
	}
	if u.connectOr(h, then, func() { u.browse(h, dir) }) != nil {
		u.navigateRoot(PageFiles)
	}
}
