package ui

import (
	"image/color"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/pointer"

	"github.com/kobri-sh/kobrish/pkg/store"
)

func TestHexColors(t *testing.T) {
	for in, want := range map[string]color.NRGBA{
		"#1E1E2E":   {0x1E, 0x1E, 0x2E, 0xFF},
		"1e1e2e":    {0x1E, 0x1E, 0x2E, 0xFF},
		" #fff ":    {0xFF, 0xFF, 0xFF, 0xFF},
		"#2BC0A866": {0x2B, 0xC0, 0xA8, 0x66},
	} {
		got, ok := parseHex(in)
		if !ok || got != want {
			t.Errorf("parseHex(%q) = %v %v, want %v", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "#12", "#12345", "#GGGGGG", "#1234567"} {
		if _, ok := parseHex(bad); ok {
			t.Errorf("parseHex(%q) accepted", bad)
		}
	}
	if h := hexColor(color.NRGBA{0x1E, 0x1E, 0x2E, 0xFF}); h != "#1E1E2E" {
		t.Errorf("hexColor = %s", h)
	}
	if h := hexColor(color.NRGBA{0x2B, 0xC0, 0xA8, 0x66}); h != "#2BC0A866" {
		t.Errorf("hexColor with alpha = %s", h)
	}
	for _, c := range []color.NRGBA{{0x1E, 0x1E, 0x2E, 0xFF}, {0xC0, 0x1C, 0x28, 0xFF}, {0xFF, 0xFF, 0xFF, 0xFF}, {0, 0, 0, 0xFF}} {
		if got := toHSV(c).rgb(0xFF); got != c {
			t.Errorf("HSV round trip of %v gave %v", c, got)
		}
	}
}

// Only colours that differ from the default are stored, and none at all when
// everything is back to the default.
func TestSetTermColor(t *testing.T) {
	var st store.Settings
	red := color.NRGBA{0xFF, 0, 0, 0xFF}
	setTermColor(&st, palANSI+1, red)
	if len(st.TermPalette) != palANSI+2 || st.TermPalette[palANSI+1] != "#FF0000" || st.TermPalette[palBg] != "" {
		t.Fatalf("palette = %q", st.TermPalette)
	}
	c := termPalette(st.TermPalette)
	if c.ANSI[1] != red || c.Bg != defaultTermColors.Bg {
		t.Errorf("termPalette: ANSI[1]=%v Bg=%v", c.ANSI[1], c.Bg)
	}
	setTermColor(&st, palANSI+1, defaultTermColors.ANSI[1])
	if st.TermPalette != nil {
		t.Errorf("back to the default, palette = %q, want nil", st.TermPalette)
	}
	// A bad entry, as from a hand-edited file, keeps the default.
	if c := termPalette([]string{"nonsense"}); c.Bg != defaultTermColors.Bg {
		t.Error("a bad entry changed the background")
	}
}

// The picker dialog: a typed hex colour is picked, Default puts the default back.
func TestColorDialog(t *testing.T) {
	u := New(Platform{DataDir: t.TempDir()}, nil)
	var got color.NRGBA
	def := defaultTermColors.Bg
	u.colorDialog("Background", color.NRGBA{1, 2, 3, 0xFF}, def, func(c color.NRGBA) { got = c })
	d, ok := u.modal.(*Dialog)
	if !ok {
		t.Fatal("no dialog")
	}
	f := d.Fields[0]
	if f.Text() != "#010203" {
		t.Errorf("field shows %q", f.Text())
	}
	f.Editor.SetText("zz")
	d.press(u, 2)
	if f.Err == "" || got != (color.NRGBA{}) {
		t.Error("a bad colour was taken")
	}
	d.press(u, 0) // Default
	if f.Text() != hexColor(def) {
		t.Errorf("Default: field shows %q", f.Text())
	}
	f.Editor.SetText("#112233")
	d.press(u, 2)
	if got != (color.NRGBA{0x11, 0x22, 0x33, 0xFF}) {
		t.Errorf("picked %v", got)
	}
}

// A tab's name shows instead of server:n, an empty one brings that back, and
// it survives a reconnect.
func TestTabName(t *testing.T) {
	_, s, _, _ := desktopEnv(t)
	u := s.u
	s.openTerminal("", true)
	if !pump(t, u, 5*time.Second, func() bool { return len(s.Terms) == 1 }) {
		t.Fatal("no shell")
	}
	tab := s.Terms[0]
	def := s.Host.Title() + ":1"
	if s.tabLabel(tab) != def {
		t.Errorf("label = %q", s.tabLabel(tab))
	}
	rename := func(name string) {
		u.renameTab(s, tab)
		d := u.modal.(*Dialog)
		d.Fields[0].Editor.SetText(name)
		d.press(u, 1)
	}
	rename("  my   logs ")
	if s.tabLabel(tab) != "my logs" {
		t.Errorf("label = %q, want my logs", s.tabLabel(tab))
	}
	first := s.Conn
	first.Close()
	if !pump(t, u, 8*time.Second, func() bool { return s.connected() && s.Conn != first && s.reviving == 0 && tab.t.Alive() }) {
		t.Fatal("no shell after the reconnect")
	}
	tab = s.Terms[0]
	if s.tabLabel(tab) != "my logs" {
		t.Errorf("after a reconnect: label = %q", s.tabLabel(tab))
	}
	rename("")
	if s.tabLabel(tab) != def {
		t.Errorf("empty name: label = %q, want %q", s.tabLabel(tab), def)
	}
}

// TestTabTapAfterHold: holding a tab opens its menu, and after the menu is
// closed the next tap on a tab switches to it (it was lost once).
func TestTabTapAfterHold(t *testing.T) {
	e, s, w, h := phoneEnv(t)
	u := e.u
	s.showShell("/")
	if !settled(e, w, h, 5*time.Second, func() bool { return u.page == PageTerminal && len(s.Terms) == 1 }) {
		t.Fatal("no terminal")
	}
	s.openTerminal("", false)
	if !settled(e, w, h, 5*time.Second, func() bool { return len(s.Terms) == 2 }) {
		t.Fatal("no second tab")
	}
	touch := func(p f32.Point, hold time.Duration) {
		e.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, Position: p, Buttons: pointer.ButtonPrimary})
		e.frame(w, h)
		for end := time.Now().Add(hold); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			e.frame(w, h)
		}
		e.router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, Position: p})
		e.frame(w, h)
		e.frame(w, h)
	}
	// Find the first tab: hold until its menu opens.
	if u.page != PageTerminal {
		t.Fatalf("page %v", u.page)
	}
	var at f32.Point
	for y := 70; y < 200 && u.modal == nil; y += 8 {
		at = f32.Pt(40*e.scale, float32(y)*e.scale)
		touch(at, 650*time.Millisecond)
	}
	m, ok := u.modal.(*Menu)
	if !ok || m.Title != s.tabLabel(s.Terms[0]) {
		t.Fatalf("holding the first tab at %v: modal %T", at, u.modal)
	}
	u.modal = nil
	e.frame(w, h)
	s.ActiveTerm = 1
	touch(at, 0)
	if s.ActiveTerm != 0 || u.modal != nil {
		t.Errorf("tap after a hold: tab %d, modal %T", s.ActiveTerm, u.modal)
	}
	u.Shutdown()
}

// TestColorDialogKeyboard: a phone doesn't bring up its keyboard for the hex
// field when the picker opens; a desktop gives the field the keys at once.
func TestColorDialogKeyboard(t *testing.T) {
	for _, phone := range []bool{false, true} {
		e, _, w, h := desktopEnv(t)
		u := e.u
		u.th.Touch = phone
		u.colorDialog("C", color.NRGBA{1, 2, 3, 0xFF}, color.NRGBA{}, func(color.NRGBA) {})
		f := u.modal.(*Dialog).Fields[0]
		e.frame(w, h)
		e.frame(w, h)
		if got := e.router.Source().Focused(&f.Editor); got == phone {
			t.Errorf("phone %v: hex field focused = %v", phone, got)
		}
		u.Shutdown()
	}
}
