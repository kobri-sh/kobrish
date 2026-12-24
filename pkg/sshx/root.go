package sshx

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"
)

// Running a script as root through sudo.
//
// The password goes to sudo's standard input and only when sudo asks for it:
// never into a command line (other users can read those), and never where the
// script would take it for its own input, as on servers where sudo asks for
// none. The script says when it started; what it reads is sent only then.

var (
	// ErrRootCanceled means that the user didn't give the password.
	ErrRootCanceled = errors.New("canceled")
	// ErrNoSudo means that the server has no sudo.
	ErrNoSudo = errors.New("sudo isn't installed on this server")
)

// RootError is a script that failed, or, when it never started, sudo's refusal.
type RootError struct {
	Started bool
	Status  int
	Msg     string // what was written to stderr
}

func (e *RootError) Error() string {
	if e.Msg != "" {
		return e.Msg
	}
	return "exit status " + strconv.Itoa(e.Status)
}

const noSudoStatus = 90

// $1 is the script, $2 the prompt, the rest are the script's arguments. -k:
// ask even if the password was given a moment ago.
const rootWrap = `s=$1 p=$2; shift 2
if [ "$(id -u)" = 0 ]; then exec sh -c "$s" kobrish "$@"; fi
command -v sudo >/dev/null 2>&1 || exit 90
LC_ALL=C exec sudo -k -S -p "$p" -- sh -c "$s" kobrish "$@"`

// RunRoot runs a POSIX shell script as root, with args as $1 and on, and in as
// its input, and returns its output. ask is called when sudo wants the user's
// password, with again after a wrong one; it may block, and returns false to
// give up. The script's own failure is a *RootError.
func (c *Conn) RunRoot(ctx context.Context, script string, args []string, in []byte, ask func(again bool) (string, bool)) ([]byte, error) {
	var r [12]byte
	if _, err := rand.Read(r[:]); err != nil {
		return nil, err
	}
	mark := "kobrish-" + hex.EncodeToString(r[:])
	cmd := "sh -c " + shellQuote(rootWrap) + " kobrish " + shellQuote("echo "+mark+"\n"+script) + " " + mark
	for _, a := range args {
		cmd += " " + shellQuote(a)
	}

	s, err := c.Client.NewSession()
	if err != nil {
		return nil, err
	}
	defer s.Close()
	stdin, err := s.StdinPipe()
	if err != nil {
		return nil, err
	}
	out := &rootOut{mark: []byte(mark + "\n"), started: func() {
		go func() { // the script may end without reading it all
			stdin.Write(in)
			stdin.Close()
		}()
	}}
	asked, canceled := 0, false
	errs := &rootErr{mark: []byte(mark), prompt: func() {
		if canceled {
			return
		}
		asked++
		pw, ok := ask(asked > 1)
		if !ok || strings.ContainsAny(pw, "\r\n\x00") {
			canceled = true
			s.Close()
			return
		}
		stdin.Write([]byte(pw + "\n"))
	}}
	s.Stdout, s.Stderr = out, errs
	stop := context.AfterFunc(ctx, func() { s.Close() })
	defer stop()
	if err := s.Start(cmd); err != nil {
		return nil, err
	}
	err = s.Wait() // the two writers are done after it
	switch {
	case canceled:
		return nil, ErrRootCanceled
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case err == nil:
		return out.buf, nil
	}
	var exit *ssh.ExitError
	if !errors.As(err, &exit) {
		return out.buf, err
	}
	if !out.on && exit.ExitStatus() == noSudoStatus {
		return nil, ErrNoSudo
	}
	return out.buf, &RootError{Started: out.on, Status: exit.ExitStatus(), Msg: errs.text()}
}

// rootOut takes the script's output, which begins after the mark.
type rootOut struct {
	mark    []byte
	on      bool
	started func()
	buf     []byte
}

const maxRootOut = 4 << 20

func (o *rootOut) Write(p []byte) (int, error) {
	o.buf = append(o.buf, p[:min(len(p), max(0, maxRootOut-len(o.buf)))]...)
	if !o.on {
		if i := bytes.Index(o.buf, o.mark); i >= 0 {
			o.on = true
			o.buf = append([]byte(nil), o.buf[i+len(o.mark):]...)
			o.started()
		}
	}
	return len(p), nil
}

// rootErr takes stderr and looks for sudo's prompt in it.
type rootErr struct {
	mark   []byte
	prompt func()
	buf    []byte
	from   int // prompts before it were seen
}

func (e *rootErr) Write(p []byte) (int, error) {
	e.buf = append(e.buf, p[:min(len(p), max(0, 64<<10-len(e.buf)))]...)
	for {
		i := bytes.Index(e.buf[e.from:], e.mark)
		if i < 0 {
			return len(p), nil
		}
		e.from += i + len(e.mark)
		e.prompt()
	}
}

// text is stderr without the prompts and what sudo says between them.
func (e *rootErr) text() string {
	var keep []string
	for _, l := range strings.Split(strings.ReplaceAll(string(e.buf), string(e.mark), "\n"), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || l == "Sorry, try again." || strings.HasPrefix(l, "[sudo:") || strings.HasPrefix(l, "] Password") ||
			strings.HasPrefix(l, "sudo: Authentication failed, try again") {
			continue
		}
		keep = append(keep, l)
	}
	return strings.Join(keep, "\n")
}

// How SaveScript fails, as exit statuses.
const (
	SaveGone    = 12 // not a file any more
	SaveChanged = 13 // not the text it was opened with
	SaveSudoers = 16 // sudo couldn't read it, which would lock everyone out
)

// SaveScript replaces the text of a file that belongs to someone else. $1 is
// the path, $2 the SHA-256 of the text it should hold ("" = whatever it is),
// $3 the size of the new text, which it reads, and $4 a stamp for the name of
// the copy it keeps, which it prints.
//
// All of the text is there before the file is touched, so a lost connection
// can't cut it short. Writing into the file keeps its owner, mode and links.
// The copy's name starts with a dot: programs that read every file of a folder
// (nginx's sites-enabled/*) don't take it for one of theirs.
// It must be a new file (set -C): in a folder that others may write to, a link
// waiting under that name would send root's copy somewhere else.
const SaveScript = `umask 077
p=$1 sum=$2 size=$3 stamp=$4
r=$(readlink -f "$p" 2>/dev/null) && [ -n "$r" ] && p=$r
[ -f "$p" ] || exit 12
if [ -n "$sum" ] && command -v sha256sum >/dev/null 2>&1; then
  set -- $(sha256sum < "$p")
  [ "$1" = "$sum" ] || exit 13
fi
t=$(mktemp) || exit 14
trap 'rm -f "$t"' EXIT
cat > "$t" || exit 14
[ "$(wc -c < "$t" | tr -d " ")" = "$size" ] || exit 15
case "$p" in
/etc/sudoers|/etc/sudoers.d/*)
  if command -v visudo >/dev/null 2>&1; then visudo -c -f "$t" >&2 || exit 16; fi ;;
esac
b=$(dirname "$p")/.$(basename "$p").$stamp.bak
(set -C; : > "$b") && cp -p "$p" "$b" || exit 17
cat "$t" > "$p" || { cat "$b" > "$p"; exit 18; }
echo "$b"`
