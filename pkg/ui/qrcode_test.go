package ui

import (
	"errors"
	"strings"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/pointer"

	"github.com/kobri-sh/kobrish/pkg/store"
)

func TestScanSyncCode(t *testing.T) {
	e, _, s, wait := criticalEnv(t, true)
	u := e.u
	var ok func(string) bool
	var done func(string, error)
	u.plat.ScanQR = func(text ScanText, o func(string) bool, d func(string, error)) { ok, done = o, d }
	u.syncSetupDialog(s.Host)
	d := u.modal.(*Dialog)
	f := d.Fields[1]
	// Pressed twice: one camera.
	press := func() {
		ok = nil
		e.frame(360, 780)
		x, y := 100, 0
		for y = 780; y > 100 && ok == nil; y -= 12 { // where the button is depends on the text above
			for _, k := range []pointer.Kind{pointer.Press, pointer.Release} {
				e.router.Queue(pointer.Event{Kind: k, Source: pointer.Touch, Position: f32.Pt(float32(x), float32(y))})
				e.frame(360, 780)
			}
			if u.modal != Modal(d) {
				t.Fatal("the dialog closed")
			}
			if f.Text() != "" {
				t.Fatal("text without a scan")
			}
		}
		if ok == nil {
			t.Fatal("no button")
		}
	}
	press()
	cfg, err := store.NewSyncConfig("h1", "x")
	if err != nil {
		t.Fatal(err)
	}
	code := strings.ReplaceAll(cfg.Code(), " ", "")
	for _, other := range []string{"", "https://example.com", code[1:], strings.Repeat("Z", 60)} {
		if ok(other) {
			t.Errorf("took %q", other)
		}
	}
	if !ok(code) {
		t.Fatal("refused the code")
	}
	go done("", ErrScanDenied)
	wait("denied", func() bool { return u.toast.msg != "" })
	press()
	go done("", errors.New("camera"))
	press2 := u.toast.msg
	wait("failed", func() bool { return u.toast.msg != press2 })
	press()
	go done(code, nil)
	wait("the code", func() bool { return f.Text() == code })
}

func TestQRImage(t *testing.T) {
	cfg, _ := store.NewSyncConfig("h1", "x")
	q := newQR(strings.ReplaceAll(cfg.Code(), " ", ""))
	if q == nil || q.size != 29+2*qrMargin {
		t.Fatalf("%+v", q)
	}
	if newQR(strings.Repeat("x", 5000)) != nil {
		t.Error("too long")
	}
}
