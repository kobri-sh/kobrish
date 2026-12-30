package ui

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// A fleet does work on several servers, a few at a time, the same on all of them
// or other work for each group (fleetPart). The
// others wait for their turn, so memory, radio and battery don't grow with
// the number of servers. It uses the connection of a server that is open, and
// else makes one of its own that is closed right after.

const (
	defAtOnce = 2    // offered once "Concurrent" is chosen
	maxAtOnce = 9999 // four digits: the user types the number, also for all servers together
	// manyAtOnce is from where on so many together are asked about first.
	manyAtOnce = 50
	// failStop is after how many servers the work waits for the user, when none
	// of them did it: what is wrong there is mostly wrong everywhere.
	failStop = 10
	// sendPackets is how many packets of 32 KB all uploads of a fleet keep under way.
	sendPackets = 1024
)

// Uploads (send) and commands each keep how they work: one server after the
// other, as it starts, or as many at the same time as the user typed.

func (u *UI) concurrent(send bool) bool {
	if send {
		return u.data.Settings.UploadTogether
	}
	return u.data.Settings.CommandTogether
}

func (u *UI) setConcurrent(send, on bool) {
	if send {
		u.data.Settings.UploadTogether = on
	} else {
		u.data.Settings.CommandTogether = on
	}
	u.save()
}

// manyNumber is the number typed last for working at the same time.
func (u *UI) manyNumber(send bool) int {
	n := u.data.Settings.CommandAtOnce
	if send {
		n = u.data.Settings.UploadAtOnce
	}
	if n > 0 {
		return min(n, maxAtOnce)
	}
	return defAtOnce
}

func (u *UI) setAtOnce(send bool, n int) {
	n = max(1, min(n, maxAtOnce))
	if send {
		u.data.Settings.UploadAtOnce = n
	} else {
		u.data.Settings.CommandAtOnce = n
	}
	u.save()
}

// atOnce is how many servers work at the same time.
func (u *UI) atOnce(send bool) int {
	if !u.concurrent(send) {
		return 1
	}
	return u.manyNumber(send)
}

type fleetState int

const (
	fleetWaiting fleetState = iota
	fleetRunning
	fleetDone
	fleetFailed
	fleetStopped
)

// fleetRow is one server of a fleet.
type fleetRow struct {
	host   store.Host
	part   *fleetPart
	before *fleetRow // the same server in an earlier group: that one is first
	// Prepared before the start, on the UI goroutine.
	cfg    sshx.Config
	cfgErr error
	live   *sshx.Conn // of the open session, if any

	typedPw string // for another try

	click, copyBtn widget.Clickable
	open           bool // all of the output is shown
	fold           folding

	mu    sync.Mutex
	state fleetState
	res   fleetResult
	job   *sftpx.Job // progress of an upload
	dir   string     // it goes to

	sent map[string]bool // files that are there, for another try
}

type fleetResult struct {
	err    error
	files  int // uploaded
	skip   int // left as they were
	out    string
	cut    bool
	code   int
	hasOut bool
}

func (r *fleetRow) get() (fleetState, fleetResult, *sftpx.Job) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state, r.res, r.job
}

func (r *fleetRow) set(s fleetState, res fleetResult) {
	r.mu.Lock()
	r.state, r.res = s, res
	r.mu.Unlock()
}

// fleetPart is one group: what is done, and on which servers.
type fleetPart struct {
	rows       []*fleetRow
	next, rest []store.Host // to be started now, and after the user saw the first
	work       func(context.Context, *fleetRow, *sshx.Conn) (fleetResult, error)

	cmd    string       // of a command
	files  []pickedFile // of an upload
	copies bool         // files are copies that will be deleted
	dir    string       // as it was typed
	record store.TransferRecord

	// Of the page with the results.
	view        resultView
	stop, retry widget.Clickable
	fold        folding
	gone        bool // the copies of its files, so it can't be tried again
	stopAsked   bool

	// Under the fleet's mu.
	ctx    context.Context
	cancel context.CancelFunc
	ran    int  // of the rows under way since the last start
	bad    int  // of these failed
	todo   int  // all of them
	hold   bool // the user is asked whether to go on
	held   bool // was asked already
}

func (p *fleetPart) folder() string { return cmp.Or(p.dir, "~") }

func (p *fleetPart) title() string {
	if len(p.files) > 0 {
		return filesTitle(p.files)
	}
	return p.cmd
}

type fleet struct {
	u      *UI
	send   bool // an upload
	parts  []*fleetPart
	rows   []*fleetRow // of all parts
	onEnd  func()      // on the UI goroutine
	ctx    context.Context
	cancel context.CancelFunc
	ended  bool
	ver    atomic.Uint32 // changes with every row

	mu      sync.Mutex
	wake    *sync.Cond // a row may have become free to start
	queue   []*fleetRow
	do      func(*fleetRow)
	most    int // at the same time, of all parts together
	workers int
	idle    chan struct{} // closed when the last worker is through
	closed  bool          // no more rows can be added

	// New servers: their keys are fetched first, so that one page has them all.
	looking, lookAll atomic.Int32 // fetched, of all
	keys             []*newKey    // for the user to look at (UI goroutine)
	keysDone         chan struct{}
}

// newKey is the key of a server that wasn't connected to before.
type newKey struct {
	rows  []*fleetRow
	req   sshx.HostKeyRequest
	off   bool // not trusted
	click widget.Clickable
}

// newFleet is for the servers hosts, as they are saved now.
func (u *UI) newFleet(hosts []store.Host) *fleet {
	f := &fleet{u: u, ended: true, parts: []*fleetPart{{next: hosts}}}
	f.line()
	return f
}

// line makes the rows of the servers that are next.
func (f *fleet) line() {
	f.rows = nil
	last := map[string]*fleetRow{}
	for _, p := range f.parts {
		for _, h := range p.next {
			p.rows = append(p.rows, &fleetRow{host: h, part: p})
		}
		p.next = nil
		f.rows = append(f.rows, p.rows...)
	}
	if len(f.parts) < 2 {
		return
	}
	for _, r := range f.rows {
		r.before = last[r.host.ID]
		last[r.host.ID] = r
	}
}

// left is how many servers wait for the user's word after the first.
func (f *fleet) left() int {
	var l [][]store.Host
	for _, p := range f.parts {
		l = append(l, p.rest)
	}
	return distinct(l...)
}

// open gives a part a context of its own, for a new start. f.mu is held.
func (f *fleet) open(p *fleetPart) {
	ctx, cancel := context.WithCancel(f.ctx)
	p.ctx, p.cancel = ctx, cancel
	context.AfterFunc(ctx, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.queue = slices.DeleteFunc(f.queue, func(r *fleetRow) bool {
			if r.part.ctx.Err() == nil {
				return false
			}
			f.set(r, fleetStopped, fleetResult{})
			return true
		})
		f.wake.Broadcast()
		f.u.plat.Invalidate()
	})
}

// prepare reads what the workers need of a row, on the UI goroutine.
func (f *fleet) prepare(r *fleetRow, cache *dialCache) {
	u := f.u
	if h, ok := u.data.Host(r.host.ID); ok { // edited since
		r.host = h
	}
	r.live = nil
	if s := u.liveSession(r.host.ID); s != nil && s.connected() && sameLogin(s.Host, r.host) {
		r.live = s.Conn
		r.typedPw = s.typedPw
	}
	r.cfg, r.cfgErr = u.hostConfigFor(r.part.ctx, r.host, cache)
	r.cfg.Patient, r.cfg.OnSilent = false, nil
	r.cfg.Requests = max(2, min(64, sendPackets/max(1, f.most)))
}

// start works through the rows that are waiting.
func (f *fleet) start() {
	u := f.u
	f.ctx, f.cancel = context.WithCancel(context.Background())
	f.ended, f.keys = false, nil
	f.mu.Lock()
	if f.wake == nil {
		f.wake = sync.NewCond(&f.mu)
	}
	f.closed = true // until the workers are there
	for _, p := range f.parts {
		p.stopAsked = false
		f.open(p)
	}
	f.mu.Unlock()
	var todo []*fleetRow
	for _, r := range f.rows {
		if st, _, _ := r.get(); st == fleetWaiting {
			todo = append(todo, r)
		}
	}
	f.most = min(u.atOnce(f.send), len(todo))
	cache := &dialCache{}
	for _, r := range todo {
		f.prepare(r, cache)
	}
	u.fleets.Add(1)
	cancel := f.cancel
	go func() {
		f.checkKeys(todo, cache.known)
		f.each(todo, f.one)
		for _, r := range todo {
			if st, _, _ := r.get(); st == fleetWaiting || st == fleetRunning {
				f.set(r, fleetStopped, fleetResult{})
			}
		}
		cancel()
		u.fleets.Add(-1)
		u.post(func() {
			f.ended, f.keys = true, nil
			f.ver.Add(1)
			if f.onEnd != nil {
				f.onEnd()
			}
		})
	}()
}

func (f *fleet) set(r *fleetRow, s fleetState, res fleetResult) {
	r.set(s, res)
	f.ver.Add(1)
}

// each does do for the rows that are waiting, f.most at the same time.
func (f *fleet) each(rows []*fleetRow, do func(*fleetRow)) {
	f.mu.Lock()
	for _, p := range f.parts {
		p.ran, p.bad, p.todo, p.hold, p.held = 0, 0, 0, false, false
	}
	f.queue, f.do = nil, do
	for _, r := range rows {
		if st, _, _ := r.get(); st != fleetWaiting {
			continue
		}
		if r.part.ctx.Err() != nil {
			f.set(r, fleetStopped, fleetResult{})
			continue
		}
		f.queue = append(f.queue, r)
		r.part.todo++
	}
	if len(f.queue) == 0 {
		f.mu.Unlock()
		return
	}
	idle := make(chan struct{})
	f.closed, f.idle = false, idle
	f.hire()
	f.mu.Unlock()
	<-idle
}

// hire starts workers for the queue. f.mu is held.
func (f *fleet) hire() {
	for k := min(f.most-f.workers, len(f.queue)); k > 0; k-- {
		f.workers++
		go func() {
			for r := f.take(); r != nil; r = f.take() {
				f.do(r)
				f.tally(r)
				f.u.plat.Invalidate()
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.workers--; f.workers == 0 {
				f.closed = true
				close(f.idle)
			}
		}()
	}
}

// take returns the next row that can start, once there is one, or nil when there
// won't be any. A group whose first servers all failed waits for the user, and a
// server in two groups for the first of them; the others go on meanwhile.
func (f *fleet) take() *fleetRow {
	f.mu.Lock()
	defer f.mu.Unlock()
	for len(f.queue) > 0 && f.ctx.Err() == nil {
		for i, r := range f.queue {
			if r.part.hold || r.part.ctx.Err() != nil || r.before != nil && r.before.pending() {
				continue
			}
			f.queue = slices.Delete(f.queue, i, i+1)
			return r
		}
		f.wake.Wait()
	}
	return nil
}

func (r *fleetRow) pending() bool {
	st, _, _ := r.get()
	return st == fleetWaiting || st == fleetRunning
}

func (f *fleet) tally(r *fleetRow) {
	st, res, _ := r.get()
	p := r.part
	f.mu.Lock()
	defer f.mu.Unlock()
	defer f.wake.Broadcast() // its server may be wanted by another group
	p.ran++
	if st == fleetFailed {
		p.bad++
	}
	left := p.todo - p.ran
	if p.held || p.bad < failStop || p.bad != p.ran || left == 0 || p.ctx.Err() != nil {
		return
	}
	p.hold, p.held = true, true
	why := i18n.F("many.st.code", res.code)
	if res.err != nil {
		why = severalErr(res.err)
	}
	ctx := p.ctx
	f.u.post(func() { f.u.askConn(ctx, func() { f.askGoOn(p, why, left) }) })
}

// askGoOn is the question after the first servers all failed.
func (f *fleet) askGoOn(p *fleetPart, why string, left int) {
	u, done := f.u, false
	answer := func(on bool) {
		if done {
			return
		}
		done = true
		if !on {
			f.stopPart(p)
		}
		f.mu.Lock()
		p.hold = false
		f.mu.Unlock()
		f.wake.Broadcast()
		u.post(u.nextAsk)
	}
	do := func(on bool) func(*Dialog) bool { return func(*Dialog) bool { answer(on); return true } }
	if len(f.parts) > 1 {
		why = i18n.F("many.group", slices.Index(f.parts, p)+1) + ": " + i18n.Keep(p.title()) + "\n\n" + why
	}
	d := &Dialog{Title: i18n.F("many.bad.title", failStop), Message: why + "\n\n" + i18n.Plural("many.bad.msg", left), Icon: icWarning, IconColor: u.th.P.Danger,
		NoEnter: true, NoDismiss: true, OnDismiss: func() { answer(false) },
		Buttons: []DialogBtn{
			{Label: i18n.T("many.bad.go"), Kind: btnText, Action: do(true)},
			{Label: i18n.T("many.stop"), Kind: btnFilled, Action: do(false)},
		}}
	u.keyAsk = d
	u.openModal(d)
}

// checkKeys asks the servers that were never connected to for their keys, and
// the user to look at them, all on one page. Important servers aren't among
// them: they ask one by one, when it is their turn (connect).
func (f *fleet) checkKeys(todo []*fleetRow, known *knownHosts) {
	if known == nil {
		return
	}
	byAddr := map[string]*newKey{}
	var first []*fleetRow
	for _, r := range todo {
		if r.live != nil || r.cfgErr != nil || r.host.Critical {
			continue
		}
		hp := r.cfg.KnownAs()
		if _, _, ok := known.Lookup(hp); ok {
			continue
		}
		if k := byAddr[hp]; k != nil {
			k.rows = append(k.rows, r)
			continue
		}
		byAddr[hp] = &newKey{rows: []*fleetRow{r}}
		first = append(first, r)
	}
	if len(first) < 2 { // one asks by itself
		return
	}
	f.looking.Store(0)
	f.lookAll.Store(int32(len(first)))
	f.each(first, func(r *fleetRow) {
		k := byAddr[r.cfg.KnownAs()]
		req, err := sshx.HostKey(r.part.ctx, r.cfg)
		if err != nil {
			if r.part.ctx.Err() == nil {
				for _, x := range k.rows {
					f.set(x, fleetFailed, fleetResult{err: err})
				}
			}
			return
		}
		k.req = req
		f.looking.Add(1)
		f.ver.Add(1)
	})
	f.lookAll.Store(0)
	var keys []*newKey
	wanted := func(r *fleetRow) bool { return r.part.ctx.Err() == nil }
	for _, r := range first {
		k := byAddr[r.cfg.KnownAs()]
		if k.req.Key != "" && known.Elsewhere(r.cfg.HostPort(), k.req.Key) { // moved to another network
			known.Pin(k.req.Host, k.req.KeyType, k.req.Key, k.req.Fingerprint)
			continue
		}
		if k.req.Key != "" && slices.ContainsFunc(k.rows, wanted) {
			keys = append(keys, k)
		}
	}
	if f.ctx.Err() != nil || len(keys) == 0 {
		return
	}
	done := make(chan struct{})
	f.u.post(func() {
		if f.ctx.Err() == nil {
			f.keys, f.keysDone = keys, done
			f.u.fleetWaits(f)
		}
	})
	select {
	case <-done:
	case <-f.ctx.Done():
		return
	}
	for _, k := range keys {
		if !k.off {
			known.note(store.KnownHost{Host: k.req.Host, Type: k.req.KeyType, Key: k.req.Key, Fingerprint: k.req.Fingerprint})
			continue
		}
		for _, r := range k.rows {
			f.set(r, fleetFailed, fleetResult{err: sshx.ErrHostKeyRejected})
		}
	}
}

// trust ends the look at the keys: those that aren't off are the servers' from now on.
func (f *fleet) trust() {
	if f.keys == nil {
		return
	}
	n := 0
	for _, k := range f.keys {
		if !k.off {
			n++
			f.u.data.PutKnownHost(store.KnownHost{Host: k.req.Host, Type: k.req.KeyType, Key: k.req.Key, Fingerprint: k.req.Fingerprint, Added: time.Now()})
		}
	}
	if n > 0 {
		f.u.save()
	}
	f.keys = nil
	close(f.keysDone)
}

func (f *fleet) one(r *fleetRow) {
	ctx := r.part.ctx
	r.mu.Lock()
	r.state, r.res, r.job = fleetRunning, fleetResult{}, nil
	r.mu.Unlock()
	f.ver.Add(1)
	f.u.plat.Invalidate()
	var res fleetResult
	conn, own, err := f.connect(r)
	if err == nil {
		if own {
			// What is under way gets a moment to end cleanly when it is stopped.
			stop := context.AfterFunc(ctx, func() { time.AfterFunc(5*time.Second, func() { conn.Close() }) })
			res, err = r.part.work(ctx, r, conn)
			stop()
			conn.Close()
		} else {
			res, err = r.part.work(ctx, r, conn)
		}
	}
	res.err = err
	switch {
	case ctx.Err() != nil && err != nil:
		f.set(r, fleetStopped, res)
	case err != nil || res.code != 0:
		f.set(r, fleetFailed, res)
	default:
		f.set(r, fleetDone, res)
	}
}

// connect returns the server's open connection, or a new one of its own.
func (f *fleet) connect(r *fleetRow) (c *sshx.Conn, own bool, err error) {
	u, ctx := f.u, r.part.ctx
	if r.live != nil {
		select {
		case <-r.live.Done(): // lost since: try again here
		default:
			return r.live, false, nil
		}
	}
	if r.cfgErr != nil {
		return nil, false, r.cfgErr
	}
	cfg := r.cfg
	save, changed := false, false
	// A key that changed is never accepted here, among many: only where that
	// server is opened by itself.
	confirm := cfg.ConfirmHostKey
	cfg.ConfirmHostKey = func(q sshx.HostKeyRequest) bool {
		changed = q.Changed
		return !q.Changed && confirm(q)
	}
	if cfg.Signer == nil && !cfg.UseAgent {
		if r.typedPw == "" && r.before != nil { // done by now: the password it asked for
			r.typedPw = r.before.typedPw
		}
		if r.typedPw != "" {
			cfg.Password = r.typedPw
		}
		cfg.AskPassword = func(again bool) (string, bool) {
			reply := make(chan passwordAnswer, 1)
			u.post(func() { u.askConn(ctx, func() { u.showLoginDialog(r.host, again, reply) }) })
			select {
			case a := <-reply:
				if a.ok {
					r.typedPw, save = a.pw, a.save
				}
				return a.pw, a.ok
			case <-ctx.Done():
				return "", false
			}
		}
	}
	c, err = sshx.Dial(ctx, cfg)
	if err != nil && changed {
		return nil, true, plainErr(i18n.T("many.keychanged"))
	}
	if err != nil && r.typedPw != "" && !refused(err) && !errors.Is(err, sshx.ErrNoPassword) && ctx.Err() == nil {
		cfg.Password, cfg.AskPassword = r.typedPw, nil // the server had hung up before the answer was there
		c, err = sshx.Dial(ctx, cfg)
	}
	if refused(errOr(err)) {
		r.typedPw = ""
	}
	if err == nil && save {
		pw := r.typedPw
		u.post(func() {
			if h, ok := u.data.Host(r.host.ID); ok && sameLogin(h, r.host) {
				edited := h
				edited.Password = pw
				u.data.EditHost(h, edited)
				u.save()
			}
		})
	}
	return c, true, err
}

func errOr(err error) error {
	if err == nil {
		return errors.New("")
	}
	return err
}

// stopPart ends one group; the others go on.
func (f *fleet) stopPart(p *fleetPart) {
	f.mu.Lock()
	cancel := p.cancel
	f.mu.Unlock()
	cancel()
}

// again tries the rows of p that failed or were stopped once more, or those of all
// parts if p is nil. While other groups are under way they join these.
func (f *fleet) again(p *fleetPart) {
	var rows []*fleetRow
	for _, r := range f.rows {
		if st, _, _ := r.get(); (p == nil || r.part == p) && (st == fleetFailed || st == fleetStopped) {
			rows = append(rows, r)
		}
	}
	wait := func() {
		for _, r := range rows {
			r.mu.Lock()
			r.state = fleetWaiting
			r.mu.Unlock()
		}
		f.ver.Add(1)
	}
	if f.ended {
		wait()
		f.start()
		return
	}
	if p == nil || len(rows) == 0 || f.lookAll.Load() > 0 || f.ctx.Err() != nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed { // about to end: right after
		f.u.post(func() { f.again(p) })
		return
	}
	p.stopAsked = false
	f.open(p)
	cache := &dialCache{}
	for _, r := range rows {
		f.prepare(r, cache)
	}
	wait()
	p.ran, p.bad, p.todo, p.hold, p.held = 0, 0, len(rows), false, false
	f.queue = append(f.queue, rows...)
	f.hire()
	f.wake.Broadcast()
}

type fleetCount struct{ done, failed, running, waiting, stopped int }

func (f *fleet) count() fleetCount { return countRows(f.rows) }

func countRows(rows []*fleetRow) (n fleetCount) {
	for _, r := range rows {
		switch st, _, _ := r.get(); st {
		case fleetDone:
			n.done++
		case fleetFailed:
			n.failed++
		case fleetRunning:
			n.running++
		case fleetStopped:
			n.stopped++
		default:
			n.waiting++
		}
	}
	return n
}

// fraction is how much of the work is behind, uploads by their bytes.
func (f *fleet) fraction() float32 {
	var sum float32
	for _, r := range f.rows {
		switch st, _, j := r.get(); {
		case st == fleetRunning && j != nil:
			sum += jobFraction(j)
		case st != fleetWaiting && st != fleetRunning:
			sum++
		}
	}
	return sum / float32(max(1, len(f.rows)))
}

func jobFraction(j *sftpx.Job) float32 {
	done, total := j.Bytes()
	if total <= 0 {
		return 0
	}
	return min(1, float32(done)/float32(total))
}

func (f *fleet) summary() string { return f.count().String() }

func (n fleetCount) String() string {
	var parts []string
	add := func(k string, c int) {
		if c > 0 {
			parts = append(parts, i18n.F(k, c))
		}
	}
	add("many.n.done", n.done)
	add("many.n.failed", n.failed)
	add("many.n.running", n.running)
	add("many.n.waiting", n.waiting)
	add("many.n.stopped", n.stopped)
	return i18n.Dots(parts...)
}
