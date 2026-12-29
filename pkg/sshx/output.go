package sshx

import (
	"context"
	"errors"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// Output is what a command wrote, on both streams, and how it ended.
type Output struct {
	Text []byte // its end, if there was more than asked for
	Cut  bool   // the start is missing
	Code int    // the exit status
}

// tail keeps the last max bytes written to it.
type tail struct {
	mu  sync.Mutex
	b   []byte
	max int
	cut bool
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := len(p)
	if n > t.max {
		p, t.cut = p[n-t.max:], true
	}
	if t.b = append(t.b, p...); len(t.b) > 2*t.max {
		t.trim()
	}
	return n, nil
}

func (t *tail) trim() {
	if len(t.b) > t.max {
		t.b, t.cut = append(t.b[:0], t.b[len(t.b)-t.max:]...), true
	}
}

// Output runs cmd without a terminal and with nothing to read, and returns the last max bytes of
// what it wrote. A status other than 0 isn't an error; err says that the command
// couldn't be run or didn't end by itself. When ctx ends it is told to stop.
func (c *Conn) Output(ctx context.Context, cmd string, max int) (Output, error) {
	s, err := c.Client.NewSession()
	if err != nil {
		return Output{}, err
	}
	defer s.Close()
	out := &tail{max: max}
	s.Stdout, s.Stderr = out, out
	ended := make(chan struct{})
	defer close(ended)
	stop := context.AfterFunc(ctx, func() {
		s.Signal(ssh.SIGTERM) // OpenSSH 7.9 and later pass it on
		select {
		case <-ended:
		case <-time.After(time.Second):
			s.Close()
		}
	})
	defer stop()
	err = s.Run(cmd)
	out.mu.Lock()
	defer out.mu.Unlock()
	out.trim()
	o := Output{Text: append([]byte(nil), out.b...), Cut: out.cut}
	if ctx.Err() != nil {
		return o, ctx.Err()
	}
	var exit *ssh.ExitError
	if errors.As(err, &exit) && exit.Signal() == "" {
		o.Code, err = exit.ExitStatus(), nil
	}
	return o, err
}
