package sshtest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestServe keeps a test server running for manual testing (e.g. from the
// Android emulator, which reaches this machine's 127.0.0.1 as 10.0.2.2):
//
//	SSHTEST_SERVE=10m go test ./pkg/sshx/sshtest -run TestServe -v -timeout 0
func TestServe(t *testing.T) {
	d, err := time.ParseDuration(os.Getenv("SSHTEST_SERVE"))
	if err != nil {
		t.Skip("set SSHTEST_SERVE=<duration> to run a manual-test server")
	}
	root := t.TempDir()
	t.Chdir(root) // the home folder of its SFTP on Windows
	for p, c := range map[string]string{
		"var/www/site/index.php":   "<?php echo 'hi'; ?>\n",
		"var/www/site/config.yaml": "port: 8080\n",
		"var/www/site/deploy.sh":   "#!/bin/sh\necho deploy\n",
		"var/www/site/error.log":   strings.Repeat("error line\n", 2000),
		"var/www/site/assets/a.js": "1\n",
		"var/www/site/README.md":   "# site\n",
	} {
		full := filepath.Join(root, p)
		os.MkdirAll(filepath.Dir(full), 0o755)
		os.WriteFile(full, []byte(c), 0o644)
	}
	// More realistic content for trying the app by hand.
	site := filepath.Join(root, "var/www/site")
	for i := 1; i <= 150; i++ {
		os.WriteFile(filepath.Join(site, "assets", fmt.Sprintf("img-%03d.png", i)), tinyPNG, 0o644)
	}
	os.WriteFile(filepath.Join(site, "تقرير المبيعات.txt"), []byte("مرحبا\n"), 0o644)
	os.WriteFile(filepath.Join(site, "notes with spaces.md"), []byte("hello\n"), 0o644)
	os.WriteFile(filepath.Join(site, "backup.tar.gz"), make([]byte, 12<<20), 0o644)
	os.WriteFile(filepath.Join(site, "photo.png"), tinyPNG, 0o644)
	os.MkdirAll(filepath.Join(site, "empty-folder"), 0o755)
	os.Symlink(filepath.Join(site, "README.md"), filepath.Join(site, "readme-link"))
	os.Mkdir(filepath.Join(site, ".git"), 0o755)
	os.WriteFile(filepath.Join(site, ".env"), []byte("SECRET=1\n"), 0o600)
	s := Start(t, root)
	s.RealShell = os.Getenv("SSHTEST_REALSHELL") == "1" // bash instead of the echo shell
	if k := os.Getenv("SSHTEST_KEX"); k != "" {         // a server with only this key exchange
		s.SetKeyExchanges(k)
	}
	t.Logf("READY port=%d user=%s password=%s dir=%s", s.Port, s.User, s.Password, filepath.Join(root, "var/www/site"))
	// Log the counters every 5s, to see what a client costs the server
	// (stats polls show up as execs, keepalives as global requests).
	end := time.After(d)
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-end:
			return
		case <-tick.C:
			t.Logf("COUNT conns=%d execs=%d globalreqs=%d", s.Conns.Load(), s.Execs.Load(), s.GlobalReqs.Load())
		}
	}
}

// tinyPNG is a 1x1 PNG.
var tinyPNG = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89, 0x00, 0x00, 0x00,
	0x0d, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0xf8, 0xcf, 0xc0, 0xf0, 0x1f, 0x00, 0x05, 0x00, 0x01, 0xff, 0x89, 0x99,
	0x3d, 0x1d, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82}
