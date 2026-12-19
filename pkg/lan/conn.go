// Package lan syncs devices on the same network directly, without a server:
// pairing a new device, and syncing devices that share a sync key.
//
// The cryptography follows CNSA 2.0 (the NSA's post-quantum suite): ML-KEM-1024
// for key exchange, combined with X25519 so it is no weaker than today's
// methods, SHA-384/512 and AES-256-GCM. Nothing rests on elliptic curves
// alone: pairing is confirmed by comparing a number on both screens, and
// devices that are already paired prove themselves with the 256-bit sync key.
package lan

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/mlkem"
	"crypto/rand"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"time"
)

const (
	maxFrame     = 40 << 20 // the shared data, with room to spare
	handshakeMax = 4 << 10
	nonceLen     = 32
)

var (
	// ErrProtocol: the other side isn't KobriSH, or the data was changed on
	// the way.
	ErrProtocol = errors.New("lan: unexpected message")
	// ErrAuth: the other side doesn't have the sync key, or someone is in
	// between.
	ErrAuth = errors.New("lan: the other device couldn't be verified")
	// ErrOtherSyncs: this device waits to add a device, and the other one
	// came from "Sync with nearby devices".
	ErrOtherSyncs = errors.New("lan: the other device wants to sync, not to join")
	// ErrOtherPairs: the other way round.
	ErrOtherPairs = errors.New("lan: the other device waits for a new device to join")
	// ErrNotOffering: this device wants to join, and the other one is in
	// "Sync with nearby devices" instead of adding a device.
	ErrNotOffering = errors.New("lan: the other device isn't adding a device")
	// ErrOtherJoins: the other way round, seen by the device that syncs.
	ErrOtherJoins = errors.New("lan: the other device wants to join")
)

// Conn is an encrypted connection between two devices.
type Conn struct {
	c          net.Conn
	send, recv cipher.AEAD
	sn, rn     uint64
}

// Close closes the connection.
func (c *Conn) Close() error { return c.c.Close() }

// SetDeadline sets the deadline for reads and writes.
func (c *Conn) SetDeadline(t time.Time) error { return c.c.SetDeadline(t) }

// RemoteAddr is the other device's address.
func (c *Conn) RemoteAddr() net.Addr { return c.c.RemoteAddr() }

// Send writes one encrypted message.
func (c *Conn) Send(b []byte) error {
	var nonce [12]byte
	binary.BigEndian.PutUint64(nonce[4:], c.sn)
	c.sn++
	return writeFrame(c.c, c.send.Seal(nil, nonce[:], b, nil))
}

// Recv reads one message; ErrProtocol if it was changed on the way.
func (c *Conn) Recv() ([]byte, error) {
	f, err := readFrame(c.c, maxFrame)
	if err != nil {
		return nil, err
	}
	var nonce [12]byte
	binary.BigEndian.PutUint64(nonce[4:], c.rn)
	c.rn++
	b, err := c.recv.Open(nil, nonce[:], f, nil)
	if err != nil {
		return nil, ErrProtocol
	}
	return b, nil
}

func newConn(c net.Conn, ikm, salt []byte, info string, first bool) (*Conn, error) {
	k, err := hkdf.Key(sha512.New, ikm, salt, info, 64)
	if err != nil {
		return nil, err
	}
	a, err := gcm(k[:32])
	if err != nil {
		return nil, err
	}
	b, err := gcm(k[32:])
	if err != nil {
		return nil, err
	}
	if !first {
		a, b = b, a
	}
	return &Conn{c: c, send: a, recv: b}, nil
}

func gcm(key []byte) (cipher.AEAD, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(blk)
}

func writeFrame(w io.Writer, b []byte) error {
	buf := make([]byte, 4+len(b))
	binary.BigEndian.PutUint32(buf, uint32(len(b)))
	copy(buf[4:], b)
	_, err := w.Write(buf)
	return err
}

func readFrame(r io.Reader, max int) ([]byte, error) {
	var h [4]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(h[:])
	if int64(n) > int64(max) {
		return nil, ErrProtocol
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	return b, nil
}

// readExact reads a handshake frame of exactly n bytes.
func readExact(r io.Reader, n int) ([]byte, error) {
	b, err := readFrame(r, handshakeMax)
	if err != nil {
		return nil, err
	}
	if len(b) != n {
		return nil, ErrProtocol
	}
	return b, nil
}

// readReply is readExact for the first answer of a handshake: a message of
// the other protocol (the other device chose another option) gives wrong.
func readReply(r io.Reader, n int, other string, wrong error) ([]byte, error) {
	b, err := readFrame(r, handshakeMax)
	if err != nil {
		return nil, err
	}
	if bytes.HasPrefix(b, []byte(other)) {
		return nil, wrong
	}
	if len(b) != n {
		return nil, ErrProtocol
	}
	return b, nil
}

// kex is one side's ephemeral keys for the hybrid exchange.
type kex struct {
	dk *mlkem.DecapsulationKey1024
	x  *ecdh.PrivateKey
}

func newKex(withKEM bool) (*kex, error) {
	x, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	k := &kex{x: x}
	if withKEM {
		if k.dk, err = mlkem.GenerateKey1024(); err != nil {
			return nil, err
		}
	}
	return k, nil
}

// encap answers the other side's ML-KEM key: the ciphertext and the secret.
func encap(ek []byte) (ct, ss []byte, err error) {
	k, err := mlkem.NewEncapsulationKey1024(ek)
	if err != nil {
		return nil, nil, ErrProtocol
	}
	ss, ct = k.Encapsulate()
	return ct, ss, nil
}

func x25519(priv *ecdh.PrivateKey, pub []byte) ([]byte, error) {
	p, err := ecdh.X25519().NewPublicKey(pub)
	if err != nil {
		return nil, ErrProtocol
	}
	ss, err := priv.ECDH(p)
	if err != nil {
		return nil, ErrProtocol
	}
	return ss, nil
}

func nonce() []byte {
	b := make([]byte, nonceLen)
	rand.Read(b)
	return b
}

func cat(parts ...[]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// transcript hashes handshake messages, each with its length.
func transcript(label string, msgs ...[]byte) []byte {
	h := sha512.New()
	h.Write([]byte(label))
	for _, m := range msgs {
		var l [4]byte
		binary.BigEndian.PutUint32(l[:], uint32(len(m)))
		h.Write(l[:])
		h.Write(m)
	}
	return h.Sum(nil)
}
