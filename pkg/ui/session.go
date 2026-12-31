package ui

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"path"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gioui.org/widget"
	"golang.org/x/crypto/ssh"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/stats"
	"github.com/kobri-sh/kobrish/pkg/store"
	"github.com/kobri-sh/kobrish/pkg/term"
)

// SessState is a connection's lifecycle state.
type SessState int

const (
	sConnecting SessState = iota
	sConnected
	sFailed
	sClosed
)

// Session is one SSH connection with its file browser and terminals.
type Session struct {
	u      *UI
	ID     int
	Host   store.Host
	State  SessState
	Err    string
	Conn   *sshx.Conn
	Stats  stats.Snapshot
	prev   *stats.Sample
	Remote *Browser
	// onLocal: of the two file panes, the local one was used last (desktop) or
	// is the one shown (phones).
	onLocal  bool
	panes    paneView
	panesWas paneView // before one was maximized
	// launched: the file page has shown this server once (launchLayout).
	// shellAsked: a shell was opened, or is being opened.
	launched, shellAsked bool
	opening              int    // shells on their way
	showNext             bool   // go to the terminal once the next one is open
	home                 string // the server's home folder, once known
	reviving             int    // terminals waiting for a new shell after a reconnect
	retrying             bool   // automatic reconnects are on their way
	retryGen             int    // the newest of their timers; older ones do nothing

	Terms      []*termTab
	ActiveTerm int
	termSeq    int

	statsPath atomic.Value // string
	// statsSeen is when a stats view (usage ring, terminal strip) last drew
	// this session, in UnixNano. The poller only runs while it is recent.
	// statsIdle is true while the connection has none; a new connection gets
	// a new one, so the last poller of the old one can't touch it.
	statsSeen   atomic.Int64
	statsIdle   *atomic.Bool
	cancel      context.CancelFunc
	retries     int         // automatic reconnect attempts since the last drop
	parked      atomic.Bool // closed in the background on purpose (park.go)
	after       []func(*Session)
	noFiles     bool              // connected, but the server has no SFTP (most routers)
	noFilesTerm widget.Clickable  // the button on the page that says so
	lostTunnels []string          // IDs of the tunnels that ran when the connection was lost
	want        *store.OpenServer // what is still to be opened again (resume.go)
	regroup     regroup           // a split tab whose shells are being opened again
	later       bool              // and to connect to once it is shown
	typedPw     string            // the password asked for at connect
	savePw      bool              // save it in place of the one the server refused, once it works

	// Its tab (switcher.go).
	used           uint64 // when it was in front last, counted by serverTabs.seq
	pinned         bool
	copying        atomic.Int32 // pastes under way that read or write here
	tabSel, tabCls widget.Clickable
	tabCtx         bool
}

type termTab struct {
	t        *term.Terminal
	in       *termGroup // the tab it is a part of (split.go)
	n        int
	dir      string // where it started
	name     string // given by the user; "" = server:n
	sel, cls widget.Clickable
	ctx      bool      // right-click area
	held     bool      // a long press opened the menu; its release isn't a click
	lastTap  time.Time // for double-clicks
	prompts  int64     // prompts the file list has followed (follow.go)
}

// tabLabel is what a terminal tab is called: the name given to it, else the
// server's and the tab's number.
func (s *Session) tabLabel(tab *termTab) string {
	if tab.name != "" {
		return tab.name
	}
	return s.Host.Title() + ":" + itoa(tab.n)
}

func (s *Session) connected() bool { return s.State == sConnected && s.Conn != nil }

// lost reports whether the connection of s ended. s is nil for local files.
func (s *Session) lost() bool {
	if s == nil {
		return false
	}
	if !s.connected() {
		return true
	}
	select {
	case <-s.Conn.Done(): // onClosed hasn't run yet
		return true
	default:
		return false
	}
}

// knownHosts adapts pinned keys for the dial goroutine: it reads a snapshot
// and writes back through the UI goroutine. Connections to many servers share
// one, so a key accepted for the first is known to those after it.
type knownHosts struct {
	u    *UI
	mu   sync.Mutex
	snap map[string]store.KnownHost
}

func (k *knownHosts) Lookup(h string) (string, string, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	v, ok := k.snap[h]
	return v.Type, v.Key, ok
}

func (k *knownHosts) Elsewhere(hostPort, key string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	for name, v := range k.snap {
		if hp, _ := store.SplitNetHost(name); hp == hostPort && v.Key == key {
			return true
		}
	}
	return false
}

func (k *knownHosts) Pin(h, t, b, fp string) {
	v := store.KnownHost{Host: h, Type: t, Key: b, Fingerprint: fp, Added: time.Now()}
	k.note(v)
	k.u.post(func() {
		k.u.data.PutKnownHost(v)
		k.u.save()
	})
}

func (k *knownHosts) note(v store.KnownHost) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.snap[v.Host] = v
}

// connect opens (or focuses) a session to host. then runs once connected. It
// returns nil when the phone's limit is reached: the user is asked, and it
// may still connect later.
func (u *UI) connect(h store.Host, then func(*Session)) *Session {
	return u.connectOr(h, then, func() { u.connect(h, then) })
}

// connectOr is connect with what to do once the user made room.
func (u *UI) connectOr(h store.Host, then func(*Session), again func()) *Session {
	for _, s := range u.sessions {
		if s.Host.ID != h.ID {
			continue
		}
		if s.State == sConnecting && !sameLogin(s.Host, h) {
			s.cancel() // edited meanwhile: start again with the new settings
			s.State = sClosed
		}
		if s.State == sFailed || s.State == sClosed {
			// Try again in place rather than list the server twice.
			if !u.roomFor(h, again) {
				return nil
			}
			u.active = s
			if then != nil {
				s.after = append(s.after, then)
			}
			s.reconnect()
			return s
		}
		if s.State == sConnecting || s.State == sConnected {
			u.active = s
			if then != nil {
				if s.connected() {
					then(s)
				} else {
					s.after = append(s.after, then)
				}
			}
			return s
		}
	}
	if !u.roomFor(h, again) {
		return nil
	}
	u.nextSID++
	s := &Session{u: u, ID: u.nextSID, Host: h, State: sConnecting, panes: minLocal}
	if then != nil {
		s.after = append(s.after, then)
	}
	u.sessions = append(u.sessions, s)
	u.active = s
	s.dial()
	return s
}

// hostConfig is how to connect to h. An unknown or changed host key is
// shown to the user until ctx ends.
func (u *UI) hostConfig(ctx context.Context, h store.Host) (sshx.Config, error) {
	return u.hostConfigFor(ctx, h, &dialCache{})
}

// dialCache is what connections to many servers share: keys that took time to
// unlock, and the known hosts.
type dialCache struct {
	signers map[string]ssh.Signer // by the key's ID
	known   *knownHosts
	hops    int // gateways between this device and the server being set up
}

func (u *UI) hostConfigFor(ctx context.Context, h store.Host, cache *dialCache) (sshx.Config, error) {
	cfg := sshx.Config{
		Addr: h.Addr, Port: h.Port, User: h.User,
		KeepAlive: time.Duration(u.data.Settings.KeepAliveSec) * time.Second,
		Timeout:   20 * time.Second,
	}
	if u.mobile() {
		// Fewer pings while nobody looks save a phone's battery. A computer keeps
		// the pace: routers and firewalls drop connections that are quiet for long.
		cfg.Idle = u.idle
	} else {
		// A VPN that comes back within minutes finds its shells still running.
		// (Phones close connections themselves when the network changes.)
		cfg.Patient = true
		cfg.OnSilent = func() { u.post(func() {}) } // draw what waiting() says
	}
	switch h.Auth {
	case store.AuthKey:
		k, ok := u.data.Key(h.KeyID)
		if !ok {
			return cfg, errors.New(i18n.T("err.keymissing"))
		}
		signer := cache.signers[k.ID]
		if signer == nil {
			var err error
			if signer, err = sshx.ParseSigner(k.PrivatePEM, k.Passphrase); err != nil {
				return cfg, err
			}
			if cache.signers == nil {
				cache.signers = map[string]ssh.Signer{}
			}
			cache.signers[k.ID] = signer
		}
		cfg.Signer = signer
		cfg.Password = h.Password // optional fallback / 2FA
	case store.AuthAgent:
		cfg.UseAgent = true
		cfg.Password = h.Password
	default:
		cfg.Password = h.Password
	}
	if cache.known == nil {
		snap := map[string]store.KnownHost{}
		for _, k := range u.data.KnownHosts {
			snap[k.Host] = k
		}
		cache.known = &knownHosts{u: u, snap: snap}
	}
	cfg.KnownHosts = cache.known
	cfg.ConfirmHostKey = u.confirmKey(ctx)
	if h.Net != "" {
		if err := u.throughNet(&cfg, h, cache); err != nil {
			return cfg, err
		}
	}
	return cfg, nil
}

// confirmKey shows an unknown or changed host key to the user until ctx ends.
func (u *UI) confirmKey(ctx context.Context) func(sshx.HostKeyRequest) bool {
	return func(req sshx.HostKeyRequest) bool {
		reply := make(chan bool, 1)
		u.post(func() { u.askConn(ctx, func() { u.showHostKeyDialog(req, reply) }) })
		select {
		case ok := <-reply:
			return ok
		case <-ctx.Done():
			return false
		}
	}
}

func (s *Session) dial() { s.dialOnce(false) }

// dialOnce connects. again: with the password that was typed for the last connection.
func (s *Session) dialOnce(again bool) {
	u := s.u
	ctx, cancel := context.WithCancel(context.Background())
	cfg, err := u.hostConfig(ctx, s.Host)
	if err != nil {
		cancel()
		s.fail(err)
		return
	}
	if cfg.Signer == nil && !cfg.UseAgent {
		cfg.Password = cmp.Or(s.typedPw, cfg.Password)
	}
	// While it reconnects by itself nothing pops up: somebody may be typing in another server.
	cfg.ViaQuiet = s.retries > 0
	late := false // answered
	if cfg.Signer == nil && !cfg.UseAgent && (cfg.Password == "" || s.retries == 0) {
		cfg.AskPassword = func(again bool) (string, bool) {
			reply := make(chan passwordAnswer, 1)
			u.post(func() { u.askConn(ctx, func() { u.showLoginDialog(s.Host, again, reply) }) })
			select {
			case a := <-reply:
				if a.ok {
					u.post(func() { s.typedPw, s.savePw, late = a.pw, a.save, true })
				}
				return a.pw, a.ok
			case <-ctx.Done():
				return "", false
			}
		}
	}
	s.cancel, s.later = cancel, false
	s.State, s.Err = sConnecting, ""
	go func() {
		conn, err := sshx.Dial(ctx, cfg)
		u.post(func() {
			if ctx.Err() != nil { // closed, or started again with other settings
				if err == nil {
					conn.Close()
				}
				return
			}
			if err != nil && late && !again && !refused(err) && !errors.Is(err, sshx.ErrNoPassword) {
				s.dialOnce(true) // the server had hung up before the answer was there
				return
			}
			if err != nil {
				s.fail(err)
				return
			}
			if s.State != sConnecting { // closed while dialing
				conn.Close()
				return
			}
			s.onConnected(conn)
		})
	}()
}

// refused reports whether the server didn't accept the login; that of the server
// in between is another matter (gateRefused).
func refused(err error) bool {
	var gate *sshx.GateError
	return !errors.As(err, &gate) && strings.Contains(err.Error(), "unable to authenticate")
}

func gateRefused(err error) bool {
	var gate *sshx.GateError
	return errors.As(err, &gate) && refused(gate.Err)
}

func (s *Session) fail(err error) {
	s.State = sFailed
	if s.Err = friendlyErr(err); errors.Is(err, sshx.ErrNoPassword) && s.Host.Password != "" && !atGate(err) {
		s.Err = i18n.T("err.auth") // the saved one was refused
	}
	refused := refused(err)
	if refused {
		s.typedPw, s.savePw = "", false // ask again
	}
	if s.retries > 0 && !refused && !gateRefused(err) && !errors.Is(err, sshx.ErrHostKeyRejected) && !errors.Is(err, sshx.ErrNoPassword) {
		// Still reconnecting after a drop: keep pending actions and retry quietly.
		s.scheduleReconnect()
		return
	}
	s.after, s.retrying = nil, false
	if !s.lostShown() {
		s.u.toastErr(i18n.F("conn.failed", s.Host.Title(), s.Err))
	}
}

// lostShown reports whether the page already says that s is disconnected; a
// message would cover its Retry button.
func (s *Session) lostShown() bool {
	return s.u.active == s && (s.u.page == PageFiles || s.u.page == PageTerminal && len(s.Terms) > 0)
}

func friendlyErr(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, sshx.ErrNoGate) {
		return i18n.T("via.nogate.host")
	}
	if gate := (*sshx.GateError)(nil); errors.As(err, &gate) {
		switch {
		case errors.Is(gate.Err, sshx.ErrNoForwarding):
			return i18n.F("via.err.off", gate.Name)
		case gate.Beyond:
			return i18n.F("via.err.beyond", gate.Name, friendlyErr(gate.Err))
		case gate.Direct && slices.Contains([]string{"err.timeout", "err.unreachable"}, netErrKey(gate.Err, gate.Err.Error())):
			return i18n.F("via.err.direct", gate.Name, friendlyErr(gate.Err))
		}
		return i18n.F("via.err", gate.Name, friendlyErr(gate.Err))
	}
	msg := err.Error()
	switch {
	case errors.Is(err, sshx.ErrHostKeyRejected):
		return i18n.T("err.hostkey")
	case errors.Is(err, sshx.ErrNoPassword):
		return i18n.T("err.nopassword")
	case errors.Is(err, sshx.ErrNoLogin):
		return i18n.T("err.nologin")
	case strings.Contains(msg, "unable to authenticate"):
		return i18n.T("err.auth")
	case errors.Is(err, sshx.ErrPassphraseNeeded):
		return i18n.T("err.passphrase")
	}
	return errText(err)
}

// keepPassword saves the password that was typed because the saved one is wrong.
func (s *Session) keepPassword() {
	if !s.savePw {
		return
	}
	s.savePw = false
	// Only for the login it was typed for: the server may have been edited meanwhile.
	if h, ok := s.u.data.Host(s.Host.ID); ok && sameLogin(h, s.Host) {
		edited := h
		edited.Password = s.typedPw
		s.Host = s.u.data.EditHost(h, edited)
		s.typedPw = ""
	}
}

func (s *Session) onConnected(conn *sshx.Conn) {
	u := s.u
	s.Conn, s.State = conn, sConnected
	s.retries, s.retrying, s.noFiles = 0, false, false
	s.restoreShells()
	s.keepPassword()
	u.data.TouchHost(s.Host.ID)
	u.save()
	u.noteSoon() // the click that opened the first server came before it was there
	start := s.Host.StartDir
	if s.Remote != nil {
		start = s.Remote.Path // reconnected: the list stays where it is
	} else if s.want != nil {
		start = cmp.Or(s.want.Dir, start)
	}
	askHome := s.want != nil && s.home == ""
	conn.OnClose(func(err error) {
		u.post(func() {
			if s.Conn == conn { // not given up for a new one (reopen)
				s.onClosed(err)
			}
		})
	})
	go func() {
		cl, err := conn.SFTP()
		if err != nil {
			select { // the session ended, or the whole connection?
			case <-conn.Done():
			case <-time.After(300 * time.Millisecond):
			}
		}
		missing, home := "", ""
		if err == nil && start != "" {
			if _, serr := cl.Stat(start); errors.Is(serr, fs.ErrNotExist) {
				missing, start = start, "" // deleted since: don't start on an error page
			}
		}
		if err == nil && start == "" {
			if h, herr := cl.Getwd(); herr == nil && h != "" {
				start, home = h, h
			} else {
				start = "/"
			}
		} else if err == nil && askHome {
			home, _ = cl.Getwd() // so that no terminal there types a cd
		}
		u.post(func() {
			if err != nil {
				if s.Conn != conn || !s.connected() {
					return // it was the connection: what waits goes on after the next one
				}
				if s.Remote != nil {
					u.toastErr(i18n.F("err.sftp", errText(err)))
				}
				s.noFiles = s.Remote == nil
				s.runAfter() // a terminal needs no SFTP
				return
			}
			if home != "" {
				s.home = home
			}
			if s.Conn != conn {
				return // dropped again meanwhile
			}
			if b := s.Remote; b == nil {
				s.Remote = newBrowser(u, sftpx.NewRemote(cl), s)
				s.Remote.open(start)
			} else {
				b.fs.(sftpx.Remote).Use(cl)
				if missing != "" && b.Path == missing {
					b.open(start)
				} else {
					b.load() // perhaps another folder than at the drop
				}
			}
			if missing != "" {
				u.toastMsg(i18n.F("files.startgone", missing))
			}
			u.sendOpened(s.Host.ID)
			s.runAfter()
		})
	}()
	s.statsIdle = new(atomic.Bool)
	s.statsIdle.Store(true) // watchStats starts a poller when one is needed
	u.autoStartTunnels(s)
}

func (s *Session) runAfter() {
	after := s.after
	s.after = nil
	for _, f := range after {
		f(s)
	}
}

func (s *Session) onClosed(err error) {
	if s.State == sClosed {
		return
	}
	wasConnected := s.State == sConnected
	s.State = sClosed
	if s.parked.Load() {
		return // closed in the background on purpose: unpark reconnects
	}
	if err != nil {
		s.Err = friendlyErr(err)
	}
	if wasConnected {
		if !s.lostShown() {
			msg := i18n.F("conn.closed", s.Host.Title())
			if n := s.u.downCount(); n > 2 {
				msg = i18n.Plural("conn.manyclosed", n)
			}
			s.u.toastMsg(msg)
		}
		s.retries = 0
		s.scheduleReconnect()
	}
}

// retryDelay is the pause before the nth automatic reconnect after a drop: 2, 4
// and 8 s, then every 15 s, and once a minute after ten minutes.
func retryDelay(n int) time.Duration {
	switch {
	case n <= 3:
		return time.Duration(1<<n) * time.Second
	case n <= 43:
		return 15 * time.Second
	}
	return time.Minute
}

// scheduleReconnect tries again until the server is back, the user disconnects or
// it refuses the login (fail). Not while nobody can see it: a locked app has no
// passwords at hand, and a phone in the background should sleep. retryDropped
// goes on from there.
func (s *Session) scheduleReconnect() {
	s.retries++
	s.retrying = true
	s.retryGen++
	u, gen := s.u, s.retryGen
	time.AfterFunc(retryDelay(s.retries), func() {
		if u.mobile() && u.idle() {
			return
		}
		u.post(func() {
			if gen == s.retryGen && !u.locked {
				s.retryNow()
			}
		})
	})
}

func (s *Session) retryNow() {
	if s.retrying && (s.State == sClosed || s.State == sFailed) && s.u.hasSession(s) {
		s.reconnect()
	}
}

// retryDropped reconnects dropped sessions at once, back from the lock screen or
// the background.
func (u *UI) retryDropped() {
	for _, s := range u.sessions {
		s.retryNow()
	}
}

// waiting reports that the server of a connected session doesn't answer, and
// the connection is kept because it may yet (sshx.Config.Patient).
func (s *Session) waiting() bool { return s.connected() && s.Conn.Silent() }

// browseEdited is browse for a server whose settings were just saved. A connection that is still
// open was made with the old ones: going on with it would look as if the new login worked.
func (u *UI) browseEdited(h store.Host) {
	i := slices.IndexFunc(u.sessions, func(s *Session) bool {
		return s.Host.ID == h.ID && s.connected() && !sameLogin(s.Host, h)
	})
	if i < 0 {
		u.browse(h, "")
		return
	}
	s, msg := u.sessions[i], i18n.T("relogin.msg")
	if !sameServer(s.Host, h) {
		msg = i18n.T("relogin.moved")
	}
	u.confirm(i18n.T("relogin.title"), i18n.F("relogin.now", i18n.Keep(s.Host.Label()))+"\n"+msg, i18n.T("relogin.ok"), false, func() {
		if u.hasSession(s) && s.connected() {
			s.relogin()
		}
		u.browse(h, "")
	})
}

// relogin connects again with the settings saved now, in place of the open connection.
func (s *Session) relogin() {
	go s.Conn.Close()
	s.Conn, s.State = nil, sClosed
	s.retries, s.retrying, s.typedPw, s.savePw = 0, false, "", false
	s.reconnect()
}

// followHost takes over what a sync or another window changed about the server of s. The login
// stays the one it is connected with, until the next connection. A device that joins a sync gets
// the other's IDs, so a server that is gone is looked for by its address, but for one that is
// open itself: a server may be saved twice.
func (s *Session) followHost() {
	u := s.u
	h, ok := u.data.Host(s.Host.ID)
	if !ok {
		i := slices.IndexFunc(u.data.Hosts, func(h store.Host) bool {
			return h.Addr == s.Host.Addr && h.Port == s.Host.Port && h.User == s.Host.User && !slices.ContainsFunc(u.sessions, func(o *Session) bool { return o.Host.ID == h.ID })
		})
		if i < 0 {
			return // deleted: it stays as it was until it is closed
		}
		h = u.data.Hosts[i]
	}
	old := s.Host
	s.Host = h
	for _, o := range u.opened {
		if o.hostID == old.ID {
			o.hostID = h.ID
		}
	}
	s.Host.Addr, s.Host.Port, s.Host.User = old.Addr, old.Port, old.User
	s.Host.Auth, s.Host.Password, s.Host.StartDir = old.Auth, old.Password, old.StartDir
	if _, ok := u.data.Key(old.KeyID); ok {
		s.Host.KeyID = old.KeyID // else the same key under its new ID
	}
}

// giveUp replaces a connection that doesn't answer with a new one.
func (s *Session) giveUp() {
	go s.Conn.Abort()
	s.Conn, s.State = nil, sClosed
	s.retries, s.retrying = 1, true
	s.reconnect()
}

func (u *UI) hasSession(s *Session) bool {
	for _, x := range u.sessions {
		if x == s {
			return true
		}
	}
	return false
}

func sameServer(a, b store.Host) bool {
	return a.Addr == b.Addr && a.Port == b.Port && a.User == b.User && a.Net == b.Net
}

func sameLogin(a, b store.Host) bool {
	return sameServer(a, b) && a.Auth == b.Auth && a.Password == b.Password && a.KeyID == b.KeyID
}

// setHost takes over edited settings while s is not connected. The folder and
// terminals it would come back to are forgotten if they belong elsewhere.
func (s *Session) setHost(h store.Host) {
	if !sameServer(s.Host, h) {
		for _, t := range s.Terms {
			t.t.Close()
		}
		s.Terms, s.ActiveTerm, s.Remote, s.home = nil, 0, nil, ""
		s.typedPw, s.savePw, s.want = "", false, nil
	}
	if s.Host.Password != h.Password { // edited: it counts, not what was typed
		s.typedPw, s.savePw = "", false
	}
	if s.Host.StartDir != h.StartDir {
		if s.want != nil {
			s.want.Dir = ""
		}
		s.Remote = nil
	}
	s.Host = h
}

// canEdit reports whether the server of s is still saved.
func (u *UI) canEdit(s *Session) bool {
	if s == nil {
		return false
	}
	_, ok := u.data.Host(s.Host.ID)
	return ok
}

// editSession opens the settings of a server that can't be reached.
func (u *UI) editSession(s *Session) {
	if s == nil {
		return
	}
	if h, ok := u.data.Host(s.Host.ID); ok {
		u.editHost(h)
	}
}

// reconnect re-dials a closed or failed session in place.
func (s *Session) reconnect() {
	if s.State == sConnecting || s.State == sConnected {
		return
	}
	if h, ok := s.u.data.Host(s.Host.ID); ok {
		s.setHost(h)
	}
	s.prev, s.Stats = nil, stats.Snapshot{}
	s.dial()
}

// watchStats records that a stats view is drawing s now, and starts the
// poller if there is none.
func (s *Session) watchStats(now time.Time) {
	s.statsSeen.Store(now.UnixNano())
	if s.Conn != nil && s.statsIdle != nil && s.statsIdle.CompareAndSwap(true, false) {
		go s.pollStats(s.Conn, s.statsIdle, s.u.data.Settings.StatsInterval)
	}
}

// pollStats samples server usage while someone is looking at it. Each sample
// is a remote command, so polling every session all the time would cost CPU,
// battery and traffic on both ends for numbers nobody sees: the poller ends
// when no stats view has drawn the session for 1.5 intervals (another
// session or screen is in front, or the app is in the background and draws
// no frames) and watchStats starts another.
func (s *Session) pollStats(conn *sshx.Conn, idle *atomic.Bool, sec int) {
	if sec == 3 && s.u.mobile() {
		sec = 5 // the default is 3 s; phones refresh less often to save battery
	}
	interval := time.Duration(sec) * time.Second
	if interval < time.Second {
		interval = 3 * time.Second
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	failures := 0
	for {
		// A stats view on screen redraws after every sample, so it marks the
		// session seen at least once per interval; one and a half intervals
		// without that means nobody is looking.
		stale := func() bool { return time.Since(time.Unix(0, s.statsSeen.Load())) > interval+interval/2 }
		if stale() {
			// Set idle before the second look: a watchStats that ran in
			// between either is seen here or has started a poller itself.
			idle.Store(true)
			if stale() || !idle.CompareAndSwap(true, false) {
				return
			}
			t.Reset(interval)
		}
		path, _ := s.statsPath.Load().(string)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		out, err := conn.Run(ctx, stats.Command(path))
		cancel()
		if err != nil && len(out) == 0 {
			failures++
		} else {
			failures = 0
			sample := stats.Parse(string(out), time.Now())
			s.u.post(func() {
				s.Stats = stats.Compute(s.prev, sample)
				s.prev = &sample
			})
		}
		if failures >= 5 {
			return // server does not allow exec; stop trying
		}
		select {
		case <-conn.Done():
			return
		case <-t.C:
		}
	}
}

// close ends the session and removes it.
func (s *Session) close() {
	u := s.u
	if s.cancel != nil {
		s.cancel()
	}
	for _, t := range s.Terms {
		t.t.Close()
	}
	// Drop the emulators and listing now: widgets from the last frame can
	// keep the Session itself reachable for a while.
	s.Terms, s.ActiveTerm = nil, 0
	if u.clip != nil && u.clip.from == s.Remote {
		u.clip = nil
	}
	s.Remote = nil
	for id, rt := range u.tunnels {
		if rt.sess == s {
			rt.t.Close()
			delete(u.tunnels, id)
		}
	}
	s.State = sClosed
	if s.Conn != nil {
		go s.Conn.Close()
	}
	// A new list: loops over the old one go on, and nothing keeps s reachable.
	out := make([]*Session, 0, len(u.sessions))
	for _, x := range u.sessions {
		if x != s {
			out = append(out, x)
		}
	}
	u.sessions = out
	u.dropGates()
	u.tabs.forget(s)
	if u.active == s {
		u.active = nil
		if len(out) > 0 { // back to the one used before
			u.active = slices.MaxFunc(out, func(a, b *Session) int { return cmp.Compare(a.used, b.used) })
		}
	}
}

// openTerminal starts a new shell tab, optionally cd-ing into dir.
func (s *Session) openTerminal(dir string, show bool) {
	s.openTerminalWith(dir, "", show)
}

// openTerminalWith is openTerminal for a tab that starts by running cmd.
func (s *Session) openTerminalWith(dir, cmd string, show bool) {
	s.startShell(dir, cmd, func(t *term.Terminal) {
		if s.u.active != s {
			return // another server was chosen meanwhile: stay there
		}
		if show {
			s.u.showTerminal()
		}
		t.RequestFocus(s.u.mobile())
	})
}

// termDir is where a terminal is: the folder its shell reports (OSC 7), or
// where it started for shells that report none.
func (s *Session) termDir(t *term.Terminal) string {
	if cwd := t.Cwd(); cwd != "" {
		return cwd
	}
	for _, x := range s.Terms {
		if x.t == t {
			return x.dir
		}
	}
	return ""
}

// showShell goes to a terminal that is already open, one in dir if there is
// such a tab, and opens a new one only when there is none.
func (s *Session) showShell(dir string) {
	if len(s.Terms) == 0 {
		if s.opening > 0 {
			s.showNext = true
			return
		}
		s.openTerminal(dir, true)
		return
	}
	in := func(i int) bool {
		t := s.Terms[i]
		return t.t.Alive() && s.termDir(t.t) == dir
	}
	s.activeTerm() // a valid s.ActiveTerm
	if !in(s.ActiveTerm) {
		for i := range s.Terms {
			if in(i) {
				s.ActiveTerm = i
				break
			}
		}
	}
	s.u.showTerminal()
	s.activeTerm().RequestFocus(false)
}

// termTo takes the terminal beside the files on a computer to a saved folder that
// was opened: the one in front if its shell waits at an empty prompt, else one
// that is there already or a new one. What runs or is half typed is left alone,
// and so are the keyboard, a minimized panel and a server without terminals.
func (s *Session) termTo(dir string) {
	if s.u.class != expanded || !s.connected() || s.reviving > 0 || s.opening > 0 {
		return
	}
	if s.want != nil && len(s.want.Terms) > 0 { // still to be opened again
		if !s.shellAsked {
			s.want.Terms[max(0, min(s.want.Term, len(s.want.Terms)-1))].Dir = dir
		}
		return
	}
	if s.activeTerm() == nil {
		return // launchLayout starts the first one there
	}
	idle := func(tab *termTab) (at string, ok bool) {
		if at, ok = tab.t.Idle(); !ok {
			return "", false
		}
		if at == "" {
			at = s.termDir(tab.t)
		}
		if rest, home := strings.CutPrefix(at, "~"); home && s.home != "" {
			at = path.Join(s.home, rest)
		}
		return at, true
	}
	front := s.Terms[s.ActiveTerm]
	if at, ok := idle(front); ok {
		if at != dir {
			front.t.SendText(" cd " + quoteDir(dir) + "\r")
			front.dir = dir
		}
		return
	}
	for _, tab := range s.Terms {
		if at, ok := idle(tab); ok && at == dir {
			s.setFront(tab)
			return
		}
	}
	s.startShell(dir, "", nil)
}

// launchLayout sets up the desktop file page the first time it shows a
// server: the terminal panel is open with a shell in the server's folder. The
// keyboard stays with the files. A panel or shell closed later stays closed.
func (u *UI) launchLayout() {
	s := u.active
	if u.page != PageFiles || s == nil || s.launched || !s.connected() || s.Remote == nil && !s.noFiles {
		return
	}
	s.launched = true
	u.shell.dockOpen, u.shell.dockMax = true, false
	if !s.shellAsked {
		if s.Remote == nil {
			s.startShell("", "", nil)
			return
		}
		s.startShell(s.Remote.Path, "", nil)
		s.Remote.focusPane()
	}
}

// restoreShells goes on in the tabs whose shells were cut off by a drop: a new
// shell in the folder each was in, under the output that is already there. The
// command that was running is typed again, and started if it only shows
// something (term.OnlyWatches); anything else waits for the user's Enter.
func (s *Session) restoreShells() {
	u, conn := s.u, s.Conn
	type lost struct {
		tab        *termTab
		cmd, dir   string
		cols, rows int
	}
	var tabs []lost
	for _, tab := range s.Terms {
		cols, rows := tab.t.Size()
		cmd, dir := tab.t.LeftOff()
		if dir == "" {
			dir = s.termDir(tab.t)
		}
		tabs = append(tabs, lost{tab, cmd, dir, cols, rows})
	}
	if s.reviving = len(tabs); s.reviving == 0 {
		return
	}
	go func() {
		for _, l := range tabs {
			sh, err := conn.OpenShell(l.cols, l.rows)
			if err == nil {
				l.tab.t.Finish()
			}
			u.post(func() {
				here := s.Conn == conn && s.connected() && slices.Contains(s.Terms, l.tab)
				if s.Conn == conn {
					s.reviving--
				}
				switch {
				case err != nil && here:
					u.toastErr(i18n.F("err.shell", errText(err)))
				case err == nil && !here: // closed, or dropped again meanwhile
					sh.Close()
				case err == nil:
					notify, attached := s.shellNotify(sh, l.dir, l.cmd, false)
					note := "term.resumed"
					switch {
					case l.cmd == "":
					case term.OnlyWatches(l.cmd):
						note = "term.resumed.run"
					default:
						note = "term.resumed.ask"
					}
					note = i18n.F(note, time.Now().Format("15:04"))
					l.tab.t.Reattach(sh.Stdout, sh.Stdin, sh, notify, note)
					attached(l.tab.t)
				}
			})
		}
	}()
}

// startShell opens a shell in a new tab, then calls ready if it isn't nil.
func (s *Session) startShell(dir, cmd string, ready func(*term.Terminal)) {
	u := s.u
	if !s.connected() {
		return
	}
	s.shellAsked = true
	s.opening++
	conn := s.Conn
	go func() {
		sh, err := conn.OpenShell(80, 24) // the size term.New starts with
		u.post(func() {
			s.opening--
			if err != nil {
				u.toastErr(i18n.F("err.shell", errText(err)))
				return
			}
			if s.Conn != conn { // dropped while it opened
				sh.Close()
				return
			}
			notify, attached := s.shellNotify(sh, dir, cmd, true)
			t := term.New(sh.Stdout, sh.Stdin, sh, notify, u.data.Settings.ScrollbackRows)
			attached(t)
			s.termSeq++
			tab := &termTab{t: t, n: s.termSeq, dir: dir}
			newGroup(tab)
			s.Terms = append(s.Terms, tab)
			s.ActiveTerm = len(s.Terms) - 1
			if ready != nil {
				ready(t)
			}
			if s.showNext {
				s.showNext = false
				if u.active == s {
					u.showTerminal()
					t.RequestFocus(false) // as with one that is there already
				}
			}
		})
	}()
}

// quoteDir quotes a folder for the shell, which has to see a leading "~" itself.
func quoteDir(dir string) string {
	if rest, ok := strings.CutPrefix(dir, "~/"); ok {
		return "~/" + sshx.ShellQuote(rest)
	}
	return sshx.ShellQuote(dir)
}

// shellNotify is what the terminal of sh calls when its screen changes. Once
// there is a terminal, call attached, which also sends the shell to dir and types
// cmd: one to run, or the one to go on with, which waits for Enter unless it only
// watches.
func (s *Session) shellNotify(sh *sshx.Shell, dir, cmd string, run bool) (notify func(), attached func(*term.Terminal)) {
	u := s.u
	// Output can arrive before the terminal is known here; redraw then, to be safe.
	var tp atomic.Pointer[term.Terminal]
	var ended atomic.Bool
	var lastOut atomic.Int64
	notify = func() {
		lastOut.Store(time.Now().UnixNano())
		if t := tp.Load(); t != nil {
			u.termChanged(t)
			if !t.Alive() && ended.CompareAndSwap(false, true) {
				s.shellEnded(t, sh.Wait())
			}
		} else {
			u.plat.Invalidate()
		}
	}
	attached = func(t *term.Terminal) {
		tp.Store(t)
		if dir == s.home || dir == "~" {
			dir = ""
		}
		if dir == "" && cmd == "" {
			return
		}
		go func() {
			// Typed at the prompt: before the shell shows it, the
			// terminal would echo the line a second time.
			quiet := func(d time.Duration, ready func() bool) bool {
				for start := time.Now(); time.Since(start) < d && t.Alive(); time.Sleep(30 * time.Millisecond) {
					if at := lastOut.Load(); at != 0 && ready() && time.Since(time.Unix(0, at)) > 150*time.Millisecond {
						return true
					}
				}
				return false
			}
			quiet(3*time.Second, func() bool { return true })
			seen := int64(0)
			if dir != "" {
				seen = t.Prompts()
				sh.Stdin.Write([]byte(" cd " + quoteDir(dir) + "\r"))
			}
			if cmd == "" {
				return
			}
			wait := 10 * time.Second
			if run {
				wait = 3 * time.Second // then without the prompt: some shells don't mark it
			}
			if !quiet(wait, func() bool { return t.Prompts() > seen }) && !run {
				return
			}
			u.post(func() {
				if !t.Alive() || t.Prompts() > 0 && !t.Untouched() {
					return // the user is typing already
				}
				t.SendText(cmd)
				if run || term.OnlyWatches(cmd) {
					t.SendText("\r")
				}
			})
		}()
	}
	return notify, attached
}

func (s *Session) activeTerm() *term.Terminal {
	if len(s.Terms) == 0 {
		return nil
	}
	if s.ActiveTerm >= len(s.Terms) {
		s.ActiveTerm = len(s.Terms) - 1
	}
	return s.Terms[s.ActiveTerm].t
}

// shellEnded closes the tab of a shell that exited ("exit", Ctrl+D). One cut
// off with its connection stays, so its output can still be read.
func (s *Session) shellEnded(t *term.Terminal, err error) {
	var missing *ssh.ExitMissingError
	if errors.As(err, &missing) {
		return
	}
	s.u.post(func() {
		for i, tab := range s.Terms {
			if tab.t == t {
				focused := t.Focused()
				s.closeTerm(i)
				if next := s.activeTerm(); next != nil && focused {
					next.RequestFocus(false)
				}
				return
			}
		}
	})
}

func (s *Session) closeTerm(i int) {
	if i < 0 || i >= len(s.Terms) {
		return
	}
	tab, front := s.Terms[i], i == s.ActiveTerm
	next := tab.in.partGone(tab)
	if i < s.ActiveTerm {
		s.ActiveTerm--
	}
	tab.t.Close()
	s.Terms = slices.Delete(s.Terms, i, i+1)
	if s.ActiveTerm >= len(s.Terms) {
		s.ActiveTerm = max(0, len(s.Terms)-1)
	}
	switch {
	case !front || len(s.Terms) == 0:
	case next != nil: // another part of the same tab
		s.setFront(next)
	default:
		s.setFront(s.Terms[s.ActiveTerm].in.front)
	}
}

// showTerminal moves to the terminal: full screen on phones/tablets, the
// docked panel on desktop.
func (u *UI) showTerminal() {
	if u.class == expanded {
		u.shell.dockOpen = true
		if u.active != nil && u.active.panes.maximized() { // make room for it
			u.active.panes = u.active.panesWas
		}
		if u.page != PageFiles && u.page != PageTerminal {
			u.navigate(PageFiles)
		}
		return
	}
	u.navigate(PageTerminal)
}

// --- tunnels -------------------------------------------------------------------

type runningTunnel struct {
	cfg  store.Tunnel
	t    *sshx.Tunnel
	sess *Session
}

func (u *UI) startTunnel(tn store.Tunnel) {
	h, ok := u.data.Host(tn.HostID)
	if !ok {
		return
	}
	u.connect(h, func(s *Session) {
		if _, running := u.tunnels[tn.ID]; running {
			return
		}
		conn := s.Conn
		spec := sshx.TunnelSpec{Kind: tn.Kind, BindAddr: tn.BindAddr, BindPort: tn.BindPort,
			TargetHost: tn.TargetHost, TargetPort: tn.TargetPort}
		t, err := sshx.StartTunnel(conn, spec)
		if sshx.AddrInUse(err) {
			// Likely: an auto-start tunnel of a server open in two windows.
			u.toastMsg(i18n.F("tun.inuse", tunnelTitle(tn), tn.BindPort))
			return
		}
		if err != nil {
			u.toastErr(i18n.F("tun.failed", tunnelTitle(tn), errText(err)))
			return
		}
		u.tunnels[tn.ID] = &runningTunnel{cfg: tn, t: t, sess: s}
		u.toastMsg(i18n.F("tun.started", tunnelTitle(tn)))
		go func() {
			<-t.Done()
			u.post(func() {
				if rt, ok := u.tunnels[tn.ID]; ok && rt.t == t {
					delete(u.tunnels, tn.ID)
					select {
					case <-conn.Done(): // the connection was lost: it comes back with it
						s.lostTunnels = append(s.lostTunnels, tn.ID)
						if s.connected() {
							u.autoStartTunnels(s)
						}
						return
					default:
					}
					if err := t.Err(); err != nil {
						u.toastErr(i18n.F("tun.stopped", tunnelTitle(tn), errText(err)))
					}
				}
			})
		}()
	})
}

func (u *UI) stopTunnel(id string) {
	if rt, ok := u.tunnels[id]; ok {
		delete(u.tunnels, id)
		rt.t.Close()
	}
}

// autoStartTunnels starts the tunnels that s starts with, and those that ran
// when its connection was lost.
func (u *UI) autoStartTunnels(s *Session) {
	lost := s.lostTunnels
	s.lostTunnels = nil
	for _, tn := range u.data.Tunnels {
		if tn.HostID == s.Host.ID && (tn.AutoStart || slices.Contains(lost, tn.ID)) {
			u.startTunnel(tn)
		}
	}
}

// tunnelName titles a tunnel where its ports are shown too.
func tunnelName(t store.Tunnel) string {
	if t.Name != "" {
		return t.Name
	}
	return kindLabel(t.Kind)
}

// tunnelTitle names a tunnel on its own, by its ports if it has no name.
func tunnelTitle(t store.Tunnel) string {
	if t.Name != "" {
		return t.Name
	}
	return i18n.Keep(sshx.TunnelSpec{Kind: t.Kind, BindAddr: t.BindAddr, BindPort: t.BindPort, TargetHost: t.TargetHost, TargetPort: t.TargetPort}.String())
}
