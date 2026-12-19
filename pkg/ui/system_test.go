package ui

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/i18n"
)

// TestSystemTheme: the "System" theme starts with and follows the system's
// preference; a theme chosen by the user stays.
func TestSystemTheme(t *testing.T) {
	var dark atomic.Bool
	dark.Store(true)
	change := make(chan func(), 1)
	u := New(Platform{DataDir: t.TempDir(), SystemLanguage: func() string { return "en" }, SystemDark: dark.Load,
		WatchDark: func(changed func()) { change <- changed }}, nil)
	t.Cleanup(u.Shutdown)
	changed := <-change
	if !u.appliedDark {
		t.Error("started light on a dark system")
	}
	follow := func(to, want bool) {
		t.Helper()
		dark.Store(to)
		changed()
		for end := time.Now().Add(5 * time.Second); u.sysDark != to; time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the change never arrived")
			}
			u.drain()
		}
		if u.appliedDark != want {
			t.Errorf("system dark=%v, theme %q: applied dark=%v", to, u.prefs.Theme, u.appliedDark)
		}
	}
	follow(false, false)
	follow(true, true)
	u.prefs.Theme = "light"
	u.savePrefs()
	u.drain()
	follow(false, false)
	follow(true, false)
	u.prefs.Theme = ""
	u.savePrefs()
	u.drain()
	if !u.appliedDark {
		t.Error("back to System: still light")
	}
}

// TestSystemLanguage: the same for the "System" language.
func TestSystemLanguage(t *testing.T) {
	var lang atomic.Value
	lang.Store("ar-EG,en-US")
	u := New(Platform{DataDir: t.TempDir(), SystemLanguage: func() string { return lang.Load().(string) }}, nil)
	t.Cleanup(u.Shutdown)
	t.Cleanup(func() { i18n.Set(i18n.English) })
	if i18n.Lang() != i18n.Arabic {
		t.Error("started in English on an Arabic system")
	}
	follow := func(to, want string) {
		t.Helper()
		lang.Store(to)
		u.CheckSystem()
		for end := time.Now().Add(5 * time.Second); u.sysLang != to; time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the change never arrived")
			}
			u.drain()
		}
		if i18n.Lang() != want || u.appliedLang != want {
			t.Errorf("system %s, chosen %q: app in %s", to, u.prefs.Language, i18n.Lang())
		}
	}
	follow("en-US", i18n.English)
	follow("ar-EG", i18n.Arabic)
	u.prefs.Language = i18n.Arabic
	u.savePrefs()
	u.drain()
	follow("en-GB", i18n.Arabic)
}
