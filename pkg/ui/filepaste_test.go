package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/kobri-sh/kobrish/pkg/sftpx"
)

type pasteEnv struct {
	*shotEnv
	t    *testing.T
	s    *Session
	w, h int
}

func newPasteEnv(t *testing.T) *pasteEnv {
	e, s, w, h := desktopEnv(t)
	p := &pasteEnv{e, t, s, w, h}
	p.frames()
	return p
}

func (p *pasteEnv) frames() { p.frame(p.w, p.h); p.frame(p.w, p.h); p.frame(p.w, p.h) }

func (p *pasteEnv) press(n key.Name, m key.Modifiers) {
	p.router.Queue(key.Event{Name: n, Modifiers: m, State: key.Press}, key.Event{Name: n, Modifiers: m, State: key.Release})
	p.frames()
}

func (p *pasteEnv) wait(what string, ok func() bool) {
	p.t.Helper()
	if !pump(p.t, p.u, 5*time.Second, func() bool { p.frame(p.w, p.h); return ok() }) {
		title := ""
		if d, ok := p.u.modal.(*Dialog); ok {
			title = d.Title
		}
		p.t.Fatalf("timed out: %s (modal %T %q, toast %q)", what, p.u.modal, title, p.u.toast.msg)
	}
}

func (p *pasteEnv) idle(b *Browser) {
	p.t.Helper()
	p.wait("the transfers", func() bool { n, _ := p.u.queue.Active(); return n == 0 && !b.loading && b.refreshAt.IsZero() })
	for _, j := range p.u.queue.Jobs() {
		if j.State == sftpx.Failed {
			p.t.Fatalf("%s failed: %v", j.Name, j.Err)
		}
	}
}

func (p *pasteEnv) pick(label string) {
	p.t.Helper()
	d, ok := p.u.modal.(*Dialog)
	if !ok {
		p.t.Fatalf("no question, but %T", p.u.modal)
	}
	for i, b := range d.Buttons {
		if b.Label == label {
			d.press(p.u, i)
			return
		}
	}
	p.t.Fatalf("no button %q in %q", label, d.Title)
}

func names(b *Browser) string {
	var out []string
	for _, e := range b.view {
		out = append(out, e.Name)
	}
	return strings.Join(out, " ")
}

func put(t *testing.T, p, s string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func get(p string) string { b, _ := os.ReadFile(p); return string(b) }

// TestCopyPasteKeys: Ctrl+C, X and V on one server, with the keyboard only.
func TestCopyPasteKeys(t *testing.T) {
	p := newPasteEnv(t)
	b := p.s.Remote
	root := t.TempDir()
	put(t, root+"/a/one.txt", "1")
	put(t, root+"/a/sub/two.txt", "2")
	put(t, root+"/b/one.txt", "old")
	b.open(root + "/a")
	p.wait("the folder", func() bool { return !b.loading && len(b.view) == 2 })
	b.focusPane()
	p.frames()

	// In its own folder a copy gets another name, without a question.
	b.selectOnly(root + "/a/one.txt")
	p.press("C", key.ModShortcut)
	p.press("V", key.ModShortcut)
	p.wait("the copy", func() bool { return get(root+"/a/one (2).txt") == "1" && len(b.view) == 3 })
	p.idle(b)

	// Everything to a folder that has one of the names.
	p.press("A", key.ModShortcut)
	p.press("C", key.ModShortcut)
	b.open(root + "/b")
	p.wait("the folder", func() bool { return !b.loading && b.listed == root+"/b" })
	b.focusPane()
	p.frames()
	p.press("V", key.ModShortcut)
	p.wait("the question", func() bool { return p.u.modal != nil })
	if get(root+"/b/one.txt") != "old" {
		t.Fatal("replaced without asking")
	}
	p.press(key.NameReturn, 0)
	if p.u.modal == nil {
		t.Fatal("Enter answers whether to replace")
	}
	p.pick("Replace")
	p.wait("the replacement", func() bool { return get(root+"/b/one.txt") == "1" })
	p.idle(b)
	if get(root+"/b/sub/two.txt") != "2" || get(root+"/a/sub/two.txt") != "2" {
		t.Fatal("the folder wasn't copied")
	}

	// Cut and paste moves; the clipboard is empty afterwards.
	b.focusPane()
	p.frames()
	b.selectOnly(root + "/b/sub")
	p.press("X", key.ModShortcut)
	if !b.isCut(root + "/b/sub") {
		t.Error("what was cut isn't marked")
	}
	b.open(root)
	p.wait("the folder", func() bool { return !b.loading && b.listed == root })
	b.focusPane()
	p.frames()
	p.press("V", key.ModShortcut)
	p.wait("the move", func() bool { return get(root+"/sub/two.txt") == "2" })
	p.idle(b)
	if _, err := os.Stat(root + "/b/sub"); err == nil {
		t.Error("the original is still there")
	}
	if p.u.clip != nil {
		t.Error("a cut can be pasted twice")
	}

	// A folder doesn't go into itself.
	b.selectOnly(root + "/a")
	p.press("C", key.ModShortcut)
	b.open(root + "/a/sub")
	p.wait("the folder", func() bool { return !b.loading && b.listed == root+"/a/sub" })
	b.focusPane()
	p.frames()
	p.press("V", key.ModShortcut)
	p.wait("the refusal", func() bool { return p.u.toast.err })
	if got, _ := os.ReadDir(root + "/a/sub"); len(got) != 1 {
		t.Error("something was pasted")
	}
}

// TestPasteBetween: from this computer to the server and back, for several names at once.
func TestPasteBetween(t *testing.T) {
	p := newPasteEnv(t)
	u, b := p.u, p.s.Remote
	up, down := t.TempDir(), t.TempDir()
	for _, n := range []string{"1", "2", "3"} {
		put(t, down+"/"+n, "new "+n)
		put(t, up+"/"+n, "old "+n)
	}
	u.setPanes(bothPanes, b, u.local)
	u.local.open(down)
	b.open(up)
	p.wait("the folders", func() bool { return !b.loading && !u.local.loading && len(u.local.view) == 3 && len(b.view) == 3 })

	u.local.selectAll()
	u.local.toClip(u.local.selection(), false)
	b.paste()
	p.wait("the question", func() bool { return u.modal != nil })
	p.pick("Skip")
	p.wait("the next question", func() bool { return u.modal != nil })
	p.pick("Keep both")
	p.wait("the last question", func() bool { return u.modal != nil })
	p.pick("Cancel")
	p.frames()
	if n, _ := u.queue.Active(); n != 0 || get(up+"/2 (2)") != "" {
		t.Fatal("something was copied after Cancel")
	}

	b.paste()
	p.wait("the question", func() bool { return u.modal != nil })
	p.pick("Skip")
	p.pick("Keep both")
	p.pick("Replace")
	p.wait("the copies", func() bool { return get(up+"/2 (2)") == "new 2" && get(up+"/3") == "new 3" })
	p.idle(b)
	if get(up+"/1") != "old 1" || get(up+"/2") != "old 2" {
		t.Error("a file was replaced that shouldn't be")
	}

	// Cut on the server, paste here: deleted there.
	b.selected = map[string]bool{up + "/2 (2)": true}
	p.wait("the list", func() bool { return len(b.view) == 4 })
	b.selectOnly(up + "/2 (2)")
	b.toClip(b.selection(), true)
	u.local.paste()
	p.wait("the move", func() bool { return get(down+"/2 (2)") == "new 2" })
	p.idle(b)
	if get(up+"/2 (2)") != "" {
		t.Error("the original is still there")
	}

	// From an important server that takes its name.
	h, _ := u.data.Host(p.s.Host.ID)
	h.Critical = true
	u.data.PutHost(h)
	b.selectOnly(up + "/1")
	b.toClip(b.selection(), true)
	u.local.paste()
	if d, ok := u.modal.(*Dialog); !ok || len(d.Fields) != 1 {
		t.Fatal("moved away from an important server without asking")
	}
}

// TestFileHistory: back, forward and up, with the keys and the mouse's side buttons.
func TestFileHistory(t *testing.T) {
	p := newPasteEnv(t)
	b := p.s.Remote
	root := t.TempDir()
	for i := range 80 {
		put(t, root+"/f"+itoa(i)+".txt", "")
	}
	put(t, root+"/z/x/file", "")
	go1 := func(d string) {
		t.Helper()
		b.open(d)
		p.wait(d, func() bool { return !b.loading && b.listed == d })
	}
	go1(root)
	b.list.Position.First, b.list.Position.BeforeEnd = 40, true
	p.frames()
	at := b.list.Position.First
	go1(root + "/z")
	go1(root + "/z/x")
	b.focusPane()
	p.frames()
	p.press(key.NameLeftArrow, key.ModAlt)
	if b.Path != root+"/z" {
		t.Fatalf("back went to %s", b.Path)
	}
	p.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: f32.Pt(300, 600), Buttons: pointer.ButtonQuaternary},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(300, 600)})
	p.frames()
	p.wait("the first folder", func() bool { return b.Path == root && b.listed == root && !b.loading })
	if got := b.list.Position.First; got != at {
		t.Errorf("scrolled to %d, was at %d", got, at)
	}
	p.press(key.NameRightArrow, key.ModAlt)
	p.press(key.NameRightArrow, key.ModAlt)
	if b.Path != root+"/z/x" || b.goForward() {
		t.Errorf("forward went to %s", b.Path)
	}
	p.press(key.NameDeleteBackward, 0)
	p.wait("the folder above", func() bool { return b.listed == root+"/z" && b.selected[root+"/z/x"] })
	if b.goForward() {
		t.Error("going somewhere else keeps the way forward")
	}
}

// TestSelectKeys: Shift, page keys, first letters, new folder and properties.
func TestSelectKeys(t *testing.T) {
	p := newPasteEnv(t)
	b := p.s.Remote
	root := t.TempDir()
	for i := range 60 {
		put(t, root+"/n"+itoa(100+i), "")
	}
	put(t, root+"/readme.md", "hello")
	put(t, root+"/Report.pdf", "")
	b.open(root)
	p.wait("the folder", func() bool { return !b.loading && b.listed == root })
	b.focusPane()
	p.frames()
	p.press(key.NameHome, 0)
	p.press(key.NameDownArrow, key.ModShift)
	p.press(key.NameDownArrow, key.ModShift)
	if len(b.selected) != 3 {
		t.Errorf("Shift+Down twice selects %d", len(b.selected))
	}
	p.press(key.NameUpArrow, key.ModShift)
	if len(b.selected) != 2 {
		t.Errorf("Shift+Up leaves %d", len(b.selected))
	}
	p.press(key.NamePageDown, 0)
	if len(b.selected) != 1 || b.selected[root+"/n100"] {
		t.Errorf("Page Down selects %v", b.selected)
	}
	p.press("R", 0)
	first := b.cursor
	p.press("R", 0)
	if first == b.cursor || !strings.HasPrefix(strings.ToLower(filepath.Base(b.cursor)), "re") {
		t.Errorf("R twice: %s, %s", first, b.cursor)
	}
	b.typedAt = time.Time{}
	for _, c := range "READ" {
		p.press(key.Name(string(c)), 0)
	}
	if !b.selected[root+"/readme.md"] {
		t.Errorf("READ selects %v", b.selected)
	}
	p.press(key.NameReturn, key.ModAlt)
	if d, ok := p.u.modal.(*Dialog); !ok || d.Title != "readme.md" {
		t.Fatal("no properties")
	}
	p.press(key.NameEscape, 0)
	p.press("N", key.ModShortcut|key.ModShift)
	d, ok := p.u.modal.(*Dialog)
	if !ok || len(d.Fields) != 1 {
		t.Fatal("Ctrl+Shift+N doesn't ask for a name")
	}
}

// TestBlankMenu: a right click below the files offers what can be done in the folder.
func TestBlankMenu(t *testing.T) {
	p := newPasteEnv(t)
	b := p.s.Remote
	root := t.TempDir()
	put(t, root+"/one", "")
	for _, dir := range []string{root, t.TempDir()} { // with a file, and empty
		b.open(dir)
		p.wait("the folder", func() bool { return !b.loading && b.listed == dir })
		b.selected = map[string]bool{}
		p.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: f32.Pt(300, 700), Buttons: pointer.ButtonSecondary},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(300, 700)})
		p.frames()
		if m, ok := p.u.modal.(*Menu); !ok || m.Title != "" {
			t.Fatalf("no menu below the files: %T", p.u.modal)
		}
		p.u.closeModal()
		p.frames()
	}
}

// TestDownloadAsks: nothing is fetched before the user said where to, and then into that folder.
func TestDownloadAsks(t *testing.T) {
	p := newPasteEnv(t)
	u, b := p.u, p.s.Remote
	root, dir := t.TempDir(), filepath.Join(t.TempDir(), "new folder")
	put(t, root+"/a.txt", "a")
	b.open(root)
	p.wait("the folder", func() bool { return !b.loading && b.listed == root })
	b.selectOnly(root + "/a.txt")
	b.download(b.selection())
	p.frames()
	d, ok := u.modal.(*Dialog)
	if n, _ := u.queue.Active(); !ok || n != 0 {
		t.Fatal("no question")
	}
	p.pick("Cancel")
	if len(u.queue.Jobs()) != 0 {
		t.Fatal("downloaded after Cancel")
	}
	b.download(b.selection())
	d = u.modal.(*Dialog)
	d.First.Editor.SetText("somewhere")
	p.pick("Save")
	if u.modal == nil || d.First.Err == "" {
		t.Fatal("a relative path was accepted")
	}
	d.First.Editor.SetText(dir)
	p.pick("Save")
	p.wait("the file", func() bool { return get(dir+"/a.txt") == "a" })
	p.idle(b)
	b.selectOnly(root + "/a.txt")
	b.download(b.selection())
	if d := u.modal.(*Dialog); d.First.Text() != dir {
		t.Errorf("the last folder isn't offered, but %s", d.First.Text())
	}
	u.modal = nil
	u.data.Settings.DownloadAuto = true
	b.download(b.selection())
	p.wait("the second copy", func() bool { return get(dir+"/a (2).txt") == "a" })
	p.idle(b)
}

// TestMinMax: the terminal panel and the file panes minimize and maximize alike.
func TestMinMax(t *testing.T) {
	p := newPasteEnv(t)
	u, s, b := p.u, p.s, p.s.Remote
	p.wait("a shell", func() bool { return len(s.Terms) == 1 })
	drawn := func() bool {
		return len(u.drawing) > 0 || func() bool { l := u.shownTerms.Load(); return l != nil && len(*l) > 0 }()
	}
	p.frames()
	if !drawn() {
		t.Fatal("no terminal")
	}
	was := s.panes
	b.focusPane()
	p.frames()
	p.press(key.NameF11, 0)
	if s.panes != maxRemote || drawn() {
		t.Fatalf("F11: view %d, terminal drawn %v", s.panes, drawn())
	}
	p.press(key.NameF11, 0)
	if s.panes != was || !drawn() {
		t.Fatalf("F11 again: view %d (was %d), terminal drawn %v", s.panes, was, drawn())
	}
	u.termScr.dockHide.Click()
	p.frames()
	if drawn() || len(s.Terms) != 1 || !s.Terms[0].t.Alive() {
		t.Fatal("minimizing should hide the terminal and leave it running")
	}
	u.shell.dockStrip.Click()
	p.frames()
	if !drawn() || !s.activeTerm().Focused() {
		t.Fatal("the strip doesn't bring the terminal back")
	}
	b.maxBtn.Click()
	p.frames()
	s.showShell("")
	p.frames()
	if !drawn() || s.panes != was {
		t.Error("the terminal stays hidden behind a maximized pane")
	}
}

// TestNewFeatureShots renders what came with copy and paste: FEATURE_SHOTS=<abs dir>.
func TestNewFeatureShots(t *testing.T) {
	out := os.Getenv("FEATURE_SHOTS")
	if out == "" {
		t.Skip("set FEATURE_SHOTS=dir")
	}
	for _, mobile := range []bool{false, true} {
		for _, lang := range []string{"en", "ar"} {
			e, _, s, wait := criticalEnv(t, mobile)
			u, w, h, tag := e.u, 1280, 800, "desktop-"+lang+"-"
			if mobile {
				w, h, tag = 360, 740, "phone-"+lang+"-"
			}
			host, _ := u.data.Host("h1")
			host.Critical = false
			u.data.PutHost(host)
			e.out = out
			if mobile {
				e.scale = 2
			}
			u.prefs.Language = lang
			if lang == "ar" {
				u.prefs.Theme = "dark"
			}
			u.applyPrefs()
			b := s.Remote
			file := func() sftpx.Entry {
				for _, x := range b.view {
					if !x.IsDir {
						return x
					}
				}
				return b.view[0]
			}
			b.toClip([]sftpx.Entry{file(), b.view[0]}, true)
			u.toast = toastState{}
			e.shoot(tag+"cut", w, h)
			u.pointerAt = f32.Pt(300, 350)
			u.entryMenu(b, file())
			e.shoot(tag+"menu", w, h)
			u.modal = nil
			u.pointerAt = f32.Pt(300, 350)
			u.folderMenu(b)
			e.shoot(tag+"folder", w, h)
			u.modal = nil
			b.toClip([]sftpx.Entry{b.view[0], file()}, false)
			root := b.Path
			b.open(b.view[0].Path)
			wait("folder", func() bool { return !b.loading })
			put(t, b.Path+"/"+filepath.Base(u.clip.es[1].Name), "x")
			os.MkdirAll(b.Path+"/x", 0o755)
			u.clip.es = append(u.clip.es[1:], sftpx.Entry{Name: "x", Path: root + "/zz", IsDir: false})
			b.paste()
			wait("question", func() bool { return u.modal != nil })
			e.shoot(tag+"exists", w, h)
			u.modal = nil
			u.showProperties(b, sftpx.Entry{Name: "my-website", Path: root, IsDir: true, ModTime: time.Now(), Mode: 0o755})
			e.shoot(tag+"props", w, h)
			u.modal = nil
			if mobile {
				continue
			}
			u.plat.ChooseFolder = func() (string, error) { return "", nil }
			u.setPanes(bothPanes, b, u.local)
			u.askDownloadDir(b.view[:1], func(string) {})
			e.shoot(tag+"download", w, h)
			u.modal = nil
			u.setPanes(minLocal, b, u.local)
			wait("shell", func() bool { return len(s.Terms) > 0 })
			u.shell.dockOpen = false
			e.shoot(tag+"termmin", w, h)
			u.data.Settings.TermDock = "bottom"
			e.shoot(tag+"termmin-bottom", w, h)
			u.toggleMax(b, u.local)
			e.shoot(tag+"filesmax", w, h)
		}
	}
}
