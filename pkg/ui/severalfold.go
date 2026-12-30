package ui

// The way back from the results of work on several servers, and what of them is shown.

import (
	"image"
	"os"

	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
)

// folding is whether something is shown: as the user likes it (resultsOpen), and
// what failed, then as it was turned.
type folding struct {
	click      widget.Clickable
	set, shown bool
}

func (f *folding) open(first bool) bool {
	if f.set {
		return f.shown
	}
	return first
}

func (f *folding) turn(open bool) { f.set, f.shown = true, open }

// resultsOpen is whether results start unfolded: not until the user shows all of
// them once, and then until all are hidden.
func (u *UI) resultsOpen(send bool) *bool {
	if send {
		return &u.data.Settings.UploadOpen
	}
	return &u.data.Settings.CommandOpen
}

// partOpen: those with a failure are open at first.
func (sc *severalScreen) partOpen(p *fleetPart) bool {
	return p.fold.open(sc.showAll || p.view.n.failed > 0)
}

// rowOpen: why it failed is shown at first.
func (sc *severalScreen) rowOpen(r *fleetRow) bool {
	st, _, _ := r.get()
	return r.fold.open(sc.showAll || st == fleetFailed)
}

// partShown: who looks for something sees all that was found.
func (sc *severalScreen) partShown(p *fleetPart) bool {
	return sc.partOpen(p) || sc.view.filter != resultsAll || sc.view.find.Text() != ""
}

func (sc *severalScreen) allFolded() bool {
	if f := sc.run; len(f.parts) > 1 {
		for _, p := range f.parts {
			if sc.partShown(p) {
				return false
			}
		}
		return true
	}
	for _, r := range sc.run.rows {
		if sc.rowOpen(r) {
			return false
		}
	}
	return true
}

// foldClicks shows or hides all results.
func (sc *severalScreen) foldClicks(gtx C, u *UI) {
	if !sc.foldAll.Clicked(gtx) {
		return
	}
	f, open := sc.run, sc.allFolded()
	if keep := u.resultsOpen(sc.send); *keep != open {
		*keep = open
		u.save()
	}
	sc.showAll = open
	if len(f.parts) > 1 {
		for _, p := range f.parts {
			p.fold.turn(open)
		}
		return
	}
	for _, r := range f.rows {
		r.fold.turn(open)
	}
}

// lastClicked goes back to the results.
func (sc *severalScreen) lastClicked(gtx C) bool {
	if sc.run != nil && sc.aside && sc.linkBtn.Clicked(gtx) {
		sc.aside, sc.resultList = false, widget.List{}
		for _, p := range sc.run.parts { // on phones others may have been chosen meanwhile
			if p.copies && len(p.files) > 0 {
				_, err := os.Stat(p.files[0].path)
				p.gone = err != nil
			}
		}
		return true
	}
	return false
}

// last is the way back to the results, until something new is started.
func (sc *severalScreen) last(u *UI) []layout.Widget {
	if sc.run == nil {
		return nil
	}
	return []layout.Widget{func(gtx C) D {
		th, n := u.th, sc.run.count()
		ic, col, _ := th.fleetLook(fleetDone)
		if n.failed > 0 {
			ic, col, _ = th.fleetLook(fleetFailed)
		}
		name := i18n.T("many.last") + ": " + i18n.Keep(sc.run.parts[0].title())
		if len(sc.run.parts) > 1 {
			name = i18n.T("many.last") + ": " + sc.partsLabel(len(sc.run.parts))
		}
		return foldRow(gtx, th, func(gtx C) D { return drawIcon(gtx, ic, 24, col) }, name, n.String(), "", col, &sc.linkBtn, false, nil)
	}, func(gtx C) D { return sc.wipeRow(gtx, u.th) }}
}

// wipeRow forgets what was chosen and how it ended.
func (sc *severalScreen) wipeRow(gtx C, th *Theme) D {
	return th.Start().Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min = image.Point{}
		return listAction(gtx, th, &sc.wipe, icDelete, i18n.T("many.wipe"))
	})
}
