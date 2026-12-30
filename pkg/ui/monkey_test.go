package ui

import (
	"bytes"
	"fmt"
	"image"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/kobri-sh/kobrish/pkg/store"
)

// TestMonkey clicks, types, scrolls, resizes and drops connections at random and
// fails when something panics or a frame takes forever. It may delete whatever
// it can reach, so it only runs in a sandbox without a home folder:
// scripts/monkey.sh. MONKEY_SEED repeats a run, as far as the network allows.
func TestMonkey(t *testing.T) {
	sec, _ := strconv.Atoi(os.Getenv("MONKEY"))
	if sec == 0 {
		t.Skip("run scripts/monkey.sh")
	}
	home, _ := os.UserHomeDir()
	if es, _ := os.ReadDir(home); len(es) > 0 {
		t.Fatalf("%s isn't empty: run this in a sandbox", home)
	}
	seed := uint64(time.Now().UnixNano())
	if n, err := strconv.ParseUint(os.Getenv("MONKEY_SEED"), 10, 64); err == nil {
		seed = n
	}
	r := rand.New(rand.NewPCG(seed, 1))
	mobile := os.Getenv("MONKEY_MOBILE") != ""
	t.Logf("seed %d, mobile %v", seed, mobile)

	e, srv := newShotEnv(t, t.TempDir(), "en", "light", 1)
	srv.RealShell = true
	u := e.u
	u.plat.Mobile = mobile
	v, err := store.Open(u.plat.DataDir, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	u.unlocked(v)
	t.Cleanup(u.Shutdown)
	u.plat.ChooseFiles = func() ([]io.ReadCloser, error) {
		return []io.ReadCloser{namedReader{strings.NewReader("one"), "one.txt"}, namedReader{strings.NewReader("two"), "two.csv"}}, nil
	}
	u.plat.CreateFile = func(string) (io.WriteCloser, error) { return nopWriter{new(bytes.Buffer)}, nil }
	h1, _ := u.data.Host("h1")
	for i := range 4 { // more that can be reached
		h := h1
		h.ID, h.Name, h.Critical = fmt.Sprintf("m%d", i), fmt.Sprintf("monkey %d", i), i == 0
		u.data.PutHost(h)
		if i < 2 {
			u.connect(h, nil)
		}
	}
	u.data.EditNetwork(u.data.AddNetwork("office", "m1").ID, func(n *store.Network) { n.Gates = append(n.Gates, "m2") })
	u.setNet(u.data.Networks[len(u.data.Networks)-1].ID, "m3")
	u.connect(h1, nil)

	sizes := []image.Point{{1280, 820}, {1920, 1080}, {900, 500}, {700, 900}, {500, 300}}
	if mobile {
		sizes = []image.Point{{360, 740}, {740, 360}, {800, 1280}, {320, 480}}
	}
	size := sizes[0]
	names := []key.Name{key.NameReturn, key.NameEscape, key.NameTab, key.NameUpArrow, key.NameDownArrow, key.NameLeftArrow, key.NameRightArrow,
		key.NameDeleteBackward, key.NameDeleteForward, key.NameF2, key.NameF5, key.NameHome, key.NameEnd, key.NamePageUp, key.NamePageDown, key.NameBack,
		"A", "C", "V", "X", "V", "T", "W", "L", "F", "N", "K", key.NameF11, key.NameTab}
	focusKeys := map[key.Name]key.FocusDirection{key.NameTab: key.FocusForward, key.NameUpArrow: key.FocusUp, key.NameDownArrow: key.FocusDown,
		key.NameLeftArrow: key.FocusLeft, key.NameRightArrow: key.FocusRight}
	pages := map[Page]int{}
	var last []string
	note := func(f string, a ...any) {
		last = append(last, fmt.Sprintf(f, a...))
		if len(last) > 25 {
			last = last[1:]
		}
	}
	defer func() {
		if p := recover(); p != nil {
			t.Logf("before it: %q on page %v, modal %T", last, u.page, u.modal)
			panic(p)
		}
	}()
	var slow time.Duration
	at := f32.Pt(10, 10)
	begin, steps := time.Now(), 0
	for ; time.Since(begin) < time.Duration(sec)*time.Second; steps++ {
		if !u.locked {
			pages[u.page]++
		}
		src := pointer.Mouse
		if mobile {
			src = pointer.Touch
		}
		p := func(kind pointer.Kind, b pointer.Buttons) {
			e.router.Queue(pointer.Event{Kind: kind, Source: src, Position: at, Buttons: b, Time: time.Since(begin)})
		}
		switch n := r.IntN(100); {
		case n < 60:
			at = f32.Pt(r.Float32()*float32(size.X), r.Float32()*float32(size.Y))
			b := pointer.ButtonPrimary
			if !mobile && r.IntN(6) == 0 {
				b = []pointer.Buttons{pointer.ButtonSecondary, pointer.ButtonSecondary, pointer.ButtonQuaternary, pointer.ButtonQuinary}[r.IntN(4)]
			}
			note("click %v %v", at, b)
			p(pointer.Move, 0)
			p(pointer.Press, b)
			if r.IntN(8) == 0 { // drag
				e.frame(size.X, size.Y)
				at = f32.Pt(r.Float32()*float32(size.X), r.Float32()*float32(size.Y))
				p(pointer.Move, b)
			}
			if r.IntN(20) == 0 { // hold
				e.frame(size.X, size.Y)
				time.Sleep(600 * time.Millisecond)
			}
			p(pointer.Release, 0)
		case n < 78:
			k := names[r.IntN(len(names))]
			mods := key.Modifiers(0)
			if len(k) == 1 || r.IntN(5) == 0 {
				mods = []key.Modifiers{key.ModCtrl, key.ModCtrl | key.ModShift, key.ModShift, key.ModAlt}[r.IntN(4)]
			}
			note("key %v %v", mods, k)
			press := key.Event{Name: k, Modifiers: mods, State: key.Press}
			dir, moves := focusKeys[k]
			moves = moves && (mods == 0 || k == key.NameTab && mods == key.ModShift) && (mobile || k == key.NameTab)
			if moves { // as Gio's window does it
				if mods == key.ModShift {
					dir = key.FocusBackward
				}
				wanted := e.router.WantsKey(press)
				e.router.Queue(input.SystemEvent{Event: press})
				if !wanted {
					e.router.MoveFocus(dir)
					e.router.RevealFocus(image.Rectangle{Max: size})
				}
			} else {
				e.router.Queue(press)
			}
			e.router.Queue(key.Event{Name: k, Modifiers: mods, State: key.Release})
		case n < 88:
			text := []string{"a", "ls\n", "نص عربي", "/", "prod-api", "monkey 0", "0", "correct horse battery", "..", "\x00", "😀"}[r.IntN(11)]
			note("type %q", text)
			e.router.Queue(key.EditEvent{Text: text})
		case n < 94:
			note("scroll")
			e.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: at, Scroll: f32.Pt(0, float32(r.IntN(800)-400))})
		case n < 96:
			size = sizes[r.IntN(len(sizes))]
			note("size %v", size)
		case n < 97 && len(u.sessions) > 0:
			if c := u.sessions[r.IntN(len(u.sessions))].Conn; c != nil {
				note("drop")
				c.Close()
			}
		case n < 98 && r.IntN(3) == 0 && !u.locked: // pages that clicks seldom reach
			to := []Page{PageTransfers, PageRunMany, PageKeys, PageTunnels, PageGateways, PageHome}[r.IntN(6)]
			note("page %v", to)
			u.navigateRoot(to)
			if sc := u.severalNow(); sc != nil && sc.run == nil && r.IntN(2) == 0 {
				sc.cmd.Editor.SetText("echo here; sleep 0.2")
				sc.dir.Editor.SetText("/tmp")
				sc.files = []pickedFile{{name: "sent.txt", path: "/etc/hostname", size: 1}}
				sc.pick.turn(u, sc.pick.allShown())
			}
		case n < 98:
			note("back")
			u.goBack()
		default:
			time.Sleep(time.Duration(r.IntN(120)) * time.Millisecond)
		}
		if u.vault == nil { // it reset the app
			break
		}
		if u.locked && r.IntN(10) == 0 {
			if v, err := store.Open(u.plat.DataDir, "correct horse battery"); err == nil {
				u.unlocked(v)
			} else {
				note("open: %v", err)
				break
			}
		}
		if len(u.data.Hosts) < 3 {
			u.data.PutHost(h1)
		}
		if len(u.sessions) == 0 && r.IntN(20) == 0 {
			u.connect(h1, nil)
		}
		if r.IntN(4) == 0 { // several of them within one frame
			continue
		}
		start := time.Now()
		e.frame(size.X, size.Y)
		if d := time.Since(start); d > slow {
			slow = d
			if d > 2*time.Second {
				t.Errorf("a frame took %v after %q", d, last)
			}
		}
	}
	t.Logf("%d steps, slowest frame %v, pages %v, %d sessions, home %v", steps, slow.Round(time.Millisecond), pages, len(u.sessions), filepath.Base(home))
}
