package ui

import (
	"os"
	"path/filepath"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/pointer"
)

// TestResultsBack: back leads from the results to what was chosen, which has the
// way to the results, and only then to Home. On phones too.
func TestResultsBack(t *testing.T) {
	for _, mobile := range []bool{false, true} {
		e, hosts, _, wait := severalEnv(t, mobile, 1)
		w, h := 1280, 800
		if mobile {
			w, h = 360, 740
			e.u.plat.ProState = func() ProState { return ProState{Bought: true} }
		}
		u, sc := e.u, &e.u.runScr
		u.data.Hosts = hosts
		u.navigateRoot(PageHome)
		u.openSeveral(false, hosts)
		e.frame(w, h)
		sc.first.Value = false
		sc.cmd.Editor.SetText("echo one")
		e.frame(w, h)
		sc.goBtn.Click()
		wait("the end", func() bool { return sc.run != nil && sc.run.ended })
		f := sc.run
		e.frame(w, h)
		u.goBack()
		e.frame(w, h)
		if u.page != PageRunMany || !sc.aside || sc.cmd.Text() != "echo one" || len(sc.pick.picked) != 2 {
			t.Fatal("not back to the command")
		}
		sc.linkBtn.Click()
		e.frame(w, h)
		if sc.aside || sc.run != f {
			t.Fatal("no way to the results")
		}
		u.goBack()
		u.goBack()
		e.frame(w, h)
		if u.page != PageHome {
			t.Fatal("not Home")
		}
		// Later the results are still a click away, until the next command.
		u.navigateRoot(PageRunMany)
		e.frame(w, h)
		if !sc.aside || sc.run != f {
			t.Fatal("the results are gone")
		}
		sc.goBtn.Click()
		wait("another one", func() bool { return sc.run != f && sc.run.ended })
		if sc.aside {
			t.Fatal("not shown")
		}
	}
}

// TestResultsFold: of several groups only those with a failure are open, and the
// buttons on a group's row don't fold it.
func TestResultsFold(t *testing.T) {
	e, hosts, _, wait := severalEnv(t, false, 1)
	u, sc := e.u, &e.u.runScr
	u.data.Hosts = hosts
	mark := filepath.Join(t.TempDir(), "mark")
	u.openSeveral(false, hosts)
	e.frame(1280, 800)
	sc.first.Value = false
	sc.cmd.Editor.SetText("echo one")
	addWork(e, sc, "echo two; test -e "+mark, hosts...)
	sc.goBtn.Click()
	e.frame(1280, 800)
	u.modal.(*Dialog).press(u, 1)
	wait("the end", func() bool { return sc.run != nil && sc.run.ended })
	e.frame(1280, 800)
	good, bad := sc.run.parts[0], sc.run.parts[1]
	if sc.partShown(good) || !sc.partShown(bad) {
		t.Fatal("the wrong ones are open")
	}
	for _, open := range []bool{false, true} {
		sc.foldAll.Click()
		e.frame(1280, 800)
		if sc.partShown(good) != open || sc.partShown(bad) != open {
			t.Fatal("all", open)
		}
	}
	good.fold.click.Click()
	bad.rows[0].fold.click.Click()
	e.frame(1280, 800)
	if sc.partShown(good) || !sc.partShown(bad) || sc.rowOpen(bad.rows[0]) || !sc.rowOpen(bad.rows[1]) {
		t.Fatal("one by one")
	}
	sc.view.chips[resultsDone].Click()
	e.frame(1280, 800)
	if !sc.partShown(good) {
		t.Fatal("hidden though it was looked for")
	}
	sc.view.chips[resultsAll].Click()
	e.frame(1280, 800)

	if err := os.WriteFile(mark, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	folds, tried := 0, false // from below "Clear all"
	for y := float32(200); y < 700 && !tried; y += 12 {
		for x := float32(700); x < 1050 && !tried; x += 20 {
			bad.fold, good.fold = folding{}, folding{}
			at := f32.Pt(x, y)
			e.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at},
				pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: at})
			e.frame(1280, 800)
			tried = !sc.run.ended
			if tried && bad.fold.set {
				t.Fatal("folded by its button")
			}
			if bad.fold.set {
				folds++
			}
			sc.view.filter = resultsAll
			e.frame(1280, 800)
		}
	}
	if !tried || folds == 0 {
		t.Fatal("not found", tried, folds)
	}
	wait("again", func() bool { return sc.run.ended })
	if states(sc.run) != "dddd" {
		t.Fatal(states(sc.run))
	}
}

// TestClearAll: what was chosen and how it ended are gone, and with them the
// copies of a phone's files; the history isn't.
func TestClearAll(t *testing.T) {
	e, hosts, _, wait := severalEnv(t, false, 1)
	u, sc := e.u, &e.u.runScr
	u.data.Hosts = hosts
	u.openSeveral(false, hosts)
	e.frame(1280, 800)
	sc.first.Value = false
	sc.cmd.Editor.SetText("sleep 0.3")
	addWork(e, sc, "echo two", hosts...)
	run := func() {
		t.Helper()
		was := sc.run
		sc.goBtn.Click()
		e.frame(1280, 800)
		if d, ok := u.modal.(*Dialog); ok {
			d.press(u, 1)
		}
		wait("the start", func() bool { return sc.run != was && sc.run != nil })
	}
	run()
	sc.wipe.Click()
	e.frame(1280, 800)
	if sc.run == nil {
		t.Fatal("cleared while it runs")
	}
	wait("the end", func() bool { return sc.run.ended })
	cleared := func() {
		t.Helper()
		sc.wipe.Click()
		e.frame(1280, 800)
		if sc.run != nil || sc.aside || len(sc.groups) != 1 || sc.cmd.Text() != "" || len(sc.pick.picked) != 0 || u.page != PageRunMany {
			t.Fatal("not cleared")
		}
	}
	cleared()
	// From the page too, and with a single one.
	sc.cmd.Editor.SetText("true")
	sc.pick.sel[hosts[0].ID], sc.pick.dirty = true, true
	e.frame(1280, 800)
	run()
	wait("the end", func() bool { return sc.run.ended })
	e.frame(1280, 800)
	u.goBack()
	e.frame(1280, 800)
	if !sc.aside {
		t.Fatal("not aside")
	}
	cleared()

	up := &u.sendScr
	u.openSeveral(true, hosts[:1])
	e.frame(1280, 800)
	dir := t.TempDir()
	up.picked = filepath.Join(dir, "copies")
	os.Mkdir(up.picked, 0o700)
	os.WriteFile(filepath.Join(up.picked, "0"), []byte("x"), 0o600)
	up.files = []pickedFile{{name: "a", path: filepath.Join(up.picked, "0"), size: 1}}
	up.dir.Editor.SetText(dir)
	e.frame(1280, 800)
	before := len(u.data.Transfers)
	up.goBtn.Click()
	wait("the upload", func() bool { return up.run != nil && up.run.ended })
	copies := up.picked
	up.wipe.Click()
	e.frame(1280, 800)
	if _, err := os.Stat(copies); err == nil || up.run != nil || up.dir.Text() != "" || len(u.data.Transfers) != before+1 {
		t.Fatal("upload", err, len(u.data.Transfers))
	}
	if _, err := os.Stat(filepath.Join(dir, "a")); err != nil {
		t.Fatal(err)
	}
}
