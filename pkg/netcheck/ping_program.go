//go:build (linux && !android) || (darwin && !ios)

package netcheck

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"time"
)

// program is the system's ping, for systems that keep pings from other programs.
// Phones must not get here: Android ends apps that start programs.
type program struct {
	path string
	args []string
	to   string
}

func newProgram(addr netip.Addr) (pinger, error) {
	name := "ping"
	if runtime.GOOS == "darwin" && addr.Is6() {
		name = "ping6"
	}
	for _, dir := range []string{"/usr/bin/", "/bin/", "/sbin/", "/usr/sbin/"} { // not from PATH
		if _, err := os.Stat(dir + name); err == nil {
			return &program{path: dir + name, args: []string{"-n", "-c", "1"}, to: addr.String()}, nil
		}
	}
	return nil, errors.New("no ping program")
}

func (p *program) Close() error { return nil }

func (p *program) ping(ctx context.Context, seq int, wait time.Duration) (Reply, error) {
	args := p.args
	if runtime.GOOS == "linux" {
		args = append(args[:len(args):len(args)], "-W", strconv.Itoa(max(1, int(wait/time.Second))))
	}
	wctx, cancel := context.WithTimeout(ctx, wait+time.Second/2)
	defer cancel()
	c := exec.CommandContext(wctx, p.path, append(args[:len(args):len(args)], p.to)...)
	c.Env = append(os.Environ(), "LC_ALL=C")
	c.WaitDelay = time.Second
	out, err := c.CombinedOutput()
	r, understood := parse(string(out))
	switch {
	case understood || wctx.Err() != nil:
		return r, nil
	case err != nil:
		if exit := (*exec.ExitError)(nil); errors.As(err, &exit) && exit.ExitCode() == 1 {
			return r, nil // no answer
		}
		return r, err
	}
	return r, nil
}
