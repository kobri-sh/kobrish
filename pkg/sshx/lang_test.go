package sshx_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/sshx/sshtest"
)

// TestShellLang: a server without C.UTF-8 gets a name it knows, and is asked
// once for all its shells. One that isn't OpenSSH is not asked.
func TestShellLang(t *testing.T) {
	t.Setenv("LANG", "en_US.UTF-8")
	for version, want := range map[string]string{"SSH-2.0-OpenSSH_7.4": "en_US.utf8", "SSH-2.0-Router": "C.UTF-8"} {
		srv := sshtest.Start(t, t.TempDir())
		srv.Change(func(c *ssh.ServerConfig) { c.ServerVersion = version })
		bin := t.TempDir()
		if err := os.WriteFile(filepath.Join(bin, "locale"), []byte("#!/bin/sh\nprintf 'C\\nPOSIX\\nen_US.utf8\\n'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		srv.Env = []string{"PATH=" + bin + ":" + os.Getenv("PATH")}
		confirms := 0
		c, err := sshx.Dial(context.Background(), cfgFor(srv, &memKnown{m: map[string][2]string{}}, &confirms))
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		for range 2 {
			sh, err := c.OpenShell(80, 24)
			if err != nil {
				t.Fatal(err)
			}
			sh.Close()
			if got := srv.Lang(); got != want {
				t.Errorf("%s: LANG %q, want %q", version, got, want)
			}
		}
		asked := int64(0)
		if want != "C.UTF-8" {
			asked = 1
		}
		if n := srv.Execs.Load(); n != asked {
			t.Errorf("%s: %d commands, want %d", version, n, asked)
		}
	}
}
