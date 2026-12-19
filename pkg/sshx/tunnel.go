package sshx

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
)

// Tunnel kinds (mirror store.Tunnel*).
const (
	Local   = "local"
	Remote  = "remote"
	Dynamic = "dynamic"
)

// TunnelSpec describes a port forward.
type TunnelSpec struct {
	Kind       string
	BindAddr   string
	BindPort   int
	TargetHost string
	TargetPort int
}

// String renders the forward like the ssh(1) flag.
func (s TunnelSpec) String() string {
	bind := net.JoinHostPort(s.bindAddr(), strconv.Itoa(s.BindPort))
	target := net.JoinHostPort(s.TargetHost, strconv.Itoa(s.TargetPort))
	switch s.Kind {
	case Remote:
		return "-R " + bind + ":" + target
	case Dynamic:
		return "-D " + bind
	default:
		return "-L " + bind + ":" + target
	}
}

func (s TunnelSpec) bindAddr() string {
	if s.BindAddr == "" {
		return "127.0.0.1"
	}
	return s.BindAddr
}

// Tunnel is a running port forward.
type Tunnel struct {
	Spec   TunnelSpec
	ln     net.Listener
	active atomic.Int32
	total  atomic.Int64
	bytes  atomic.Int64
	wg     sync.WaitGroup
	closed atomic.Bool
	errMu  sync.Mutex
	err    error
	done   chan struct{}
}

// AddrInUse reports that a local port is taken, by this or another program.
func AddrInUse(err error) bool {
	const wsaEADDRINUSE = syscall.Errno(10048) // Windows
	return errors.Is(err, syscall.EADDRINUSE) || runtime.GOOS == "windows" && errors.Is(err, wsaEADDRINUSE)
}

// StartTunnel opens the listener and begins forwarding.
func StartTunnel(c *Conn, spec TunnelSpec) (*Tunnel, error) {
	if spec.BindPort < 0 || spec.BindPort > 65535 {
		return nil, fmt.Errorf("invalid bind port %d", spec.BindPort)
	}
	bind := net.JoinHostPort(spec.bindAddr(), strconv.Itoa(spec.BindPort))
	var (
		ln  net.Listener
		err error
	)
	switch spec.Kind {
	case Remote:
		ln, err = c.Client.Listen("tcp", bind)
	case Local, Dynamic, "":
		ln, err = net.Listen("tcp", bind)
	default:
		return nil, fmt.Errorf("unknown tunnel kind %q", spec.Kind)
	}
	if err != nil {
		return nil, err
	}
	if spec.BindPort == 0 {
		if a, ok := ln.Addr().(*net.TCPAddr); ok {
			spec.BindPort = a.Port
		}
	}
	t := &Tunnel{Spec: spec, ln: ln, done: make(chan struct{})}
	go t.serve(c)
	go func() {
		select {
		case <-c.Done():
			t.fail(errors.New("connection closed"))
		case <-t.done:
		}
	}()
	return t, nil
}

func (t *Tunnel) serve(c *Conn) {
	for {
		in, err := t.ln.Accept()
		if err != nil {
			t.fail(err)
			return
		}
		t.wg.Add(1)
		t.active.Add(1)
		t.total.Add(1)
		go func() {
			defer t.wg.Done()
			defer t.active.Add(-1)
			defer in.Close()
			var out net.Conn
			var err error
			target := net.JoinHostPort(t.Spec.TargetHost, strconv.Itoa(t.Spec.TargetPort))
			switch t.Spec.Kind {
			case Remote:
				out, err = net.Dial("tcp", target)
			case Dynamic:
				target, err = socks5Handshake(in)
				if err == nil {
					out, err = c.Client.Dial("tcp", target)
					socks5Reply(in, err)
				}
			default:
				out, err = c.Client.Dial("tcp", target)
			}
			if err != nil {
				return
			}
			defer out.Close()
			finished := make(chan struct{})
			defer close(finished)
			go func() {
				select {
				case <-c.Done(): // an idle program would otherwise wait for ever
					in.Close()
					out.Close()
				case <-finished:
				}
			}()
			t.pipe(in, out)
		}()
	}
}

// counter counts what is written as it goes, so a long transfer shows up.
type counter struct {
	io.Writer
	n *atomic.Int64
}

func (c counter) Write(p []byte) (int, error) {
	n, err := c.Writer.Write(p)
	c.n.Add(int64(n))
	return n, err
}

func (t *Tunnel) pipe(a, b net.Conn) {
	done := make(chan struct{}, 2)
	cp := func(dst, src net.Conn) {
		io.Copy(counter{dst, &t.bytes}, src)
		if cw, ok := dst.(interface{ CloseWrite() error }); ok {
			cw.CloseWrite()
		}
		done <- struct{}{}
	}
	go cp(a, b)
	go cp(b, a)
	<-done
	<-done
}

func (t *Tunnel) fail(err error) {
	if t.closed.Swap(true) {
		return
	}
	t.errMu.Lock()
	t.err = err
	t.errMu.Unlock()
	t.ln.Close()
	close(t.done)
}

// Close stops the listener; open connections finish on their own.
func (t *Tunnel) Close() { t.fail(nil) }

// Done is closed when the tunnel stops.
func (t *Tunnel) Done() <-chan struct{} { return t.done }

// Err is the reason the tunnel stopped (nil when closed by the user).
func (t *Tunnel) Err() error {
	t.errMu.Lock()
	defer t.errMu.Unlock()
	if errors.Is(t.err, net.ErrClosed) {
		return nil
	}
	return t.err
}

// Stats returns active connections, total connections and bytes moved.
func (t *Tunnel) Stats() (active int, total int64, bytes int64) {
	return int(t.active.Load()), t.total.Load(), t.bytes.Load()
}

// socks5Handshake implements the no-auth CONNECT subset of RFC 1928.
func socks5Handshake(c net.Conn) (string, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(c, hdr[:]); err != nil {
		return "", err
	}
	if hdr[0] != 5 {
		return "", errors.New("socks: unsupported version")
	}
	methods := make([]byte, hdr[1])
	if _, err := io.ReadFull(c, methods); err != nil {
		return "", err
	}
	if _, err := c.Write([]byte{5, 0}); err != nil {
		return "", err
	}
	var req [4]byte
	if _, err := io.ReadFull(c, req[:]); err != nil {
		return "", err
	}
	if req[1] != 1 {
		c.Write([]byte{5, 7, 0, 1, 0, 0, 0, 0, 0, 0})
		return "", errors.New("socks: only CONNECT is supported")
	}
	var host string
	switch req[3] {
	case 1:
		var ip [4]byte
		if _, err := io.ReadFull(c, ip[:]); err != nil {
			return "", err
		}
		host = net.IP(ip[:]).String()
	case 4:
		var ip [16]byte
		if _, err := io.ReadFull(c, ip[:]); err != nil {
			return "", err
		}
		host = net.IP(ip[:]).String()
	case 3:
		var l [1]byte
		if _, err := io.ReadFull(c, l[:]); err != nil {
			return "", err
		}
		name := make([]byte, l[0])
		if _, err := io.ReadFull(c, name); err != nil {
			return "", err
		}
		host = string(name)
	default:
		return "", errors.New("socks: bad address type")
	}
	var p [2]byte
	if _, err := io.ReadFull(c, p[:]); err != nil {
		return "", err
	}
	return net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(p[:])))), nil
}

func socks5Reply(c net.Conn, err error) {
	code := byte(0)
	if err != nil {
		code = 5 // connection refused
	}
	c.Write([]byte{5, code, 0, 1, 0, 0, 0, 0, 0, 0})
}
