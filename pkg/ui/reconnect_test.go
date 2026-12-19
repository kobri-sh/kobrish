package ui

import (
	"errors"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"

	"github.com/kobri-sh/kobrish/pkg/i18n"
)

// TestReconnectKeepsPlace: after a drop the session goes back to its folder
// and opens a shell for every terminal it had, the same one in front.
func TestReconnectKeepsPlace(t *testing.T) {
	e, s, w, h := desktopEnv(t)
	u := e.u
	shells := func(n int) {
		t.Helper()
		if !pump(t, u, 10*time.Second, func() bool { e.frame(w, h); return s.connected() && len(s.Terms) == n }) {
			t.Fatalf("%d shells, want %d", len(s.Terms), n)
		}
	}
	shells(1) // opened with the server
	dir := s.Remote.Path
	for n := 2; n <= 3; n++ {
		s.openTerminal("/", false)
		shells(n)
	}
	s.ActiveTerm = 1
	s.Conn.Close()
	if !pump(t, u, 5*time.Second, func() bool { return !s.connected() }) {
		t.Fatal("not dropped")
	}
	e.frame(w, h)
	if len(s.Terms) != 3 || !u.shell.dockOpen {
		t.Error("the output of the terminals can't be read while disconnected")
	}
	shells(3)
	if !pump(t, u, 5*time.Second, func() bool { return s.ActiveTerm == 1 }) {
		t.Errorf("terminal %d in front, want 1", s.ActiveTerm)
	}
	if s.Remote.Path != dir || s.Terms[0].dir != dir || s.Terms[2].dir != "/" {
		t.Errorf("folders: files %q, terminals %q %q", s.Remote.Path, s.Terms[0].dir, s.Terms[2].dir)
	}
	e.settle(w, h, 500*time.Millisecond, nil)
	if len(s.Terms) != 3 {
		t.Errorf("%d shells in the end, want 3", len(s.Terms))
	}
}

// TestStartFolderGone: a saved start folder that was deleted since opens the
// home folder and says so.
func TestStartFolderGone(t *testing.T) {
	e, s, _, _ := desktopEnv(t)
	u := e.u
	h := s.Host
	s.close()
	h.StartDir = "/no/such/folder"
	s = u.connect(h, nil)
	if !pump(t, u, 5*time.Second, func() bool { return s.Remote != nil && !s.Remote.loading }) {
		t.Fatal("no connection")
	}
	if s.Remote.Path == h.StartDir || s.Remote.err != "" {
		t.Errorf("opened %q: %s", s.Remote.Path, s.Remote.err)
	}
}

func TestErrTextTranslated(t *testing.T) {
	defer i18n.Set(i18n.Lang())
	i18n.Set("ar")
	_, perr := os.Open("/no/such/file")
	dial := func(text string) error { return &net.OpError{Op: "dial", Net: "tcp", Err: errors.New(text)} }
	for _, err := range []error{
		dial("connect: connection refused"),
		dial("connectex: No connection could be made because the target machine actively refused it."),
		dial("connect: network is unreachable"), dial("connect: no route to host"),
		dial("connectex: A socket operation was attempted to an unreachable network."),
		dial("i/o timeout"), dial("bind: address already in use"), dial("read: connection reset by peer"),
		&net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "server misbehaving", Name: "h"}},
		errors.New("ssh: handshake failed: EOF"),
		os.ErrNotExist, perr, os.ErrPermission, &sftp.StatusError{Code: uint32(sftp.ErrSSHFxFailure)}, sftp.ErrSSHFxConnectionLost} {
		if s := errText(err); strings.ContainsAny(s, "abcdefghijklmnopqrstuvwxyz") {
			t.Errorf("%v: %q", err, s)
		}
	}
}
