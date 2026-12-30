package ui

import (
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sshx/sshtest"
	"github.com/kobri-sh/kobrish/pkg/store"
)

// severalEnv has n servers beside the open one, h1.
func severalEnv(t *testing.T, mobile bool, n int) (e *shotEnv, hosts []store.Host, srv []*sshtest.Server, wait func(string, func() bool)) {
	t.Helper()
	t.Setenv("HOME", t.TempDir()) // commands really run here
	e, _, _, wait = criticalEnv(t, mobile)
	u := e.u
	h1, _ := u.data.Host("h1")
	h1.Critical = false
	u.data.PutHost(h1)
	hosts = append(hosts, h1)
	for i := range n {
		s := sshtest.Start(t, t.TempDir())
		srv = append(srv, s)
		h := u.data.PutHost(store.Host{Name: fmt.Sprintf("web-%02d", i+1), Addr: "127.0.0.1", Port: s.Port, User: s.User, Auth: store.AuthPassword, Password: s.Password})
		k := s.HostKey.PublicKey()
		u.data.PutKnownHost(store.KnownHost{Host: fmt.Sprintf("127.0.0.1:%d", s.Port), Type: k.Type(), Key: base64.StdEncoding.EncodeToString(k.Marshal()), Fingerprint: ssh.FingerprintSHA256(k)})
		hosts = append(hosts, h)
	}
	u.plat.ChooseFiles = func() ([]io.ReadCloser, error) { return nil, nil }
	return
}

func states(f *fleet) (s string) {
	for _, r := range f.rows {
		st, _, _ := r.get()
		s += string("wrdfs"[st])
	}
	return
}

func TestRunOnSeveral(t *testing.T) {
	e, hosts, srv, wait := severalEnv(t, false, 4)
	u, sc := e.u, &e.u.runScr
	u.openSeveral(false, hosts)
	e.frame(1280, 800)
	if u.page != PageRunMany || !sc.first.Value {
		t.Fatal("page")
	}
	begin := func() { sc.goBtn.Click(); e.frame(1280, 800) }
	begin()
	if sc.run != nil || sc.cmd.Err == "" {
		t.Fatal("ran without a command")
	}
	sc.cmd.Editor.SetText(`printf '\033[31mred\033[0m\n'; echo err >&2`)
	conns := srv[0].Conns.Load()
	begin()
	wait("the first", func() bool { return sc.run != nil && sc.run.ended })
	if states(sc.run) != "d" || sc.run.left() != 4 || srv[0].Conns.Load() != conns {
		t.Fatalf("%s, %d left", states(sc.run), sc.run.left())
	}
	if _, res, _ := sc.run.rows[0].get(); res.out != "red\nerr" && res.out != "err\nred" { // two streams
		t.Fatalf("%q", res.out)
	}
	sc.rest.Click()
	e.frame(1280, 800)
	wait("the others", func() bool { return len(sc.run.rows) == 5 && sc.run.ended })
	if states(sc.run) != "ddddd" || sc.run.left() != 0 {
		t.Fatal(states(sc.run))
	}
	time.Sleep(100 * time.Millisecond)
	if u.fleets.Load() != 0 {
		t.Fatal("still counted")
	}

	// Codes, a wrong password asked for once, and another try with only what failed.
	u.goBack()
	e.frame(1280, 800)
	bad, _ := u.data.Host(hosts[2].ID)
	bad.Password = "wrong"
	u.data.PutHost(bad)
	mark := filepath.Join(t.TempDir(), "mark")
	sc.cmd.Editor.SetText(fmt.Sprintf(`echo x >> %s; test $(wc -l < %s) -gt 3 || exit 3`, mark, mark))
	sc.first.Value = false
	sc.number.Editor.SetText("1")
	begin()
	wait("the password", func() bool { _, ok := u.modal.(*Dialog); return ok })
	u.modal.(*Dialog).press(u, 0)
	wait("the end", func() bool { return sc.run.ended })
	if states(sc.run) != "fffdd" && states(sc.run) != "ffffd" {
		t.Fatal(states(sc.run))
	}
	if _, res, _ := sc.run.rows[2].get(); severalErr(res.err) != i18n.T("err.nopassword") {
		t.Fatal(res.err)
	}
	sc.retry.Click()
	e.frame(1280, 800)
	wait("the password", func() bool { _, ok := u.modal.(*Dialog); return ok })
	d := u.modal.(*Dialog)
	d.Fields[0].Editor.SetText(srv[1].Password)
	d.press(u, 1)
	wait("the end", func() bool { return sc.run.ended })
	if states(sc.run) != "ddddd" {
		t.Fatal(states(sc.run))
	}
	wait("the password is saved", func() bool { h, _ := u.data.Host(bad.ID); return h.Password == srv[1].Password })
	if b, _ := os.ReadFile(mark); strings.Count(string(b), "x") > 8 {
		t.Fatalf("ran %d times", strings.Count(string(b), "x"))
	}

	// Stopping, also from another page; the result stays until it is seen.
	u.goBack()
	e.frame(1280, 800)
	sc.cmd.Editor.SetText("sleep 30")
	begin()
	wait("running", func() bool { return sc.run.count().running == 1 })
	u.navigateRoot(PageTransfers)
	e.frame(1280, 800)
	e.frame(1280, 800)
	if sc.run == nil {
		t.Fatal("forgotten while it runs")
	}
	u.openSeveral(false, hosts[:2])
	if len(sc.pick.picked) != 5 {
		t.Fatal("a second one took its place")
	}
	e.frame(1280, 800)
	start := time.Now()
	sc.stop.Click()
	e.frame(1280, 800)
	wait("stopped", func() bool { return sc.run.ended })
	if states(sc.run) != "sssss" || time.Since(start) > 8*time.Second {
		t.Fatal(states(sc.run), time.Since(start))
	}
	e.frame(1280, 800)
	u.navigateRoot(PageHome)
	e.frame(1280, 800)
	if sc.run == nil {
		t.Fatal("what it wrote is gone")
	}
	u.navigateRoot(PageRunMany)
	e.frame(1280, 800)
	u.goBack()
	e.frame(1280, 800)
	u.navigateRoot(PageHome)
	e.frame(1280, 800)
	if sc.run == nil || !sc.aside {
		t.Fatal("what a command wrote is gone")
	}
}

// TestSeveralAtOnce: never more servers than chosen.
func TestSeveralAtOnce(t *testing.T) {
	e, hosts, _, wait := severalEnv(t, false, 6)
	u, sc := e.u, &e.u.runScr
	if u.atOnce(false) != 1 || u.atOnce(true) != 1 {
		t.Fatal("not one by one at first")
	}
	u.openSeveral(false, hosts)
	e.frame(1280, 800)
	sc.modes[1].Click()
	e.frame(1280, 800)
	sc.number.Editor.SetText("")
	sc.cmd.Editor.SetText("true")
	sc.goBtn.Click()
	e.frame(1280, 800)
	if sc.run != nil || sc.number.Err == "" {
		t.Fatal("no number will do")
	}
	sc.number.Editor.SetText("2")
	sc.first.Value = false
	sc.cmd.Editor.SetText("sleep 0.2")
	sc.goBtn.Click()
	most := 0
	wait("the end", func() bool {
		if sc.run != nil {
			most = max(most, sc.run.count().running)
		}
		return sc.run != nil && sc.run.ended
	})
	if most != 2 || states(sc.run) != "ddddddd" {
		t.Fatal(most, states(sc.run))
	}
	if u.atOnce(false) != 2 || u.atOnce(true) != 1 {
		t.Fatal("not remembered, or for uploads too")
	}
	u.setAtOnce(false, 0)
	if u.atOnce(false) != 1 {
		t.Fatal("none")
	}
	// One by one again, which keeps the number.
	u.setAtOnce(false, 4)
	u.goBack()
	e.frame(1280, 800)
	sc.modes[0].Click()
	e.frame(1280, 800)
	sc.goBtn.Click()
	e.frame(1280, 800)
	most = 0
	wait("the end", func() bool {
		if sc.run != nil {
			most = max(most, sc.run.count().running)
		}
		return sc.run != nil && sc.run.ended
	})
	if most != 1 || u.atOnce(false) != 1 || u.manyNumber(false) != 4 {
		t.Fatal(most, u.atOnce(false), u.manyNumber(false))
	}
}

func TestRunOnImportant(t *testing.T) {
	e, hosts, _, wait := severalEnv(t, false, 2)
	u, sc := e.u, &e.u.runScr
	hosts[1].Critical = true
	u.data.PutHost(hosts[1])
	u.openSeveral(false, hosts)
	sc.cmd.Editor.SetText("true")
	e.frame(1280, 800)
	sc.goBtn.Click()
	e.frame(1280, 800)
	wait("the first, not important", func() bool { return sc.run != nil && sc.run.ended })
	sc.rest.Click()
	e.frame(1280, 800)
	d, ok := u.modal.(*Dialog)
	if !ok || len(d.Fields) != 1 || len(sc.run.rows) != 1 {
		t.Fatal("no question")
	}
	d.Fields[0].Editor.SetText("web-02")
	d.press(u, 1)
	if len(sc.run.rows) != 1 {
		t.Fatal("any name will do")
	}
	d.Fields[0].Editor.SetText("web-01")
	d.press(u, 1)
	wait("the others", func() bool { return len(sc.run.rows) == 3 && sc.run.ended })
}

func TestSendToSeveral(t *testing.T) {
	e, hosts, _, wait := severalEnv(t, false, 3)
	u, sc := e.u, &e.u.sendScr
	src := t.TempDir()
	big := strings.Repeat("0123456789", 300000)
	os.WriteFile(filepath.Join(src, "a.txt"), []byte("new"), 0o644)
	os.WriteFile(filepath.Join(src, "big.bin"), []byte(big), 0o600)
	u.plat.ChooseFiles = func() ([]io.ReadCloser, error) {
		a, _ := os.Open(filepath.Join(src, "a.txt"))
		b, _ := os.Open(filepath.Join(src, "big.bin"))
		return []io.ReadCloser{a, b}, nil
	}
	// All of them are this computer, so one at a time: the names are taken from the second on.
	dst := t.TempDir()
	run := func(policy takenPolicy, dir string) string {
		t.Helper()
		u.openSeveral(true, hosts)
		sc.filesBtn.Click()
		wait("files", func() bool { return len(sc.files) == 2 })
		sc.taken = policy
		sc.dir.Editor.SetText(dir)
		sc.goBtn.Click()
		e.frame(1280, 800)
		wait("the end", func() bool {
			if d, ok := u.modal.(*Dialog); ok && u.keyAsk == d {
				d.press(u, 2) // keep both, for all
			}
			return sc.run != nil && sc.run.ended
		})
		s := states(sc.run)
		return s
	}
	names := func() (n int) {
		es, _ := os.ReadDir(dst)
		for _, x := range es {
			if strings.Contains(x.Name(), "kobrish") {
				t.Errorf("left behind: %s", x.Name())
			}
		}
		return len(es)
	}
	if s := run(takenSkip, dst); s != "dddd" || names() != 2 {
		t.Fatal(s, names())
	}
	if _, res, _ := sc.run.rows[3].get(); res.files != 0 || res.skip != 2 {
		t.Fatalf("%+v", res)
	}
	os.WriteFile(filepath.Join(dst, "a.txt"), []byte("old"), 0o644)
	if s := run(takenReplace, dst); s != "dddd" || names() != 2 {
		t.Fatal(s, names())
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "a.txt")); string(b) != "new" {
		t.Fatalf("%q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "big.bin")); string(b) != big {
		t.Fatal("big file differs")
	}
	if s := run(takenAsk, dst); s != "dddd" || names() != 10 {
		t.Fatal(s, names())
	}
	if s := run(takenBoth, dst+"/missing"); s != "ffff" {
		t.Fatal(s)
	}
	if _, err := os.Stat(dst + "/missing"); err == nil {
		t.Fatal("made a folder nobody asked for")
	}
	if _, res, _ := sc.run.rows[0].get(); !strings.Contains(severalErr(res.err), "missing") {
		t.Fatal(res.err)
	}
	if s := run(takenBoth, dst+"/a.txt"); s != "ffff" {
		t.Fatal(s)
	}
	// Another try sends what is missing, once.
	if err := os.Mkdir(filepath.Join(dst, "missing"), 0o755); err != nil {
		t.Fatal(err)
	}
	sc.run.parts[0].work = u.sendWork(sc.files, dst+"/missing", takenSkip, &takenAnswer{})
	sc.retry.Click()
	e.frame(1280, 800)
	wait("the end", func() bool { return sc.run.ended })
	if es, _ := os.ReadDir(dst + "/missing"); len(es) != 2 || states(sc.run) != "dddd" {
		t.Fatal(len(es), states(sc.run))
	}
	// No way to write there.
	if os.Getuid() != 0 {
		os.Chmod(filepath.Join(dst, "missing"), 0o555)
		defer os.Chmod(filepath.Join(dst, "missing"), 0o755)
		if s := run(takenBoth, dst+"/missing"); s != "ffff" {
			t.Fatal(s)
		}
	}
}

// TestSendFromPhone: what a picker hands over once goes to all servers, and no
// copy stays; without Pro it is offered.
func TestSendFromPhone(t *testing.T) {
	e, hosts, _, wait := severalEnv(t, true, 2)
	u, sc := e.u, &e.u.sendScr
	bought := false
	u.plat.ProState = func() ProState { return ProState{Bought: bought, TrialEnd: time.Now().Add(time.Hour)} }
	for _, send := range []bool{true, false} {
		u.modal = nil
		u.openSeveral(send, hosts)
		if offeredFor(u) != i18n.T("pro.whyseveral") || u.page == PageTransfers || u.page == PageRunMany {
			t.Fatal("no offer")
		}
	}
	u.modal, bought = nil, true
	u.plat.ChooseFiles = func() ([]io.ReadCloser, error) {
		return []io.ReadCloser{namedReader{strings.NewReader("one"), "x.txt"}, namedReader{strings.NewReader("two"), "x.txt"}, namedReader{strings.NewReader("3"), "../../evil"}}, nil
	}
	copies := func() int { l, _ := filepath.Glob(filepath.Join(u.plat.CacheDir, pickedPrefix+"*")); return len(l) }
	u.openSeveral(true, hosts)
	e.frame(360, 740)
	sc.filesBtn.Click()
	wait("files", func() bool { return len(sc.files) == 3 })
	if sc.files[1].name != "x (2).txt" || sc.files[2].name != "evil" || copies() != 1 {
		t.Fatalf("%+v, %d", sc.files, copies())
	}
	dst := t.TempDir()
	sc.taken = takenBoth
	sc.number.Editor.SetText("1")
	sc.dir.Editor.SetText(dst)
	sc.goBtn.Click()
	wait("the end", func() bool { return sc.run != nil && sc.run.ended })
	es, _ := os.ReadDir(dst)
	if states(sc.run) != "ddd" || len(es) != 9 {
		t.Fatal(states(sc.run), len(es))
	}
	e.frame(360, 740)
	u.navigateRoot(PageHome)
	e.frame(360, 740)
	if copies() != 0 || sc.open {
		t.Fatal("copies stay")
	}
	os.Mkdir(filepath.Join(u.plat.CacheDir, pickedPrefix+"123"), 0o700)
	tidyPicked(u.plat.CacheDir)
	if copies() != 0 {
		t.Fatal("copies of the last run stay")
	}
}

func TestCleanOutput(t *testing.T) {
	for in, want := range map[string]string{
		"a\r\nb\r\n\n":                       "a\nb",
		"\x1b[1;31mred\x1b[0m \x1b]0;t\x07x": "red x",
		"10%\r50%\r100%\ndone":               "100%\ndone",
		"a\u202eb\x00c\xff":                  "a\uFFFDb\uFFFDc\uFFFD",
		"":                                   "",
	} {
		if got := cleanOutput([]byte(in)); got != want {
			t.Errorf("%q: %q, not %q", in, got, want)
		}
	}
	if s, more := lastLines("1\n2\n3", 2); s != "2\n3" || !more {
		t.Error(s, more)
	}
	if s, more := lastLines("1\n2", 2); s != "1\n2" || more {
		t.Error(s, more)
	}
}
