package sshx_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/kobri-sh/kobrish/pkg/sshx"
)

// TestOpenSSH connects to a real sshd, which checks the post-quantum parts
// against OpenSSH's own. It needs the path of one in SSHD; SSHD_KEYGEN, an
// ssh-keygen of 10.6 or newer, adds a post-quantum host key. sshd runs as the
// current user and only on 127.0.0.1.
func TestOpenSSH(t *testing.T) {
	bin := os.Getenv("SSHD")
	if bin == "" {
		t.Skip("set SSHD to the path of an sshd")
	}
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	keygen := os.Getenv("SSHD_KEYGEN")
	kinds := []string{sshx.KeyEd25519}
	if keygen != "" {
		kinds = append(kinds, sshx.KeyMLDSA)
	}
	dir := t.TempDir()
	conf := "ListenAddress 127.0.0.1\nPidFile none\nStrictModes no\nPasswordAuthentication no\n" +
		"AuthorizedKeysFile " + dir + "/authorized\n"
	for _, k := range []string{"/sshd-session", "/sshd-auth"} { // 10.x runs these two
		if p := filepath.Dir(bin) + k; fileExists(p) {
			conf += map[string]string{"/sshd-session": "SshdSessionPath ", "/sshd-auth": "SshdAuthPath "}[k] + p + "\n"
		}
	}
	var authorized string
	pems := map[string]string{}
	hosts := map[string]ssh.PublicKey{}
	for _, k := range kinds {
		p, info, err := sshx.GenerateKey(k, "me@test")
		if err != nil {
			t.Fatal(err)
		}
		pems[k] = p
		authorized += info.Authorized + "\n"
		host, _, err := sshx.GenerateKey(k, "host")
		if err != nil {
			t.Fatal(err)
		}
		hs, err := sshx.ParseSigner(host, "")
		if err != nil {
			t.Fatal(err)
		}
		hosts[k] = hs.PublicKey()
		f := filepath.Join(dir, "host_"+k)
		os.WriteFile(f, []byte(host), 0o600)
		conf += "HostKey " + f + "\n"
	}
	if keygen != "" {
		// OpenSSH reads the key we made, and we read the one it makes.
		f := filepath.Join(dir, "host_"+sshx.KeyMLDSA)
		if out, err := exec.Command(keygen, "-y", "-f", f).CombinedOutput(); err != nil {
			t.Fatalf("ssh-keygen can't read our key: %v %s", err, out)
		}
		f = filepath.Join(dir, "theirs")
		if out, err := exec.Command(keygen, "-q", "-t", "mldsa44-ed25519", "-N", "pass", "-f", f).CombinedOutput(); err != nil {
			t.Fatalf("ssh-keygen: %v %s", err, out)
		}
		b, _ := os.ReadFile(f)
		if info, err := sshx.InspectKey(string(b), "pass", ""); err != nil || info.Type != ssh.KeyAlgoMLDSA44Ed25519 {
			t.Fatalf("OpenSSH's key: %+v %v", info, err)
		}
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	conf += fmt.Sprintf("Port %d\n", port)
	os.WriteFile(dir+"/authorized", []byte(authorized), 0o600)
	os.WriteFile(dir+"/conf", []byte(conf), 0o600)
	var log strings.Builder
	cmd := exec.Command(bin, "-D", "-e", "-f", dir+"/conf")
	cmd.Stderr = &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cmd.Process.Kill()
		cmd.Wait()
		if t.Failed() {
			t.Log(log.String())
		}
	}()
	time.Sleep(500 * time.Millisecond)

	for _, k := range kinds {
		signer, err := sshx.ParseSigner(pems[k], "")
		if err != nil {
			t.Fatal(err)
		}
		cfg := sshx.Config{Addr: "127.0.0.1", Port: port, User: me.Username, Signer: signer,
			Timeout: 10 * time.Second, KnownHosts: &memKnown{m: map[string][2]string{}},
			ConfirmHostKey: func(sshx.HostKeyRequest) bool { return true }}
		c, err := sshx.Dial(context.Background(), cfg)
		if err != nil {
			t.Fatalf("%s: %v", k, err)
		}
		a := c.Client.Conn.(ssh.AlgorithmsConnMetadata).Algorithms()
		t.Logf("%s, key %s: kex %s, host key %s, cipher %s", c.Client.ServerVersion(), k, a.KeyExchange, a.HostKey, a.Write.Cipher)
		if !strings.Contains(a.KeyExchange, "mlkem") && !strings.Contains(a.KeyExchange, "sntrup") {
			t.Errorf("the key exchange isn't post-quantum: %s", a.KeyExchange)
		}
		if strings.Contains(a.Write.Cipher+a.Read.Cipher, "128") {
			t.Errorf("a 128-bit cipher: %s", a.Write.Cipher)
		}
		if keygen != "" && a.HostKey != ssh.KeyAlgoMLDSA44Ed25519 {
			t.Errorf("the host key isn't post-quantum: %s", a.HostKey)
		}
		s, err := c.Client.NewSession()
		if err != nil {
			t.Fatal(err)
		}
		if out, err := s.Output("echo hello"); err != nil || string(out) != "hello\n" {
			t.Errorf("echo: %q %v", out, err)
		}
		c.Close()
	}

	// A server known by its Ed25519 key keeps being asked for that one: a
	// post-quantum key added to it later must not look like a changed key.
	signer, err := sshx.ParseSigner(pems[sshx.KeyEd25519], "")
	if err != nil {
		t.Fatal(err)
	}
	known := &memKnown{m: map[string][2]string{}}
	old := hosts[sshx.KeyEd25519]
	cfg := sshx.Config{Addr: "127.0.0.1", Port: port, User: me.Username, Signer: signer, Timeout: 10 * time.Second,
		KnownHosts: known, ConfirmHostKey: func(r sshx.HostKeyRequest) bool {
			t.Errorf("asked about a known server: %+v", r)
			return false
		}}
	known.Pin(cfg.HostPort(), old.Type(), base64.StdEncoding.EncodeToString(old.Marshal()), "")
	c, err := sshx.Dial(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }
