// Package sshtest runs an in-process SSH server for integration tests. It
// supports password/public-key auth, exec (via the local sh), a PTY-less
// "shell" that echoes input, the sftp subsystem rooted at a directory, and
// direct-tcpip forwarding.
package sshtest

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// Server is a running test server.
type Server struct {
	Addr     string
	Port     int
	User     string
	Password string
	HostKey  ssh.Signer
	Root     string

	// Conns counts accepted SSH connections, Execs exec requests (stats
	// polls and other remote commands) and GlobalReqs connection-level
	// requests such as keepalives.
	Conns, Execs, GlobalReqs atomic.Int64

	// RealShell serves bash on a pseudo-terminal instead of the echo shell
	// (manual testing; see TestServe).
	RealShell bool
	env       []string // SetEnv

	// NoForwarding refuses direct-tcpip channels, like AllowTcpForwarding no.
	NoForwarding atomic.Bool

	// NoSFTP ends SFTP right away, like a router without sftp-server.
	NoSFTP atomic.Bool

	mu         sync.Mutex
	kex        []string // see SetKeyExchanges
	change     func(*ssh.ServerConfig)
	lang       string
	authorized []ssh.PublicKey
	ln         net.Listener
}

// ListenAddr is where Start listens; the guide pictures use a fixed port in a
// network namespace of their own.
var ListenAddr = "127.0.0.1:0"

// Start launches a server on 127.0.0.1 serving root over sftp.
func Start(t testing.TB, root string) *Server {
	t.Helper()
	_, pk, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(pk)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", ListenAddr)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{
		Addr: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port,
		User: "tester", Password: "secret", HostKey: signer, Root: root, ln: ln,
	}
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			if c.User() == s.User && string(pw) == s.Password {
				return nil, nil
			}
			return nil, fmt.Errorf("denied")
		},
		PublicKeyCallback: func(c ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			for _, k := range s.authorized {
				if string(k.Marshal()) == string(key.Marshal()) {
					return nil, nil
				}
			}
			return nil, fmt.Errorf("unknown key")
		},
	}
	cfg.AddHostKey(signer)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.handle(c, cfg)
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return s
}

// SetKeyExchanges limits the key exchanges new connections may use.
func (s *Server) SetKeyExchanges(kex ...string) {
	s.mu.Lock()
	s.kex = kex
	s.mu.Unlock()
}

// Change edits the settings new connections get.
func (s *Server) Change(f func(*ssh.ServerConfig)) {
	s.mu.Lock()
	s.change = f
	s.mu.Unlock()
}

// Lang is the LANG a client sent last.
func (s *Server) Lang() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lang
}

// Authorize allows key to log in.
func (s *Server) Authorize(key ssh.PublicKey) {
	s.mu.Lock()
	s.authorized = append(s.authorized, key)
	s.mu.Unlock()
}

func (s *Server) handle(c net.Conn, cfg *ssh.ServerConfig) {
	s.mu.Lock()
	if kex := s.kex; kex != nil {
		cc := *cfg
		cc.KeyExchanges = kex
		cfg = &cc
	}
	if s.change != nil {
		cc := *cfg
		s.change(&cc)
		cfg = &cc
	}
	s.mu.Unlock()
	conn, chans, reqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		c.Close()
		return
	}
	defer conn.Close()
	s.Conns.Add(1)
	go func() {
		for r := range reqs {
			s.GlobalReqs.Add(1)
			if r.WantReply {
				r.Reply(false, nil)
			}
		}
	}()
	for nc := range chans {
		switch nc.ChannelType() {
		case "session":
			ch, creqs, err := nc.Accept()
			if err != nil {
				continue
			}
			go s.session(ch, creqs)
		case "direct-tcpip":
			if s.NoForwarding.Load() {
				nc.Reject(ssh.Prohibited, "open failed")
				continue
			}
			var p struct {
				Host     string
				Port     uint32
				OrigHost string
				OrigPort uint32
			}
			if err := ssh.Unmarshal(nc.ExtraData(), &p); err != nil {
				nc.Reject(ssh.ConnectionFailed, "bad payload")
				continue
			}
			out, err := net.Dial("tcp", net.JoinHostPort(p.Host, strconv.Itoa(int(p.Port))))
			if err != nil {
				nc.Reject(ssh.ConnectionFailed, err.Error())
				continue
			}
			ch, creqs, err := nc.Accept()
			if err != nil {
				out.Close()
				continue
			}
			go ssh.DiscardRequests(creqs)
			go func() {
				defer ch.Close()
				defer out.Close()
				go func() {
					io.Copy(out, ch)
					out.(*net.TCPConn).CloseWrite() // like sshd
				}()
				io.Copy(ch, out)
			}()
		default:
			nc.Reject(ssh.UnknownChannelType, "unsupported")
		}
	}
}

func (s *Server) session(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()
	cols, rows := uint32(80), uint32(24)
	var sh *realShell
	for r := range reqs {
		switch r.Type {
		case "pty-req":
			if c, rw, ok := ptySize(r.Payload); ok {
				cols, rows = c, rw
			}
			r.Reply(true, nil)
		case "window-change":
			if len(r.Payload) >= 8 && sh != nil {
				sh.resize(binary.BigEndian.Uint32(r.Payload), binary.BigEndian.Uint32(r.Payload[4:]))
			}
			if r.WantReply {
				r.Reply(true, nil)
			}
		case "env":
			var kv struct{ Name, Value string }
			if ssh.Unmarshal(r.Payload, &kv) == nil && kv.Name == "LANG" {
				s.mu.Lock()
				s.lang = kv.Value
				s.mu.Unlock()
			}
			r.Reply(true, nil)
		case "subsystem":
			name := string(r.Payload[4:])
			if name != "sftp" {
				r.Reply(false, nil)
				continue
			}
			r.Reply(true, nil)
			if s.NoSFTP.Load() {
				return
			}
			var opts []sftp.ServerOption
			if runtime.GOOS != "windows" { // there it would go before "C:\\..." too
				opts = append(opts, sftp.WithServerWorkingDirectory(s.Root))
			}
			srv, err := sftp.NewServer(ch, opts...)
			if err != nil {
				return
			}
			srv.Serve()
			return
		case "exec":
			s.Execs.Add(1)
			cmdLen := binary.BigEndian.Uint32(r.Payload[:4])
			cmd := string(r.Payload[4 : 4+cmdLen])
			r.Reply(true, nil)
			c := exec.Command("sh", "-c", cmd)
			c.Dir = s.Root
			c.Env = append(os.Environ(), s.environ()...)
			c.Stdout, c.Stderr = ch, ch.Stderr()
			if in, err := c.StdinPipe(); err == nil { // c.Stdin would make Run wait for the client's end of file
				go func() {
					io.Copy(in, ch)
					in.Close()
				}()
			}
			code := 0
			if err := c.Run(); err != nil {
				code = 1
				if ee, ok := err.(*exec.ExitError); ok {
					code = ee.ExitCode()
				}
			}
			ch.SendRequest("exit-status", false, ssh.Marshal(struct{ C uint32 }{uint32(code)}))
			return
		case "shell":
			if s.RealShell {
				var err error
				if sh, err = startRealShell(s.Root, cols, rows, ch); err != nil {
					r.Reply(false, nil)
					return
				}
				r.Reply(true, nil)
				go func() {
					sh.wait()
					ch.SendRequest("exit-status", false, ssh.Marshal(struct{ C uint32 }{0}))
					ch.Close()
				}()
				continue
			}
			r.Reply(true, nil)
			// Echo shell: prints a prompt and echoes every byte back.
			io.WriteString(ch, "$ ")
			buf := make([]byte, 1024)
			for {
				n, err := ch.Read(buf)
				if n > 0 {
					ch.Write(buf[:n])
				}
				if err != nil {
					return
				}
			}
		default:
			if r.WantReply {
				r.Reply(false, nil)
			}
		}
	}
}

// SetEnv adds env to the environment of the commands that start from now on.
func (s *Server) SetEnv(env ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.env = env
}

func (s *Server) environ() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.env
}
