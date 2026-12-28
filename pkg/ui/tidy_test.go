package ui

import (
	"fmt"
	"os"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/pointer"

	"github.com/kobri-sh/kobrish/pkg/store"
)

// TestOneServerTab: a single server has a tab too, and closing the last one
// leaves the "+" to connect with.
func TestOneServerTab(t *testing.T) {
	e, _, s, _ := criticalEnv(t, false)
	u := e.u
	e.frame(1280, 800)
	if len(u.tabs.slots) != 1 || u.tabs.slots[0] != s {
		t.Fatalf("tabs %v", u.tabs.slots)
	}
	s.State = sFailed // nothing to ask about
	s.tabCls.Click()
	e.frame(1280, 800)
	e.frame(1280, 800)
	if len(u.sessions) != 0 {
		t.Fatal("the tab's × didn't close the server")
	}
	u.tabs.add.Click()
	e.frame(1280, 800)
	e.frame(1280, 800)
	if u.modal == nil {
		t.Fatal("+ does nothing without a server")
	}
}

// TestCloseFailed: a server that can't be reached can be closed where it says so.
func TestCloseFailed(t *testing.T) {
	e, _, s, _ := criticalEnv(t, true)
	u, w, h := e.u, 360, 740
	f := fakeSessions(u, 3, sFailed)
	u.switchTo(f[0])
	e.frame(w, h)
	u.files.closeBtn.Click()
	e.frame(w, h)
	e.frame(w, h)
	if len(u.sessions) != 3 || u.hasSession(f[0]) {
		t.Fatal("Close on the files page")
	}
	u.switchTo(s)
	e.frame(w, h)
	f[1].tabCls.Click() // not the open one
	e.frame(w, h)
	e.frame(w, h)
	if u.hasSession(f[1]) || u.active != s {
		t.Fatal("× on the strip")
	}
	u.active, u.page = f[2], PageTerminal
	e.frame(w, h)
	u.termScr.closeBtn.Click()
	e.frame(w, h)
	e.frame(w, h)
	if u.hasSession(f[2]) {
		t.Fatal("Close on the terminal page")
	}
}

func TestHostLabel(t *testing.T) {
	h := store.Host{Addr: "192.0.2.5", Port: 22, User: "root"}
	if l := hostLabel(h); countIn(l, "192.0.2.5") != 1 {
		t.Errorf("said twice: %q", l)
	}
	h.Name = "web"
	if l := hostLabel(h); countIn(l, "web") != 1 || countIn(l, "192.0.2.5") != 1 {
		t.Errorf("%q", l)
	}
}

func countIn(s, sub string) (n int) {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			n++
		}
	}
	return n
}

// TestTidyShots renders what this file is about: FEATURE_SHOTS=dir.
func TestTidyShots(t *testing.T) {
	out := os.Getenv("FEATURE_SHOTS")
	if out == "" {
		t.Skip("set FEATURE_SHOTS=dir")
	}
	for _, mobile := range []bool{false, true} {
		for _, lang := range []string{"en", "ar"} {
			e, _, s, wait := criticalEnv(t, mobile)
			u, w, h, tag := e.u, 1440, 860, "d-"+lang+"-"
			if mobile {
				w, h, tag, e.scale = 360, 780, "p-"+lang+"-", 2
				u.plat.ProState = func() ProState { return ProState{Bought: true} }
			}
			e.out = out
			u.SetWindow(!mobile, false)
			hh, _ := u.data.Host("h1")
			hh.Critical, s.Host.Critical = false, false
			u.data.PutHost(hh)
			u.prefs.Language = lang
			u.applyPrefs()
			if !mobile {
				wait("shell", func() bool { return len(s.Terms) > 0 })
				e.shoot(tag+"one", w, h)
			}
			few := fakeSessions(u, 2, sFailed)
			few[0].State = sConnected
			e.shoot(tag+"few", w, h)
			if !mobile {
				x := func(v float32) float32 {
					if lang == "ar" {
						return float32(w) - v
					}
					return v
				}
				for i, ev := range []pointer.Event{{Kind: pointer.Press, Position: f32.Pt(x(60), 25)}, {Kind: pointer.Move, Position: f32.Pt(x(100), 25)}, {Kind: pointer.Move, Position: f32.Pt(x(250), 27)}, {Kind: pointer.Release, Position: f32.Pt(x(60), 25)}} {
					ev.Source = pointer.Mouse
					if ev.Kind != pointer.Release {
						ev.Buttons = pointer.ButtonPrimary
					}
					e.router.Queue(ev)
					e.frame(w, h)
					if i == 2 {
						e.shoot(tag+"drag", w, h)
					}
				}
				e.frame(w, h)
			}
			u.switchTo(few[1])
			few[1].Err = errText(os.ErrDeadlineExceeded)
			e.shoot(tag+"failed", w, h)
			few[0].State = sConnecting
			u.navigate(PageTerminal)
			e.shoot(tag+"term", w, h)
			e.frame(int(float32(w)*e.scale), int(float32(h)*e.scale))
			u.navigateRoot(PageHome)
			e.shoot(tag+"home", w, h)
			work := u.data.AddCategory(map[string]string{"en": "Work", "ar": "العمل"}[lang])
			u.setCategory("h1", work.ID)
			u.setCategory("h2", work.ID)
			e.shoot(tag+"homecat", w, h)
			u.data.DeleteCategory(work.ID)
			u.switchTo(s)
			real := s.Remote.Path
			s.Remote.Path = "/var/www/my-website"
			u.data.Bookmarks = nil
			for _, d := range []string{"/var/www/my-website", "/etc/nginx", "/var/log/nginx"} {
				u.data.ToggleBookmark("h1", d, d)
			}
			e.shoot(tag+"files", w, h)
			u.savedFolders(s.Remote)
			if !mobile { // where the bookmark is
				p := f32.Pt(672, 135)
				if lang == "ar" {
					p.X = float32(w) - p.X
				}
				u.modal.(*Menu).at = &p
			}
			e.shoot(tag+"folders", w, h)
			u.modal = nil
			if mobile {
				u.plat.ProState = func() ProState { return ProState{TrialDays: 30} }
				u.plat.ProTiers = func() []ProTier {
					return []ProTier{{ID: "a", Price: "$2.99"}, {ID: "b", Price: "$4.99"}, {ID: "c", Price: "$9.99"}}
				}
				u.plat.BuyPro = func(string, func(ProResult)) {}
				u.savedFolders(s.Remote)
				e.shoot(tag+"offer", w, h)
				u.modal = nil
				u.plat.ProState = func() ProState { return ProState{Bought: true} }
			}
			s.Remote.Path = real
			u.navigateRoot(PageHome)
			for i := range 6 {
				u.data.PutHost(store.Host{ID: fmt.Sprint("n", i), Name: fmt.Sprintf("node-%02d", i), Addr: fmt.Sprint("10.0.7.", i), Port: 22, User: "deploy", LastUsed: time.Now().Add(-time.Duration(i+1) * time.Hour)})
			}
			e.shoot(tag+"homemany", w, h)
			u.openSwitcher(swAll)
			e.shoot(tag+"search", w, h)
			u.modal = nil
			if !mobile {
				u.switchTo(s)
				e.frame(w, h)
				s.Remote.openFind()
				s.Remote.find.Editor.SetText("a")
				u.title.maximized = true
				e.shoot(tag+"find", w, h)
				u.title.maximized = false
				s.Remote.closeFind()
				e.shoot(tag+"narrow", 900, 640)
				e.shoot(tag+"tiny", 420, 640)
			}
			u.navigateRoot(PageSettings)
			e.frame(int(float32(w)*e.scale), int(float32(h)*e.scale))
			u.setScr.list.Position.First, u.setScr.list.Position.BeforeEnd = 99, true
			e.shoot(tag+"settings", w, h)
			for _, x := range []*Session{few[0], few[1], s} {
				x.close()
			}
			u.navigateRoot(PageFiles)
			e.shoot(tag+"none", w, h)
		}
	}
}

// TestStageShots renders the dialogs around leaving and signing in (STAGE_SHOTS=dir).
func TestStageShots(t *testing.T) {
	out := os.Getenv("STAGE_SHOTS")
	if out == "" {
		t.Skip("set STAGE_SHOTS=dir")
	}
	for _, mobile := range []bool{false, true} {
		for _, lang := range []string{"en", "ar"} {
			e, _, s, _ := criticalEnv(t, mobile)
			u, w, h, tag := e.u, 1280, 800, "d-"+lang+"-"
			if mobile {
				w, h, tag, e.scale = 360, 780, "p-"+lang+"-", 2
				u.plat.ScanQR = func(ScanText, func(string) bool, func(string, error)) {}
			}
			e.out = out
			u.SetWindow(!mobile, false)
			u.prefs.Language = lang
			u.applyPrefs()
			u.navigateRoot(PageHome)
			u.syncSetupDialog(s.Host)
			e.shoot(tag+"join", w, h)
			cfg, err := store.NewSyncConfig("h1", "")
			if err != nil {
				t.Fatal(err)
			}
			u.data.Sync = &cfg
			u.syncCodeDialog()
			e.shoot(tag+"code", w, h)
			if mobile {
				e.shoot(tag+"code-low", 640, 340)
			}
			u.data.Sync = nil
		}
	}
}

// TestSwitchNotTwice: menus list the open servers only where no tabs do.
func TestSwitchNotTwice(t *testing.T) {
	e, _, s, _ := criticalEnv(t, true)
	u := e.u
	icons := func() (n int) {
		for _, it := range u.modal.(*Menu).Items {
			if it.Icon == Icon(icServer) {
				n++
			}
		}
		u.modal = nil
		return n
	}
	fakeSessions(u, 2, sFailed)
	u.serverMenu(s)
	if icons() != 0 {
		t.Error("in the tab's menu")
	}
	for _, c := range []struct{ w, h, want int }{{360, 740, 0}, {740, 360, 3}} { // on its side a phone has no strip
		e.frame(c.w, c.h)
		u.files.sessBtn.Click()
		e.frame(c.w, c.h)
		if n := icons(); n != c.want {
			t.Errorf("%dx%d: %d servers in the menu, want %d", c.w, c.h, n, c.want)
		}
	}
	fakeSessions(u, 9, sFailed)
	u.sessionMenu(false)
	if icons() != 1 {
		t.Error("many servers: the list isn't offered")
	}
}
