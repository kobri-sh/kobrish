package ui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/version"
)

// TestLanguageSwitchFields: a page with fields that stays open meanwhile
// changes its language too.
func TestLanguageSwitchFields(t *testing.T) {
	defer i18n.Set(i18n.English)
	e, _, _, _ := severalEnv(t, true, 1)
	u := e.u
	i18n.Set(i18n.English)
	for _, send := range []bool{true, false} {
		u.setConcurrent(send, true)
		u.openSeveral(send, nil)
		e.frame(1080, 2340)
		u.prefs.Language = i18n.Arabic
		u.savePrefs()
		e.frame(1080, 2340)
		sc := u.severalNow()
		f := sc.cmd
		if send {
			f = sc.dir
		}
		if f.Label[0] < 0x80 || sc.number.Label[0] < 0x80 {
			t.Errorf("%q, %q", f.Label, sc.number.Label)
		}
		u.prefs.Language = i18n.English
		u.savePrefs()
		e.frame(1080, 2340)
	}
}

// TestLanguageSwitchRedraws checks that switching language from inside a
// frame (the lock screen button) asks for a new frame and that the next
// frame is drawn wholly in the new direction. Before, the switch happened
// mid-frame and nothing redrew, leaving English laid out right-to-left and
// Arabic left-to-right until the next tap.
func TestLanguageSwitchRedraws(t *testing.T) {
	defer i18n.Set(i18n.English)
	e, _ := newShotEnv(t, t.TempDir(), "en", "light", 1)
	u := e.u
	redraws := 0
	u.plat.Invalidate = func() { redraws++ }
	e.frame(1080, 2340)
	if u.th.RTL {
		t.Fatal("English should start left-to-right")
	}

	u.prefs.Language = i18n.Arabic
	u.savePrefs() // as the lock screen button does, mid-frame
	if u.th.RTL || i18n.RTL() {
		t.Fatal("direction changed in the middle of a frame")
	}
	if redraws == 0 {
		t.Fatal("language switch did not ask for a new frame")
	}
	e.frame(1080, 2340)
	if !u.th.RTL || !i18n.RTL() {
		t.Fatal("next frame is not right-to-left")
	}

	u.prefs.Language = i18n.English
	u.savePrefs()
	e.frame(1080, 2340)
	if u.th.RTL || i18n.RTL() {
		t.Fatal("switching back did not restore left-to-right")
	}
}

func TestLockIndex(t *testing.T) {
	for min, want := range map[int]int{0: 0, 1: 1, 5: 2, 10: 3, 30: 4, 60: 4} {
		if got := lockIndex(min); got != want {
			t.Errorf("lockIndex(%d) = %d, want %d", min, got, want)
		}
	}
}

// TestPrivacyURL: the policy opens in the app's language, and the pages are
// on the website when it is checked out beside this repository.
func TestPrivacyURL(t *testing.T) {
	old := i18n.Lang()
	defer i18n.Set(old)
	for lang, want := range map[string]string{"en": "privacy-policy.html", "ar": "ar/privacy-policy.html"} {
		i18n.Set(lang)
		if got := privacyURL(); got != version.Site+want {
			t.Errorf("%s: %s", lang, got)
		}
		site := filepath.Join("..", "..", "..", "kobri-sh.github.io")
		if _, err := os.Stat(site); err == nil {
			if _, err := os.Stat(filepath.Join(site, want)); err != nil {
				t.Error(err)
			}
		}
	}
}
