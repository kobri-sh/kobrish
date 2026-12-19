package ui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"gioui.org/layout"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/lan"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// Sync over Wi-Fi (pkg/lan): pairing a new device, and syncing with devices
// nearby. Each runs in a dialog; nothing listens on the network while no
// such dialog is open.

const lanWindow = 10 * time.Minute // a dialog left open stops listening after this

// lanPort is where announcements are heard; tests use another.
var lanPort = lan.Port

var errLanTimeout = errors.New("the app didn't answer in time")

// lanState is the open Wi-Fi dialog.
type lanState struct {
	ctx     context.Context
	stop    context.CancelFunc
	dlg     *Dialog
	inst    string // ours, in announcements
	addr    string // ours, to type on the other device
	port    int    // the TCP port we listen on
	status  string
	number  string    // pairing: the digits to compare
	answer  chan bool // pairing: the user's answer
	asked   bool
	busy    bool // pairing: a connection is being handled
	noPort  bool // announcements can't be heard here
	found   []lan.Found
	clicks  []widget.Clickable
	field   *Field
	results []string
	seen    map[string]bool // sync: devices (inst) heard
	called  map[string]bool // sync: devices (inst) that connected to us
	taken   atomic.Bool     // pairing: a connection is being handled
	connect func(addr string)
}

// close stops listening and announcing.
func (st *lanState) close() {
	if st.stop != nil {
		st.stop()
	}
}

// deviceName is how this device is shown to others.
func deviceName() string {
	h, _ := os.Hostname()
	if h != "" && h != "localhost" {
		return h
	}
	g := runtime.GOOS
	return strings.ToUpper(g[:1]) + g[1:]
}

// call runs f on the UI goroutine and waits for it.
func (u *UI) call(f func() error) error {
	ch := make(chan error, 1)
	u.post(func() { ch <- f() })
	select {
	case err := <-ch:
		return err
	case <-time.After(30 * time.Second):
		return errLanTimeout
	}
}

func lanErrText(err error) string {
	switch {
	case errors.Is(err, lan.ErrAuth):
		return i18n.T("lan.auth")
	case errors.Is(err, lan.ErrRejected):
		return i18n.T("lan.rejected")
	case errors.Is(err, lan.ErrSameDevice):
		return i18n.T("lan.same")
	case errors.Is(err, lan.ErrOtherSyncs):
		return i18n.T("lan.othersyncs")
	case errors.Is(err, lan.ErrOtherPairs):
		return i18n.T("lan.otherpairs")
	case errors.Is(err, lan.ErrNotOffering):
		return i18n.T("lan.notoffering")
	case errors.Is(err, lan.ErrProtocol):
		return i18n.T("lan.protocol")
	}
	return friendlyErr(err)
}

// openLan shows a Wi-Fi dialog and starts its network work.
func (u *UI) openLan(title, msg string, withField bool) (*lanState, net.Listener, error) {
	if u.lan != nil {
		u.lan.close()
	}
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), lanWindow)
	st := &lanState{ctx: ctx, stop: cancel, inst: store.NewID(), seen: map[string]bool{}, called: map[string]bool{}, answer: make(chan bool, 1)}
	port := ln.Addr().(*net.TCPAddr).Port
	st.port = port
	if ip := lan.LocalIP(); ip != "" {
		st.addr = net.JoinHostPort(ip, strconv.Itoa(port))
	}
	go func() {
		<-ctx.Done()
		ln.Close()
		u.post(func() {
			if u.lan == st && u.modal == Modal(st.dlg) && !st.busy {
				u.modal = nil
			}
			if u.lan == st {
				u.lan = nil
			}
		})
	}()
	if withField {
		st.field = newField(i18n.T("lan.addr"), true)
		st.field.LTR, st.field.Mono = true, true
		st.field.Hint = i18n.T("lan.addr.hint")
	}
	d := &Dialog{Title: title, Message: msg, Icon: icSwap, NoDismiss: true, OnDismiss: st.close}
	d.Body = func(gtx C) D { return u.lanBody(gtx, st) }
	d.First = st.field
	st.dlg = d
	u.lan = st
	u.lanButtons(st, nil)
	u.openModal(d)
	return st, ln, nil
}

// lanButtons sets the dialog's buttons: Cancel, and main if given.
func (u *UI) lanButtons(st *lanState, main *DialogBtn) {
	cancel := DialogBtn{Label: i18n.T("action.cancel"), Kind: btnText, Action: func(*Dialog) bool {
		if st.number != "" && !st.asked {
			st.asked = true
			st.answer <- false
		}
		st.close()
		return true
	}}
	st.dlg.Buttons = []DialogBtn{cancel}
	if main != nil {
		st.dlg.Buttons = append(st.dlg.Buttons, *main)
	}
}

// askNumber shows the number to compare, with the two answers.
func (u *UI) askNumber(st *lanState, number string) {
	st.number, st.asked, st.status = number, false, i18n.T("lan.compare")
	answer := func(yes bool) func(*Dialog) bool {
		return func(*Dialog) bool {
			if !st.asked {
				st.asked = true
				st.answer <- yes
			}
			st.status = i18n.T("lan.waitother")
			u.lanButtons(st, nil)
			return false
		}
	}
	st.dlg.Buttons = []DialogBtn{
		{Label: i18n.T("lan.nomatch"), Kind: btnText, Action: answer(false)},
		{Label: i18n.T("lan.match"), Kind: btnFilled, Action: answer(true)},
	}
}

func (u *UI) lanBody(gtx C, st *lanState) D {
	th := u.th
	var rows []layout.FlexChild
	line := func(s string, size float32, c colorNRGBA) {
		rows = append(rows, rigid(func(gtx C) D {
			l := th.Label(unit.Sp(size), s, c, false)
			l.MaxLines, l.Truncator = 0, ""
			return th.Inset(4, 0, 4, 0).Layout(gtx, l.Layout)
		}))
	}
	if st.addr != "" && st.number == "" {
		line(i18n.F("lan.thisdevice", i18n.Dots(deviceName(), i18n.Keep(st.addr))), 13, th.P.TextSec)
	}
	if st.number != "" {
		rows = append(rows, rigid(func(gtx C) D {
			gtx.Locale = ltrLocale
			l := th.Label(34, st.number, th.P.Primary, true)
			l.Font.Typeface = th.Mono
			l.Alignment = text.Middle
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Inset{Top: 8, Bottom: 8}.Layout(gtx, l.Layout)
		}))
	}
	if st.status != "" {
		line(st.status, 14, th.P.Text)
	}
	for _, r := range st.results {
		line(r, 14, th.P.Text)
	}
	if st.number == "" && !st.busy {
		if len(st.clicks) < len(st.found) {
			st.clicks = append(st.clicks, make([]widget.Clickable, len(st.found)-len(st.clicks))...)
		}
		for i := range st.found {
			f, click := st.found[i], &st.clicks[i]
			if click.Clicked(gtx) {
				addr := f.Addr
				u.post(func() { u.lanConnect(st, addr) })
			}
			rows = append(rows, rigid(func(gtx C) D {
				return pressable(gtx, th, click, 12, func(gtx C) D {
					return th.Inset(10, 12, 10, 12).Layout(gtx, func(gtx C) D {
						return th.Row(gtx, layout.Alignment(0),
							rigid(func(gtx C) D { return drawIcon(gtx, icServer, 20, th.P.Primary) }),
							rigid(layout.Spacer{Width: 12}.Layout),
							flexed(1, func(gtx C) D { return th.Text(gtx, 15, i18n.Dots(f.Name, i18n.Keep(f.Addr)), th.P.Text, false) }),
						)
					})
				})
			}))
		}
		if st.field != nil {
			// Enter in the address field presses Connect.
			for {
				ev, ok := st.field.Editor.Update(gtx)
				if !ok {
					break
				}
				if _, ok := ev.(widget.SubmitEvent); ok {
					if n := len(st.dlg.Buttons); n > 1 {
						d, i := st.dlg, n-1
						u.post(func() { d.press(u, i) })
					}
				}
			}
			rows = append(rows, rigid(func(gtx C) D {
				return th.Inset(8, 0, 0, 0).Layout(gtx, func(gtx C) D { return st.field.Layout(gtx, th) })
			}))
		}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
}

// lanConnect dials a device: a pairing offer (join dialog) or a device of
// the same sync (nearby dialog).
func (u *UI) lanConnect(st *lanState, addr string) {
	if st.connect != nil {
		st.connect(addr)
	}
}

// connectBtn is the dialog's Connect button for a typed address.
func (u *UI) connectBtn(st *lanState) *DialogBtn {
	return &DialogBtn{Label: i18n.T("lan.connect"), Kind: btnFilled, Action: func(*Dialog) bool {
		a := strings.TrimSpace(st.field.Text())
		if _, _, err := net.SplitHostPort(a); err != nil || a == "" {
			st.field.Err = i18n.T("lan.badaddr")
			return false
		}
		u.lanConnect(st, a)
		return false
	}}
}

// --- pairing ------------------------------------------------------------------------

// pairPayload is what the offering device sends once both said yes.
type pairPayload struct {
	Key    string `json:"key"`
	HostID string `json:"host_id,omitempty"`
	Path   string `json:"path,omitempty"`
}

// lanOffer lets a new device join this device's sync over Wi-Fi; when sync
// is off, it starts one without a server.
func (u *UI) lanOffer() {
	pending := store.SyncConfig{}
	if u.data.Sync.On() {
		pending = *u.data.Sync
	} else {
		c, err := store.NewLANSyncConfig()
		if err != nil {
			u.toastErr(errText(err))
			return
		}
		pending = c
	}
	st, ln, err := u.openLan(i18n.T("lan.title.offer"), i18n.T("lan.offer.msg"), false)
	if err != nil {
		u.toastErr(friendlyErr(err))
		return
	}
	st.status = i18n.T("lan.waiting")
	name := deviceName()
	port := ln.Addr().(*net.TCPAddr).Port
	if err := lan.Announce(st.ctx, lan.Announcement{Kind: lan.KindPair, Port: port, Inst: st.inst, Name: name}, lanPort); err != nil {
		st.status = friendlyErr(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			if !st.taken.CompareAndSwap(false, true) {
				c.Close()
				continue
			}
			u.post(func() { st.busy = true })
			err = u.offerOne(st, c, pending, name)
			c.Close()
			if err == nil {
				return
			}
			st.taken.Store(false)
			u.post(func() {
				st.busy, st.number = false, ""
				st.status = i18n.F("lan.failedpair", lanErrText(err))
				u.lanButtons(st, nil)
				// A wrong answer drains the channel for the next try.
				select {
				case <-st.answer:
				default:
				}
			})
		}
	}()
}

func (u *UI) offerOne(st *lanState, c net.Conn, pending store.SyncConfig, name string) error {
	c.SetDeadline(time.Now().Add(30 * time.Second))
	u.post(func() { st.status = i18n.T("lan.connecting") })
	p, err := lan.PairOffer(c)
	if err != nil {
		return err
	}
	c.SetDeadline(time.Now().Add(3 * time.Minute))
	u.post(func() { u.askNumber(st, p.Number) })
	var yes bool
	select {
	case yes = <-st.answer:
	case <-st.ctx.Done():
	}
	if err := p.Confirm(yes); err != nil {
		return err
	}
	// Both said yes: this device's sync is set up (if it wasn't) and the
	// new one gets the key.
	var payload pairPayload
	var me lan.Peer
	err = u.call(func() error {
		if !u.data.Sync.On() {
			c := pending
			u.data.Sync = &c
			u.save()
		}
		s := u.data.Sync
		payload = pairPayload{Key: s.Key, HostID: s.HostID, Path: s.Path}
		me = lan.Peer{Device: s.Device, Name: name, Inst: st.inst}
		st.status = i18n.T("lan.syncing")
		return nil
	})
	if err != nil {
		return err
	}
	b, _ := json.Marshal(payload)
	if err := p.Conn.Send(b); err != nil {
		return err
	}
	peer, err := u.lanAnswer(p.Conn, me)
	if err != nil {
		return err
	}
	u.post(func() {
		st.busy = false
		if u.modal == Modal(st.dlg) {
			u.modal = nil
		}
		st.close()
		u.toastMsg(i18n.F("lan.paired", peer.Name))
	})
	return nil
}

// lanJoin joins the sync of a nearby device that offers pairing.
func (u *UI) lanJoin() {
	st, ln, err := u.openLan(i18n.T("lan.title.join"), i18n.T("lan.join.msg"), true)
	if err != nil {
		u.toastErr(friendlyErr(err))
		return
	}
	ln.Close() // joining dials; it only needs the address field
	st.addr = ""
	st.status = i18n.T("lan.searching")
	u.lanButtons(st, u.connectBtn(st))
	if err := lan.Listen(st.ctx, lanPort, func(f lan.Found) {
		if f.Kind != lan.KindPair {
			return
		}
		u.post(func() {
			for i, g := range st.found {
				if g.Inst == f.Inst {
					st.found[i] = f
					return
				}
			}
			st.found = append(st.found, f)
		})
	}); err != nil {
		st.noPort, st.status = true, i18n.T("lan.noport")
	}
	name := deviceName()
	st.connect = func(addr string) {
		if st.busy {
			return
		}
		st.busy, st.status = true, i18n.T("lan.connecting")
		u.lanButtons(st, nil)
		go func() {
			err := u.joinOne(st, addr, name)
			if err != nil {
				u.post(func() {
					st.busy, st.number = false, ""
					st.status = i18n.F("lan.failedpair", lanErrText(err))
					u.lanButtons(st, u.connectBtn(st))
					select {
					case <-st.answer:
					default:
					}
				})
			}
		}()
	}
}

func (u *UI) joinOne(st *lanState, addr, name string) error {
	c, err := net.DialTimeout("tcp", addr, 10*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(30 * time.Second))
	p, err := lan.PairJoin(c)
	if err != nil {
		return err
	}
	c.SetDeadline(time.Now().Add(3 * time.Minute))
	u.post(func() { u.askNumber(st, p.Number) })
	var yes bool
	select {
	case yes = <-st.answer:
	case <-st.ctx.Done():
	}
	if err := p.Confirm(yes); err != nil {
		return err
	}
	b, err := p.Conn.Recv()
	if err != nil {
		return err
	}
	var payload pairPayload
	if json.Unmarshal(b, &payload) != nil {
		return lan.ErrProtocol
	}
	key, err := base64.StdEncoding.DecodeString(payload.Key)
	if err != nil || len(key) != 32 {
		return lan.ErrProtocol
	}
	var me lan.Peer
	err = u.call(func() error {
		if u.data.Sync.On() {
			return errors.New(i18n.T("lan.already"))
		}
		c := store.PairedSyncConfig(key, payload.HostID, payload.Path)
		u.data.Sync = &c
		u.save()
		me = lan.Peer{Device: c.Device, Name: name, Inst: st.inst}
		st.status = i18n.T("lan.syncing")
		return nil
	})
	if err != nil {
		return err
	}
	peer, err := u.lanMerge(p.Conn, me)
	if err != nil {
		return err
	}
	u.post(func() {
		st.busy = false
		if u.modal == Modal(st.dlg) {
			u.modal = nil
		}
		st.close()
		u.toastMsg(i18n.F("lan.paired", peer.Name))
	})
	return nil
}

// --- the data exchange ------------------------------------------------------------

// lanMerge merges with the peer on c (this side dialed, or joined).
func (u *UI) lanMerge(c *lan.Conn, me lan.Peer) (lan.Peer, error) {
	var pm *store.PeerMerge
	peer, err := lan.Merge(c, me, func(p lan.Peer, theirs *store.Data) (*store.Data, error) {
		err := u.call(func() error {
			if !u.data.Sync.On() {
				return errors.New(i18n.T("lan.off"))
			}
			pm = u.data.MergePeer(p.Device, theirs)
			return nil
		})
		if err != nil {
			return nil, err
		}
		return pm.Merged, nil
	})
	if err != nil {
		return peer, err
	}
	return peer, u.call(func() error {
		u.data.ApplyPeer(pm, nil)
		u.save()
		u.proUsed()
		return nil
	})
}

// lanAnswer answers a peer that merges.
func (u *UI) lanAnswer(c *lan.Conn, me lan.Peer) (lan.Peer, error) {
	var snap *store.PeerMerge
	return lan.Answer(c, me, func(p lan.Peer) (*store.Data, error) {
		var d *store.Data
		err := u.call(func() error {
			if !u.data.Sync.On() {
				return errors.New(i18n.T("lan.off"))
			}
			snap, d = u.data.PeerSnapshot(p.Device), u.data.Shared()
			if u.lan != nil && p.Inst != "" {
				u.lan.called[p.Inst] = true
			}
			return nil
		})
		return d, err
	}, func(p lan.Peer, merged *store.Data) error {
		return u.call(func() error {
			u.data.ApplyPeer(snap, merged)
			u.save()
			u.proUsed()
			return nil
		})
	})
}

// --- nearby sync --------------------------------------------------------------------

// lanNearby syncs with the devices of this sync that have the same dialog
// open on the network.
func (u *UI) lanNearby() {
	if !u.data.Sync.On() {
		return
	}
	cfg := *u.data.Sync
	key, err := cfg.KeyBytes()
	if err != nil {
		u.toastErr(errText(err))
		return
	}
	st, ln, err := u.openLan(i18n.T("lan.title.nearby"), i18n.T("lan.nearby.msg"), true)
	if err != nil {
		u.toastErr(friendlyErr(err))
		return
	}
	st.status = i18n.T("lan.searching")
	u.lanButtons(st, u.connectBtn(st))
	me := lan.Peer{Device: cfg.Device, Name: deviceName(), Inst: st.inst}
	port := ln.Addr().(*net.TCPAddr).Port
	report := func(who string, err error) {
		u.post(func() {
			if err != nil {
				st.results = append(st.results, i18n.F("lan.failed", who, lanErrText(err)))
			} else {
				st.results = append(st.results, i18n.F("lan.synced", who))
				st.status = ""
			}
		})
	}
	dial := func(addr string) {
		go func() {
			c, err := net.DialTimeout("tcp", addr, 10*time.Second)
			if err != nil {
				report(addr, err)
				return
			}
			defer c.Close()
			c.SetDeadline(time.Now().Add(time.Minute))
			conn, err := lan.SyncDial(c, key)
			if err != nil {
				report(addr, err)
				return
			}
			peer, err := u.lanMerge(conn, me)
			if peer.Name != "" {
				addr = peer.Name
			}
			report(addr, err)
		}()
	}
	st.connect = dial
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(time.Minute))
				conn, err := lan.SyncAccept(c, key)
				if errors.Is(err, lan.ErrOtherJoins) {
					// A new device chose "Join": say how to add it.
					u.post(func() { st.status = i18n.T("lan.otherjoins") })
					return
				}
				if err != nil {
					return // not one of ours; say nothing
				}
				peer, err := u.lanAnswer(conn, me)
				who := peer.Name
				if who == "" {
					who = c.RemoteAddr().String()
				}
				report(who, err)
			}()
		}
	}()
	if err := lan.Announce(st.ctx, lan.Announcement{Kind: lan.KindSync, Port: port, Inst: st.inst, Tag: lan.Tag(key, time.Now())}, lanPort); err != nil {
		st.status = friendlyErr(err)
	}
	if err := lan.Listen(st.ctx, lanPort, func(f lan.Found) {
		if f.Kind != lan.KindSync || f.Inst == st.inst || !lan.TagMatches(key, f.Tag, time.Now()) {
			return
		}
		u.post(func() {
			if st.seen[f.Inst] {
				return
			}
			st.seen[f.Inst] = true
			// Both sides hear each other; the one with the smaller ID dials,
			// the other only if it wasn't called within a few seconds (it may
			// not hear announcements).
			if st.inst < f.Inst {
				dial(f.Addr)
				return
			}
			time.AfterFunc(4*time.Second, func() {
				u.post(func() {
					if !st.called[f.Inst] && st.ctx.Err() == nil {
						dial(f.Addr)
					}
				})
			})
		})
	}); err != nil {
		st.noPort, st.status = true, i18n.T("lan.noport")
	}
}
