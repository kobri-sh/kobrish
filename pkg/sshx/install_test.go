package sshx

import (
	"crypto/ed25519"
	"encoding/pem"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

// The command adds a key once, and never onto the end of the last line.
func TestInstallKeyCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	for _, c := range []struct{ before, want string }{
		{"", "ssh-x NEW it's\n"},
		{"ssh-x OLD\n", "ssh-x OLD\nssh-x NEW it's\n"},
		{"ssh-x OLD", "ssh-x OLD\nssh-x NEW it's\n"},
	} {
		home := t.TempDir()
		file := filepath.Join(home, ".ssh", "authorized_keys")
		if c.before != "" {
			os.Mkdir(filepath.Dir(file), 0o700)
			os.WriteFile(file, []byte(c.before), 0o600)
		}
		for range 2 {
			cmd := exec.Command("sh", "-c", InstallKeyCommand("ssh-x NEW it's\n"))
			cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatal(err, string(out))
			}
		}
		if b, _ := os.ReadFile(file); string(b) != c.want {
			t.Errorf("after %q: %q, want %q", c.before, b, c.want)
		}
	}
}

func TestPeekKey(t *testing.T) {
	plain, want, err := GenerateKey(KeyEd25519, "")
	if err != nil {
		t.Fatal(err)
	}
	if info, locked, err := PeekKey(plain); err != nil || locked || info.Fingerprint != want.Fingerprint {
		t.Error("plain key:", info, locked, err)
	}
	_, k, _ := ed25519.GenerateKey(nil)
	block, err := ssh.MarshalPrivateKeyWithPassphrase(k, "", []byte("pw"))
	if err != nil {
		t.Fatal(err)
	}
	enc := string(pem.EncodeToMemory(block))
	info, locked, err := PeekKey(enc)
	if err != nil || !locked || !strings.HasPrefix(info.Fingerprint, "SHA256:") || info.Type != "ssh-ed25519" {
		t.Error("key with a passphrase:", info, locked, err)
	}
	if _, _, err := PeekKey("-----BEGIN OPENSSH PRIVATE KEY-----\nxx\n-----END OPENSSH PRIVATE KEY-----"); err == nil {
		t.Error("rubbish was taken")
	}
}
