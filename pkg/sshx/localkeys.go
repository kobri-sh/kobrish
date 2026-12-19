package sshx

import (
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/crypto/ssh"
)

// LocalKey is a private key file found on this computer (usually in ~/.ssh).
type LocalKey struct {
	Name        string // file name, e.g. id_ed25519
	PEM         string
	Type        string // from the .pub file; "" when there is none
	Fingerprint string // from the .pub file; "" when there is none
}

// FindLocalKeys lists the private keys directly inside dir. It only reads
// files that start like a PEM private key and are under 64 KiB, and never
// changes anything. A missing folder gives no keys and no error.
func FindLocalKeys(dir string) []LocalKey {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []LocalKey
	for _, e := range ents {
		n := e.Name()
		if !e.Type().IsRegular() || strings.HasSuffix(n, ".pub") || strings.HasPrefix(n, "known_hosts") ||
			n == "config" || n == "authorized_keys" {
			continue
		}
		b, err := readSmall(filepath.Join(dir, n), 64<<10)
		if err != nil {
			continue
		}
		s := strings.TrimSpace(string(b))
		if !strings.HasPrefix(s, "-----BEGIN ") || !strings.Contains(s[:min(len(s), 60)], "PRIVATE KEY-----") {
			continue
		}
		k := LocalKey{Name: n, PEM: s}
		if pb, err := readSmall(filepath.Join(dir, n+".pub"), 16<<10); err == nil {
			if pub, _, _, _, err := ssh.ParseAuthorizedKey(pb); err == nil {
				k.Type, k.Fingerprint = pub.Type(), ssh.FingerprintSHA256(pub)
			}
		}
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func readSmall(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, os.ErrInvalid
	}
	return b, nil
}
