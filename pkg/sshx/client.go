// Package sshx wraps golang.org/x/crypto/ssh with the connection features the
// app needs: host-key pinning with user confirmation, password/key/agent
// auth, keepalive with latency measurement, PTY shells and lazy SFTP.
package sshx

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// HostKeyRequest asks the user to trust a server key.
type HostKeyRequest struct {
	Host           string // addr:port
	KeyType        string
	Key            string // base64 wire format
	Fingerprint    string // SHA256:...
	Changed        bool   // a different key was pinned before (possible MITM)
	OldFingerprint string
}

// KnownHosts is the pinned-key store, implemented by the app over the vault.
type KnownHosts interface {
	// Lookup returns the pinned key (type, base64 wire format).
	Lookup(host string) (keyType, keyB64 string, ok bool)
	// Pin stores the key for host.
	Pin(host, keyType, keyB64, fingerprint string)
	// Elsewhere reports whether this key is pinned for the same address in another
	// network, or without one: then it is the same machine.
	Elsewhere(hostPort, keyB64 string) bool
}

// Config describes how to reach and authenticate to a server.
type Config struct {
	Addr     string
	Port     int
	User     string
	Password string
	Signer   ssh.Signer
	UseAgent bool
	// AskPassword, when set, is called (off the UI goroutine) once the server's
	// key was accepted, if Password is empty or refused. again: the last one it
	// gave was wrong. It blocks until the user answers.
	AskPassword func(again bool) (pw string, ok bool)

	KnownHosts KnownHosts
	// ConfirmHostKey is called (off the UI goroutine) when the key is unknown
	// or changed. It blocks until the user decides.
	ConfirmHostKey func(HostKeyRequest) bool

	KeepAlive time.Duration
	Timeout   time.Duration
	// Idle, when set, reports that nobody is looking (the app draws no
	// frames). Keepalives then go out every IdleKeepAlive instead, which
	// spares the radio and battery; Poke restores the normal pace at once.
	Idle func() bool
	// Patient keeps a connection that stopped answering while the server can't
	// be reached (patient.go). OnSilent is called when Silent changes.
	Patient  bool
	OnSilent func()
	// Requests is how much of a file is under way at the same time over SFTP, in
	// packets of 32 KB (64 if 0). Many connections at once need less of it each.
	Requests int

	// Via, when set, is the way to a server that isn't always reached directly
	// (route.go).
	Via      *Route
	ViaQuiet bool // don't ask for the gate's password again

	keySeen func() // the server's key was accepted
}

// IdleKeepAlive is the keepalive interval while Config.Idle reports true.
// It stays well under common NAT and firewall idle timeouts. (A variable
// only so tests can shorten it.)
var IdleKeepAlive = 2 * time.Minute

// HostPort returns "addr:port".
func (c Config) HostPort() string {
	port := c.Port
	if port == 0 {
		port = 22
	}
	return net.JoinHostPort(c.Addr, strconv.Itoa(port))
}

// KnownAs is the name the server's key is kept under.
func (c Config) KnownAs() string {
	if c.Via != nil {
		return c.HostPort() + " via " + c.Via.ID
	}
	return c.HostPort()
}

// ErrHostKeyRejected is returned when the user refuses the server key.
var ErrHostKeyRejected = errors.New("host key rejected")

// Conn is a live SSH connection.
type Conn struct {
	Client *ssh.Client
	cfg    Config
	gated  *gatedConn // set if it goes through a gate

	latency atomic.Int64 // nanoseconds
	authBy  string

	sftpMu sync.Mutex
	sftp   *sftp.Client

	langOnce sync.Once // locale.go
	langName string

	silent  atomic.Bool // patient.go
	beating atomic.Bool // a keepalive is in flight (kahub.go)
	done    chan struct{}
	once    sync.Once
	errMu   sync.Mutex
	err     error
	onClose []func(error)
}

// ErrNoLogin means that Config has no password, key or agent to log in with.
var ErrNoLogin = errors.New("no authentication method configured")

// ErrNoPassword means that AskPassword got none.
var ErrNoPassword = errors.New("no password given")

// handshakeTimeout is how long a server may take from the open connection to the
// finished login, not counting the time a question waits for the user. Without
// it one that accepts connections and says nothing would never be given up.
var handshakeTimeout = time.Minute

// passwordTries is how often AskPassword is called; servers allow 6 by default.
const passwordTries = 3

// HostKey asks a server for its key and hangs up before any login. Nothing but
// the key is asked for: cfg's password and keys aren't sent.
func HostKey(ctx context.Context, cfg Config) (got HostKeyRequest, err error) {
	cfg.Signer, cfg.UseAgent, cfg.AskPassword, cfg.KnownHosts = nil, false, nil, nil
	cfg.Password = "-" // never used: the key is refused first
	seen := false
	cfg.ConfirmHostKey = func(r HostKeyRequest) bool {
		got, seen = r, true
		return false
	}
	c, err := Dial(ctx, cfg)
	if err == nil { // can't be
		c.Close()
		return got, ErrHostKeyRejected
	}
	if seen {
		return got, nil
	}
	return got, err
}

// Dial connects and authenticates.
func Dial(ctx context.Context, cfg Config) (*Conn, error) {
	if cfg.Timeout == 0 {
		cfg.Timeout = 15 * time.Second
	}
	if cfg.Signer == nil && !cfg.UseAgent && cfg.Password == "" && cfg.AskPassword == nil {
		return nil, ErrNoLogin
	}
	if cfg.Via != nil {
		return cfg.Via.dial(ctx, cfg)
	}
	// No TCP keepalive: the SSH keepalive already detects dead connections, and
	// Go's default (a probe every 15 s of silence) would wake a phone's radio far
	// more often than needed.
	d := net.Dialer{Timeout: cfg.Timeout, KeepAlive: -1}
	raw, err := d.DialContext(ctx, "tcp", cfg.HostPort())
	if err != nil {
		return nil, err
	}
	return dialOver(ctx, cfg, raw)
}

// dialOver authenticates over raw, which it closes if that fails.
func dialOver(ctx context.Context, cfg Config, raw net.Conn) (*Conn, error) {
	var authMethods []ssh.AuthMethod
	authBy := ""
	if cfg.Signer != nil {
		authMethods = append(authMethods, ssh.PublicKeys(cfg.Signer))
		authBy = cfg.Signer.PublicKey().Type()
	}
	var agentConn net.Conn
	if cfg.UseAgent {
		if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
			if c, err := net.Dial("unix", sock); err == nil {
				agentConn = c
				authMethods = append(authMethods, ssh.PublicKeysCallback(agent.NewClient(c).Signers))
				if authBy == "" {
					authBy = "agent"
				}
			}
		}
	}
	if cfg.Password != "" && cfg.AskPassword == nil {
		pw := cfg.Password
		authMethods = append(authMethods,
			ssh.Password(pw),
			ssh.KeyboardInteractive(func(name, instruction string, questions []string, echos []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range questions {
					answers[i] = pw
				}
				return answers, nil
			}))
		if authBy == "" {
			authBy = "password"
		}
	}
	if agentConn != nil {
		defer agentConn.Close()
	}
	asking := func(bool) {} // set once the handshake is on
	noPassword := false
	if cfg.AskPassword != nil {
		asked, saved, tries := 0, cfg.Password, passwordTries
		if saved != "" {
			tries++
		}
		ask := func() (string, error) {
			if pw := saved; pw != "" {
				saved = ""
				return pw, nil
			}
			if noPassword || asked == passwordTries {
				return "", ErrNoPassword
			}
			asked++
			asking(true)
			pw, ok := cfg.AskPassword(asked > 1)
			asking(false)
			if !ok {
				noPassword = true
				return "", ErrNoPassword
			}
			return pw, nil
		}
		authMethods = append(authMethods,
			ssh.RetryableAuthMethod(ssh.PasswordCallback(ask), tries),
			ssh.RetryableAuthMethod(ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
				answers := make([]string, len(questions))
				if len(questions) == 0 {
					return answers, nil
				}
				pw, err := ask()
				for i := range answers {
					answers[i] = pw
				}
				return answers, err
			}), tries))
		if authBy == "" {
			authBy = "password"
		}
	}
	if len(authMethods) == 0 {
		raw.Close()
		return nil, ErrNoLogin
	}

	hostPort := cfg.HostPort()
	if confirm := cfg.ConfirmHostKey; confirm != nil {
		cfg.ConfirmHostKey = func(r HostKeyRequest) bool {
			asking(true)
			defer asking(false)
			return confirm(r)
		}
	}
	sc := &ssh.ClientConfig{
		User:            cfg.User,
		Auth:            authMethods,
		HostKeyCallback: hostKeyCallback(cfg, cfg.KnownAs()),
		Timeout:         cfg.Timeout,
		// Our copy of the library puts post-quantum key exchanges and host
		// keys first by itself.
		Config: ssh.Config{Ciphers: ciphers},
	}
	if cfg.KnownHosts != nil {
		if t, _, ok := cfg.KnownHosts.Lookup(cfg.KnownAs()); ok {
			// Ask for the pinned algorithm so the server presents the same key.
			sc.HostKeyAlgorithms = algorithmsFor(t)
		}
	}

	if cfg.Patient {
		persist(raw)
	}
	// Abort the handshake if ctx is cancelled.
	hctx, abort := context.WithCancel(ctx)
	defer abort()
	stop := context.AfterFunc(hctx, func() { raw.Close() })
	var late atomic.Bool
	watch := time.AfterFunc(handshakeTimeout, func() { late.Store(true); abort() })
	var mu sync.Mutex
	over := false
	asking = func(on bool) {
		mu.Lock()
		defer mu.Unlock()
		watch.Stop()
		if !on && !over {
			watch.Reset(handshakeTimeout)
		}
	}
	start := time.Now()
	cc, chans, reqs, err := handshake(hctx, raw, hostPort, sc)
	stop()
	mu.Lock()
	over = true
	watch.Stop()
	mu.Unlock()
	if err != nil {
		raw.Close()
		switch {
		case late.Load():
			return nil, fmt.Errorf("no answer from the server: %w", os.ErrDeadlineExceeded)
		case noPassword:
			return nil, ErrNoPassword
		}
		return nil, err
	}
	cfg.AskPassword, cfg.keySeen = nil, nil // they hold on to who asked
	c := &Conn{Client: ssh.NewClient(cc, chans, reqs), cfg: cfg, done: make(chan struct{}), authBy: authBy}
	c.gated, _ = raw.(*gatedConn)
	c.latency.Store(int64(time.Since(start) / 4)) // rough until first keepalive
	go func() {
		err := c.Client.Wait()
		c.finish(err)
	}()
	// Measure once right away so the UI gets a real latency quickly; beat
	// then schedules the regular keepalives (kahub.go).
	go c.beat()
	return c, nil
}

// handshake is ssh.NewClientConn, given up when ctx ends. Closing a TCP connection
// ends it at once; inside a gate's only the other side's answer does.
func handshake(ctx context.Context, raw net.Conn, addr string, sc *ssh.ClientConfig) (ssh.Conn, <-chan ssh.NewChannel, <-chan *ssh.Request, error) {
	if _, ok := raw.(*gatedConn); !ok {
		return ssh.NewClientConn(raw, addr, sc)
	}
	type result struct {
		c     ssh.Conn
		chans <-chan ssh.NewChannel
		reqs  <-chan *ssh.Request
		err   error
	}
	got := make(chan result, 1)
	go func() {
		c, chans, reqs, err := ssh.NewClientConn(raw, addr, sc)
		got <- result{c, chans, reqs, err}
	}()
	select {
	case r := <-got:
		return r.c, r.chans, r.reqs, r.err
	case <-ctx.Done():
		go func() {
			if r := <-got; r.err == nil {
				r.c.Close()
			}
		}()
		return nil, nil, nil, ctx.Err()
	}
}

// ciphers are the ones the library uses by default, 256-bit keys first: half
// of a key's strength is what a quantum computer leaves (Grover). The 128-bit
// ones stay for servers with nothing else.
var ciphers = func() []string {
	first := []string{ssh.CipherAES256GCM, ssh.CipherChaCha20Poly1305, ssh.CipherAES256CTR}
	if runtime.GOARCH == "arm" { // no AES instructions in Go's code there
		first[0], first[1] = first[1], first[0]
	}
	for _, c := range ssh.SupportedAlgorithms().Ciphers {
		if !slices.Contains(first, c) {
			first = append(first, c)
		}
	}
	return first
}()

func algorithmsFor(keyType string) []string {
	switch keyType {
	case ssh.KeyAlgoRSA:
		return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA}
	default:
		return []string{keyType}
	}
}

func hostKeyCallback(cfg Config, hostPort string) ssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key ssh.PublicKey) (err error) {
		defer func() {
			if err == nil && cfg.keySeen != nil {
				cfg.keySeen()
			}
		}()
		fp := ssh.FingerprintSHA256(key)
		b64 := base64.StdEncoding.EncodeToString(key.Marshal())
		req := HostKeyRequest{Host: hostPort, KeyType: key.Type(), Key: b64, Fingerprint: fp}
		if cfg.KnownHosts != nil {
			if _, pinned, ok := cfg.KnownHosts.Lookup(hostPort); ok {
				if pinned == b64 {
					return nil
				}
				req.Changed = true
				if raw, err := base64.StdEncoding.DecodeString(pinned); err == nil {
					if old, err := ssh.ParsePublicKey(raw); err == nil {
						req.OldFingerprint = ssh.FingerprintSHA256(old)
					}
				}
			} else if cfg.KnownHosts.Elsewhere(cfg.HostPort(), b64) {
				cfg.KnownHosts.Pin(hostPort, key.Type(), b64, fp)
				return nil
			}
		}
		if cfg.ConfirmHostKey == nil || !cfg.ConfirmHostKey(req) {
			return ErrHostKeyRejected
		}
		if cfg.KnownHosts != nil {
			cfg.KnownHosts.Pin(hostPort, key.Type(), b64, fp)
		}
		return nil
	}
}

// untilAligned is the time from now to the next multiple of d on the wall
// clock. Every connection with the same interval wakes at the same moments,
// so a phone's radio powers up once per interval for all sessions instead
// of once per session at scattered times. A tick closer than d/4 is skipped
// so a fresh connection doesn't ping twice in quick succession.
func untilAligned(now time.Time, d time.Duration) time.Duration {
	next := now.Truncate(d).Add(d)
	if next.Sub(now) < d/4 {
		next = next.Add(d)
	}
	return next.Sub(now)
}

// Poke sends a keepalive now (and, through it, picks the normal interval
// again after an idle spell). Coming back from the background, it finds a
// connection that died meanwhile at once instead of at the next tick.
func (c *Conn) Poke() {
	select {
	case <-c.done:
	default:
		hub.schedule(c, time.Now())
	}
}

// ping asks the server for a sign of life. If none came in time it returns
// errSilent and where the answer will still arrive.
func (c *Conn) ping(timeout time.Duration) (<-chan error, error) {
	res := make(chan error, 1)
	start := time.Now()
	go func() {
		_, _, err := c.Client.SendRequest("keepalive@openssh.com", true, nil)
		res <- err
	}()
	select {
	case err := <-res:
		// Servers reply with failure to unknown requests; any reply is alive.
		// SendRequest only errors when the transport is gone.
		if err != nil {
			return nil, err
		}
		c.latency.Store(int64(time.Since(start)))
		return nil, nil
	case <-time.After(timeout * 2):
		return res, errSilent
	case <-c.done:
		return nil, io.EOF
	}
}

// Latency returns the last measured round-trip time.
func (c *Conn) Latency() time.Duration { return time.Duration(c.latency.Load()) }

// AuthMethod describes what authenticated the session (e.g. "ssh-ed25519").
func (c *Conn) AuthMethod() string { return c.authBy }

// Config returns the dial configuration.
func (c *Conn) Config() Config { return c.cfg }

// Gate is the gate the connection goes through, nil without one.
func (c *Conn) Gate() *Gate {
	if c.gated == nil {
		return nil
	}
	return c.gated.g
}

// Done is closed when the connection ends.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Err returns why the connection ended.
func (c *Conn) Err() error {
	c.errMu.Lock()
	defer c.errMu.Unlock()
	return c.err
}

// OnClose registers f to run when the connection ends.
func (c *Conn) OnClose(f func(error)) {
	c.errMu.Lock()
	defer c.errMu.Unlock()
	c.onClose = append(c.onClose, f)
}

func (c *Conn) finish(err error) {
	c.once.Do(func() {
		c.errMu.Lock()
		c.err = err
		fns := c.onClose
		c.errMu.Unlock()
		close(c.done)
		hub.remove(c)
		for _, f := range fns {
			f(err)
		}
	})
}

// Close terminates the connection.
func (c *Conn) Close() error {
	c.sftpMu.Lock()
	if c.sftp != nil {
		c.sftp.Close()
		c.sftp = nil
	}
	c.sftpMu.Unlock()
	err := c.Client.Close()
	c.finish(nil)
	return err
}

// Abort drops the connection without a word to the server, which Close could
// wait for when nothing gets through.
func (c *Conn) Abort() {
	c.finish(nil)
	c.Client.Close()
}

// drain is io.Discard with a small buffer. Each open channel keeps one for as
// long as it lives, to wait for error output that hardly ever comes, and
// io.Discard's is 8 KiB.
type drain struct{}

func (drain) Write(p []byte) (int, error) { return len(p), nil }

func (drain) ReadFrom(r io.Reader) (n int64, err error) {
	buf := make([]byte, 256)
	for {
		m, err := r.Read(buf)
		n += int64(m)
		if err == io.EOF {
			return n, nil
		}
		if err != nil {
			return n, err
		}
	}
}

// SFTP returns a shared SFTP client, opening it on first use.
func (c *Conn) SFTP() (*sftp.Client, error) {
	c.sftpMu.Lock()
	defer c.sftpMu.Unlock()
	if c.sftp != nil {
		return c.sftp, nil
	}
	cl, err := sftp.NewClient(c.Client,
		sftp.UseConcurrentReads(true),
		sftp.UseConcurrentWrites(true),
		sftp.MaxConcurrentRequestsPerFile(cmp.Or(c.cfg.Requests, 64)),
		sftp.CopyStderrTo(drain{}))
	if err != nil {
		return nil, err
	}
	c.sftp = cl
	go func() {
		cl.Wait()
		c.sftpMu.Lock()
		if c.sftp == cl {
			c.sftp = nil
		}
		c.sftpMu.Unlock()
	}()
	return cl, nil
}

// Run executes cmd and returns stdout (stderr is appended on failure).
func (c *Conn) Run(ctx context.Context, cmd string) ([]byte, error) {
	s, err := c.Client.NewSession()
	if err != nil {
		return nil, err
	}
	defer s.Close()
	var out, errb bytes.Buffer
	s.Stdout, s.Stderr = &out, &errb
	stop := context.AfterFunc(ctx, func() { s.Close() })
	defer stop()
	if err := s.Run(cmd); err != nil {
		if errb.Len() > 0 {
			return out.Bytes(), fmt.Errorf("%w: %s", err, bytes.TrimSpace(errb.Bytes()))
		}
		return out.Bytes(), err
	}
	return out.Bytes(), nil
}

// Shell is an interactive PTY session.
type Shell struct {
	sess   *ssh.Session
	Stdin  io.WriteCloser
	Stdout io.Reader
}

// OpenShell starts a login shell on a PTY of the given size.
func (c *Conn) OpenShell(cols, rows int) (*Shell, error) {
	lang := c.lang()
	s, err := c.Client.NewSession()
	if err != nil {
		return nil, err
	}
	modes := ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 115200,
		ssh.TTY_OP_OSPEED: 115200,
	}
	s.Setenv("LANG", lang)
	s.Setenv("COLORTERM", "truecolor")
	if err := s.RequestPty("xterm-256color", rows, cols, modes); err != nil {
		s.Close()
		return nil, err
	}
	in, err := s.StdinPipe()
	if err != nil {
		s.Close()
		return nil, err
	}
	out, err := s.StdoutPipe()
	if err != nil {
		s.Close()
		return nil, err
	}
	s.Stderr = drain{} // PTY merges stderr into stdout
	if err := s.Shell(); err != nil {
		s.Close()
		return nil, err
	}
	return &Shell{sess: s, Stdin: in, Stdout: out}, nil
}

// Resize informs the server of a new terminal size.
func (s *Shell) Resize(cols, rows int) error { return s.sess.WindowChange(rows, cols) }

// Wait blocks until the remote shell exits.
func (s *Shell) Wait() error { return s.sess.Wait() }

// Close ends the shell session.
func (s *Shell) Close() error { return s.sess.Close() }
