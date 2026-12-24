package ui

import (
	"errors"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// Unlocking with the fingerprint, beside the master password. What opens the
// vault (store.Vault.QuickKey) is sealed by the system with a key in its
// secure hardware that works only right after the fingerprint was recognized,
// so the app never decides by itself that it was the owner.

// Biometrics is the system's fingerprint check. Seal and Open show its dialog
// and call done on any goroutine.
type Biometrics struct {
	// Ready reports whether there is a sensor good enough for keys, and a
	// fingerprint enrolled. Called from background goroutines.
	Ready func() bool
	// Seal encrypts secret with a new key; one made before stops working.
	Seal func(secret []byte, text BioText, done func(sealed []byte, err error))
	// Open decrypts what Seal made.
	Open func(sealed []byte, text BioText, done func(secret []byte, err error))
	// Forget deletes the key.
	Forget func()
}

// BioText is what the system's dialog says.
type BioText struct{ Title, Cancel string }

// How a fingerprint check fails, besides errors of the system.
var (
	ErrBioCanceled = errors.New("canceled")
	ErrBioLockout  = errors.New("too many attempts")
	// ErrBioChanged: the phone's fingerprints changed, which ends the key.
	ErrBioChanged = errors.New("the enrolled fingerprints changed")
)

// bioState is the UI's side; it belongs to the frame goroutine.
type bioState struct {
	ready bool // Biometrics.Ready, as of the last look
	on    bool // a sealed key is kept
	busy  bool // the system's dialog is open
}

// checkBio looks whether the fingerprint can be used; the user may have
// enrolled one, or removed them, while the app was in the background.
func (u *UI) checkBio() {
	b := u.plat.Bio
	if b == nil {
		return
	}
	go func() {
		ready := b.Ready()
		u.post(func() { u.bio.ready = ready })
	}()
}

func (u *UI) bioText() BioText {
	return BioText{Title: i18n.T("bio.title"), Cancel: i18n.T("action.cancel")}
}

// enableBio turns fingerprint unlocking on, or renews it for a new password.
func (u *UI) enableBio() {
	if u.bio.busy || u.vault == nil {
		return
	}
	quick := u.vault.QuickKey()
	if quick == nil {
		return
	}
	u.bio.busy = true
	v := u.vault
	u.plat.Bio.Seal(quick, u.bioText(), func(sealed []byte, err error) {
		clear(quick)
		u.post(func() {
			u.bio.busy = false
			if v != u.vault {
				return // reset meanwhile
			}
			if err == nil {
				err = store.SaveSealed(u.plat.DataDir, sealed)
			}
			if err != nil {
				was := u.bio.on
				u.disableBio() // the key made before is gone
				switch {
				case err == ErrBioLockout:
					u.toastErr(i18n.T("bio.lockout.short"))
				case err != ErrBioCanceled:
					u.toastErr(i18n.T("bio.notset"))
				case was: // renewing it for a new password
					u.toastMsg(i18n.T("bio.off"))
				}
				return
			}
			u.bio.on = true
			u.toastMsg(i18n.T("bio.enabled"))
		})
	})
}

// offerBio asks once, after the master password was made (or, for those who
// had one before this was there, entered), whether to use the fingerprint from
// now on. Settings has the switch for later.
func (u *UI) offerBio() {
	if u.plat.Bio == nil || !u.bio.ready || u.bio.on || u.prefs.BioOffered || u.modal != nil {
		return
	}
	u.prefs.BioOffered = true
	u.savePrefs()
	u.openModal(&Dialog{Title: i18n.T("bio.offer"), Message: i18n.T("bio.offer.msg"), Icon: icFingerpr, Buttons: []DialogBtn{
		{Label: i18n.T("bio.notnow"), Kind: btnText},
		{Label: i18n.T("bio.use"), Kind: btnFilled, Action: func(*Dialog) bool {
			u.enableBio()
			return true
		}},
	}})
}

func (u *UI) disableBio() {
	u.bio.on = false
	if u.plat.Bio == nil {
		return
	}
	if err := store.SaveSealed(u.plat.DataDir, nil); err != nil {
		u.toastErr(errText(err))
	}
	u.plat.Bio.Forget()
}

func bioErr(err error) string {
	switch err {
	case ErrBioLockout:
		return i18n.T("bio.lockout")
	case ErrBioChanged:
		return i18n.T("bio.changed")
	}
	return i18n.T("bio.failed")
}

// bioOffered reports whether the lock screen has the fingerprint button.
func (l *lockScreen) bioOffered(u *UI) bool { return !l.create && u.bio.on && u.bio.ready }

// askBio opens the vault with the fingerprint.
func (l *lockScreen) askBio(u *UI) {
	if u.bio.busy || l.busy {
		return
	}
	sealed := store.LoadSealed(u.plat.DataDir)
	if sealed == nil {
		u.bio.on = false
		return
	}
	u.bio.busy, l.err = true, ""
	u.plat.Bio.Open(sealed, u.bioText(), func(quick []byte, err error) {
		u.post(func() {
			u.bio.busy = false
			if !u.locked || l.busy {
				clear(quick) // the password was faster
				return
			}
			switch {
			case err == nil:
				l.open(u, func(v *store.Vault) (*store.Vault, func() error, error) {
					defer clear(quick)
					if v != nil {
						finish, err := v.UnlockQuick(quick)
						return v, finish, err
					}
					v, err := store.OpenQuick(u.plat.DataDir, quick)
					return v, nil, err
				}, func(err error) string {
					if err != store.ErrWrongPassword {
						return ""
					}
					u.disableBio() // sealed for another password or vault
					return i18n.T("bio.failed")
				}, nil)
			case err == ErrBioCanceled:
			default:
				if err == ErrBioChanged {
					u.disableBio()
				}
				l.err = bioErr(err)
			}
		})
	})
}
