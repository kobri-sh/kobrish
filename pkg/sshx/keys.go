package sshx

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/ssh"
)

// Key algorithms offered by the generator.
const (
	KeyEd25519 = "ed25519"
	KeyRSA     = "rsa"
	KeyECDSA   = "ecdsa"
	// KeyMLDSA is post-quantum: ML-DSA-44 together with Ed25519, so it holds
	// as long as either does. Servers take it from OpenSSH 10.6 on.
	KeyMLDSA = "mldsa44-ed25519"
)

// ErrPassphraseNeeded means the imported key is encrypted.
var ErrPassphraseNeeded = errors.New("key is protected by a passphrase")

// KeyInfo is the public part of a key.
type KeyInfo struct {
	Type        string // e.g. ssh-ed25519
	Authorized  string // authorized_keys line
	Fingerprint string // SHA256:...
}

// GenerateKey creates a new key pair and returns the OpenSSH PEM private key.
func GenerateKey(kind, comment string) (privPEM string, info KeyInfo, err error) {
	var priv any
	switch kind {
	case KeyEd25519, "":
		_, k, e := ed25519.GenerateKey(rand.Reader)
		priv, err = k, e
	case KeyRSA:
		priv, err = rsa.GenerateKey(rand.Reader, 4096)
	case KeyECDSA:
		priv, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	case KeyMLDSA:
		priv, err = ssh.GenerateCompositeKey(ssh.KeyAlgoMLDSA44Ed25519)
	default:
		return "", info, fmt.Errorf("unknown key type %q", kind)
	}
	if err != nil {
		return "", info, err
	}
	block, err := ssh.MarshalPrivateKey(priv, comment)
	if err != nil {
		return "", info, err
	}
	privPEM = string(pem.EncodeToMemory(block))
	info, err = InspectKey(privPEM, "", comment)
	return privPEM, info, err
}

// ParseSigner parses a PEM private key, decrypting it with passphrase if set.
func ParseSigner(privPEM, passphrase string) (ssh.Signer, error) {
	b := []byte(strings.TrimSpace(privPEM) + "\n")
	if passphrase != "" {
		s, err := ssh.ParsePrivateKeyWithPassphrase(b, []byte(passphrase))
		if err != nil {
			return nil, err
		}
		return s, nil
	}
	s, err := ssh.ParsePrivateKey(b)
	var pe *ssh.PassphraseMissingError
	if errors.As(err, &pe) {
		return nil, ErrPassphraseNeeded
	}
	return s, err
}

// PeekKey tells what can be known of a private key without its passphrase.
// locked: it needs one, and info may then be empty (old formats hide all).
func PeekKey(privPEM string) (info KeyInfo, locked bool, err error) {
	info, err = InspectKey(privPEM, "", "")
	if err != ErrPassphraseNeeded {
		return info, false, err
	}
	_, err = ssh.ParseRawPrivateKey([]byte(strings.TrimSpace(privPEM) + "\n"))
	var pe *ssh.PassphraseMissingError
	if errors.As(err, &pe) && pe.PublicKey != nil {
		info = KeyInfo{Type: pe.PublicKey.Type(), Fingerprint: ssh.FingerprintSHA256(pe.PublicKey)}
	}
	return info, true, nil
}

// InspectKey validates a private key and returns its public information.
func InspectKey(privPEM, passphrase, comment string) (KeyInfo, error) {
	s, err := ParseSigner(privPEM, passphrase)
	if err != nil {
		return KeyInfo{}, err
	}
	pub := s.PublicKey()
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub)))
	if comment != "" {
		line += " " + comment
	}
	return KeyInfo{Type: pub.Type(), Authorized: line, Fingerprint: ssh.FingerprintSHA256(pub)}, nil
}

// InstallKeyCommand returns a shell command that appends an authorized_keys
// line idempotently (the ssh-copy-id equivalent). A file whose last line has no
// end gets one first, or the new key would ruin the last one.
func InstallKeyCommand(authorized string) string {
	q := shellQuote(strings.TrimSpace(authorized))
	return `umask 077; mkdir -p ~/.ssh && touch ~/.ssh/authorized_keys && ` +
		`(grep -qxF ` + q + ` ~/.ssh/authorized_keys || ` +
		`{ if [ -n "$(tail -c 1 ~/.ssh/authorized_keys)" ]; then echo >> ~/.ssh/authorized_keys; fi; ` +
		`printf '%s\n' ` + q + ` >> ~/.ssh/authorized_keys; })`
}

// ShellQuote single-quotes s for POSIX shells.
func ShellQuote(s string) string { return shellQuote(s) }

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
