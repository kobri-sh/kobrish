package ui

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/lan"
	"github.com/kobri-sh/kobrish/pkg/store"
)

func init() { lan.NoBroadcast = true }

// pump2 runs posted work of two UIs until cond holds.
func pump2(t *testing.T, a, b *UI, d time.Duration, cond func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		a.drain()
		b.drain()
		if cond() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func lanUI(t *testing.T, password string, hosts ...store.Host) *UI {
	t.Helper()
	dir := t.TempDir()
	v, err := store.Create(dir, password)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hosts {
		v.Data.PutHost(h)
	}
	if err := v.Save(); err != nil {
		t.Fatal(err)
	}
	u := New(Platform{DataDir: dir, SystemLanguage: func() string { return "en" }}, nil)
	u.unlocked(v)
	t.Cleanup(u.Shutdown)
	return u
}

// press presses the dialog button with the given label key.
func press(t *testing.T, u *UI, label string) {
	t.Helper()
	d, ok := u.modal.(*Dialog)
	if !ok {
		t.Fatalf("no dialog open: %T", u.modal)
	}
	for i, b := range d.Buttons {
		if b.Label == label {
			d.press(u, i)
			return
		}
	}
	t.Fatalf("no button %q in %q", label, d.Title)
}

func TestWiFiPairAndSync(t *testing.T) {
	lanPort = 0 // nobody hears the announcements; devices connect by address
	defer func() { lanPort = lan.Port }()
	a := lanUI(t, "password a", store.Host{ID: "a1", Name: "web", Addr: "web.example", Port: 22, User: "root"})
	b := lanUI(t, "password b", store.Host{ID: "b1", Name: "my web", Addr: "web.example", Port: 22, User: "root"},
		store.Host{ID: "b2", Name: "pi", Addr: "pi.local", Port: 22, User: "pi"})

	// A offers (starting a Wi-Fi-only sync), B joins by address.
	a.lanOffer()
	sa := a.lan
	b.lanJoin()
	sb := b.lan
	sb.connect("127.0.0.1:" + strconv.Itoa(sa.port))
	if !pump2(t, a, b, 10*time.Second, func() bool { return sa.number != "" && sb.number != "" }) {
		t.Fatalf("no numbers: %q / %q", sa.status, sb.status)
	}
	if sa.number != sb.number {
		t.Fatalf("numbers differ: %s %s", sa.number, sb.number)
	}
	if a.data.Sync != nil {
		t.Fatal("A's sync set up before the numbers were confirmed")
	}
	press(t, a, "Numbers match")
	press(t, b, "Numbers match")
	if !pump2(t, a, b, 10*time.Second, func() bool { return b.lan == nil && a.lan == nil && len(b.data.Hosts) == 2 }) {
		t.Fatalf("pairing didn't finish: %q / %q, hosts %d", sa.status, sb.status, len(b.data.Hosts))
	}
	if !a.data.Sync.On() || !b.data.Sync.On() || a.data.Sync.Key != b.data.Sync.Key || a.data.Sync.Server() {
		t.Fatal("sync setup")
	}
	if len(a.data.Hosts) != 2 {
		t.Fatalf("A has %d servers", len(a.data.Hosts))
	}
	if a.data.Sync.Device == b.data.Sync.Device {
		t.Fatal("same device ID")
	}

	// Later: a change on A reaches B through "Sync with nearby devices".
	a.data.PutHost(store.Host{ID: "new", Name: "new", Addr: "n.example", User: "u"})
	a.lanNearby()
	sa = a.lan
	b.lanNearby()
	b.lan.connect("127.0.0.1:" + strconv.Itoa(sa.port))
	if !pump2(t, a, b, 10*time.Second, func() bool { _, ok := b.data.Host("new"); return ok && len(sa.results) == 1 }) {
		t.Fatalf("nearby sync: %v / %v", sa.results, b.lan.results)
	}
	press(t, a, "Cancel")
	press(t, b, "Cancel")

	// A device that isn't in the sync is refused.
	c := lanUI(t, "password c")
	cc, _ := store.NewLANSyncConfig()
	c.data.Sync = &cc
	a.lanNearby()
	sa = a.lan
	c.lanNearby()
	sc := c.lan
	sc.connect("127.0.0.1:" + strconv.Itoa(sa.port))
	if !pump2(t, a, c, 10*time.Second, func() bool { return len(sc.results) == 1 }) {
		t.Fatal("no result")
	}
	if _, ok := c.data.Host("new"); ok || len(sa.results) != 0 {
		t.Fatalf("a stranger synced: %v", sc.results)
	}
	press(t, a, "Cancel")
	press(t, c, "Cancel")
}

func TestProTrial(t *testing.T) {
	u := lanUI(t, "password p")
	st := ProState{TrialDays: 3}
	used := 0
	u.plat.ProState = func() ProState { return st }
	u.plat.ProUsed = func() {
		used++
		if st.TrialEnd.IsZero() {
			st.TrialEnd = time.Now().Add(72 * time.Hour)
		}
	}
	u.plat.ProTiers = func() []ProTier {
		return []ProTier{{ID: "pro_299", Price: "$2.99"}, {ID: "pro_99999", Price: "$999.99"}}
	}

	// Before the first sync: the menu opens and says how the trial works.
	u.syncMenu()
	m, ok := u.modal.(*Menu)
	if !ok || m.Title != "Sync between devices" || m.Subtitle == "" {
		t.Fatalf("got %T %+v", u.modal, u.modal)
	}
	u.modal = nil

	// A Wi-Fi sync starts the trial; while it runs the row says so.
	lanPort = 0
	defer func() { lanPort = lan.Port }()
	b := lanUI(t, "password q")
	u.lanOffer()
	sa := u.lan
	b.lanJoin()
	b.lan.connect("127.0.0.1:" + strconv.Itoa(sa.port))
	if !pump2(t, u, b, 10*time.Second, func() bool { return sa.number != "" && b.lan != nil && b.lan.number != "" }) {
		t.Fatal("no number")
	}
	press(t, u, "Numbers match")
	press(t, b, "Numbers match")
	if !pump2(t, u, b, 10*time.Second, func() bool { return u.lan == nil && b.lan == nil }) {
		t.Fatal("pairing didn't finish")
	}
	if used == 0 || st.TrialEnd.IsZero() {
		t.Fatal("the first sync didn't start the trial")
	}
	if got := u.syncStatus(); !strings.Contains(got, "Free trial: 3 days left") {
		t.Errorf("status %q", got)
	}

	// Once it's over: the amounts are offered, and nothing syncs.
	st.TrialEnd = time.Now().Add(-time.Minute)
	u.syncMenu()
	m, ok = u.modal.(*Menu)
	if !ok || m.Title != "KobriSH Pro" || len(m.Items) != 2 || m.Items[0].Label != "Unlock Pro for $2.99" {
		t.Fatalf("got %+v", u.modal)
	}
	m.Items[0].Action() // no purchases yet: a notice, no crash
	u.modal = nil
	if u.syncAllowed() {
		t.Fatal("sync allowed after the trial")
	}
	bought := ""
	var done func(ProResult)
	u.plat.BuyPro = func(id string, f func(ProResult)) { bought, done = id, f }
	u.syncMenu()
	u.modal.(*Menu).Items[1].Action()
	done(ProPending)
	u.drain()
	if bought != "pro_99999" || u.syncAllowed() || u.toast.msg != i18n.T("pro.pending") {
		t.Fatalf("pending: %q, toast %q", bought, u.toast.msg)
	}
	// The store says it's paid while the menu is open.
	u.syncMenu()
	st.Bought = true
	u.proChanged()
	if !u.syncAllowed() || u.modal != nil || u.toast.msg != i18n.T("pro.thanks") {
		t.Fatalf("paid: modal %T, toast %q", u.modal, u.toast.msg)
	}
	// Refunded: the amounts are back. Without prices the offer waits for the
	// store a moment, then has a way to retry, which waits again; the menu
	// fills itself when they arrive.
	st.Bought = false
	u.proChanged()
	tiers := u.plat.ProTiers
	u.plat.ProTiers = func() []ProTier { return nil }
	u.syncMenu()
	if m := u.modal.(*Menu); len(m.Items) != 1 || m.Items[0].Label != i18n.T("pro.loading") {
		t.Fatalf("waiting for prices: %+v", m.Items)
	}
	u.proWait = time.Now().Add(-time.Second)
	u.proMenu()
	m = u.modal.(*Menu)
	if len(m.Items) != 1 || m.Items[0].Label != i18n.T("pro.noprices") {
		t.Fatalf("no prices: %+v", m.Items)
	}
	m.Items[0].Action()
	if m := u.modal.(*Menu); m.Items[0].Label != i18n.T("pro.loading") {
		t.Fatalf("retry doesn't wait again: %+v", m.Items)
	}
	u.plat.ProTiers = tiers
	u.proChanged()
	if m := u.modal.(*Menu); len(m.Items) != 2 {
		t.Fatalf("prices didn't fill the menu: %+v", m.Items)
	}
}

// TestProRowAndReminder: Settings says where Pro stands, the offer doesn't
// call a running trial over, and the notice before its end comes once.
func TestProRowAndReminder(t *testing.T) {
	u := lanUI(t, "password p")
	if u.proOffered() {
		t.Fatal("Pro offered on a computer")
	}
	st := ProState{TrialDays: 30}
	u.plat.ProState = func() ProState { return st }
	u.plat.ProTiers = func() []ProTier { return []ProTier{{ID: "pro_299", Price: "$2.99"}} }
	u.plat.BuyPro = func(string, func(ProResult)) {}
	if !u.proOffered() || u.proStatus() != i18n.T("pro.state.new") {
		t.Fatalf("new: %q", u.proStatus())
	}

	offer := func(want string) {
		t.Helper()
		u.proMenu()
		if got := u.modal.(*Menu).Subtitle; got != i18n.T(want) {
			t.Errorf("offer says %q, want %s", got, want)
		}
		u.modal = nil
	}
	offer("pro.sync")

	st.TrialEnd = time.Now().Add(10 * 24 * time.Hour)
	cfg, err := store.NewLANSyncConfig()
	if err != nil {
		t.Fatal(err)
	}
	u.data.Sync = &cfg
	offer("pro.sync") // still running
	if u.proStatus() != "Free trial: 10 days left" {
		t.Errorf("trial: %q", u.proStatus())
	}
	u.remindPro()
	if u.modal != nil || u.prefs.ProReminded {
		t.Fatal("reminded too early")
	}

	st.TrialEnd = time.Now().Add(2 * 24 * time.Hour)
	other := &Menu{}
	u.modal = other
	u.remindPro()
	if u.modal != Modal(other) || u.prefs.ProReminded {
		t.Fatal("the notice replaced an open menu")
	}
	u.modal = nil
	u.remindPro()
	d, ok := u.modal.(*Dialog)
	if !ok || d.Title != "Free trial: 2 days left" || !store.LoadPrefs(u.plat.DataDir).ProReminded {
		t.Fatalf("no notice: %T", u.modal)
	}
	press(t, u, "KobriSH Pro")
	if m, ok := u.modal.(*Menu); !ok || m.Title != "KobriSH Pro" {
		t.Fatalf("the button opened %T", u.modal)
	}
	u.modal = nil
	u.remindPro()
	if u.modal != nil {
		t.Fatal("reminded twice")
	}

	st.TrialEnd = time.Now().Add(-time.Minute)
	offer("pro.ended")
	if u.proStatus() != i18n.T("pro.state.ended") {
		t.Errorf("ended: %q", u.proStatus())
	}
	st.Bought = true
	if u.proStatus() != i18n.T("pro.state.bought") {
		t.Errorf("bought: %q", u.proStatus())
	}
}
