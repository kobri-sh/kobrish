package sshx_test

import (
	"context"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/sshx/sshtest"
)

// The client must offer the hybrid post-quantum key exchange
// (ML-KEM-768 with X25519), so that recorded sessions can't be decrypted
// later with a quantum computer. A server that accepts nothing else must
// still let us in.
func TestPostQuantumKeyExchange(t *testing.T) {
	s := sshtest.Start(t, t.TempDir())
	s.SetKeyExchanges(ssh.KeyExchangeMLKEM768X25519)
	confirms := 0
	c, err := sshx.Dial(context.Background(), cfgFor(s, &memKnown{m: map[string][2]string{}}, &confirms))
	if err != nil {
		t.Fatalf("dial with ML-KEM only: %v", err)
	}
	c.Close()

	// And the server check is real: a key exchange we don't offer fails.
	s.SetKeyExchanges("diffie-hellman-group1-sha1")
	if c, err := sshx.Dial(context.Background(), cfgFor(s, &memKnown{m: map[string][2]string{}}, &confirms)); err == nil {
		c.Close()
		t.Fatal("dial succeeded with a key exchange the client doesn't offer")
	}
}
