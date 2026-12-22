package sntrup761

import (
	"bytes"
	"crypto/rand"
	"crypto/sha512"
	"encoding/hex"
	"testing"
)

// lcg gives the same bytes as the generator the C program below used.
type lcg uint64

func (s *lcg) Read(b []byte) (int, error) {
	for i := range b {
		*s = *s*6364136223846793005 + 1442695040888963407
		b[i] = byte(*s >> 56)
	}
	return len(b), nil
}

// TestReference compares with the C code in OpenSSH 10.6's sntrup761.c. The
// digest is that of its output, for seeds 1 to 40: public key, private key,
// ciphertext, shared key, the key from decapsulating, and the one from
// decapsulating with a flipped bit (byte 7*seed).
func TestReference(t *testing.T) {
	const want = "e1508ef23e3461a862b7c0b7cb88ff5d76ff32e2b1dbe66341eb7b535b142be724d605363f769cc11c3754f06774f2cf245bcabf72fc286e68c33973171e08c9"
	h := sha512.New()
	for seed := 1; seed <= 40; seed++ {
		r := lcg(seed)
		pk, sk, err := GenerateKey(&r)
		if err != nil {
			t.Fatal(err)
		}
		ct, k, err := Encapsulate(&r, pk)
		if err != nil {
			t.Fatal(err)
		}
		k2, err := Decapsulate(ct, sk)
		if err != nil || !bytes.Equal(k, k2) {
			t.Fatalf("seed %d: the keys differ (%v)", seed, err)
		}
		bad := bytes.Clone(ct)
		bad[7*seed] ^= 1
		k3, _ := Decapsulate(bad, sk)
		if bytes.Equal(k, k3) {
			t.Fatalf("seed %d: a changed ciphertext gave the key", seed)
		}
		for _, b := range [][]byte{pk, sk, ct, k, k2, k3} {
			h.Write(b)
		}
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		t.Fatalf("differs from the reference: %s", got)
	}
}

// TestR3Recip checks the inversions by multiplying, for many inputs.
func TestR3Recip(t *testing.T) {
	r := lcg(99)
	found := 0
	for range 2000 {
		var in, inv, one small
		smallRandom(&r, &in)
		if r3Recip(&inv, &in) != 0 {
			continue
		}
		found++
		r3Mult(&one, &in, &inv)
		if want := (small{0: 1}); one != want {
			t.Fatalf("not an inverse: %v", in)
		}
	}
	if found < 1000 {
		t.Fatalf("only %d of 2000 had an inverse", found)
	}
}

func TestFqFreeze(t *testing.T) {
	for x := int32(-1 << 26); x <= 1<<26; x++ {
		want := x % q
		if want > q12 {
			want -= q
		} else if want < -q12 {
			want += q
		}
		if int32(fqFreeze(x)) != want {
			t.Fatalf("%d: %d, want %d", x, fqFreeze(x), want)
		}
	}
}

func TestLengths(t *testing.T) {
	pk, sk, err := GenerateKey(rand.Reader)
	if err != nil || len(pk) != PublicKeySize || len(sk) != PrivateKeySize {
		t.Fatal(len(pk), len(sk), err)
	}
	if _, _, err := Encapsulate(rand.Reader, pk[1:]); err == nil {
		t.Error("took a short public key")
	}
	if _, err := Decapsulate(make([]byte, CiphertextSize+1), sk); err == nil {
		t.Error("took a long ciphertext")
	}
}

func BenchmarkGenerateKey(b *testing.B) {
	for b.Loop() {
		GenerateKey(rand.Reader)
	}
}

func BenchmarkDecapsulate(b *testing.B) {
	pk, sk, _ := GenerateKey(rand.Reader)
	ct, _, _ := Encapsulate(rand.Reader, pk)
	for b.Loop() {
		Decapsulate(ct, sk)
	}
}
