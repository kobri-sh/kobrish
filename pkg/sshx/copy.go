package sshx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/ssh"
)

// ErrNoShell means that the server doesn't let this user run commands (SFTP
// only), or that the names can't be passed to its shell safely.
var ErrNoShell = errors.New("no commands on this server")

// copyScript copies $1 to $2, a name that isn't taken. It watches its input,
// which ends when the copy is given up or the connection is lost: cp stops then
// and nothing half done stays.
const copyScript = `command -v cp >/dev/null 2>&1 || exit 1
echo kobrish-copy
if [ -e "$2" ] || [ -L "$2" ]; then echo "$2: File exists" >&2; exit 1; fi
exec 3<&0
cp -pPR -- "$1" "$2" </dev/null & c=$!
{ read -r x <&3; kill $c; } >/dev/null 2>&1 & w=$!
wait $c; s=$?
kill $w 2>/dev/null
[ $s = 0 ] || rm -rf -- "$2"
exit $s`

// CopyPath copies a file or folder on the server itself, so that nothing goes
// through this device. Owner, mode, times and links are kept, as far as the
// user may. to must not exist.
func (c *Conn) CopyPath(ctx context.Context, from, to string) error {
	for _, p := range []string{from, to} {
		// A login shell such as fish or csh reads these differently, even quoted.
		if !strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\\\n\r\x00!") {
			return ErrNoShell
		}
	}
	s, err := c.Client.NewSession()
	if err != nil {
		return err
	}
	defer s.Close()
	stdin, err := s.StdinPipe()
	if err != nil {
		return err
	}
	defer stdin.Close()
	var out, errs limited
	s.Stdout, s.Stderr = &out, &errs
	if err := s.Start("sh -c " + shellQuote(copyScript) + " kobrish " + shellQuote(from) + " " + shellQuote(to)); err != nil {
		return ErrNoShell
	}
	stop := context.AfterFunc(ctx, func() { stdin.Close() })
	defer stop()
	err = s.Wait()
	switch started := bytes.Contains(out.b, []byte("kobrish-copy")); {
	case ctx.Err() != nil:
		return ctx.Err()
	case err == nil && started:
		return nil
	case errors.As(err, new(*ssh.ExitError)) && started:
		if msg := strings.TrimSpace(string(errs.b)); msg != "" {
			return fmt.Errorf("%s", msg)
		}
		return err
	case err == nil || errors.As(err, new(*ssh.ExitError)):
		return ErrNoShell
	}
	return err // the connection was lost
}

// limited keeps the first 4 KiB of what is written to it.
type limited struct{ b []byte }

func (l *limited) Write(p []byte) (int, error) {
	l.b = append(l.b, p[:min(len(p), 4096-len(l.b))]...)
	return len(p), nil
}
