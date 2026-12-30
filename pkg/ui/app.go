// Package ui implements the KobriSH interface with Gio. It adapts one
// widget tree to phones (bottom navigation), tablets (navigation rail) and
// desktops (dual-pane file manager with docked terminal and status bar), and
// mirrors the whole layout for Arabic (RTL).
package ui

import (
	"errors"
	"fmt"
	"image"
	"io"
	"io/fs"
	"net"
	"path"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/system"
	"gioui.org/op"
	"gioui.org/widget"
	"github.com/pkg/sftp"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/store"
	"github.com/kobri-sh/kobrish/pkg/term"
)

var (
	ltrLocale = system.Locale{Language: "en", Direction: system.LTR}
	rtlLocale = system.Locale{Language: "ar", Direction: system.RTL}
)

// Platform provides OS services to the UI.
type Platform struct {
	DataDir    string
	Invalidate func()
	// ChooseFiles opens the system picker; nil when unsupported.
	ChooseFiles func() ([]io.ReadCloser, error)
	// CreateFile opens the system "save as" dialog; nil when unsupported.
	CreateFile func(name string) (io.WriteCloser, error)
	// ChooseFolder picks a local folder (desktop); nil when unsupported.
	ChooseFolder func() (string, error)
	// Metered reports a metered network (mobile data); nil when unknown.
	// Called from background goroutines.
	Metered func() bool
	// SSHDir is the user's ~/.ssh folder on desktop, offered when importing
	// keys; "" on phones.
	SSHDir string
	// SystemLanguage lists the OS languages, the preferred one first (e.g.
	// "ar-EG,en-US"); nil counts as English. Called from background
	// goroutines too, like SystemDark.
	SystemLanguage func() string
	// SystemDark reports the OS dark-mode preference; nil counts as light.
	SystemDark func() bool
	// WatchDark calls changed whenever that preference changes, until the app
	// ends; nil where that isn't possible. window.Run also asks again when
	// the window gets the focus.
	WatchDark func(changed func())
	Mobile    bool
	// OwnTitle lets the app draw the window's title bar (titlebar.go).
	OwnTitle bool
	// UpdateURL is the release API address to check for new builds; empty
	// turns update notices off (phones, dev builds, no repository yet).
	UpdateURL string
	// OpenFile opens a file in the system's default app for its type; nil
	// when unsupported (iOS). It is called from goroutines and may take a
	// few seconds, to return ErrNoApp when no app takes the file.
	OpenFile func(path string) error
	// CacheDir holds temporary copies of server files open in other apps.
	CacheDir string
	// OpenURL opens a web page in the browser; nil when unsupported.
	OpenURL func(url string) error
	// StorageAccess reports whether the app may read this device's shared
	// files, and AskStorage asks the user for it; nil when there is nothing
	// to ask (all but Android).
	StorageAccess func() bool
	// LocalHome is where the Local list starts and the top of its path bar;
	// nil = the user's home folder, below the root. Android's is the shared
	// storage: apps can't open the folders above it.
	LocalHome  func() string
	AskStorage func()
	// Bio unlocks with the fingerprint (biometric.go); nil where the app
	// can't.
	Bio *Biometrics
	// ScanQR reads a QR code with the camera, on a page of its own, and asks
	// for the camera first if needed. ok says whether a code is the one
	// wanted; done is called once, on any goroutine. nil where the app can't
	// (computers).
	ScanQR func(text ScanText, ok func(code string) bool, done func(code string, err error))
	// ProState says where the Pro features (sync between devices) stand;
	// nil means they are free, as on desktop (vaultsync.go).
	ProState func() ProState
	// ProUsed says a Pro feature was used; the first call starts the trial.
	ProUsed func()
	// ProTiers are the amounts offered, cheapest first; each unlocks Pro.
	// Empty while the store hasn't told its prices.
	ProTiers func() []ProTier
	// BuyPro buys a tier and calls done, on any goroutine, when that ended;
	// nil where purchases aren't available.
	BuyPro func(id string, done func(ProResult))
	// WatchPro calls changed, on any goroutine, when ProState or ProTiers
	// changed by itself: the store answered, or a purchase was refunded.
	WatchPro func(changed func())
}

// ProResult is how a purchase ended.
type ProResult int

const (
	ProBought  ProResult = iota
	ProPending           // ordered, but not paid yet
	ProCancelled
	ProUnavailable
	ProOffline
	ProFailed
)

// ProState: Pro is bought, or in its free trial, which starts at the first
// sync and ends at TrialEnd (zero until then).
type ProState struct {
	Bought    bool
	TrialEnd  time.Time
	TrialDays int // its length, for the notice before it starts
}

// ProTier is one price the user can pick; every tier unlocks Pro.
type ProTier struct {
	ID    string // the store's product ID
	Price string // as the store shows it, in the buyer's currency
}

// Page identifies a screen.
type Page int

const (
	PageHome Page = iota
	PageFiles
	PageTerminal
	PageKeys
	PageTunnels
	PageTransfers
	PageSettings
	PageHostEdit
	PageEditor
	PageServices
	PageHostImport
	PageRunMany
	PageService
	PageGateways
)

// sizeClass is the responsive breakpoint.
type sizeClass int

const (
	compact  sizeClass = iota // phones: bottom nav
	medium                    // tablets / narrow windows: rail
	expanded                  // desktop: rail + panes + dock
)

// UI is the application state. All fields are owned by the UI goroutine;
// background work hands results back through post.
type UI struct {
	th   *Theme
	plat Platform

	// keyPane is the file pane that had the keyboard before a dialog or menu
	// opened; refocus counts the frames left to give it back (keepPaneFocus).
	keyPane *Browser
	refocus int

	// The system's preferences, for the "System" theme and language.
	sysDark bool
	sysLang string
	// noStorage: the device's own files are off limits until the user allows it.
	noStorage bool

	prefs      store.Prefs
	savedPrefs store.Prefs // as last loaded from or written to the file
	vault      *store.Vault
	data       *store.Data
	saveDue    bool // see save
	resume     resumeState
	locked     bool
	// hiddenShown is Settings.ShowHidden as the file lists last used it.
	hiddenShown bool
	stopStore   chan struct{}

	postMu sync.Mutex
	posts  []func()

	// lastFrame is when Layout last ran, in UnixNano. Gio draws no frames
	// while the app is in the background (or a static screen is left
	// alone), so a stale value means nobody is looking: see idle.
	lastFrame atomic.Int64

	park      parkState
	fleets    atomic.Int32 // at work (fleet.go)
	upd       updateState
	updateOff atomic.Bool // mirrors prefs.UpdateCheckOff for the check loop

	// drawing collects the terminals laid out in the current frame; at the
	// end of the frame they become shownTerms, which terminal output checks
	// (from its own goroutine) before asking for a redraw.
	drawing    []*term.Terminal
	shownTerms atomic.Pointer[[]*term.Terminal]
	splitDp    float32 // pixels per dp where terminals were drawn (split.go)

	sessions []*Session
	active   *Session
	nextSID  int
	queue    *sftpx.Queue
	tunnels  map[string]*runningTunnel
	opened   []*openedFile // server files open in other apps
	local    *Browser

	page    Page
	back    []Page
	modal   Modal
	typing  func(gtx C)  // gives the keyboard back after a question (noteTyping)
	keyAsk  *Dialog      // the question of a connection on screen
	keyShow func()       // shows it again
	keyWait []func()     // the others, one after the other (askConn)
	termPal termPalCache // termColors, worked out once per palette
	over    *popupMenu   // a text field's menu, above any modal
	overDo  func(gtx C)  // what was chosen in it

	clip             *fileClip // files copied or cut (filepaste.go)
	pasteOK, pasteNo widget.Clickable
	toast            toastState
	batches          []*batch
	class            sizeClass
	now              time.Time
	size             image.Point

	lastActivity time.Time
	pendingCopy  string
	pendingPaste *term.Terminal
	pointerAt    f32.Point // last press or release, in the window below the title bar
	title        titleBar
	appliedLang  string
	appliedDark  bool

	lockScr   lockScreen
	home      homeScreen
	hostEdit  hostEditScreen
	files     filesScreen
	termScr   terminalScreen
	keysScr   keysScreen
	tunScr    tunnelsScreen
	hostSel   hostSelection
	xferScr   transfersScreen
	setScr    settingsScreen
	editorScr editorScreen
	tabs      serverTabs
	gates     map[string]*viaGate    // by Host.ID (via.go)
	routes    map[string]*sshx.Route // by Network.ID
	gwScr     gatewaysScreen
	drag      paneDrag
	svcScr    servicesScreen
	impScr    importScreen
	sendScr   severalScreen
	runScr    severalScreen
	rootAsk   func() // gives up the sudo password being asked for (root.go)
	shell     shellState
	vsync     syncState // sync between devices (vaultsync.go)
	adopted   bool      // the copies of the last run were looked at (openkeep.go)
	proWhy    string    // what the user wanted when the Pro menu opened
	proSheet  *Menu     // the Pro menu last opened, to refill it (proChanged)
	bio       bioState  // unlocking with the fingerprint
	proWait   time.Time // until then the Pro menu waits for prices (proWaiting)
	hadPro    bool      // Pro as of the last proChanged
	lan       *lanState // the open Wi-Fi sync dialog (lansync.go)
}

// New creates the UI. collection is the embedded font set.
func New(plat Platform, collection []font.FontFace) *UI {
	if plat.Invalidate == nil {
		plat.Invalidate = func() {}
	}
	u := &UI{plat: plat, tunnels: map[string]*runningTunnel{}}
	u.startStoreWatcher() // before reading anything, so no change is missed
	u.prefs = store.LoadPrefs(plat.DataDir)
	u.savedPrefs = u.prefs
	// Asked now, so the first frame is already right.
	if plat.SystemLanguage != nil {
		u.sysLang = plat.SystemLanguage()
	}
	if plat.SystemDark != nil {
		u.sysDark = plat.SystemDark()
		if plat.WatchDark != nil {
			go plat.WatchDark(u.CheckSystem)
		}
	}
	u.th = NewTheme(collection)
	u.th.Touch = plat.Mobile
	u.th.editMenu = u.openEditMenu
	u.applyPrefs()
	u.queue = sftpx.NewQueue(2)
	u.queue.OnChange = u.plat.Invalidate
	u.queue.OnFinish = func(v sftpx.JobView) { u.post(func() { u.recordTransfer(v) }) }
	u.locked = true
	u.lockScr.init(u)
	if plat.Bio != nil {
		u.bio.on = store.LoadSealed(plat.DataDir) != nil
		u.lockScr.autoBio = u.bio.on
		u.checkBio()
	}
	u.lastActivity = time.Now()
	if plat.CacheDir == "" {
		u.plat.CacheDir = plat.DataDir
	}
	if u.mobile() && plat.OpenFile != nil {
		u.tidyCopies()
	}
	if u.mobile() {
		tidyPicked(u.plat.CacheDir)
	}
	if plat.WatchPro != nil && plat.ProState != nil {
		u.hadPro = plat.ProState().Bought
		plat.WatchPro(func() { u.post(u.proChanged) })
	}
	u.startUpdateChecks()
	u.startParkWatcher()
	return u
}

func (u *UI) dark() bool {
	switch u.prefs.Theme {
	case "dark":
		return true
	case "light":
		return false
	}
	return u.sysDark
}

// CheckSystem follows the system's theme and language.
func (u *UI) CheckSystem() {
	u.noteOpen() // the system may end a phone's app in the background without a word
	u.flushSave()
	u.checkBio()
	u.lookOpened()
	go func() {
		dark, lang := false, ""
		if u.plat.SystemDark != nil {
			dark = u.plat.SystemDark()
		}
		if u.plat.SystemLanguage != nil {
			lang = u.plat.SystemLanguage()
		}
		blocked := u.plat.StorageAccess != nil && !u.plat.StorageAccess()
		u.post(func() {
			if blocked != u.noStorage {
				u.noStorage = blocked
				if !blocked && u.local != nil {
					u.local.counted = nil // counted without access: nothing was found
					u.local.openHome()
				}
			}
			if dark != u.sysDark || lang != u.sysLang {
				u.sysDark, u.sysLang = dark, lang
				u.applyPrefs()
			}
		})
	}()
}

// applyPrefs switches to the language and theme in the preferences. Only
// between frames.
func (u *UI) applyPrefs() {
	i18n.Set(i18n.Resolve(u.prefs.Language, u.sysLang))
	u.applyTheme()
}

func (u *UI) applyTheme() {
	u.th.NoBars = u.prefs.HideBars && !u.mobile()
	u.th.Apply(u.dark())
	u.appliedLang, u.appliedDark = i18n.Lang(), u.dark()
}

// savePrefs stores the preferences and switches language and theme at the
// start of the next frame. Switching in the middle of a frame left the rest
// of that frame drawn in the old direction (gtx.Locale is set once per
// frame), and nothing redrew it until the next input.
func (u *UI) savePrefs() {
	if p, err := store.SavePrefs(u.plat.DataDir, u.savedPrefs, u.prefs); err == nil {
		u.prefs, u.savedPrefs = p, p
	}
	u.post(u.applyPrefs)
}

// post schedules f on the UI goroutine and wakes the window.
func (u *UI) post(f func()) {
	u.postMu.Lock()
	u.posts = append(u.posts, f)
	u.postMu.Unlock()
	u.plat.Invalidate()
}

func (u *UI) drain() {
	u.postMu.Lock()
	fs := u.posts
	u.posts = nil
	u.postMu.Unlock()
	for _, f := range fs {
		f()
	}
	u.flushSave()
}

// save persists the vault at the start of the next frame. Saving also takes
// over what other windows changed (see store.Vault), and replacing the lists
// in u.data while a frame is being laid out from them is not safe.
func (u *UI) save() {
	if u.vault == nil || u.saveDue {
		return
	}
	u.saveDue = true
	u.plat.Invalidate()
}

// flushSave does the save that is due, reporting failures.
func (u *UI) flushSave() {
	if !u.saveDue {
		return
	}
	u.saveDue = false
	if u.vault == nil {
		return
	}
	err := u.vault.Save()
	if u.storeGone(err) {
		return
	}
	u.dataChanged()
	if err == nil && u.data.SyncPending() {
		u.syncSoon()
	}
	if err != nil {
		msg := errText(err)
		switch err {
		case store.ErrNewerVault:
			msg = i18n.T("lock.newer")
		case store.ErrBusy:
			msg = i18n.T("err.busy")
		}
		u.toastErr(i18n.F("err.save", msg))
	}
}

// unlocked is called once the vault is open.
func (u *UI) unlocked(v *store.Vault) {
	first := u.vault == nil
	u.vault, u.data, u.locked = v, v.Data, false
	u.lastActivity = time.Now()
	u.queue.SetParallel(u.data.Settings.Parallel)
	u.hiddenShown = u.data.Settings.ShowHidden
	if first {
		u.local = newBrowser(u, sftpx.Local{}, nil)
		u.local.openHome()
		u.page = PageHome
	}
	u.retryDropped()
	if first {
		u.resumeOpen()
	}
	u.showUpdateToast()
	u.nextAsk()
	u.adoptOpened()
	u.offerBio()
	u.remindPro()
}

// lock hides everything behind the master password. Connections stay up.
func (u *UI) lock() {
	if u.vault == nil {
		return
	}
	u.locked = true
	if u.rootAsk != nil {
		u.rootAsk()
	}
	if u.keyAsk != nil && u.modal == Modal(u.keyAsk) { // unlocked shows it again
		u.keyWait = append([]func(){u.keyShow}, u.keyWait...)
	}
	u.modal, u.over = nil, nil
	u.lockScr.reset()
}

// --- navigation -------------------------------------------------------------

func (u *UI) navigate(p Page) {
	if p == u.page || u.keepEditor(func() { u.navigate(p) }) {
		return
	}
	u.back = append(u.back, u.page)
	if len(u.back) > 32 {
		u.back = u.back[1:]
	}
	u.page = p
}

// navigateRoot switches top-level destination and clears history.
func (u *UI) navigateRoot(p Page) {
	if u.keepEditor(func() { u.navigateRoot(p) }) {
		return
	}
	u.back = u.back[:0]
	u.page = p
}

// keepEditor asks before leaving the text editor or the server form with unsaved
// changes, and reports that it did. leave runs once they are saved, or given up.
func (u *UI) keepEditor(leave func()) bool {
	es, form := &u.editorScr, &u.hostEdit
	inForm := u.page == PageHostEdit && form.form() != form.was
	if u.locked || !inForm && (u.page != PageEditor || !es.dirty()) {
		return false
	}
	then := func(do func()) func(*Dialog) bool {
		return func(*Dialog) bool {
			u.modal = nil // first, so that do can open another dialog
			do()
			return true
		}
	}
	u.openModal(&Dialog{Title: i18n.T("edit.unsaved"), Message: i18n.T("edit.unsavedmsg"), Buttons: []DialogBtn{
		{Label: i18n.T("action.cancel"), Kind: btnText},
		{Label: i18n.T("edit.discardok"), Kind: btnDangerText, Action: then(func() {
			if inForm {
				form.was = form.form()
			} else {
				es.orig = es.ed.Text()
			}
			leave()
		})},
		{Label: i18n.T("action.save"), Kind: btnFilled, Action: then(func() {
			if !inForm {
				es.saveThen(u, leave)
			} else if h, ok := form.store(u); ok {
				u.toastMsg(i18n.F("host.saved", h.Title()))
				leave()
			}
		})},
	}})
	return true
}

func (u *UI) goBack() bool {
	if u.over != nil {
		u.over = nil
		return true
	}
	if u.modal != nil {
		u.closeModal()
		return true
	}
	if u.keepEditor(func() { u.goBack() }) {
		return true
	}
	if u.clearSelection() {
		return true
	}
	if u.page == PageFiles && u.class != expanded && u.active != nil && u.active.Remote != nil && u.phonePane().goBack() {
		return true
	}
	if sc := u.severalNow(); sc != nil && sc.leaveResults() {
		return true
	}
	if u.page == PageTransfers && u.xferScr.back(u) || u.page == PageGateways && u.gwScr.choose(u) {
		return true
	}
	if n := len(u.back); n > 0 {
		u.page = u.back[n-1]
		u.back = u.back[:n-1]
		return true
	}
	if u.page != PageHome {
		u.page = PageHome
		return true
	}
	return false
}

// clearSelection deselects the files or servers on screen, if any.
func (u *UI) clearSelection() bool {
	if u.locked {
		return false
	}
	if u.selectingHosts() {
		u.hostSel.clear()
		return true
	}
	if u.page != PageFiles {
		return false
	}
	any := false
	for _, b := range u.browsers() {
		if (b.sess == nil || b.sess == u.active) && b.selecting() {
			b.selected, any = map[string]bool{}, true
		}
	}
	return any
}

// --- toasts -----------------------------------------------------------------

type toastState struct {
	msg   string
	err   bool
	until time.Time
}

func (u *UI) toastMsg(msg string) {
	u.toast = toastState{msg: msg, until: time.Now().Add(3 * time.Second)}
	u.plat.Invalidate()
}

func (u *UI) toastErr(msg string) {
	u.toast = toastState{msg: msg, err: true, until: time.Now().Add(5 * time.Second)}
	u.plat.Invalidate()
}

// --- frame ------------------------------------------------------------------

// Layout draws one frame.
func (u *UI) Layout(gtx C) D {
	u.now = gtx.Now
	if u.now.IsZero() {
		u.now = time.Now()
	}
	wasIdle := u.idle()
	u.lastFrame.Store(time.Now().UnixNano())
	u.drain()
	u.syncTick()
	u.noteUse()
	if wasIdle {
		// Back after an idle spell (often from the background): reconnect
		// what was closed meanwhile, and check every other connection now
		// rather than at its next, slower keepalive.
		u.unpark()
		if !u.locked {
			u.retryDropped()
		}
		u.syncSoon()
		u.remindPro()
		for _, s := range u.sessions {
			if s.connected() {
				s.Conn.Poke()
			}
		}
	}
	if u.appliedLang != i18n.Lang() || u.appliedDark != u.dark() {
		u.applyTheme()
	}
	if u.th.RTL {
		gtx.Locale = rtlLocale
	} else {
		gtx.Locale = ltrLocale
	}
	w := float32(gtx.Constraints.Max.X) / gtx.Metric.PxPerDp
	switch {
	case w < 600:
		u.class = compact
	case w < 1100:
		u.class = medium
	default:
		u.class = expanded
	}
	window := gtx
	u.title.h = u.titleHeight(gtx)
	gtx.Constraints.Max.Y = max(0, gtx.Constraints.Max.Y-u.title.h)
	gtx.Constraints.Min.Y = min(gtx.Constraints.Min.Y, gtx.Constraints.Max.Y)
	u.size = gtx.Constraints.Max

	// Clicks are handled while laying out, so a click can change the page or
	// close a modal after parts of this frame were drawn with the old state.
	// Ask for one more frame then; otherwise the stale frame stays on screen
	// until the next input event (seen on Android after picking a menu item).
	page0, modal0, back0 := u.page, u.modal, len(u.back)
	active0, term0 := u.active, u.frontTerm()
	u.drawing = u.drawing[:0]
	defer func() {
		shown := append([]*term.Terminal(nil), u.drawing...)
		u.shownTerms.Store(&shown)
		u.snapshotPark()
		if u.page != page0 || u.modal != modal0 || len(u.back) != back0 ||
			u.active != active0 || u.frontTerm() != term0 {
			gtx.Execute(op.InvalidateCmd{})
		}
	}()

	u.watchInput(gtx)
	u.keepPaneFocus(gtx)
	u.typeOn(gtx)
	u.resumeShown()
	u.th.tipFrame()
	u.handleGlobalKeys(gtx)
	u.leaveSearch()
	if u.class == expanded && u.active == nil && (u.page == PageFiles || u.page == PageTerminal) {
		u.page = PageHome // the last server was closed
	}
	if u.pendingCopy != "" {
		u.copyText(gtx, u.pendingCopy)
		u.pendingCopy = ""
	}
	if u.pendingPaste != nil {
		u.pendingPaste.RequestPaste(gtx)
		u.pendingPaste = nil
	}
	page := op.Offset(image.Pt(0, u.title.h)).Push(gtx.Ops)
	fill(gtx, image.Rectangle{Max: gtx.Constraints.Max}, u.th.P.Bg)

	if u.locked {
		u.lockScr.Layout(gtx, u)
	} else {
		u.layoutShell(gtx)
	}
	if u.modal != nil {
		u.layoutModal(gtx)
	}
	u.layoutOver(gtx)
	u.layoutToast(gtx)
	page.Pop()
	if u.title.h > 0 {
		u.layoutTitle(window)
	}
	u.trackActivity(window)
	u.windowEdge(window)
	return D{Size: window.Constraints.Max}
}

func (u *UI) handleGlobalKeys(gtx C) {
	filters := []event.Filter{
		key.Filter{Name: key.NameBack},
		key.Filter{Name: "L", Required: key.ModShortcut | key.ModShift},
	}
	// Esc and Ctrl+L belong to the program in a focused terminal (vim, clearing the screen).
	if t := u.frontTerm(); t == nil || !t.Focused() || u.modal != nil || u.locked {
		filters = append(filters, key.Filter{Name: key.NameEscape}, key.Filter{Name: "L", Required: key.ModShortcut})
	}
	if !u.locked && u.modal == nil && u.over == nil && u.class == expanded && (u.page == PageHome || u.page == PageFiles) {
		if t := u.frontTerm(); t == nil || !t.Focused() {
			filters = append(filters, key.Filter{Name: "F", Required: key.ModShortcut})
		}
	}
	if !u.locked {
		filters = append(filters, key.Filter{Name: "K", Required: key.ModShortcut | key.ModShift}, key.Filter{Name: "B", Required: key.ModShortcut | key.ModShift})
		if u.modal == nil && len(u.sessions) > 1 {
			filters = append(filters, key.Filter{Name: key.NameTab, Required: key.ModCtrl, Optional: key.ModShift})
		}
		if u.tabs.cycle != nil {
			filters = append(filters, key.Filter{Name: key.NameCtrl, Optional: key.ModCtrl | key.ModShift})
		}
	}
	// Enter in a dialog without text fields presses its main (last) button. Only asked for while
	// such a dialog is open: Gio would otherwise give Enter to this filter before a focused field.
	// Not for dialogs that must be answered deliberately (trusting a host key).
	d, _ := u.modal.(*Dialog)
	if d != nil && !d.NoDismiss && !d.NoEnter && len(d.Fields) == 0 && len(d.Buttons) > 0 {
		filters = append(filters, key.Filter{Name: key.NameReturn}, key.Filter{Name: key.NameEnter})
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		e, ok := ev.(key.Event)
		if ok && e.Name == key.NameCtrl && e.State == key.Release {
			u.tabs.cycle = nil // this is the one
			u.noteUse()
		}
		if !ok || e.State != key.Press {
			continue
		}
		switch e.Name {
		case key.NameTab:
			by := 1
			if e.Modifiers.Contain(key.ModShift) {
				by = -1
			}
			u.cycleServers(by)
		case "K":
			if _, open := u.modal.(*switcher); open {
				u.modal = nil
			} else if u.modal == nil {
				u.openSwitcher(swAll)
			}
		case "B":
			if !u.mobile() {
				u.toggleRail()
			}
		case key.NameBack, key.NameEscape:
			if u.over == nil && u.modal == nil && (u.termScr.closeFind() || u.page == PageEditor && u.editorScr.closeFind() || u.cancelPathEdit() || u.closeSearch(gtx)) {
				continue
			}
			if u.drag.on {
				u.drag.stop()
				continue
			}
			// On the desktop Esc closes things; only the forms with a back arrow are left with it.
			if e.Name == key.NameEscape && u.class == expanded && u.over == nil && u.modal == nil &&
				u.page != PageEditor && u.page != PageHostEdit {
				u.clearSelection()
				continue
			}
			u.goBack()
		case key.NameReturn, key.NameEnter:
			if d != nil && u.modal == Modal(d) {
				d.press(u, len(d.Buttons)-1)
			}
		case "F":
			u.openSearch()
		case "L":
			if e.Modifiers.Contain(key.ModShift) {
				u.lock()
			} else if b := u.currentBrowser(); b != nil && u.page == PageFiles && !u.locked && u.modal == nil {
				b.editPath()
			}
		}
	}
}

// trackActivity runs the auto-lock timer.
func (u *UI) trackActivity(gtx C) {
	u.watchArea(gtx)
	if u.locked || u.data == nil || u.data.Settings.AutoLockMin <= 0 {
		return
	}
	deadline := u.lastActivity.Add(time.Duration(u.data.Settings.AutoLockMin) * time.Minute)
	if u.now.After(deadline) {
		u.lock()
		u.lockScr.autoBio = true
		return
	}
	gtx.Execute(op.InvalidateCmd{At: deadline})
}

// Activity resets the auto-lock timer (called on key input by main).
func (u *UI) Activity() {
	u.lastActivity = time.Now()
	u.noteSoon()
}

// Shutdown closes sessions and tunnels.
func (u *UI) Shutdown() {
	u.noteOpen()
	u.resume.done = true
	u.flushSave()
	defer u.resume.release()
	if u.stopStore != nil {
		close(u.stopStore)
		u.stopStore = nil
	}
	if u.upd.stop != nil {
		u.upd.stop()
	}
	if u.park.stop != nil {
		close(u.park.stop)
		u.park.stop = nil
	}
	u.disconnectAll()
}

// disconnectAll closes every connection and the files opened from them.
func (u *UI) disconnectAll() {
	if u.mobile() {
		u.leaveOpened() // the other app may still have them (openkeep.go)
	} else {
		u.clearOpened()
	}
	for id := range u.tunnels {
		u.stopTunnel(id)
	}
	// close removes the session from u.sessions in place, so walk a copy.
	for _, s := range append([]*Session(nil), u.sessions...) {
		s.close()
	}
	u.sessions, u.active = nil, nil
}

// termChanged is a terminal's redraw request. Output from a terminal that
// is not on screen (another tab or session, the app in the background) does
// not redraw the window; it shows when that terminal is drawn next. An exit
// always redraws, since tab bars show it.
func (u *UI) termChanged(t *term.Terminal) {
	if !t.Alive() {
		u.plat.Invalidate()
		return
	}
	if p := u.shownTerms.Load(); p != nil {
		for _, s := range *p {
			if s == t {
				u.plat.Invalidate()
				return
			}
		}
	}
}

// idleAfter is how long without frames counts as nobody looking.
const idleAfter = time.Minute

// idle reports that no frame was drawn for idleAfter. Safe from any goroutine.
func (u *UI) idle() bool {
	last := u.lastFrame.Load()
	return last != 0 && time.Since(time.Unix(0, last)) > idleAfter
}

func (u *UI) mobile() bool {
	return u.plat.Mobile || runtime.GOOS == "android" || runtime.GOOS == "ios"
}

// recordTransfer stores a finished transfer in the history.
func (u *UI) recordTransfer(v sftpx.JobView) {
	if u.data == nil {
		return
	}
	if v.State == sftpx.Done && v.Skipped > 0 {
		key := "xfer.skipped"
		if v.Op == sftpx.OpMove {
			key = "xfer.kept"
		}
		u.info(v.Name, i18n.F(key, v.Skipped))
	}
	if v.State == sftpx.Done {
		u.batchDone(v.ID)
	}
	if v.Host == "" { // within one machine: not a transfer
		if v.State == sftpx.Failed {
			u.toastErr(i18n.F("xfer.failed", v.Name, errText(v.Err)))
		}
		return
	}
	r := store.TransferRecord{Name: v.Name, HostName: v.Host, Remote: v.Remote, Size: v.Total, Upload: v.Upload,
		OK: v.State == sftpx.Done, Time: v.Finished}
	if v.Err != nil {
		r.Error = v.Err.Error()
	}
	u.data.AddTransfer(r)
	u.save()
	if v.State == sftpx.Failed {
		u.toastErr(i18n.F("xfer.failed", v.Name, errText(v.Err)))
	}
	// Refresh listings that may show the new file.
	for _, s := range u.sessions {
		if s.Remote != nil && v.Upload && s.Remote.hostName() == v.Host {
			s.Remote.refreshIn(path.Dir(v.Remote))
		}
	}
	if !v.Upload && u.local != nil {
		u.local.refreshSoon()
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	if atGate(err) {
		return friendlyErr(err)
	}
	// The usual reasons, in the user's language.
	for _, r := range []struct {
		err error
		key string
	}{
		{fs.ErrNotExist, "err.notexist"}, {fs.ErrPermission, "err.permission"}, {fs.ErrExist, "err.exists"},
		{sftpx.ErrInside, "err.inside"}, {sftpx.ErrSame, "err.same"}, {sftpx.ErrOtherKind, "err.otherkind"}, {sftpx.ErrSpecial, "err.special"},
		{sftpx.ErrBadName, "err.badlocal"},
		{syscall.ENOSPC, "err.nospace"}, {ErrNoApp, "err.noapp"}, {sftp.ErrSSHFxConnectionLost, "err.lost"},
	} {
		if errors.Is(err, r.err) {
			return i18n.T(r.key)
		}
	}
	if st := (*sftp.StatusError)(nil); errors.As(err, &st) && st.FxCode() == sftp.ErrSSHFxFailure {
		return i18n.T("err.failure")
	}
	s := err.Error()
	if k := netErrKey(err, s); k != "" {
		return i18n.T(k)
	}
	// Trim noisy wrapping from ssh/sftp.
	s = strings.TrimPrefix(s, "ssh: ")
	if len(s) > 160 {
		s = s[:160] + "…"
	}
	return s
}

// netErrKey names the message for a network error. Windows has its own wording
// and its own error numbers, so the text is what there is to go by.
func netErrKey(err error, msg string) string {
	for _, r := range []struct{ text, key string }{
		{"connection refused", "err.refused"}, {"actively refused", "err.refused"},
		{"i/o timeout", "err.timeout"}, {"deadline exceeded", "err.timeout"},
		{"connection timed out", "err.timeout"}, {"did not properly respond", "err.timeout"},
		{"network is unreachable", "err.unreachable"}, {"no route to host", "err.unreachable"}, {"host is down", "err.unreachable"},
		{"unreachable network", "err.unreachable"}, {"unreachable host", "err.unreachable"},
		{"address already in use", "err.portused"}, {"Only one usage of each socket address", "err.portused"},
		{"connection reset by peer", "err.lost"}, {"broken pipe", "err.lost"}, {"forcibly closed", "err.lost"},
		{"handshake failed: EOF", "err.closed"}, {"no such host", "err.nohost"},
	} {
		if strings.Contains(msg, r.text) {
			return r.key
		}
	}
	if dns := (*net.DNSError)(nil); errors.As(err, &dns) {
		return "err.nohost"
	}
	return ""
}

// widgetClicks is a growable slice of clickables for dynamic lists.
type widgetClicks []*widget.Clickable

func (w *widgetClicks) at(i int) *widget.Clickable {
	for len(*w) <= i {
		*w = append(*w, new(widget.Clickable))
	}
	return (*w)[i]
}

func sprintf(format string, a ...any) string { return fmt.Sprintf(format, a...) }
