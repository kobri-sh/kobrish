package sshx_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/sshx/sshtest"
)

// Without a saved password it is asked for, after the server's key was accepted.
func TestAskPassword(t *testing.T) {
	for _, kind := range []string{"password", "keyboard-interactive"} {
		t.Run(kind, func(t *testing.T) {
			defer sshx.ShortHandshake(400 * time.Millisecond)()
			s := sshtest.Start(t, t.TempDir())
			if kind != "password" {
				s.Change(func(c *ssh.ServerConfig) {
					c.PasswordCallback = nil
					c.KeyboardInteractiveCallback = func(_ ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
						a, err := ask("", "", []string{"Password: "}, []bool{false})
						if err != nil || len(a) != 1 || a[0] != s.Password {
							return nil, fmt.Errorf("denied")
						}
						_, err = ask("", "Welcome", nil, nil)
						return nil, err
					}
				})
			}
			saved := ""
			dial := func(answers ...string) (asked []bool, err error) {
				confirms := 0
				cfg := cfgFor(s, &memKnown{m: map[string][2]string{}}, &confirms)
				cfg.Password = saved
				cfg.AskPassword = func(again bool) (string, bool) {
					if confirms != 1 {
						t.Error("asked before the server's key was accepted")
					}
					time.Sleep(600 * time.Millisecond) // the user may take longer than a server
					asked = append(asked, again)
					if len(answers) == 0 {
						return "", false
					}
					a := answers[0]
					answers = answers[1:]
					return a, true
				}
				c, err := sshx.Dial(context.Background(), cfg)
				if err == nil {
					defer c.Close()
					if c.Config().AskPassword != nil {
						t.Error("the connection holds on to AskPassword")
					}
					_, err = c.Run(context.Background(), "echo hello")
				}
				return asked, err
			}
			if asked, err := dial("wrong", s.Password); err != nil || fmt.Sprint(asked) != "[false true]" {
				t.Errorf("second try: %v %v", asked, err)
			}
			if asked, err := dial(); !errors.Is(err, sshx.ErrNoPassword) || len(asked) != 1 {
				t.Errorf("canceled: %v %v", asked, err)
			}
			if asked, err := dial("a", "b", "c", "d"); err == nil || errors.Is(err, sshx.ErrNoPassword) || len(asked) != 3 {
				t.Errorf("always wrong: %v %v", asked, err)
			}
			saved = "old"
			if asked, err := dial("wrong", s.Password); err != nil || fmt.Sprint(asked) != "[false true]" {
				t.Errorf("saved one refused: %v %v", asked, err)
			}
			saved = s.Password
			if asked, err := dial(); err != nil || len(asked) != 0 {
				t.Errorf("saved one right: %v %v", asked, err)
			}
		})
	}
}

// A server that takes the connection and says nothing is given up.
func TestSilentServer(t *testing.T) {
	defer sshx.ShortHandshake(200 * time.Millisecond)()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go io.Copy(io.Discard, c)
		}
	}()
	begin := time.Now()
	_, err = sshx.Dial(context.Background(), sshx.Config{Addr: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, User: "u", Password: "p"})
	if !errors.Is(err, os.ErrDeadlineExceeded) || time.Since(begin) > 5*time.Second {
		t.Errorf("%v after %v", err, time.Since(begin))
	}
}

// The keys of a connection are renewed after a while (OpenSSH's RekeyLimit).
// That doesn't ask about the server's key again.
func TestRekeyKeepsQuiet(t *testing.T) {
	defer sshx.ShortHandshake(300 * time.Millisecond)()
	s := sshtest.Start(t, t.TempDir())
	s.Change(func(c *ssh.ServerConfig) { c.RekeyThreshold = 4 << 10 })
	confirms := 0
	cfg := cfgFor(s, &memKnown{m: map[string][2]string{}}, &confirms)
	cfg.KnownHosts = nil // as the app: what it knew when it began
	c, err := sshx.Dial(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for begin := time.Now(); time.Since(begin) < time.Second; {
		if _, err := c.Run(context.Background(), "echo hello"); err != nil {
			t.Fatal(err)
		}
	}
	if confirms != 1 {
		t.Errorf("asked %d times", confirms)
	}
}
