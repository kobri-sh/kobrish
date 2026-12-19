package ui

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/update"
	"github.com/kobri-sh/kobrish/pkg/version"
)

// Update notices (desktop only). A background loop asks the release page
// for the latest build once a day; a newer one shows a toast once and a row
// in Settings > About with how to install it. Nothing is downloaded or
// replaced: the user installs the update themselves.

type updateState struct {
	release  *update.Release // newer than this build, or nil
	pending  bool            // toast not shown yet (it waits for unlock)
	checkNow chan struct{}
	stop     context.CancelFunc
}

// firstUpdateDelay is update.FirstDelay; tests shorten it.
var firstUpdateDelay = update.FirstDelay

// startUpdateChecks runs the check loop when the platform has a release URL.
func (u *UI) startUpdateChecks() {
	if u.plat.UpdateURL == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	u.upd.stop = cancel
	u.upd.checkNow = make(chan struct{}, 1)
	u.updateOff.Store(u.prefs.UpdateCheckOff)
	client := &http.Client{Timeout: 20 * time.Second}
	go func() {
		wait := time.NewTimer(firstUpdateDelay)
		defer wait.Stop()
		for {
			manual := false
			select {
			case <-ctx.Done():
				return
			case <-wait.C:
			case <-u.upd.checkNow:
				manual = true
			}
			if manual || !u.updateOff.Load() {
				r, err := update.Latest(ctx, client, u.plat.UpdateURL, version.Version)
				if ctx.Err() != nil {
					return
				}
				u.post(func() { u.gotRelease(r, err, manual) })
			}
			if !wait.Stop() {
				select {
				case <-wait.C:
				default:
				}
			}
			wait.Reset(update.Interval)
		}
	}()
}

// checkForUpdate asks the loop for a check now (Settings > Check now).
func (u *UI) checkForUpdate() {
	if u.upd.checkNow == nil {
		return
	}
	select {
	case u.upd.checkNow <- struct{}{}:
	default:
	}
}

func currentBuild() int {
	b, _ := strconv.Atoi(version.Build)
	return b
}

// gotRelease handles a check result on the UI goroutine.
func (u *UI) gotRelease(r update.Release, err error, manual bool) {
	if err != nil {
		// Offline, rate-limited or no release yet: stay quiet unless the
		// user asked.
		if manual {
			u.toastErr(i18n.T("update.failed"))
		}
		return
	}
	if r.Build <= currentBuild() {
		u.upd.release = nil
		if manual {
			u.toastMsg(i18n.T("update.none"))
		}
		return
	}
	u.upd.release = &r
	if r.Build > u.prefs.UpdateSeenBuild || manual {
		u.upd.pending = true
		u.showUpdateToast()
	}
	u.plat.Invalidate()
}

// showUpdateToast shows the one-time notice, once the vault is unlocked.
func (u *UI) showUpdateToast() {
	if !u.upd.pending || u.locked || u.upd.release == nil {
		return
	}
	u.upd.pending = false
	u.toastMsg(i18n.F("update.toast", u.upd.release.Version))
	if u.prefs.UpdateSeenBuild != u.upd.release.Build {
		u.prefs.UpdateSeenBuild = u.upd.release.Build
		u.savePrefs()
	}
}

// updateDialog says a new version is out and links to its release page,
// where the user downloads it and installs it as before.
func (u *UI) updateDialog(r update.Release) {
	th := u.th
	var link widget.Clickable
	d := &Dialog{Title: i18n.F("update.title", r.Version), Icon: icDownload}
	d.Body = func(gtx C) D {
		if link.Clicked(gtx) && u.plat.OpenURL != nil {
			if err := u.plat.OpenURL(r.URL); err != nil {
				u.toastErr(errText(err))
			}
		}
		// The sentence itself is the link to the release page.
		if u.plat.OpenURL == nil || r.URL == "" {
			return Fill(gtx, func(gtx C) D { return th.Wrap(gtx, 14, i18n.T("update.download"), th.P.TextSec) })
		}
		// No side padding, so the link lines up with the title's start edge.
		return th.Start().Layout(gtx, func(gtx C) D {
			return pressable(gtx, th, &link, 8, func(gtx C) D {
				gtx.Constraints.Min.Y = gtx.Dp(36)
				return layout.W.Layout(gtx, func(gtx C) D {
					return th.Row(gtx, layout.Middle,
						rigid(func(gtx C) D { return drawIcon(gtx, icOpenNew, 20, th.P.Primary) }),
						spacerW(8),
						flexed(1, func(gtx C) D {
							return Fill(gtx, func(gtx C) D { return th.Wrap(gtx, 15, i18n.T("update.download"), th.P.Primary) })
						}),
					)
				})
			})
		})
	}
	d.Buttons = []DialogBtn{{Label: i18n.T("action.close"), Kind: btnText}}
	u.openModal(d)
}
