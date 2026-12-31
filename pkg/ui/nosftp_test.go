package ui

import "testing"

// TestNoSFTP: a router without SFTP still gets its terminal, on both layouts, and
// what was asked for with the connection happens.
func TestNoSFTP(t *testing.T) {
	for _, mobile := range []bool{false, true} {
		e, srv, s, wait := criticalEnv(t, mobile)
		u, w, h := e.u, 1280, 820
		if mobile {
			w, h = 360, 740
		}
		host := s.Host
		s.close()
		u.sessions, u.active = nil, nil
		srv.NoSFTP.Store(true)
		ran := false
		s = u.connect(host, func(*Session) { ran = true })
		u.navigateRoot(PageFiles)
		wait("it is noticed", func() bool { e.frame(w, h); return s.noFiles })
		if !ran || !s.connected() || s.Remote != nil {
			t.Errorf("mobile %v: ran %v, connected %v", mobile, ran, s.connected())
		}
		if mobile {
			s.noFilesTerm.Click()
			e.frame(w, h)
		}
		wait("a terminal", func() bool { e.frame(w, h); return len(s.Terms) == 1 })

		// Lost and back: the same again.
		s.Conn.Client.Close()
		wait("back", func() bool {
			e.frame(w, h)
			return s.noFiles && s.connected() && s.reviving == 0 && s.activeTerm().Alive()
		})
		s.close()
	}
}
