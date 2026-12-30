package ui

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"time"

	"gioui.org/layout"
	"github.com/pkg/sftp"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// Sync between devices: the shared part of the vault goes, encrypted with a
// random sync key, into a file on one of the user's own servers (store/sync.go).
// Other devices join with the sync code. There is no server of ours.

const (
	syncDelay = 3 * time.Second  // after a change, so a burst of edits makes one round
	syncEvery = 10 * time.Minute // to fetch what other devices changed
)

type syncState struct {
	running bool
	again   bool   // something changed while a round ran
	err     string // the last round failed
	timer   *time.Timer
	last    time.Time   // when a periodic round last started
	onErr   func(error) // instead of err, for the round a dialog waits on
}

// sftpRemote keeps the sync file on a server.
type sftpRemote struct {
	c    *sftp.Client
	path string
}

func (r sftpRemote) Load() ([]byte, error) {
	f, err := r.c.Open(r.path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, os.ErrNotExist) {
			return nil, fs.ErrNotExist
		}
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 32<<20+1))
	if err == nil && len(b) > 32<<20 {
		err = errors.New("sync file too large")
	}
	return b, err
}

// Store writes a temporary file beside the sync file, checks that the sync
// file is still the one read, and renames over it. Two devices writing in
// the same second could still both pass the check; the next round of the
// one that lost merges its changes again, since its base didn't move.
func (r sftpRemote) Store(raw []byte, existed bool, gen uint64) error {
	dir := path.Dir(r.path)
	if dir != "." && dir != "/" {
		if _, err := r.c.Stat(dir); err != nil {
			if err := r.c.MkdirAll(dir); err != nil {
				return err
			}
			_ = r.c.Chmod(dir, 0o700)
		}
	}
	tmp := path.Join(dir, ".kobrish-sync-"+store.NewID()+".tmp")
	f, err := r.c.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return err
	}
	_ = f.Chmod(0o600)
	_, err = f.Write(raw)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = r.c.Remove(tmp)
		return err
	}
	cur, lerr := r.Load()
	switch {
	case lerr != nil && !errors.Is(lerr, fs.ErrNotExist):
		_ = r.c.Remove(tmp)
		return lerr
	case (lerr == nil) != existed:
		_ = r.c.Remove(tmp)
		return store.ErrSyncRace
	case existed:
		if _, g, err := store.SyncHeader(cur); err != nil || g != gen {
			_ = r.c.Remove(tmp)
			return store.ErrSyncRace
		}
	}
	if err := r.c.PosixRename(tmp, r.path); err == nil {
		return nil
	}
	if err := r.c.Rename(tmp, r.path); err == nil {
		return nil
	}
	_ = r.c.Remove(r.path)
	if err := r.c.Rename(tmp, r.path); err != nil {
		_ = r.c.Remove(tmp)
		return err
	}
	return nil
}

// syncConn gives an SFTP client for the sync server: the connection of an
// open session if there is one, else a new one that done closes.
func (u *UI) syncConn(h store.Host, run func(c *sftp.Client) error) error {
	for _, s := range u.sessions {
		if s.Host.ID == h.ID && s.connected() {
			conn := s.Conn
			go func() {
				c, err := conn.SFTP()
				if err == nil {
					err = run(c)
				}
				if err != nil {
					u.post(func() { u.syncFailed(err) })
				}
			}()
			return nil
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	cfg, err := u.hostConfig(ctx, h)
	if err != nil {
		cancel()
		return err
	}
	go func() {
		defer cancel()
		conn, err := sshx.Dial(ctx, cfg)
		if err == nil {
			var c *sftp.Client
			if c, err = conn.SFTP(); err == nil {
				err = run(c)
			}
			conn.Close()
		}
		if err != nil {
			u.post(func() { u.syncFailed(err) })
		}
	}()
	return nil
}

// syncFailed ends a round that couldn't reach the file. It is only called
// for errors before SyncRound returned; those go through run's own post.
func (u *UI) syncFailed(err error) {
	u.vsync.running = false
	if u.vsync.onErr != nil {
		f := u.vsync.onErr
		u.vsync.onErr = nil
		f(err)
		return
	}
	u.vsync.err = syncErrText(err)
}

func syncErrText(err error) string {
	switch {
	case errors.Is(err, store.ErrSyncKey):
		return i18n.T("sync.wrongcode")
	case errors.Is(err, store.ErrSyncOther):
		return i18n.T("sync.other")
	case errors.Is(err, store.ErrSyncMissing):
		return i18n.T("sync.missing")
	case errors.Is(err, store.ErrSyncExists):
		return i18n.T("sync.exists")
	case errors.Is(err, store.ErrNewerVault):
		return i18n.T("lock.newer")
	}
	return errText(err)
}

// syncSoon starts a round after syncDelay, unless one is already waiting.
func (u *UI) syncSoon() {
	if u.data == nil || !u.data.Sync.Server() || u.vsync.timer != nil || !u.syncAllowed() {
		return
	}
	u.vsync.timer = time.AfterFunc(syncDelay, func() {
		u.post(func() {
			u.vsync.timer = nil
			u.startSync(false)
		})
	})
}

// syncTick runs once a frame: a round every syncEvery while the app is used.
func (u *UI) syncTick() {
	if u.data == nil || !u.data.Sync.Server() || u.locked || !u.syncAllowed() {
		return
	}
	if u.vsync.last.IsZero() || time.Since(u.vsync.last) >= syncEvery {
		u.startSync(false)
	}
}

// startSync runs one round in the background; manual shows how it went.
func (u *UI) startSync(manual bool) {
	if u.data == nil || !u.data.Sync.Server() || !u.syncAllowed() {
		return
	}
	if u.vsync.running {
		u.vsync.again = true
		return
	}
	cfg := *u.data.Sync
	h, ok := u.data.Host(cfg.HostID)
	if !ok {
		u.vsync.err = i18n.T("sync.nohost")
		if manual {
			u.toastErr(u.vsync.err)
		}
		return
	}
	u.vsync.running, u.vsync.again, u.vsync.last = true, false, time.Now()
	if manual {
		u.vsync.onErr = func(err error) {
			u.vsync.err = syncErrText(err)
			u.toastErr(i18n.F("sync.state.failed", u.vsync.err))
		}
	} else {
		u.vsync.onErr = nil
	}
	local := u.data.Shared()
	err := u.syncConn(h, func(c *sftp.Client) error {
		res, err := store.SyncRound(sftpRemote{c, cfg.Path}, cfg, local)
		if err != nil {
			return err
		}
		u.post(func() {
			u.vsync.running, u.vsync.err, u.vsync.onErr = false, "", nil
			if u.data == nil {
				return
			}
			u.data.ApplySync(res, false)
			u.save()
			u.proUsed()
			if manual {
				u.toastMsg(i18n.T("sync.done"))
			}
			if u.vsync.again {
				u.syncSoon()
			}
		})
		return nil
	})
	if err != nil {
		u.syncFailed(err)
	}
}

// --- settings -----------------------------------------------------------------

// syncStatus is the line under "Sync between devices".
func (u *UI) syncStatus() string {
	c := u.data.Sync
	if !c.On() {
		return i18n.T("sync.setup.sub")
	}
	host := ""
	if h, ok := u.data.Host(c.HostID); ok {
		host = h.Title()
	}
	var st string
	switch {
	case u.vsync.running:
		st = i18n.T("sync.state.running")
	case u.vsync.err != "":
		st = i18n.F("sync.state.failed", u.vsync.err)
	case c.Last.IsZero() && c.LastLAN.IsZero():
		st = i18n.T("sync.state.never")
	default:
		last := c.Last
		if c.LastLAN.After(last) {
			last = c.LastLAN
		}
		st = i18n.F("sync.state.ok", i18n.Ago(last, u.now))
	}
	if t := u.trialLeft(); t != "" {
		st = i18n.Dots(st, t)
	}
	if !c.Server() {
		return i18n.Dots(i18n.T("lan.wifi"), st)
	}
	if host == "" {
		return st
	}
	return i18n.Dots(host, st)
}

// syncAllowed: sync is free on desktop; on phones it needs Pro, or the free
// trial that starts with the first sync.
func (u *UI) syncAllowed() bool {
	if u.plat.ProState == nil {
		return true
	}
	p := u.plat.ProState()
	return p.Bought || p.TrialEnd.IsZero() || time.Now().Before(p.TrialEnd)
}

// proUsed tells the platform a sync went through (starting the trial).
func (u *UI) proUsed() {
	if u.plat.ProUsed != nil {
		u.plat.ProUsed()
	}
}

// trialLeft is the line about the free trial for the sync row, or "".
func (u *UI) trialLeft() string {
	if u.plat.ProState == nil {
		return ""
	}
	p := u.plat.ProState()
	left := time.Until(p.TrialEnd)
	if p.Bought || p.TrialEnd.IsZero() || left <= 0 {
		return ""
	}
	return i18n.Plural("pro.trialleft", int((left+24*time.Hour-1)/(24*time.Hour)))
}

// proMenu offers Pro: the user picks the amount; every one unlocks it.
func (u *UI) proMenu() { u.proFor("") }

// proFor is proMenu for someone who just met a limit; why says which one.
func (u *UI) proFor(why string) {
	u.proWhy = why
	msg, sync := i18n.T("pro.sync"), i18n.T("pro.p.sync")
	if !u.syncAllowed() {
		msg = i18n.T("pro.ended")
	} else if u.plat.ProState != nil && u.plat.ProState().TrialEnd.IsZero() {
		sync = i18n.T("pro.p.synctrial")
	}
	if why != "" {
		msg = why
	}
	m := &Menu{Title: i18n.T("pro.title"), Subtitle: msg, Lead: icStar, Note: i18n.T("pro.terms"), Points: []string{
		sync,
		i18n.F("pro.p.servers", freeHosts, freeConns),
		i18n.T("pro.p.copy"),
		i18n.T("pro.p.several"),
		i18n.T("pro.p.sorted"),
		i18n.T("pro.p.via"),
		i18n.T("pro.p.services"),
	}}
	if u.plat.ProTiers != nil {
		for _, t := range u.plat.ProTiers() {
			m.Items = append(m.Items, MenuItem{Icon: icStar, Label: i18n.F("pro.tier", i18n.Keep(t.Price)), Action: func() {
				if u.plat.BuyPro == nil {
					u.toastMsg(i18n.T("pro.notyet"))
					return
				}
				u.plat.BuyPro(t.ID, func(r ProResult) { u.post(func() { u.proBuyEnded(r) }) })
			}})
		}
	}
	if len(m.Items) == 0 {
		if u.plat.BuyPro == nil {
			m.Items = append(m.Items, MenuItem{Icon: icInfo, Label: i18n.T("pro.notyet")})
		} else if u.proWaiting() {
			// The store is only asked once the offer is opened: give it a
			// moment before saying it didn't answer. proChanged fills the menu
			// when the prices arrive.
			m.Items = append(m.Items, MenuItem{Icon: icRefresh, Label: i18n.T("pro.loading"), Action: u.proAgain})
		} else {
			m.Items = append(m.Items, MenuItem{Icon: icRefresh, Label: i18n.T("pro.noprices"), Action: func() {
				u.proWait = time.Time{}
				u.proAgain()
			}})
		}
	}
	u.proSheet = m
	u.openModal(m)
}

// proAgain fills the open offer again.
func (u *UI) proAgain() { u.proFor(u.proWhy) }

// proPriceWait is how long the Pro offer waits for the store's prices before
// it says they couldn't be had.
const proPriceWait = 5 * time.Second

// proWaiting reports whether the Pro offer still waits for the prices. The
// first call starts the wait, and refills the offer when it is over.
func (u *UI) proWaiting() bool {
	if u.proWait.IsZero() {
		u.proWait = time.Now().Add(proPriceWait)
		time.AfterFunc(proPriceWait, func() {
			u.post(func() {
				if u.proSheet != nil && u.modal == Modal(u.proSheet) {
					u.proAgain()
				}
			})
		})
	}
	return time.Now().Before(u.proWait)
}

// proBuyEnded says how a purchase ended; that Pro is unlocked is proChanged's
// to say.
func (u *UI) proBuyEnded(r ProResult) {
	switch r {
	case ProPending:
		u.toastMsg(i18n.T("pro.pending"))
	case ProUnavailable:
		u.toastErr(i18n.T("pro.unavailable"))
	case ProOffline:
		u.toastErr(i18n.T("pro.offline"))
	case ProFailed:
		u.toastErr(i18n.T("pro.failed"))
	}
}

// proChanged follows the store: new prices, Pro bought (here or before, on
// this account) or refunded.
func (u *UI) proChanged() {
	has := u.plat.ProState().Bought
	open := u.proSheet != nil && u.modal == Modal(u.proSheet)
	if has && !u.hadPro {
		if open {
			u.modal = nil
		}
		u.toastMsg(i18n.T("pro.thanks"))
		u.startSync(false)
	} else if open {
		u.proAgain()
	}
	u.hadPro = has
	u.plat.Invalidate()
}

// proOffered reports whether Settings has a row for Pro: where it was bought
// or can be.
func (u *UI) proOffered() bool {
	return u.plat.ProState != nil && (u.plat.BuyPro != nil || u.plat.ProState().Bought)
}

// proStatus is the line under "KobriSH Pro" in Settings.
func (u *UI) proStatus() string {
	if u.plat.ProState().Bought {
		return i18n.T("pro.state.bought")
	}
	if !u.syncAllowed() {
		return i18n.T("pro.state.ended")
	}
	if t := u.trialLeft(); t != "" {
		return t
	}
	return i18n.T("pro.state.new")
}

// proRemindLeft is how long before the free trial ends the user hears of it.
const proRemindLeft = 3 * 24 * time.Hour

// remindPro says once that the free trial ends soon, so that sync doesn't
// stop without a word. It waits for a moment when nothing else is open.
func (u *UI) remindPro() {
	if u.locked || u.vault == nil || u.modal != nil || u.prefs.ProReminded ||
		!u.proOffered() || !u.data.Sync.On() {
		return
	}
	left := u.trialLeft()
	if left == "" || time.Until(u.plat.ProState().TrialEnd) > proRemindLeft {
		return
	}
	u.prefs.ProReminded = true
	u.savePrefs()
	u.openModal(&Dialog{Title: left, Message: i18n.T("pro.remind"), Buttons: []DialogBtn{
		{Label: i18n.T("pro.later"), Kind: btnText},
		{Label: i18n.T("pro.title"), Kind: btnFilled, Action: func(*Dialog) bool {
			u.modal = nil
			u.proMenu()
			return true
		}},
	}})
}

// addProItem offers Pro during the free trial too, where it can be bought.
func (u *UI) addProItem(m *Menu) {
	if u.plat.ProState != nil && u.plat.BuyPro != nil && !u.plat.ProState().Bought {
		m.Items = append(m.Items, MenuItem{Icon: icStar, Label: i18n.T("pro.get"), Action: u.proMenu})
	}
}

// syncMenu is what "Sync between devices" opens.
func (u *UI) syncMenu() {
	if !u.syncAllowed() {
		u.proMenu()
		return
	}
	m := &Menu{Title: i18n.T("sync.setup")}
	if !u.data.Sync.On() {
		if u.plat.ProState != nil {
			if p := u.plat.ProState(); !p.Bought && p.TrialEnd.IsZero() {
				m.Subtitle = i18n.Plural("pro.trialnote", p.TrialDays)
			}
		}
		m.Items = []MenuItem{
			{Icon: icServer, Label: i18n.T("sync.viaserver"), Action: func() { u.pickHost(i18n.T("sync.pickhost"), u.syncSetupDialog) }},
			{Icon: icSwap, Label: i18n.T("lan.start"), Action: u.lanOffer},
			{Icon: icDownload, Label: i18n.T("lan.join"), Action: u.lanJoin},
		}
		u.addProItem(m)
		u.openModal(m)
		return
	}
	if u.data.Sync.Server() {
		m.Items = append(m.Items, MenuItem{Icon: icRefresh, Label: i18n.T("sync.now"), Action: func() { u.startSync(true) }})
	}
	m.Items = append(m.Items,
		MenuItem{Icon: icSwap, Label: i18n.T("lan.nearby"), Action: u.lanNearby},
		MenuItem{Icon: icAdd, Label: i18n.T("lan.add"), Action: u.lanOffer},
	)
	if u.data.Sync.Server() {
		m.Items = append(m.Items, MenuItem{Icon: icKey, Label: i18n.T("sync.showcode"), Action: u.syncCodeDialog})
	} else {
		m.Items = append(m.Items, MenuItem{Icon: icServer, Label: i18n.T("sync.addserver"), Action: func() { u.pickHost(i18n.T("sync.pickhost"), u.syncAddServerDialog) }})
	}
	u.addProItem(m)
	m.Items = append(m.Items, MenuItem{Icon: icPower, Label: i18n.T("sync.off"), Danger: true, Action: func() {
		u.confirm(i18n.T("sync.off"), i18n.T("sync.off.msg"), i18n.T("sync.off"), true, func() {
			u.data.Sync = nil
			u.vsync = syncState{}
			u.save()
		})
	}})
	u.openModal(m)
}

// syncSetupDialog starts a new sync on h, or joins one with a code.
func (u *UI) syncSetupDialog(h store.Host) {
	pf := newField(i18n.T("sync.path"), true)
	pf.LTR, pf.Mono = true, true
	pf.Editor.SetText(store.DefaultSyncPath)
	cf := newField(i18n.T("sync.code"), true)
	cf.LTR, cf.Mono, cf.Secret = true, true, true
	cf.Hint = i18n.T("sync.code.hint")
	busy := false
	d := &Dialog{Title: i18n.T("sync.title"), Message: i18n.F("sync.msg", h.Title()), Icon: icSwap, Fields: []*Field{pf, cf}}
	if u.plat.ScanQR != nil {
		d.Under = u.scanButton(cf)
	}
	d.Buttons = []DialogBtn{
		{Label: i18n.T("action.cancel"), Kind: btnText},
		{Label: i18n.T("sync.start"), Kind: btnFilled, Action: func(*Dialog) bool {
			if busy || u.vsync.running {
				return false
			}
			pf.Err, cf.Err = "", ""
			code := cf.Text()
			err := u.syncSetup(h, pf.Text(), code, func(err error) {
				busy = false
				switch {
				case err == nil:
					if u.modal == Modal(d) {
						u.modal = nil
					}
					if code != "" {
						u.toastMsg(i18n.T("sync.done"))
					} else {
						u.syncCodeDialog()
					}
				case errors.Is(err, store.ErrSyncKey), errors.Is(err, store.ErrSyncOther):
					cf.Err = syncErrText(err)
				case errors.Is(err, store.ErrSyncExists), errors.Is(err, store.ErrSyncMissing):
					pf.Err = syncErrText(err)
				default:
					u.toastErr(friendlyErr(err))
				}
			})
			switch {
			case errors.Is(err, store.ErrSyncCode):
				cf.Err = i18n.T("sync.badcode")
			case err != nil:
				u.toastErr(errText(err))
			default:
				busy = true
			}
			return false
		}},
	}
	u.openModal(d)
}

// syncSetup starts a new sync with the file at path on h (code empty) or
// joins the one code opens. done runs on the UI goroutine once the first
// round is over; an error returned here means it never started.
func (u *UI) syncSetup(h store.Host, path, code string, done func(error)) error {
	var cfg store.SyncConfig
	var err error
	if code != "" {
		cfg, err = store.JoinSyncConfig(h.ID, path, code)
	} else {
		cfg, err = store.NewSyncConfig(h.ID, path)
	}
	if err != nil {
		return err
	}
	u.syncFirst(h, cfg, false, done)
	return nil
}

// syncFirst runs the first round of cfg on h. orJoin: a file already there
// (another device of this sync was first) is taken over instead of refused.
func (u *UI) syncFirst(h store.Host, cfg store.SyncConfig, orJoin bool, done func(error)) {
	u.vsync.running = true
	u.vsync.onErr = done
	local := u.data.Shared()
	err := u.syncConn(h, func(c *sftp.Client) error {
		r := sftpRemote{c, cfg.Path}
		res, err := store.SyncRound(r, cfg, local)
		if orJoin && errors.Is(err, store.ErrSyncExists) {
			res, err = store.SyncRound(r, cfg.JoinFile(), local)
		}
		if err != nil {
			return err
		}
		u.post(func() {
			u.vsync = syncState{last: time.Now()}
			if u.data != nil {
				u.data.ApplySync(res, true)
				u.save()
				u.proUsed()
			}
			done(nil)
		})
		return nil
	})
	if err != nil {
		u.syncFailed(err)
	}
}

// syncAddServerDialog lets a sync over Wi-Fi only go through a file on h too.
func (u *UI) syncAddServerDialog(h store.Host) {
	pf := newField(i18n.T("sync.path"), true)
	pf.LTR, pf.Mono = true, true
	pf.Editor.SetText(store.DefaultSyncPath)
	busy := false
	d := &Dialog{Title: i18n.T("sync.addserver"), Message: i18n.F("sync.addserver.msg", h.Title()), Icon: icServer, Fields: []*Field{pf}}
	d.Buttons = []DialogBtn{
		{Label: i18n.T("action.cancel"), Kind: btnText},
		{Label: i18n.T("sync.start"), Kind: btnFilled, Action: func(*Dialog) bool {
			if busy || u.vsync.running || !u.data.Sync.On() {
				return false
			}
			pf.Err = ""
			cfg, err := u.data.Sync.WithServer(h.ID, pf.Text())
			if err != nil {
				u.toastErr(errText(err))
				return false
			}
			busy = true
			u.syncFirst(h, cfg, true, func(err error) {
				busy = false
				switch {
				case err == nil:
					if u.modal == Modal(d) {
						u.modal = nil
					}
					u.toastMsg(i18n.T("sync.done"))
				case errors.Is(err, store.ErrSyncKey), errors.Is(err, store.ErrSyncOther):
					pf.Err = i18n.T("sync.addserver.other")
				default:
					u.toastErr(friendlyErr(err))
				}
			})
			return false
		}},
	}
	u.openModal(d)
}

// syncCodeDialog shows the code other devices join with.
func (u *UI) syncCodeDialog() {
	c := u.data.Sync
	if !c.On() {
		return
	}
	code := c.Code()
	// Without the spaces: a smaller QR code, whose parts are larger.
	qr := newQR(strings.ReplaceAll(code, " ", ""))
	d := &Dialog{Title: i18n.T("sync.codetitle"), Message: i18n.T("sync.codemsg"), Icon: icKey, Body: func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			rigid(func(gtx C) D {
				if qr == nil {
					return D{}
				}
				return layout.Inset{Top: 10, Bottom: 6}.Layout(gtx, func(gtx C) D { return qr.Layout(gtx, 230) })
			}),
			rigid(func(gtx C) D {
				gtx.Locale = ltrLocale
				l := u.th.Label(16, code, u.th.P.Text, false)
				l.Font.Typeface = u.th.Mono
				l.MaxLines, l.Truncator = 0, ""
				return layout.Inset{Top: 8}.Layout(gtx, l.Layout)
			}),
		)
	}}
	d.Buttons = []DialogBtn{
		{Label: i18n.T("action.copy"), Kind: btnText, Action: func(*Dialog) bool {
			u.pendingCopy = code
			u.toastMsg(i18n.T("toast.copied"))
			return false
		}},
		{Label: i18n.T("action.done"), Kind: btnFilled},
	}
	u.openModal(d)
}
