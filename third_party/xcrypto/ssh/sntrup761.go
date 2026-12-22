// Added by the KobriSH Authors, after mlkem.go; not part of golang.org/x/crypto.

package ssh

import (
	"crypto"
	"crypto/sha512"
	"errors"
	"fmt"
	"io"

	"golang.org/x/crypto/curve25519"
	"golang.org/x/crypto/ssh/internal/sntrup761"
)

// KeyExchangeSNTRUP761X25519 is the post-quantum key exchange of OpenSSH 8.5
// to 9.8, which don't have mlkem768x25519-sha256 yet. Until OpenSSH 9.9 it
// only had the name with the vendor suffix.
const (
	KeyExchangeSNTRUP761X25519        = "sntrup761x25519-sha512"
	KeyExchangeSNTRUP761X25519OpenSSH = "sntrup761x25519-sha512@openssh.com"
)

// sntrup761WithCurve25519sha512 implements the hybrid sntrup761x25519-sha512
// key exchange method, as described by RFC 9941.
type sntrup761WithCurve25519sha512 struct{}

func (kex *sntrup761WithCurve25519sha512) Client(c packetConn, rand io.Reader, magics *handshakeMagics) (*kexResult, error) {
	var c25519kp curve25519KeyPair
	if err := c25519kp.generate(rand); err != nil {
		return nil, err
	}

	pk, sk, err := sntrup761.GenerateKey(rand)
	if err != nil {
		return nil, err
	}

	hybridKey := append(pk, c25519kp.pub[:]...)
	if err := c.writePacket(Marshal(&kexECDHInitMsg{hybridKey})); err != nil {
		return nil, err
	}

	packet, err := c.readPacket()
	if err != nil {
		return nil, err
	}

	var reply kexECDHReplyMsg
	if err = Unmarshal(packet, &reply); err != nil {
		return nil, err
	}

	if len(reply.EphemeralPubKey) != sntrup761.CiphertextSize+32 {
		return nil, errors.New("ssh: peer's sntrup761x25519 public value has wrong length")
	}

	// Perform KEM decapsulate operation to obtain the shared key.
	kemSecret, err := sntrup761.Decapsulate(reply.EphemeralPubKey[:sntrup761.CiphertextSize], sk)
	if err != nil {
		return nil, err
	}

	// Complete Curve25519 ECDH to obtain its shared key.
	c25519Secret, err := curve25519.X25519(c25519kp.priv[:], reply.EphemeralPubKey[sntrup761.CiphertextSize:])
	if err != nil {
		return nil, fmt.Errorf("ssh: peer's sntrup761x25519 public value is not valid: %w", err)
	}
	// Compute actual shared key.
	h := sha512.New()
	h.Write(kemSecret)
	h.Write(c25519Secret)
	secret := h.Sum(nil)

	h.Reset()
	magics.write(h)
	writeString(h, reply.HostKey)
	writeString(h, hybridKey)
	writeString(h, reply.EphemeralPubKey)

	K := make([]byte, stringLength(len(secret)))
	marshalString(K, secret)
	h.Write(K)

	return &kexResult{
		H:         h.Sum(nil),
		K:         K,
		HostKey:   reply.HostKey,
		Signature: reply.Signature,
		Hash:      crypto.SHA512,
	}, nil
}

func (kex *sntrup761WithCurve25519sha512) Server(c packetConn, rand io.Reader, magics *handshakeMagics, priv AlgorithmSigner, algo string) (*kexResult, error) {
	packet, err := c.readPacket()
	if err != nil {
		return nil, err
	}

	var kexInit kexECDHInitMsg
	if err = Unmarshal(packet, &kexInit); err != nil {
		return nil, err
	}

	if len(kexInit.ClientPubKey) != sntrup761.PublicKeySize+32 {
		return nil, errors.New("ssh: peer's sntrup761x25519 public value has wrong length")
	}

	// Perform KEM encapsulate operation to obtain ciphertext and shared key.
	kemCiphertext, kemSecret, err := sntrup761.Encapsulate(rand, kexInit.ClientPubKey[:sntrup761.PublicKeySize])
	if err != nil {
		return nil, err
	}

	// Perform server side of Curve25519 ECDH to obtain server public value and
	// shared key.
	var c25519kp curve25519KeyPair
	if err := c25519kp.generate(rand); err != nil {
		return nil, err
	}
	c25519Secret, err := curve25519.X25519(c25519kp.priv[:], kexInit.ClientPubKey[sntrup761.PublicKeySize:])
	if err != nil {
		return nil, fmt.Errorf("ssh: peer's sntrup761x25519 public value is not valid: %w", err)
	}
	hybridKey := append(kemCiphertext, c25519kp.pub[:]...)

	// Compute actual shared key.
	h := sha512.New()
	h.Write(kemSecret)
	h.Write(c25519Secret)
	secret := h.Sum(nil)

	hostKeyBytes := priv.PublicKey().Marshal()

	h.Reset()
	magics.write(h)
	writeString(h, hostKeyBytes)
	writeString(h, kexInit.ClientPubKey)
	writeString(h, hybridKey)

	K := make([]byte, stringLength(len(secret)))
	marshalString(K, secret)
	h.Write(K)

	H := h.Sum(nil)

	sig, err := signAndMarshal(priv, rand, H, algo)
	if err != nil {
		return nil, err
	}

	reply := kexECDHReplyMsg{
		EphemeralPubKey: hybridKey,
		HostKey:         hostKeyBytes,
		Signature:       sig,
	}
	if err := c.writePacket(Marshal(&reply)); err != nil {
		return nil, err
	}
	return &kexResult{
		H:         H,
		K:         K,
		HostKey:   hostKeyBytes,
		Signature: sig,
		Hash:      crypto.SHA512,
	}, nil
}
