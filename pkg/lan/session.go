package lan

import (
	"bytes"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha512"
	"net"
	"sync/atomic"
	"time"
)

// Devices that share the sync key connect with it: each proves it has the
// key (HMAC-SHA-384 over the handshake), and the connection keys come from
// the sync key and a fresh ML-KEM-1024 + X25519 exchange. The sync key is
// symmetric, so the check holds against quantum computers; the exchange
// keeps past sessions secret even if the sync key leaks later. Fresh random
// values on both sides stop old sessions from being replayed.
//
//	I -> R  "KOBRSYNC1" | N_I | ek_I | x_I
//	R -> I  N_R | ciphertext | x_R | HMAC(k_mac, "R" | m1 | rest of m2)
//	I -> R  HMAC(k_mac, "I" | m1 | m2)
//	keys = HKDF-SHA-512(sync key | ss_kem | ss_x25519, salt = hash of m1..m3)

const (
	syncMagic    = "KOBRSYNC1"
	macInfo      = "kobrish lan mac v1"
	syncKeysInfo = "kobrish lan keys v1"
	macLen       = 48
)

func macKey(key []byte) ([]byte, error) {
	return hkdf.Key(sha512.New, key, nil, macInfo, 48)
}

func mac(k []byte, side string, msgs ...[]byte) []byte {
	h := hmac.New(sha512.New384, k)
	h.Write([]byte(side))
	h.Write(transcript(syncMagic, msgs...))
	return h.Sum(nil)
}

// firstWait is how long SyncAccept waits for the dialer to speak before it
// says that it is a sync, not an offer.
var firstWait = 5 * time.Second

// SyncDial opens a session to a device that has the same sync key.
func SyncDial(c net.Conn, key []byte) (*Conn, error) {
	mk, err := macKey(key)
	if err != nil {
		return nil, err
	}
	k, err := newKex(true)
	if err != nil {
		return nil, err
	}
	m1 := cat([]byte(syncMagic), nonce(), k.dk.EncapsulationKey().Bytes(), k.x.PublicKey().Bytes())
	if err := writeFrame(c, m1); err != nil {
		return nil, err
	}
	body := nonceLen + ctLen + xLen
	m2, err := readReply(c, body+macLen, pairMagic, ErrOtherPairs)
	if err != nil {
		return nil, err
	}
	if !hmac.Equal(m2[body:], mac(mk, "R", m1, m2[:body])) {
		return nil, ErrAuth
	}
	ct, xr := m2[nonceLen:nonceLen+ctLen], m2[nonceLen+ctLen:body]
	ssK, err := k.dk.Decapsulate(ct)
	if err != nil {
		return nil, ErrProtocol
	}
	ssX, err := x25519(k.x, xr)
	if err != nil {
		return nil, err
	}
	m3 := mac(mk, "I", m1, m2)
	if err := writeFrame(c, m3); err != nil {
		return nil, err
	}
	return newConn(c, cat(key, ssK, ssX), transcript(syncMagic, m1, m2, m3), syncKeysInfo, true)
}

// SyncAccept answers SyncDial on an accepted connection.
func SyncAccept(c net.Conn, key []byte) (*Conn, error) {
	mk, err := macKey(key)
	if err != nil {
		return nil, err
	}
	// SyncDial speaks first, at once. A device that only waits is joining
	// ("Join a nearby device", which waits for the offer to speak): tell it
	// what this side is, so neither waits for nothing.
	var hinted atomic.Bool
	hint := time.AfterFunc(firstWait, func() {
		hinted.Store(true)
		writeFrame(c, []byte(syncMagic))
	})
	m1, err := readExact(c, len(syncMagic)+nonceLen+ekLen+xLen)
	hint.Stop()
	if hinted.Load() {
		return nil, ErrOtherJoins
	}
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(m1, []byte(syncMagic)) {
		return nil, ErrProtocol
	}
	ek, xi := m1[len(syncMagic)+nonceLen:len(syncMagic)+nonceLen+ekLen], m1[len(syncMagic)+nonceLen+ekLen:]
	k, err := newKex(false)
	if err != nil {
		return nil, err
	}
	ct, ssK, err := encap(ek)
	if err != nil {
		return nil, err
	}
	ssX, err := x25519(k.x, xi)
	if err != nil {
		return nil, err
	}
	rest := cat(nonce(), ct, k.x.PublicKey().Bytes())
	m2 := cat(rest, mac(mk, "R", m1, rest))
	if err := writeFrame(c, m2); err != nil {
		return nil, err
	}
	m3, err := readExact(c, macLen)
	if err != nil {
		return nil, err
	}
	if !hmac.Equal(m3, mac(mk, "I", m1, m2)) {
		return nil, ErrAuth
	}
	return newConn(c, cat(key, ssK, ssX), transcript(syncMagic, m1, m2, m3), syncKeysInfo, false)
}
