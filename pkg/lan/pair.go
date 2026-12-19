package lan

import (
	"bytes"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
)

// Pairing: a device that has (or starts) a sync gives its sync key to a new
// one. The devices agree on keys with ML-KEM-1024 + X25519, and the user
// compares an 8-digit number shown on both screens; equal numbers mean no one
// is in between.
//
// The number can't be steered by someone in between: the device that offers
// pairing (A) first commits to its keys and a random value, the joining device
// (B) then sends its own, and only then does A reveal. Whoever sits in between
// would have to fix their values on one side before learning what the other
// side's number will depend on, so they match with a chance of 1 in 10^8.
// The KEM ciphertext comes after the number and is checked by the keys
// themselves: a changed one leaves the two devices with different keys.
//
//	A -> B  "KOBRPAIR1" | SHA-512(commit label | ek_A | x_A | N_A)
//	B -> A  x_B | N_B
//	A -> B  ek_A | x_A | N_A           (B checks the commitment)
//	B -> A  ML-KEM-1024 ciphertext to ek_A
//	both:   number from m1..m3; keys = HKDF-SHA-512(ss_kem | ss_x25519, salt = hash of m1..m4)
//	both -> encrypted yes/no, as the user answered

const (
	pairMagic    = "KOBRPAIR1" // the version: a new protocol gets a new magic
	commitLabel  = "kobrish pair commit v1"
	sasLabel     = "kobrish pair number v1"
	pairKeysInfo = "kobrish pair keys v1"
	ekLen        = 1568 // ML-KEM-1024 encapsulation key
	ctLen        = 1568 // and ciphertext
	xLen         = 32
)

// ErrRejected: the user on one side said the numbers differ (or cancelled).
var ErrRejected = errors.New("lan: pairing was not confirmed")

// Pairing is a pairing waiting for the user to compare the numbers.
type Pairing struct {
	Conn *Conn
	// Number is the 8 digits both screens show ("1234 5678").
	Number string
}

// PairOffer runs the offering device's side (A) on an accepted connection.
func PairOffer(c net.Conn) (*Pairing, error) {
	k, err := newKex(true)
	if err != nil {
		return nil, err
	}
	ek := k.dk.EncapsulationKey().Bytes()
	xa := k.x.PublicKey().Bytes()
	na := nonce()
	commit := transcript(commitLabel, ek, xa, na)
	m1 := cat([]byte(pairMagic), commit)
	if err := writeFrame(c, m1); err != nil {
		return nil, err
	}
	m2, err := readReply(c, xLen+nonceLen, syncMagic, ErrOtherSyncs)
	if err != nil {
		return nil, err
	}
	m3 := cat(ek, xa, na)
	if err := writeFrame(c, m3); err != nil {
		return nil, err
	}
	m4, err := readExact(c, ctLen)
	if err != nil {
		return nil, err
	}
	ssK, err := k.dk.Decapsulate(m4)
	if err != nil {
		return nil, ErrProtocol
	}
	ssX, err := x25519(k.x, m2[:xLen])
	if err != nil {
		return nil, err
	}
	return pairDone(c, m1, m2, m3, m4, ssK, ssX, true)
}

// PairJoin runs the joining device's side (B) on a connection to A.
func PairJoin(c net.Conn) (*Pairing, error) {
	k, err := newKex(false)
	if err != nil {
		return nil, err
	}
	// A device in "Sync with nearby devices" waits for the dialer too, and
	// after a while sends only its magic to say so (SyncAccept).
	m1, err := readReply(c, len(pairMagic)+sha512.Size, syncMagic, ErrNotOffering)
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(m1, []byte(pairMagic)) {
		return nil, ErrProtocol
	}
	m2 := cat(k.x.PublicKey().Bytes(), nonce())
	if err := writeFrame(c, m2); err != nil {
		return nil, err
	}
	m3, err := readExact(c, ekLen+xLen+nonceLen)
	if err != nil {
		return nil, err
	}
	ek, xa, na := m3[:ekLen], m3[ekLen:ekLen+xLen], m3[ekLen+xLen:]
	if subtle.ConstantTimeCompare(transcript(commitLabel, ek, xa, na), m1[len(pairMagic):]) != 1 {
		return nil, ErrAuth
	}
	m4, ssK, err := encap(ek)
	if err != nil {
		return nil, err
	}
	if err := writeFrame(c, m4); err != nil {
		return nil, err
	}
	ssX, err := x25519(k.x, xa)
	if err != nil {
		return nil, err
	}
	return pairDone(c, m1, m2, m3, m4, ssK, ssX, false)
}

func pairDone(c net.Conn, m1, m2, m3, m4, ssK, ssX []byte, offer bool) (*Pairing, error) {
	conn, err := newConn(c, cat(ssK, ssX), transcript(pairMagic, m1, m2, m3, m4), pairKeysInfo, offer)
	if err != nil {
		return nil, err
	}
	return &Pairing{Conn: conn, Number: number(m1, m2, m3)}, nil
}

// number is the 8 digits to compare, from the committed messages.
func number(m1, m2, m3 []byte) string {
	h := transcript(sasLabel, m1, m2, m3)
	n := binary.BigEndian.Uint64(h[:8]) % 100000000
	s := fmt.Sprintf("%08d", n)
	return s[:4] + " " + s[4:]
}

// Confirm sends the user's answer and waits for the other side's. Both
// must say yes; otherwise ErrRejected. A changed KEM ciphertext shows up
// here as ErrAuth.
func (p *Pairing) Confirm(yes bool) error {
	ans := []byte("no")
	if yes {
		ans = []byte("yes")
	}
	if err := p.Conn.Send(ans); err != nil {
		return err
	}
	if !yes {
		return ErrRejected
	}
	got, err := p.Conn.Recv()
	if errors.Is(err, ErrProtocol) {
		return ErrAuth
	}
	if err != nil {
		return err
	}
	if string(got) != "yes" {
		return ErrRejected
	}
	return nil
}
