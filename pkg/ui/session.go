package ui

import (
	"context"
	"errors"
	"io/fs"
	"strings"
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
	onLocal bool
	panes   paneView
	// launched: the file page has shown this server once (launchLayout).
	// shellAsked: a shell was opened, or is being opened.
	launched, shellAsked bool
	opening              int    // shells on their way
	showNext             bool   // go to the terminal once the next one is open
	home                 string // the server's home folder, once known
	// What a reconnect goes back to: the folder, and a shell per terminal.
	back       string
	backShells []backShell
	backActive int
	backFocus  bool

	Terms      []*termTab
	ActiveTerm int
	termSeq    int

	statsPath atomic.Value // string
	// statsSeen is when a stats view (usage ring, terminal strip) last drew
	// this session, in UnixNano. The poller only runs while it is recent.
	// statsIdle is true while the connection has none; a new connection gets
	// a new one, so the last poller of the old one can't touch it.
	statsSeen atomic.Int64
	statsIdle *atomic.Bool
	cancel    context.CancelFunc
	retries   int         // automatic reconnect attempts since the last drop
	parked    atomic.Bool // closed in the background on purpose (park.go)
	after     []func(*Session)

	open, termBtn, closeBtn, retry, favBtn, editBtn widget.Clickable
}

type termTab struct {
	t        *term.Terminal
	n        int
	dir      string // where it started
	name     string // given by the user; "" = server:n
	sel, cls widget.Clickable
	ctx      bool      // right-click area
	held     bool      // a long press opened the menu; its release isn't a click
	lastTap  time.Time // for double-clicks
}

// backShell is a terminal to open again after a reconnect.
type backShell struct {
	dir  string // "" = home
	name string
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

// knownHosts adapts pinned keys for the dial goroutine: it reads a snapshot
// and writes back through the UI goroutine.
type knownHosts struct {
	u    *UI
	snap map[string]store.KnownHost
}

func (k *knownHosts) Lookup(h string) (string, string, bool) {
	v, ok := k.snap[h]
	return v.Type, v.Key, ok
}

func (k *knownHosts) Pin(h, t, b, fp string) {
	k.u.post(func() {
		k.u.data.PutKnownHost(store.KnownHost{Host: h, Type: t, Key: b, Fingerprint: fp, Added: time.Now()})
		k.u.save()
	})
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
	cfg := sshx.Config{
		Addr: h.Addr, Port: h.Port, User: h.User,
		KeepAlive: time.Duration(u.data.Settings.KeepAliveSec) * time.Second,
		Timeout:   20 * time.Second,
		Idle:      u.idle,
	}
	switch h.Auth {
	case store.AuthKey:
		k, ok := u.data.Key(h.KeyID)
		if !ok {
			return cfg, errors.New(i18n.T("err.keymissing"))
		}
		signer, err := sshx.ParseSigner(k.PrivatePEM, k.Passphrase)
		if err != nil {
			return cfg, err
		}
		cfg.Signer = signer
		cfg.Password = h.Password // optional fallback / 2FA
	case store.AuthAgent:
		cfg.UseAgent = true
		cfg.Password = h.Password
	default:
		cfg.Password = h.Password
	}
	snap := map[string]store.KnownHost{}
	for _, k := range u.data.KnownHosts {
		snap[k.Host] = k
	}
	cfg.KnownHosts = &knownHosts{u: u, snap: snap}
	cfg.ConfirmHostKey = func(req sshx.HostKeyRequest) bool {
		reply := make(chan bool, 1)
		u.post(func() { u.showHostKeyDialog(req, reply) })
		select {
		case ok := <-reply:
			return ok
		case <-ctx.Done():
			return false
		}
	}
	return cfg, nil
}

func (s *Session) dial() {
	u := s.u
	ctx, cancel := context.WithCancel(context.Background())
	cfg, err := u.hostConfig(ctx, s.Host)
	if err != nil {
		cancel()
		s.fail(err)
		return
	}
	s.cancel = cancel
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

func (s *Session) fail(err error) {
	s.State = sFailed
	s.Err = friendlyErr(err)
	if s.retries > 0 && s.retries < maxRetries && !errors.Is(err, sshx.ErrHostKeyRejected) && !strings.Contains(err.Error(), "unable to authenticate") {
		// Still auto-reconnecting after a drop: keep pending actions and retry quietly.
		s.scheduleReconnect()
		return
	}
	s.after = nil
	if !s.lostBarShown() && !(s.u.page == PageFiles && s.u.active == s && s.Remote == nil) { // the page says it
		s.u.toastErr(i18n.F("conn.failed", s.Host.Title(), s.Err))
	}
}

// lostBarShown reports whether the terminal page already says that s is
// disconnected; a message would cover its Retry button.
func (s *Session) lostBarShown() bool {
	return s.u.page == PageTerminal && s.u.active == s && len(s.Terms) > 0
}

func friendlyErr(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	switch {
	case errors.Is(err, sshx.ErrHostKeyRejected):
		return i18n.T("err.hostkey")
	case strings.Contains(msg, "unable to authenticate"):
		return i18n.T("err.auth")
	case errors.Is(err, sshx.ErrPassphraseNeeded):
		return i18n.T("err.passphrase")
	}
	return errText(err)
}

func (s *Session) onConnected(conn *sshx.Conn) {
	u := s.u
	s.Conn, s.State = conn, sConnected
	s.retries = 0
	s.dropShells()
	u.data.TouchHost(s.Host.ID)
	u.save()
	start := s.Host.StartDir
	if s.back != "" {
		start, s.back = s.back, ""
	}
	conn.OnClose(func(err error) {
		u.post(func() { s.onClosed(err) })
	})
	go func() {
		cl, err := conn.SFTP()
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
		}
		u.post(func() {
			if err != nil {
				u.toastErr(i18n.F("err.sftp", errText(err)))
				return
			}
			if home != "" {
				s.home = home
			}
			s.Remote = newBrowser(u, sftpx.Remote{C: cl}, s)
			s.Remote.open(start)
			if missing != "" {
				u.toastMsg(i18n.F("files.startgone", missing))
			}
			s.restoreShells(s.backShells)
			after := s.after
			s.after = nil
			for _, f := range after {
				f(s)
			}
		})
	}()
	s.statsIdle = new(atomic.Bool)
	s.statsIdle.Store(true) // watchStats starts a poller when one is needed
	u.autoStartTunnels(s)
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
		if !s.lostBarShown() {
			s.u.toastMsg(i18n.F("conn.closed", s.Host.Title()))
		}
		s.retries = 0
		s.scheduleReconnect()
	}
}

// maxRetries bounds automatic reconnects after an unexpected drop (for
// example a network change or the phone waking up). Backoff: 2s, 4s, 8s.
const maxRetries = 3

func (s *Session) scheduleReconnect() {
	if s.retries >= maxRetries {
		return
	}
	s.retries++
	delay := time.Duration(1<<s.retries) * time.Second
	u := s.u
	time.AfterFunc(delay, func() {
		u.post(func() {
			if (s.State == sClosed || s.State == sFailed) && u.hasSession(s) && !u.locked {
				s.reconnect()
			}
		})
	})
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
	return a.Addr == b.Addr && a.Port == b.Port && a.User == b.User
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
		s.back, s.backShells = "", nil
	}
	if s.Host.StartDir != h.StartDir {
		s.back, s.Remote = "", nil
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
	if s.Remote != nil {
		s.back = s.Remote.Path
	}
	s.Remote = nil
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
	out := u.sessions[:0]
	for _, x := range u.sessions {
		if x != s {
			out = append(out, x)
		}
	}
	u.sessions = out
	if u.active == s {
		u.active = nil
		if len(out) > 0 {
			u.active = out[len(out)-1]
		}
	}
}

// openTerminal starts a new shell tab, optionally cd-ing into dir.
func (s *Session) openTerminal(dir string, show bool) {
	s.startShell(dir, func(t *term.Terminal) {
		s.u.active = s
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

// launchLayout sets up the desktop file page the first time it shows a
// server: the terminal panel is open with a shell in the server's folder. The
// keyboard stays with the files. A panel or shell closed later stays closed.
func (u *UI) launchLayout() {
	s := u.active
	if u.page != PageFiles || s == nil || s.launched || !s.connected() || s.Remote == nil {
		return
	}
	s.launched = true
	u.shell.dockOpen, u.shell.dockMax = true, false
	if !s.shellAsked {
		s.startShell(s.Remote.Path, nil)
		s.Remote.focusPane()
	}
}

// dropShells closes the terminals cut off by a drop and notes where they were.
// Until the server is back they stay, so that their output can be read.
func (s *Session) dropShells() {
	s.backShells, s.backActive, s.backFocus = nil, s.ActiveTerm, false
	for _, t := range s.Terms {
		dir := t.t.Cwd()
		if dir == "" {
			dir = t.dir
		}
		s.backShells = append(s.backShells, backShell{dir, t.name})
		s.backFocus = s.backFocus || t.t.Focused()
		t.t.Close()
	}
	s.Terms, s.ActiveTerm, s.termSeq = nil, 0, 0
}

// restoreShells opens a shell in each folder, one after the other so that the
// tabs keep their order, after a reconnect.
func (s *Session) restoreShells(dirs []backShell) {
	if len(dirs) == 0 {
		return
	}
	s.startShell(dirs[0].dir, func(t *term.Terminal) {
		if tab := s.Terms[len(s.Terms)-1]; tab.t == t {
			tab.name = dirs[0].name
		}
		if len(dirs) > 1 {
			s.restoreShells(dirs[1:])
			return
		}
		s.ActiveTerm = min(s.backActive, len(s.Terms)-1)
		if s.backFocus {
			s.activeTerm().RequestFocus(false)
		}
	})
}

// startShell opens a shell in a new tab, then calls ready if it isn't nil.
func (s *Session) startShell(dir string, ready func(*term.Terminal)) {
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
			// Output can arrive before New returns; redraw then, to be safe.
			var tp atomic.Pointer[term.Terminal]
			var ended atomic.Bool
			var lastOut atomic.Int64
			notify := func() {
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
			t := term.New(sh.Stdout, sh.Stdin, sh, notify, u.data.Settings.ScrollbackRows)
			tp.Store(t)
			if dir != "" && dir != s.home {
				go func() {
					// Typed at the prompt: before the shell shows it, the
					// terminal would echo the line a second time.
					for start := time.Now(); time.Since(start) < 3*time.Second && t.Alive(); time.Sleep(30 * time.Millisecond) {
						if at := lastOut.Load(); at != 0 && time.Since(time.Unix(0, at)) > 150*time.Millisecond {
							break
						}
					}
					sh.Stdin.Write([]byte(" cd " + sshx.ShellQuote(dir) + "\r"))
				}()
			}
			s.termSeq++
			s.Terms = append(s.Terms, &termTab{t: t, n: s.termSeq, dir: dir})
			s.ActiveTerm = len(s.Terms) - 1
			if ready != nil {
				ready(t)
			}
			if s.showNext {
				s.showNext = false
				if u.active == s {
					u.showTerminal()
				}
			}
		})
	}()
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
	if i < s.ActiveTerm {
		s.ActiveTerm--
	}
	s.Terms[i].t.Close()
	s.Terms = append(s.Terms[:i], s.Terms[i+1:]...)
	if s.ActiveTerm >= len(s.Terms) {
		s.ActiveTerm = max(0, len(s.Terms)-1)
	}
}

// showTerminal moves to the terminal: full screen on phones/tablets, the
// docked panel on desktop.
func (u *UI) showTerminal() {
	if u.class == expanded {
		u.shell.dockOpen = true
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
		spec := sshx.TunnelSpec{Kind: tn.Kind, BindAddr: tn.BindAddr, BindPort: tn.BindPort,
			TargetHost: tn.TargetHost, TargetPort: tn.TargetPort}
		t, err := sshx.StartTunnel(s.Conn, spec)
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

func (u *UI) autoStartTunnels(s *Session) {
	for _, tn := range u.data.Tunnels {
		if tn.AutoStart && tn.HostID == s.Host.ID {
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
