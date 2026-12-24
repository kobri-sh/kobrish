package ui

import (
	"context"
	"errors"
	"time"

	"github.com/kobri-sh/kobrish/pkg/i18n"
	"github.com/kobri-sh/kobrish/pkg/sshx"
)

// Doing something on a server as root, through sudo (sshx.RunRoot). The
// password is asked for each time and never kept (decided).

// rootTimeout covers typing the password and the work itself: systemctl waits
// for a service up to a minute and a half.
const rootTimeout = 5 * time.Minute

// runRoot runs script as root on s. what says in the password dialog what it is
// for. done runs on the frame goroutine.
func (u *UI) runRoot(s *Session, what, script string, args []string, in []byte, done func(out []byte, err error)) {
	conn := s.Conn
	if conn == nil || !s.connected() {
		done(nil, errors.New(i18n.T("conn.disconnected")))
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), rootTimeout)
		defer cancel()
		type answer struct {
			pw string
			ok bool
		}
		out, err := conn.RunRoot(ctx, script, args, in, func(again bool) (string, bool) {
			ch := make(chan answer, 1)
			u.post(func() { u.askRoot(s, what, again, func(pw string, ok bool) { ch <- answer{pw, ok} }) })
			select {
			case a := <-ch:
				return a.pw, a.ok
			case <-ctx.Done():
			case <-conn.Done():
			}
			u.post(func() {
				if u.rootAsk != nil { // nobody waits for the password any more
					u.rootAsk()
				}
			})
			return "", false
		})
		u.post(func() { done(out, err) })
	}()
}

// askRoot asks for the sudo password. answer is called once.
func (u *UI) askRoot(s *Session, what string, again bool, answer func(pw string, ok bool)) {
	if u.locked || u.rootAsk != nil {
		answer("", false)
		return
	}
	reply := func(pw string, ok bool) {
		if u.rootAsk != nil {
			u.rootAsk = nil
			answer(pw, ok)
		}
	}
	d := passwordDialog(what, i18n.F("root.msg", s.Host.Title()), i18n.F("root.password", s.Host.User), reply)
	if again {
		d.Fields[0].Err = i18n.T("root.wrong")
	}
	u.rootAsk = func() {
		reply("", false)
		if u.modal == Modal(d) {
			u.modal = nil
		}
	}
	u.openModal(d)
}

// rootErrText explains why runRoot failed; "" if the user gave up.
func rootErrText(err error) string {
	var re *sshx.RootError
	switch {
	case errors.Is(err, sshx.ErrRootCanceled):
		return ""
	case errors.Is(err, sshx.ErrNoSudo):
		return i18n.T("root.nosudo")
	case errors.Is(err, context.DeadlineExceeded):
		return i18n.T("err.timeout")
	case errors.As(err, &re):
		msg := re.Error()
		if r := []rune(msg); len(r) > 600 {
			msg = "…" + string(r[len(r)-600:])
		}
		if !re.Started {
			return i18n.T("root.refused") + "\n" + i18n.Keep(msg)
		}
		return i18n.Keep(msg)
	}
	return errText(err)
}
