package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sshx/sshtest"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// criticalEnv is connected to a server marked as important.
func criticalEnv(t *testing.T, mobile bool) (*shotEnv, *sshtest.Server, *Session, func(string, func() bool)) {
	t.Helper()
	e, srv := newGuideEnv(t, t.TempDir(), "en")
	u := e.u
	w, h := 1280, 800
	if mobile {
		u.plat.Mobile, u.th.Touch, w, h = true, true, 360, 740
	}
	v, err := store.Open(u.plat.DataDir, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	u.unlocked(v)
	host, _ := u.data.Host("h1")
	host.Critical = true
	u.data.PutHost(host)
	wait := func(what string, ok func() bool) {
		t.Helper()
		if !pump(t, u, 15*time.Second, func() bool { e.frame(w, h); return ok() }) {
			t.Fatalf("%s: modal %#v, toast %q", what, u.modal, u.toast.msg)
		}
	}
	s := u.connect(host, nil)
	u.navigateRoot(PageFiles)
	wait("connected", func() bool { return s.connected() && s.Remote != nil && len(s.Remote.view) > 0 })
	return e, srv, s, wait
}

func TestCriticalDelete(t *testing.T) {
	e, _, s, wait := criticalEnv(t, false)
	u := e.u
	u.data.Settings.ConfirmDelete = false // asks all the same
	dir := t.TempDir()
	file := filepath.Join(dir, "keep.txt")
	os.WriteFile(file, []byte("x"), 0o644)
	s.Remote.open(dir)
	wait("folder", func() bool { return len(s.Remote.view) == 1 })
	u.confirmDelete(s.Remote, s.Remote.view)
	d, ok := u.modal.(*Dialog)
	if !ok || len(d.Fields) != 1 {
		t.Fatalf("no question: %T", u.modal)
	}
	d.Fields[0].Editor.SetText("prod")
	d.press(u, 1)
	if u.modal == nil || d.Fields[0].Err == "" {
		t.Fatal("any name will do")
	}
	d.Fields[0].Editor.SetText(" Prod-API ")
	d.press(u, 1)
	wait("deleted", func() bool { _, err := os.Stat(file); return os.IsNotExist(err) })

	h1, _ := u.data.Host("h1")
	h2, _ := u.data.Host("h2")
	u.deleteHosts([]store.Host{h2, h1})
	if d := u.modal.(*Dialog); len(d.Fields) != 1 || !strings.Contains(d.Message, i18n.T("host.critical")) {
		t.Fatalf("several servers: %q", d.Message)
	}
	u.confirmDeleteHost(h2, func() {})
	if d := u.modal.(*Dialog); len(d.Fields) != 0 {
		t.Fatal("asks for the name of an ordinary server")
	}
}

func TestCriticalPaste(t *testing.T) {
	e, _, s, wait := criticalEnv(t, false)
	u := e.u
	s.showShell("")
	wait("terminal", func() bool { return len(s.Terms) > 0 && strings.Contains(s.activeTerm().ScreenText(), "$") })
	tm := s.activeTerm()
	wait("drawn", func() bool { return tm.OnPaste != nil })
	has := func(text string) func() bool {
		return func() bool { return strings.Contains(tm.ScreenText(), text) }
	}
	tm.Paste("one-line")
	wait("one line", has("one-line"))
	if u.modal != nil {
		t.Fatal("asked about one line")
	}
	tm.Paste("first\nsecond\x1b[31m\n")
	d, ok := u.modal.(*Dialog)
	if !ok || !d.NoEnter {
		t.Fatalf("not asked: %T", u.modal)
	}
	e.frame(1280, 800)
	d.press(u, 0)
	time.Sleep(100 * time.Millisecond)
	e.frame(1280, 800)
	if has("first")() {
		t.Fatal("pasted after Cancel")
	}
	tm.Paste("first\nsecond")
	u.modal.(*Dialog).press(u, 1)
	wait("pasted", has("second"))

	tm.Paste("reboot\n") // this shell doesn't mark pastes: it would run
	if u.modal == nil {
		t.Fatal("a line that runs at once wasn't asked about")
	}
	u.modal = nil

	h, _ := u.data.Host("h1")
	h.Critical = false
	u.data.PutHost(h)
	e.frame(1280, 800)
	tm.Paste("third\nfourth")
	if u.modal != nil {
		t.Fatal("asked on an ordinary server")
	}
}

func TestPastePreview(t *testing.T) {
	got, more := pastePreview("a\r\nb\x1b[1m\u202ec\n" + strings.Repeat("x\n", 20))
	if !strings.HasPrefix(got, "a\nb�[1m�c\nx") || more != 10 {
		t.Fatalf("%q, %d", got, more)
	}
}

const testSudo = `#!/bin/sh
while [ "$1" != -- ]; do [ "$1" = -p ] && prompt=$2; shift; done
shift
n=0
while [ $n -lt 3 ]; do
  printf %s "$prompt" >&2
  IFS= read -r pw || exit 1
  [ "$pw" = "s3cret" ] && AS_ROOT=1 exec "$@"
  n=$((n+1))
done
echo "sudo: 3 incorrect password attempts" >&2
exit 1
`

// fakeBin puts scripts first in the PATH of the server's commands.
func fakeBin(t *testing.T, srv *sshtest.Server, scripts map[string]string) string {
	t.Helper()
	bin := t.TempDir()
	for name, text := range scripts {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	srv.SetEnv("PATH="+bin+":"+os.Getenv("PATH"), "BIN="+bin)
	return bin
}

// answerRoot types the sudo password once it is asked for.
func answerRoot(u *UI, wait func(string, func() bool), pw string) {
	wait("sudo password", func() bool { return u.rootAsk != nil })
	d := u.modal.(*Dialog)
	d.Fields[0].Editor.SetText(pw)
	d.press(u, len(d.Buttons)-1)
}

func TestEditorSavesWithSudo(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may write anywhere")
	}
	e, srv, s, wait := criticalEnv(t, false)
	u := e.u
	dir := t.TempDir()
	file := filepath.Join(dir, "app.conf")
	os.WriteFile(file, []byte("old\n"), 0o444)
	// "root" here is allowed to write by making the file writable for a moment.
	fakeBin(t, srv, map[string]string{"sudo": strings.Replace(testSudo, "AS_ROOT=1 exec", "chmod 644 "+file+" && exec", 1),
		"id": "#!/bin/sh\necho 1000\n"})
	s.Remote.open(dir)
	wait("folder", func() bool { return len(s.Remote.view) == 1 })
	es := &u.editorScr
	es.open(u, s.Remote, s.Remote.view[0])
	wait("loaded", func() bool { return !es.loading })
	es.ed.SetText("new\n")
	es.save(u, false)
	wait("offer", func() bool { return u.modal != nil })
	d := u.modal.(*Dialog)
	if d.Title != i18n.T("edit.root") {
		t.Fatalf("%q", d.Title)
	}
	d.press(u, 1)
	answerRoot(u, wait, "wrong")
	wait("asked again", func() bool { return u.rootAsk != nil && u.modal.(*Dialog).Fields[0].Err != "" })

	// Locking the app gives up, and nothing is written.
	u.lock()
	wait("given up", func() bool { return !es.saving })
	if b, _ := os.ReadFile(file); string(b) != "old\n" || !es.dirty() {
		t.Fatalf("%q, dirty %v", b, es.dirty())
	}
	u.locked = false

	es.saveRoot(u, false)
	answerRoot(u, wait, "s3cret")
	wait("saved", func() bool { return !es.saving })
	if b, _ := os.ReadFile(file); string(b) != "new\n" || es.dirty() {
		t.Fatalf("%q, dirty %v, modal %#v", b, es.dirty(), u.modal)
	}
	copies, _ := filepath.Glob(filepath.Join(dir, ".app.conf.*.bak"))
	if len(copies) != 1 || !strings.Contains(u.toast.msg, filepath.Base(copies[0])) {
		t.Fatalf("copies %v, toast %q", copies, u.toast.msg)
	}

	// Someone else saves it while it is open.
	os.WriteFile(file, []byte("theirs\n"), 0o644)
	es.ed.SetText("mine\n")
	es.save(u, false)
	wait("changed", func() bool { return u.modal != nil })
	if d := u.modal.(*Dialog); d.Title != i18n.T("edit.changed") {
		t.Fatalf("%q", d.Title)
	}
	if b, _ := os.ReadFile(file); string(b) != "theirs\n" {
		t.Fatalf("replaced without asking: %q", b)
	}
	u.modal.(*Dialog).press(u, 1)
	wait("replaced", func() bool { b, _ := os.ReadFile(file); return !es.saving && string(b) == "mine\n" })
}

const testSystemctl = `#!/bin/sh
case "$*" in
*list-units*) st=$(cat "$BIN/state" 2>/dev/null || echo "failed failed")
echo "nginx.service loaded $st A web server"
echo "ssh.service loaded active running OpenBSD Secure Shell server" ;;
*list-unit-files*) echo "nginx.service enabled enabled" ;;
*) echo "$*" >> "$BIN/did"; [ "$2" = start ] && echo "active running" > "$BIN/state"; [ "$2" = stop ] && echo "inactive dead" > "$BIN/state"; exit 0 ;;
esac
`

const testJournal = `#!/bin/sh
echo "2026-01-05T10:00:00+0000 web nginx[1]: started"
[ -z "$AS_ROOT" ] && echo "Hint: You are currently not seeing messages from other users and the system."
[ -n "$AS_ROOT" ] && echo "2026-01-05T10:00:01+0000 web nginx[1]: only for root"
exit 0
`

func TestServices(t *testing.T) {
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		t.Skip("no systemd here")
	}
	e, srv, s, wait := criticalEnv(t, true)
	u, sc := e.u, &e.u.svcScr
	bin := fakeBin(t, srv, map[string]string{"sudo": testSudo, "id": "#!/bin/sh\necho 1000\n", "systemctl": testSystemctl, "journalctl": testJournal})

	bought := false
	u.plat.ProState = func() ProState { return ProState{Bought: bought} }
	u.openServices(s)
	if _, ok := u.modal.(*Menu); !ok || u.page == PageServices {
		t.Fatal("free on a phone")
	}
	// Said before connecting: no password is asked for something that isn't there.
	n := len(u.sessions)
	u.hostServices(store.Host{ID: "other", Name: "other", Addr: "127.0.0.1", Port: 1, User: "u"})
	if m, ok := u.modal.(*Menu); !ok || m.Title != i18n.T("pro.title") || len(u.sessions) != n {
		t.Fatalf("connected first: %d sessions, %#v", len(u.sessions), u.modal)
	}
	u.modal, bought = nil, true
	u.openServices(s)
	wait("list", func() bool { return sc.loaded })
	if len(sc.all) != 2 || sc.all[0].Name != "nginx" || u.page != PageServices {
		t.Fatalf("%+v, %q", sc.all, sc.err)
	}
	sc.show(u, "nginx")
	wait("log", func() bool { return len(sc.log) == 1 && sc.hidden })
	sc.readLog(u, true)
	answerRoot(u, wait, "s3cret")
	wait("whole log", func() bool { return len(sc.log) == 2 && !sc.hidden })

	did := func() string { b, _ := os.ReadFile(filepath.Join(bin, "did")); return string(b) }
	svc, _ := sc.one()
	sc.ask(u, svc, "start")
	answerRoot(u, wait, "s3cret")
	wait("started", func() bool { s, _ := sc.one(); return !sc.busy && s.State == 2 })
	if did() != "--no-ask-password start -- nginx.service\n" {
		t.Fatalf("%q", did())
	}

	// Stopping on an important server needs its name; a lifeline is explained.
	sc.ask(u, sc.all[1], "stop")
	if d := u.modal.(*Dialog); len(d.Fields) != 1 || !strings.Contains(d.Message, i18n.T("svc.lifeline")) {
		t.Fatalf("%q", d.Message)
	}
	u.modal = nil
	svc, _ = sc.one()
	sc.ask(u, svc, "stop")
	d := u.modal.(*Dialog)
	d.Fields[0].Editor.SetText("prod-api")
	d.press(u, 1)
	answerRoot(u, wait, "s3cret")
	wait("stopped", func() bool { s, _ := sc.one(); return !sc.busy && s.State == 4 })

	// Giving up the password changes nothing.
	before := did()
	sc.ask(u, svc, "restart")
	u.modal.(*Dialog).press(u, 1)
	wait("password", func() bool { return u.rootAsk != nil })
	u.closeModal()
	wait("given up", func() bool { return !sc.busy })
	if did() != before || u.modal != nil {
		t.Fatalf("%q, %#v", did(), u.modal)
	}

	s.close()
	wait("left", func() bool { return u.page == PageHome })
}

// TestNewScreens renders what this file is about: NEW_SHOTS=<abs dir>.
func TestNewScreens(t *testing.T) {
	out := os.Getenv("NEW_SHOTS")
	if out == "" {
		t.Skip("set NEW_SHOTS=dir")
	}
	for _, mobile := range []bool{true, false} {
		for _, lang := range []string{"en", "ar"} {
			e, srv, s, wait := criticalEnv(t, mobile)
			u, w, h, tag := e.u, 1280, 800, "desktop-"+lang+"-"
			if mobile {
				w, h, tag = 360, 740, "phone-"+lang+"-"
			}
			e.out = out
			fakeBin(t, srv, map[string]string{"sudo": testSudo, "id": "#!/bin/sh\necho 1000\n", "systemctl": testSystemctl, "journalctl": testJournal})
			u.prefs.Language = lang
			if lang == "ar" {
				u.prefs.Theme = "dark"
			}
			u.applyPrefs()
			e.shoot(tag+"files", w, h)
			u.confirmDelete(s.Remote, s.Remote.view[:1])
			e.shoot(tag+"delete", w, h)
			u.modal = nil
			s.showShell("")
			wait("terminal", func() bool { return len(s.Terms) > 0 && s.activeTerm().OnPaste != nil })
			s.activeTerm().Paste("cd /var/www\nrm -rf cache\nsystemctl restart nginx\n")
			e.shoot(tag+"paste", w, h)
			u.modal = nil
			e.shoot(tag+"terminal", w, h)
			u.openServices(s)
			wait("services", func() bool { return u.svcScr.loaded })
			e.shoot(tag+"services", w, h)
			u.svcScr.show(u, "nginx")
			wait("log", func() bool { return len(u.svcScr.log) > 0 })
			e.shoot(tag+"service", w, h)
			u.svcScr.ask(u, u.svcScr.all[1], "stop")
			e.shoot(tag+"stop", w, h)
			u.askRoot(s, "nginx.conf", true, func(string, bool) {})
			e.shoot(tag+"sudo", w, h)
			u.rootAsk()
			host, _ := u.data.Host("h1")
			u.showLoginDialog(host, false, make(chan passwordAnswer, 1))
			e.shoot(tag+"login", w, h)
			u.closeModal()
			u.editHost(host)
			u.hostEdit.list.Position.First = 20
			u.hostEdit.list.Position.BeforeEnd = false
			e.shoot(tag+"form", w, h)
			u.navigateRoot(PageHome)
			e.shoot(tag+"servers", w, h)
		}
	}
	i18n.Set(i18n.English)
}

// TestTerminalRunsCommand: "Follow in the terminal" opens a tab that runs its
// command by itself.
func TestTerminalRunsCommand(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil || runtime.GOOS == "windows" {
		t.Skip("the test server's bash needs python3")
	}
	_, srv, s, wait := criticalEnv(t, false)
	srv.RealShell = true
	n := len(s.Terms)
	s.openTerminalWith("", "echo sum-$((40+2))", true)
	wait("ran", func() bool {
		return len(s.Terms) > n && strings.Contains(s.Terms[len(s.Terms)-1].t.ScreenText(), "sum-42")
	})
}
