package sshtest

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
)

// ptyHelper runs bash on a pseudo-terminal (Python's pty module, so no cgo
// or extra Go dependency). Window sizes arrive as "cols rows" lines on fd 3.
const ptyHelper = `
import os, pty, sys, select, fcntl, termios, struct, signal
pid, fd = pty.fork()
if pid == 0:
    # A script's background jobs ignore Ctrl+C, and so would everything started here.
    signal.signal(signal.SIGINT, signal.SIG_DFL)
    signal.signal(signal.SIGQUIT, signal.SIG_DFL)
    os.execvp("bash", ["bash", "--norc", "--noprofile", "-i"])
def size(line):
    try:
        c, r = map(int, line.split())
        fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", r, c, 0, 0))
    except Exception:
        pass
ctl = os.fdopen(3)
size(os.environ.get("PTY_SIZE", "80 24"))
while True:
    rs, _, _ = select.select([0, fd, 3], [], [])
    try:
        if 0 in rs:
            d = os.read(0, 4096)
            if not d: break
            os.write(fd, d)
        if fd in rs:
            d = os.read(fd, 4096)
            if not d: break
            os.write(1, d)
        if 3 in rs:
            l = ctl.readline()
            if not l: break
            size(l)
    except OSError:
        break
`

// realShell serves a bash session over ch. Manual testing only
// (Server.RealShell): it runs as the current user, in the server's root.
type realShell struct {
	cmd *exec.Cmd
	ctl *os.File
}

func ptySize(payload []byte) (cols, rows uint32, ok bool) {
	// pty-req: string term, uint32 cols, rows, px w, px h, string modes.
	if len(payload) < 4 {
		return 0, 0, false
	}
	n := binary.BigEndian.Uint32(payload)
	if uint32(len(payload)) < 4+n+8 {
		return 0, 0, false
	}
	p := payload[4+n:]
	return binary.BigEndian.Uint32(p), binary.BigEndian.Uint32(p[4:]), true
}

func startRealShell(root string, cols, rows uint32, rw io.ReadWriter) (*realShell, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	c := exec.Command("python3", "-I", "-c", ptyHelper)
	c.Dir = root
	c.Env = []string{"HOME=" + root, "TERM=xterm-256color", "PATH=/usr/bin:/bin",
		"PS1=tester@sshtest:\\w$ ", "LANG=C.UTF-8", fmt.Sprintf("PTY_SIZE=%d %d", cols, rows)}
	c.Stdout, c.Stderr = rw, rw
	// Not c.Stdin: Wait would then wait for more input after the shell ended.
	in, err := c.StdinPipe()
	if err != nil {
		return nil, err
	}
	c.ExtraFiles = []*os.File{r}
	if err := c.Start(); err != nil {
		r.Close()
		w.Close()
		return nil, err
	}
	r.Close()
	go func() {
		io.Copy(in, rw)
		in.Close()
	}()
	return &realShell{cmd: c, ctl: w}, nil
}

func (s *realShell) resize(cols, rows uint32) { fmt.Fprintf(s.ctl, "%d %d\n", cols, rows) }

func (s *realShell) wait() {
	s.cmd.Wait()
	s.ctl.Close()
}
