package sshx_test

import (
	"context"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/sshx/sshtest"
)

func negotiated(t *testing.T, s *sshtest.Server) (ssh.NegotiatedAlgorithms, error) {
	t.Helper()
	confirms := 0
	c, err := sshx.Dial(context.Background(), cfgFor(s, &memKnown{m: map[string][2]string{}}, &confirms))
	if err != nil {
		return ssh.NegotiatedAlgorithms{}, err
	}
	defer c.Close()
	return c.Client.Conn.(ssh.AlgorithmsConnMetadata).Algorithms(), nil
}

// TestPostQuantumKeyExchange checks that the client offers the hybrid
// post-quantum key exchanges: ML-KEM-768 with X25519 (OpenSSH 9.9 and newer),
// and sntrup761 with X25519 (OpenSSH 8.5 to 9.8, under its older name). An
// eavesdropper who records the session can't decrypt it later with a quantum
// computer. TestOpenSSH checks them against OpenSSH itself.
func TestPostQuantumKeyExchange(t *testing.T) {
	s := sshtest.Start(t, t.TempDir())
	for _, kex := range []string{ssh.KeyExchangeMLKEM768X25519, ssh.KeyExchangeSNTRUP761X25519, ssh.KeyExchangeSNTRUP761X25519OpenSSH} {
		// Listed last by the server: the client's order decides.
		s.SetKeyExchanges(ssh.KeyExchangeCurve25519, ssh.KeyExchangeECDHP384, kex)
		a, err := negotiated(t, s)
		if err != nil {
			t.Fatalf("dial with %s: %v", kex, err)
		}
		if a.KeyExchange != kex {
			t.Errorf("used %s though the server has %s", a.KeyExchange, kex)
		}
		if strings.Contains(a.Write.Cipher+a.Read.Cipher, "128") {
			t.Errorf("a 128-bit cipher comes before the 256-bit ones: %+v", a)
		}
	}

	// And the server check is real: a key exchange we don't offer fails.
	s.SetKeyExchanges("diffie-hellman-group1-sha1")
	if _, err := negotiated(t, s); err == nil {
		t.Fatal("dial succeeded with a key exchange the client doesn't offer")
	}
}
