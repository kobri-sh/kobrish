package ui

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/unit"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sftpx"
)

// TestStatsCard: one line at first; a click opens the large card, which stays
// open for the next server, and another closes it. The same on every device.
func TestStatsCard(t *testing.T) {
	for _, mobile := range []bool{false, true} {
		e, _, s, wait := criticalEnv(t, mobile)
		u, w, h := e.u, 1280, 800
		if mobile {
			w, h = 360, 740
		}
		wait("stats", func() bool { return s.Stats.Valid })
		if u.data.Settings.StatsOpen {
			t.Fatal("open from the start")
		}
		height := func() int { // of the files' part; the first row moves down when the card opens
			e.frame(w, h)
			e.frame(w, h)
			return s.Remote.list.Position.Count
		}
		before := height()
		u.files.stats.Click()
		if after := height(); !u.data.Settings.StatsOpen || after >= before {
			t.Errorf("mobile %v: open %v, %d rows before and %d after", mobile, u.data.Settings.StatsOpen, before, after)
		}
		// In a low window there is only the line, and nothing to click.
		if mobile {
			e.frame(740, 360)
		} else {
			e.frame(1280, 500)
		}
		u.files.stats.Click()
		if height() != before || u.data.Settings.StatsOpen {
			t.Errorf("mobile %v: the second click didn't close it", mobile)
		}
	}
}

// TestBatchDone: "Downloading" gives way to "Downloaded" once the last one is there.
func TestBatchDone(t *testing.T) {
	p := newPasteEnv(t)
	u := p.u
	n := func(k int) string { return i18n.Plural("xfer.items", k) }
	u.announce(false, "/tmp/x", []int{101, 102, 103})
	if u.toast.msg != i18n.F("xfer.queued.down", n(3), i18n.Keep("/tmp/x")) {
		t.Fatalf("start: %q", u.toast.msg)
	}

	root, dir := t.TempDir(), t.TempDir()
	put(t, root+"/a.txt", "a")
	put(t, root+"/b.txt", "b")
	b := p.s.Remote
	b.open(root)
	p.wait("the folder", func() bool { return !b.loading && len(b.view) == 2 })
	u.data.Settings.DownloadAuto, u.data.Settings.DownloadDir = true, dir
	b.selectAll()
	b.download(b.selection())
	p.wait("both", func() bool { return u.toast.msg == i18n.F("xfer.done.down", n(2), i18n.Keep(dir)) })
	if get(filepath.Join(dir, "a.txt")) != "a" || get(filepath.Join(dir, "b.txt")) != "b" {
		t.Error("said to be done before it was")
	}
	if len(u.batches) != 1 { // the invented one
		t.Errorf("%d batches kept", len(u.batches))
	}

	// Several: nothing is said until the last. One that failed keeps its own message.
	u.batches = nil
	stop := make(chan struct{})
	slow := u.queue.Add("slow", "", "", true, waitJob(stop, nil))
	bad := u.queue.Add("bad", "h", "/bad", true, waitJob(nil, os.ErrPermission))
	good := u.queue.Add("good", "h", "/good", true, waitJob(nil, nil))
	u.announce(true, "", []int{slow, good})
	start := u.toast.msg
	u.track(true, "", bad)
	p.wait("the short ones", func() bool { k, _ := u.queue.Active(); return k == 1 })
	p.wait("the failure", func() bool { return u.toast.err })
	u.toast.msg = start
	p.frames()
	if u.toast.msg != start {
		t.Fatalf("one of two is still running: %q", u.toast.msg)
	}
	close(stop)
	p.wait("the last", func() bool { return u.toast.msg == i18n.F("xfer.done.up", n(2)) })
}

// TestStatsShots renders what this file is about (FEATURE_SHOTS=dir).
func TestStatsShots(t *testing.T) {
	out := os.Getenv("FEATURE_SHOTS")
	if out == "" {
		t.Skip("set FEATURE_SHOTS=dir")
	}
	for _, mobile := range []bool{false, true} {
		for _, lang := range []string{"en", "ar"} {
			e, _, s, wait := criticalEnv(t, mobile)
			u, w, h, tag := e.u, 1280, 800, "st-desktop-"+lang+"-"
			if mobile {
				w, h, tag = 360, 740, "st-phone-"+lang+"-"
				e.scale = 2
			}
			e.out = out
			u.prefs.Language = lang
			if lang == "ar" {
				u.prefs.Theme = "dark"
			}
			host, _ := u.data.Host("h1")
			host.Critical = false
			u.data.PutHost(host)
			u.applyPrefs()
			wait("stats", func() bool { return s.Stats.Valid && s.Stats.CPUPercent >= 0 })
			e.shoot(tag+"closed", w, h)
			u.data.Settings.StatsOpen = true
			e.shoot(tag+"open", w, h)
			u.data.Settings.StatsOpen = false
			b := s.Remote
			var files []sftpx.Entry
			for _, x := range b.view {
				if !x.IsDir {
					files = append(files, x)
				}
			}
			if len(files) == 0 {
				files = b.view[:1]
			}
			b.selectOnly(files[0].Path)
			e.shoot(tag+"select", w, h)
			b.selected = map[string]bool{}
			dir := t.TempDir()
			it := &pasteItem{e: files[0]}
			put(t, dir+"/x", "an older copy")
			it.have, _ = os.Stat(dir + "/x")
			u.askConflicts(b.hostName(), []*pasteItem{it, {e: files[0], have: it.have}}, func() {}, func() {})
			e.shoot(tag+"exists", w, h)
			u.modal = nil
			u.announce(false, "/home/demo/Downloads", []int{u.queue.Add("site.css", "h", "/site.css", false, waitJob(nil, nil))})
			wait("done", func() bool { return len(u.batches) == 0 })
			e.shoot(tag+"done", w, h)
			if !mobile {
				u.toast.msg = ""
				u.queue.ClearFinished()
				u.setPanes(bothPanes, b, u.local)
				e.shoot(tag+"three", w, h)
				u.shell.dockOpen = false
				e.shoot(tag+"strip", w, h)
				u.shell.dockOpen = true
				b.minBtn.Click()
				e.shoot(tag+"local", w, h)
				u.setPanes(bothPanes, b, u.local)
				u.setPanes(maxRemote, b, u.local)
				e.shoot(tag+"max", w, h)
				u.setPanes(bothPanes, b, u.local)
				u.data.Settings.TermDock = "bottom"
				host.Critical = true
				u.data.PutHost(host)
				e.shoot(tag+"bottom", w, h)
				u.data.Settings.TermDock = ""
				e.shoot(tag+"critical", w, 560)
			}
			u.toast.until = time.Time{}
		}
	}
}

// waitJob is a transfer that ends with err once stop is closed.
func waitJob(stop chan struct{}, err error) sftpx.RunFunc {
	return func(ctx context.Context, _ *sftpx.Job) error {
		if stop != nil {
			<-stop
		}
		return err
	}
}

// TestDockSize: beside the files the terminal is as wide as they are, until
// its edge is dragged; a double-click on the edge makes them equal again.
func TestDockSize(t *testing.T) {
	p := newPasteEnv(t)
	u, s := p.u, p.s
	st := &u.data.Settings
	p.wait("a shell", func() bool { return len(s.Terms) == 1 })
	const rail = 93 // with its line
	var at time.Duration
	mouse := func(k pointer.Kind, x float32) {
		b := pointer.ButtonPrimary
		if k == pointer.Release {
			b = 0
		}
		at += 20 * time.Millisecond
		p.router.Queue(pointer.Event{Kind: k, Source: pointer.Mouse, Position: f32.Pt(x, float32(p.h)/2), Buttons: b, Time: at})
		p.frames()
	}
	edge := func() float32 { return rail + float32(u.shell.dockOff) + dockHandle/2 }
	drag := func(by float32) {
		at += time.Second
		x := edge()
		mouse(pointer.Move, x)
		mouse(pointer.Press, x)
		mouse(pointer.Move, x+by/2)
		mouse(pointer.Move, x+by)
		mouse(pointer.Release, x+by)
	}
	equal := edge()
	if term, files := float32(p.w)-equal-3-dockGap, equal-3-rail-2*dockGap-12-40; term-files > 2 || files-term > 2 {
		t.Fatalf("the terminal has %v, the files %v", term, files)
	}
	drag(-80)
	if d := equal - edge(); d < 75 || d > 85 || st.TermDockWidth == 0 {
		t.Fatalf("dragged by 80, moved %v", d)
	}
	u.termScr.dockHide.Click()
	p.frames()
	u.shell.dockStrip.Click()
	p.frames()
	if d := equal - edge(); d < 75 || d > 85 {
		t.Errorf("minimized and back: moved %v", d)
	}

	// At the bottom of a low window the files keep some rows.
	gtx := layout.Context{Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	if d := u.dockSize(gtx, 436, true); 436-d < minPaneH {
		t.Errorf("a terminal %d high leaves %d for the files", d, 436-d)
	}
	if d := u.dockSize(gtx, 900, true); d != dockDefH {
		t.Errorf("with room it is %d high", d)
	}

	// Both panes leave less room, and one click changes nothing.
	at += time.Second
	x, w := edge(), st.TermDockWidth
	mouse(pointer.Move, x)
	mouse(pointer.Press, x)
	mouse(pointer.Release, x)
	if st.TermDockWidth != w {
		t.Error("a click changed the size")
	}
	mouse(pointer.Press, x)
	mouse(pointer.Release, x)
	if st.TermDockWidth != 0 || edge() != equal {
		t.Errorf("double-click: %d, edge %v instead of %v", st.TermDockWidth, edge(), equal)
	}
	u.setPanes(bothPanes, s.Remote, u.local)
	p.frames()
	if term, want := float32(p.w)-edge()-3-dockGap, (float32(p.w)-rail-18)/3-dockGap; term-want > 2 || want-term > 2 {
		t.Errorf("three parts: the terminal has %v, want %v", term, want)
	}
	drag(-2000)
	if left := edge() - 3 - rail; left < 2*minPaneW {
		t.Errorf("only %v left for two panes", left)
	}
}
