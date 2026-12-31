package ui

import (
	"os"
	"path/filepath"
	"time"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// Several windows (each its own process) can be open on one data folder. The
// store merges their changes on save; this file makes a window notice what
// the others saved and follow it.

// storeCheckEvery is how often a window looks for changes by other windows.
const storeCheckEvery = time.Second

// startStoreWatcher posts syncStore after the vault or the preferences were
// written, by this window (then syncStore finds nothing new) or another.
func (u *UI) startStoreWatcher() {
	if u.mobile() {
		return // one window only
	}
	stop := make(chan struct{})
	u.stopStore = stop
	last := store.Stamp(u.plat.DataDir)
	dir := u.plat.DataDir
	go func() {
		t := time.NewTicker(storeCheckEvery)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				if s := store.Stamp(dir); s != last {
					last = s
					u.post(u.syncStore)
				}
			}
		}
	}()
}

// syncStore takes over what other windows saved.
func (u *UI) syncStore() {
	u.loadPrefs()
	if u.vault == nil {
		// Another window created the vault, or deleted it.
		if l := &u.lockScr; !l.busy && l.create == store.Exists(u.plat.DataDir) {
			l.create = !l.create
			l.reset()
			if !l.create {
				l.err = i18n.T("lock.exists")
			}
		}
		return
	}
	changed, err := u.vault.Reload()
	if u.storeGone(err) || err != nil {
		return // a save will report it if it lasts
	}
	if changed {
		u.dataChanged()
	}
}

// loadPrefs takes over the preferences in the file; without one (a reset) they
// are the defaults again. Only between frames: it changes language and theme.
func (u *UI) loadPrefs() {
	p := store.LoadPrefs(u.plat.DataDir)
	if p == u.savedPrefs {
		return
	}
	u.prefs, u.savedPrefs = p, p
	u.updateOff.Store(p.UpdateCheckOff)
	u.applyPrefs()
}

// storeGone handles the changes by another window that lock this one
// out, and reports whether err was one of them.
func (u *UI) storeGone(err error) bool {
	switch err {
	case store.ErrPasswordChanged:
		if !u.locked {
			u.lock()
		}
		u.lockScr.err = i18n.T("lock.pwchanged")
	case store.ErrStrengthened:
		if !u.locked {
			u.lock()
		}
		u.lockScr.err = i18n.T("lock.stronger")
	case store.ErrNoVault:
		u.forgetVault()
		u.lockScr.err = i18n.T("lock.removed")
	default:
		return false
	}
	return true
}

// dataChanged adapts what runs to settings and items merged into u.data.
func (u *UI) dataChanged() {
	u.queue.SetParallel(u.data.Settings.Parallel)
	for _, s := range u.sessions {
		s.followHost()
	}
	have := map[string]bool{}
	for _, t := range u.data.Tunnels {
		have[t.ID] = true
	}
	for id := range u.tunnels {
		if !have[id] {
			u.stopTunnel(id) // its row is gone, so nothing else could stop it
		}
	}
	if h := u.data.Settings.ShowHidden; h != u.hiddenShown {
		u.hiddenShown = h
		for _, b := range u.browsers() {
			b.applyView()
		}
	}
}

// browsers are the file lists of this device and of every session.
func (u *UI) browsers() []*Browser {
	var out []*Browser
	if u.local != nil {
		out = append(out, u.local)
	}
	for _, s := range u.sessions {
		if s.Remote != nil {
			out = append(out, s.Remote)
		}
	}
	return out
}

// forgetVault disconnects everything and goes back to the first-run screen,
// after the vault was deleted here or in another window.
func (u *UI) forgetVault() {
	u.resume.release()
	u.disconnectAll()
	u.clearOpened()
	if u.vault != nil {
		u.vault.Close()
	}
	// Empty rather than nil: background work that ends late still reads it.
	u.vault, u.data, u.saveDue = nil, store.NewData(), false
	u.impScr = importScreen{}
	u.sendScr.drop()
	u.runScr.drop()
	u.stopCheck()
	u.gates, u.routes = nil, nil
	u.gwScr = gatewaysScreen{}
	u.back = u.back[:0]
	u.modal, u.over = nil, nil
	u.locked = true
	u.lockScr.create = true
	u.lockScr.reset()
}

// confirmReset asks before resetApp. Wiping everything takes a click; Enter
// alone could be a key pressed too many.
func (u *UI) confirmReset() {
	u.confirm(i18n.T("lock.reset.title"), i18n.T("lock.reset.msg"), i18n.T("lock.reset.ok"), true, u.resetApp)
	u.modal.(*Dialog).NoEnter = true
}

// resetApp deletes everything the app keeps on this device, for every window:
// vault, preferences and the copies of server files open in other apps.
// Downloaded files stay.
func (u *UI) resetApp() {
	u.resume.release() // Windows can't delete a file that is open
	if err := store.Remove(u.plat.DataDir); err != nil {
		u.toastErr(errText(err))
		return
	}
	if u.bio.on {
		u.disableBio()
	}
	u.forgetVault()
	if c := u.plat.CacheDir; c != u.plat.DataDir {
		os.Remove(c) // empty now; its parent only without other windows
		os.Remove(filepath.Dir(c))
	}
	u.post(u.loadPrefs)
}
