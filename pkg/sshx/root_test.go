package sshx_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/sshx/sshtest"
)

// fakeSudo behaves as sudo -S does: it prompts on stderr, reads one line, and
// asks up to three times. PASS="" is a server that wants no password.
const fakeSudo = `#!/bin/sh
echo "$*" >> "$SUDO_LOG"
while [ "$1" != -- ]; do [ "$1" = -p ] && prompt=$2; shift; done
shift
[ -z "$PASS" ] && exec "$@"
n=0
while [ $n -lt 3 ]; do
  printf %s "$prompt" >&2
  IFS= read -r pw || { echo "sudo: no password was provided" >&2; exit 1; }
  [ "$pw" = "$PASS" ] && exec "$@"
  echo "Sorry, try again." >&2
  n=$((n+1))
done
echo "sudo: 3 incorrect password attempts" >&2
exit 1
`

// sudoServer is a server whose user isn't root and whose sudo is fakeSudo.
func sudoServer(t *testing.T, pass string) (*sshx.Conn, string, string) {
	t.Helper()
	root, bin := t.TempDir(), t.TempDir()
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real // a Mac's is behind a link
	}
	log := filepath.Join(bin, "log")
	os.WriteFile(filepath.Join(bin, "sudo"), []byte(fakeSudo), 0o755)
	os.WriteFile(filepath.Join(bin, "id"), []byte("#!/bin/sh\necho 1000\n"), 0o755)
	srv := sshtest.Start(t, root)
	srv.SetEnv("PATH="+bin+":"+os.Getenv("PATH"), "PASS="+pass, "SUDO_LOG="+log)
	confirms := 0
	c, err := sshx.Dial(context.Background(), cfgFor(srv, &memKnown{m: map[string][2]string{}}, &confirms))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c, root, log
}

func answers(pws ...string) (func(bool) (string, bool), *int) {
	n := new(int)
	return func(again bool) (string, bool) {
		if again != (*n > 0) || *n >= len(pws) {
			return "", false
		}
		*n++
		return pws[*n-1], true
	}, n
}

func TestRunRoot(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	const echo = `cat; echo "$1"`
	t.Run("password", func(t *testing.T) {
		c, _, log := sudoServer(t, "it's s3cret")
		ask, n := answers("wrong", "it's s3cret")
		out, err := c.RunRoot(ctx, echo, []string{"it's $HOME"}, []byte("data\n"), ask)
		if err != nil || string(out) != "data\nit's $HOME\n" || *n != 2 {
			t.Fatalf("%q, %v, asked %d", out, err, *n)
		}
		if b, _ := os.ReadFile(log); strings.Contains(string(b), "s3cret") {
			t.Fatal("the password is on a command line")
		}
	})
	t.Run("no password needed", func(t *testing.T) {
		c, _, _ := sudoServer(t, "")
		ask, n := answers("s3cret")
		out, err := c.RunRoot(ctx, echo, []string{"x"}, []byte("data\n"), ask)
		if err != nil || string(out) != "data\nx\n" || *n != 0 {
			t.Fatalf("%q, %v, asked %d", out, err, *n)
		}
	})
	t.Run("refused", func(t *testing.T) {
		c, _, _ := sudoServer(t, "s3cret")
		ask, _ := answers("a", "b", "c")
		out, err := c.RunRoot(ctx, echo, nil, []byte("data\n"), ask)
		var re *sshx.RootError
		if !errors.As(err, &re) || re.Started || re.Msg != "sudo: 3 incorrect password attempts" || len(out) > 0 {
			t.Fatalf("%q, %v", out, err)
		}
	})
	t.Run("canceled", func(t *testing.T) {
		c, _, _ := sudoServer(t, "s3cret")
		if _, err := c.RunRoot(ctx, echo, nil, nil, func(bool) (string, bool) { return "", false }); err != sshx.ErrRootCanceled {
			t.Fatal(err)
		}
	})
	t.Run("script fails", func(t *testing.T) {
		c, _, _ := sudoServer(t, "s3cret")
		ask, _ := answers("s3cret")
		_, err := c.RunRoot(ctx, "echo broken >&2; exit 7", nil, []byte(strings.Repeat("unread", 1<<18)), ask)
		var re *sshx.RootError
		if !errors.As(err, &re) || !re.Started || re.Status != 7 || re.Msg != "broken" {
			t.Fatal(err)
		}
	})
}

func TestSaveScript(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a script for the server")
	}
	c, root, _ := sudoServer(t, "s3cret")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	real, link := filepath.Join(root, "it's nginx.conf"), filepath.Join(root, "link")
	if err := os.WriteFile(real, []byte("old\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	os.Symlink(real, link)
	was, _ := os.Stat(real)
	save := func(path, old, text string, size int) (string, error) {
		ask, _ := answers("s3cret")
		sum := sha256.Sum256([]byte(old))
		out, err := c.RunRoot(ctx, sshx.SaveScript, []string{path, hex.EncodeToString(sum[:]), strconv.Itoa(size), "20260102-030405"}, []byte(text), ask)
		return strings.TrimSpace(string(out)), err
	}
	status := func(err error) int {
		var re *sshx.RootError
		if errors.As(err, &re) && re.Started {
			return re.Status
		}
		return -1
	}
	content := func() string { b, _ := os.ReadFile(real); return string(b) }

	if _, err := save(link, "something else", "new", 3); status(err) != sshx.SaveChanged || content() != "old\n" {
		t.Fatalf("changed file: %v, %q", err, content())
	}
	if _, err := save(link, "old\n", "ne", 3); err == nil || content() != "old\n" { // the connection was cut
		t.Fatalf("short text: %v, %q", err, content())
	}
	if _, err := save(filepath.Join(root, "none"), "", "x", 1); status(err) != sshx.SaveGone {
		t.Fatalf("no file: %v", err)
	}
	text := "new\nserver { root \\n '$x'; }\n" + strings.Repeat("line\n", 100000)
	bak, err := save(link, "old\n", text, len(text))
	if err != nil || content() != text {
		t.Fatalf("%v, %d bytes", err, len(content()))
	}
	now, _ := os.Stat(real)
	if !os.SameFile(was, now) || now.Mode() != was.Mode() {
		t.Error("another file, or another mode")
	}
	if bak != filepath.Join(root, ".it's nginx.conf.20260102-030405.bak") {
		t.Errorf("copy: %q", bak)
	}
	if b, _ := os.ReadFile(bak); string(b) != "old\n" {
		t.Errorf("the copy holds %q", b)
	}

	// Somebody else's link waits where the copy would go.
	victim := filepath.Join(root, "victim")
	os.WriteFile(victim, []byte("mine\n"), 0o600)
	os.Remove(bak)
	os.Symlink(victim, bak)
	if _, err := save(link, text, "newer", 5); err == nil || content() != text {
		t.Errorf("saved without a copy: %v", err)
	}
	if b, _ := os.ReadFile(victim); string(b) != "mine\n" {
		t.Errorf("the link's target was written: %q", b)
	}
}

// TestRealSudo checks RunRoot against a real sudo. SUDO_SERVER=host:port is a
// throwaway server with the users tester (may use sudo), free (without a
// password) and nobodyx (may not), all with the password "secret pw", and
// /etc/app/app.conf holding "old\n".
func TestRealSudo(t *testing.T) {
	host, port, ok := strings.Cut(os.Getenv("SUDO_SERVER"), ":")
	if !ok {
		t.Skip("set SUDO_SERVER")
	}
	n, _ := strconv.Atoi(port)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	dial := func(user string) *sshx.Conn {
		confirms := 0
		cfg := cfgFor(&sshtest.Server{Addr: host, Port: n, User: user, Password: "secret pw"}, &memKnown{m: map[string][2]string{}}, &confirms)
		c, err := sshx.Dial(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	const who = `id -u; cat`
	c := dial("tester")
	ask, asked := answers("wrong", "secret pw")
	if out, err := c.RunRoot(ctx, who, nil, []byte("data"), ask); err != nil || string(out) != "0\ndata" || *asked != 2 {
		t.Errorf("tester: %q, %v, asked %d", out, err, *asked)
	}
	ask, _ = answers("a", "b", "c")
	_, err := c.RunRoot(ctx, who, nil, []byte("data"), ask)
	t.Logf("wrong passwords: %v", err)
	if err == nil {
		t.Error("let in with a wrong password")
	}
	if _, err := c.RunRoot(ctx, who, nil, nil, func(bool) (string, bool) { return "", false }); err != sshx.ErrRootCanceled {
		t.Errorf("canceled: %v", err)
	}
	ask, asked = answers("x")
	if out, err := dial("free").RunRoot(ctx, who, nil, []byte("data"), ask); err != nil || string(out) != "0\ndata" || *asked != 0 {
		t.Errorf("free: %q, %v, asked %d", out, err, *asked)
	}
	ask, _ = answers("secret pw")
	_, err = dial("nobodyx").RunRoot(ctx, who, nil, []byte("data"), ask)
	t.Logf("not allowed: %v", err)
	var re *sshx.RootError
	if !errors.As(err, &re) || re.Started {
		t.Errorf("nobodyx: %v", err)
	}

	sum := sha256.Sum256([]byte("old\n"))
	ask, _ = answers("secret pw")
	out, err := c.RunRoot(ctx, sshx.SaveScript, []string{"/etc/app/app.conf", hex.EncodeToString(sum[:]), "4", "1"}, []byte("new\n"), ask)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	ask, _ = answers("secret pw")
	st, err := c.RunRoot(ctx, `cat "$1"; stat -c "%a %U %G" "$1"`, []string{"/etc/app/app.conf"}, nil, ask)
	if err != nil || string(st) != "new\n640 root daemon\n" || strings.TrimSpace(string(out)) != "/etc/app/.app.conf.1.bak" {
		t.Errorf("%q, copy %q, %v", st, out, err)
	}
	ask, _ = answers("secret pw")
	_, err = c.RunRoot(ctx, sshx.SaveScript, []string{"/etc/sudoers.d/free", "", "8", "1"}, []byte("garbage\n"), ask)
	t.Logf("broken sudoers: %v", err)
	if !errors.As(err, &re) || re.Status != sshx.SaveSudoers {
		t.Errorf("a broken sudoers file: %v", err)
	}
}
