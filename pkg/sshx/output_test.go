package sshx

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestTail(t *testing.T) {
	w := &tail{max: 10}
	var all []byte
	for i := range 40 {
		p := bytes.Repeat([]byte{'a' + byte(i%26)}, i%15)
		all = append(all, p...)
		if n, _ := w.Write(p); n != len(p) {
			t.Fatal(n)
		}
	}
	if w.trim(); !w.cut || !bytes.Equal(w.b, all[len(all)-10:]) {
		t.Fatalf("%q", w.b)
	}
	if w = (&tail{max: 10}); true {
		w.Write([]byte("0123456789"))
		if w.trim(); w.cut || string(w.b) != "0123456789" {
			t.Fatalf("%q %v", w.b, w.cut)
		}
	}
}

// TestRealOutput runs commands on a real server: OUTPUT_SERVER=host:port with
// OUTPUT_USER and OUTPUT_PASSWORD (scripts/test-server.sh has one).
func TestRealOutput(t *testing.T) {
	addr := os.Getenv("OUTPUT_SERVER")
	if addr == "" {
		t.Skip("set OUTPUT_SERVER")
	}
	host, p, _ := strings.Cut(addr, ":")
	port, _ := strconv.Atoi(p)
	c, err := Dial(t.Context(), Config{Addr: host, Port: port, User: os.Getenv("OUTPUT_USER"), Password: os.Getenv("OUTPUT_PASSWORD"),
		ConfirmHostKey: func(HostKeyRequest) bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	run := func(cmd string) Output {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		o, err := c.Output(ctx, cmd, 1000)
		if err != nil {
			t.Fatalf("%s: %v", cmd, err)
		}
		t.Logf("%s: %d %q", cmd, o.Code, o.Text)
		return o
	}
	if o := run("echo hi; exit 3"); o.Code != 3 || string(o.Text) != "hi\n" {
		t.Error("code")
	}
	if o := run("seq 100000"); !o.Cut || len(o.Text) != 1000 || !bytes.HasSuffix(o.Text, []byte("\n100000\n")) {
		t.Error("the end")
	}
	run("cat") // asks for input: ends at once
	for _, cmd := range []string{"top", "sudo id", "nosuchcommand"} {
		if o := run(cmd); o.Code == 0 {
			t.Error(cmd, "worked")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(time.Second, cancel)
	start := time.Now()
	if _, err := c.Output(ctx, "exec sleep 4321", 1000); !errors.Is(err, context.Canceled) || time.Since(start) > 4*time.Second {
		t.Error(err, time.Since(start))
	}
	if o := run("sleep 0.5; pgrep -x sleep | wc -l"); strings.TrimSpace(string(o.Text)) != "0" {
		t.Error("it still runs")
	}
}
