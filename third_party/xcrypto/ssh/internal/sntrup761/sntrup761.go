// Package sntrup761 implements the key encapsulation mechanism Streamlined
// NTRU Prime sntrup761, which OpenSSH uses in its key exchange
// sntrup761x25519-sha512 (RFC 9941).
//
// It is a port to Go of the public domain reference implementation by Daniel
// J. Bernstein, Chitchanok Chuengsatiansup, Tanja Lange and Christine van
// Vredendaal (supercop-20240808, crypto_kem/sntrup761/compact), as found in
// OpenSSH's sntrup761.c. Function names follow it. Like the original it has
// no branches or memory accesses that depend on secrets, but for the retry in
// keyGen. The tests compare it with the output of the C code.
//
// Added by the KobriSH Authors; not part of golang.org/x/crypto.
package sntrup761

import (
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"io"
)

const (
	p   = 761
	q   = 4591
	w   = 286
	q12 = (q - 1) / 2

	hashBytes    = 32
	smallBytes   = (p + 3) / 4
	secretBytes  = 2 * smallBytes
	confirmBytes = 32

	PublicKeySize  = 1158
	PrivateKeySize = secretBytes + PublicKeySize + smallBytes + hashBytes
	CiphertextSize = 1007 + confirmBytes
	SharedKeySize  = 32
)

type (
	small = [p]int8  // coefficients -1, 0, 1
	fq    = [p]int16 // coefficients -q12..q12
)

// GenerateKey makes a key pair.
func GenerateKey(rand io.Reader) (pk, sk []byte, err error) {
	var h fq
	var f, v small
	if err := keyGen(rand, &h, &f, &v); err != nil {
		return nil, nil, err
	}
	pk = rqEncode(&h)
	sk = make([]byte, 0, PrivateKeySize)
	sk = append(sk, smallEncode(&f)...)
	sk = append(sk, smallEncode(&v)...)
	sk = append(sk, pk...)
	rho := make([]byte, smallBytes)
	if _, err := io.ReadFull(rand, rho); err != nil {
		return nil, nil, err
	}
	sk = append(sk, rho...)
	sk = append(sk, hashPrefix(4, pk)...)
	return pk, sk, nil
}

// Encapsulate makes a shared key and its ciphertext for the holder of pk.
func Encapsulate(rand io.Reader, pk []byte) (ct, key []byte, err error) {
	if len(pk) != PublicKeySize {
		return nil, nil, errors.New("sntrup761: wrong public key length")
	}
	var r small
	if err := shortRandom(rand, &r); err != nil {
		return nil, nil, err
	}
	ct, rEnc := hide(&r, pk, hashPrefix(4, pk))
	return ct, hashSession(1, rEnc, ct), nil
}

// Decapsulate returns the shared key in ct. A ciphertext that wasn't made for
// this key gives an unrelated key, not an error.
func Decapsulate(ct, sk []byte) ([]byte, error) {
	if len(ct) != CiphertextSize || len(sk) != PrivateKeySize {
		return nil, errors.New("sntrup761: wrong ciphertext or private key length")
	}
	pk := sk[secretBytes : secretBytes+PublicKeySize]
	rho := sk[secretBytes+PublicKeySize:][:smallBytes]
	cache := sk[secretBytes+PublicKeySize+smallBytes:]

	var r, f, v small
	var c fq
	smallDecode(&f, sk)
	smallDecode(&v, sk[smallBytes:])
	roundedDecode(&c, ct)
	decrypt(&r, &c, &f, &v)
	again, rEnc := hide(&r, pk, cache)

	var diff byte
	for i := range ct {
		diff |= ct[i] ^ again[i]
	}
	mask := nonzeroMask(int16(diff)) // -1 when ct isn't what r encrypts to
	for i := range rEnc {
		rEnc[i] ^= byte(mask) & (rEnc[i] ^ rho[i])
	}
	return hashSession(byte(1+mask), rEnc, ct), nil
}

// --- masks: -1 for yes, 0 for no ----------------------------------------------

func nonzeroMask(x int16) int32  { return -int32(uint16(x)) >> 31 }
func negativeMask(x int32) int32 { return x >> 31 }

// --- sorting (djbsort, portable4) -----------------------------------------------

func minmax(a, b *int32) {
	x, y := *a, *b
	swap := int32((int64(y)-int64(x))>>63) & (x ^ y)
	*a, *b = x^swap, y^swap
}

func sortInt32(x []int32) {
	n := len(x)
	if n < 2 {
		return
	}
	top := 1
	for top < n-top {
		top += top
	}
	for s := top; s >= 1; s >>= 1 {
		i := 0
		for i+2*s <= n {
			for j := i; j < i+s; j++ {
				minmax(&x[j], &x[j+s])
			}
			i += 2 * s
		}
		for j := i; j < n-s; j++ {
			minmax(&x[j], &x[j+s])
		}
		i = 0
		j := 0
		for t := top; t > s; t >>= 1 {
			// chain moves x[j+s] through its partners up to distance t.
			chain := func(j int) {
				a := x[j+s]
				for r := t; r > s; r >>= 1 {
					minmax(&a, &x[j+r])
				}
				x[j+s] = a
			}
			if j != i {
				done := false
				for {
					if j == n-t {
						done = true
						break
					}
					chain(j)
					j++
					if j == i+s {
						i += 2 * s
						break
					}
				}
				if done {
					continue
				}
			}
			for i+s <= n-t {
				for j = i; j < i+s; j++ {
					chain(j)
				}
				i += 2 * s
			}
			for j = i; j < n-t; j++ {
				chain(j)
			}
		}
	}
}

// --- arithmetic -------------------------------------------------------------------

func f3Freeze(x int16) int8 {
	y := int32(x)
	return int8(y - 3*((10923*y+16384)>>15))
}

// fqFreeze reduces x to -q12..q12, for |x| up to 2^26. The quotient is x/q
// rounded: the error of the multiplier moves it by less than 2^26 / 2^41,
// and as q is odd, x/q stays 1/2q away from where rounding changes.
func fqFreeze(x int32) int16 {
	const k = 40
	const m = (1<<k + q/2) / q
	return int16(x - q*int32((int64(x)*m+1<<(k-1))>>k))
}

func divmod14(x uint32, m uint16) (quo uint32, rem uint16) {
	v := 0x80000000 / uint32(m) // m is public
	part := uint32((uint64(x) * uint64(v)) >> 31)
	x -= part * uint32(m)
	quo = part
	part = uint32((uint64(x) * uint64(v)) >> 31)
	x -= part * uint32(m)
	quo += part
	x -= uint32(m)
	quo++
	mask := uint32(negativeMask(int32(x)))
	x += mask & uint32(m)
	quo += mask
	return quo, uint16(x)
}

func mod14(x uint32, m uint16) uint16 {
	_, r := divmod14(x, m)
	return r
}

func r3Mult(h, f, g *small) {
	var fg [2*p - 1]int16
	for i, a := range f {
		row := fg[i : i+p]
		for j, b := range g {
			row[j] += int16(a) * int16(b)
		}
	}
	for i := p; i < 2*p-1; i++ {
		fg[i-p] += fg[i]
	}
	for i := p; i < 2*p-1; i++ {
		fg[i-p+1] += fg[i]
	}
	for i := range h {
		h[i] = f3Freeze(fg[i])
	}
}

func rqMultSmall(h, f *fq, g *small) {
	var fg [2*p - 1]int32
	for i, a := range f {
		row := fg[i : i+p]
		for j, b := range g {
			row[j] += int32(a) * int32(b)
		}
	}
	for i := p; i < 2*p-1; i++ {
		fg[i-p] += fg[i]
	}
	for i := p; i < 2*p-1; i++ {
		fg[i-p+1] += fg[i]
	}
	for i := range h {
		h[i] = fqFreeze(fg[i])
	}
}

// poly3 holds p+1 coefficients -1, 0, 1 as bits, 64 to a word: one for 1 and
// one for -1. The reference handles them one by one; this gives the same
// results with the same absence of branches.
type poly3 struct{ pos, neg [words]uint64 }

const (
	words   = (p + 1 + 63) / 64
	topBits = 1<<((p+1)%64) - 1 // used in the last word
)

func (a *poly3) set(i int, x int8) {
	a.pos[i/64] |= uint64(x&^(x>>7)&1) << (i % 64)
	a.neg[i/64] |= uint64(x>>7&1) << (i % 64)
}

func (a *poly3) at(i int) int8 {
	return int8(a.pos[i/64]>>(i%64)&1) - int8(a.neg[i/64]>>(i%64)&1)
}

// addMul adds b times the number whose masks are given (1: pos, -1: neg).
func (a *poly3) addMul(b *poly3, pos, neg uint64) {
	for i := range a.pos {
		ap, an := a.pos[i], a.neg[i]
		bp := b.pos[i]&pos | b.neg[i]&neg
		bn := b.neg[i]&pos | b.pos[i]&neg
		a0, b0 := ^(ap | an), ^(bp | bn)
		a.pos[i] = ap&b0 | bp&a0 | an&bn
		a.neg[i] = an&b0 | bn&a0 | ap&bp
	}
}

// swap3 exchanges a and b where mask is all ones.
func swap3(a, b *poly3, mask uint64) {
	for i := range a.pos {
		t := mask & (a.pos[i] ^ b.pos[i])
		a.pos[i] ^= t
		b.pos[i] ^= t
		t = mask & (a.neg[i] ^ b.neg[i])
		a.neg[i] ^= t
		b.neg[i] ^= t
	}
}

func shiftUp(w *[words]uint64) {
	for i := words - 1; i > 0; i-- {
		w[i] = w[i]<<1 | w[i-1]>>63
	}
	w[0] <<= 1
	w[words-1] &= topBits
}

func shiftDown(w *[words]uint64) {
	for i := range words - 1 {
		w[i] = w[i]>>1 | w[i+1]<<63
	}
	w[words-1] >>= 1
}

// r3Recip sets out to 1/in; it returns 0 when there is one, else -1.
func r3Recip(out, in *small) int32 {
	var f, g, v, r poly3
	r.set(0, 1)
	f.set(0, 1)
	f.set(p-1, -1)
	f.set(p, -1)
	for i, x := range in {
		g.set(p-1-i, x)
	}
	delta := int32(1)
	for range 2*p - 1 {
		shiftUp(&v.pos)
		shiftUp(&v.neg)
		// sign = -g[0]*f[0], as masks
		gp, gn, fp, fn := g.pos[0]&1, g.neg[0]&1, f.pos[0]&1, f.neg[0]&1
		pos, neg := -(gp&fn | gn&fp), -(gp&fp | gn&fn)
		swap := negativeMask(-delta) & -int32(gp|gn)
		delta ^= swap & (delta ^ -delta)
		delta++
		mask := uint64(int64(swap))
		swap3(&f, &g, mask)
		swap3(&v, &r, mask)
		g.addMul(&f, pos, neg)
		r.addMul(&v, pos, neg)
		shiftDown(&g.pos)
		shiftDown(&g.neg)
	}
	sign := f.at(0)
	for i := range out {
		out[i] = sign * v.at(p-1-i)
	}
	return nonzeroMask(int16(delta))
}

func fqRecip(a int16) int16 {
	x := a
	for i := 1; i < q-2; i++ {
		x = fqFreeze(int32(a) * int32(x))
	}
	return x
}

// rqRecip3 sets out to 1/(3*in), which always exists. It runs the reference's
// loop only over the coefficients that matter, which the round alone decides:
// a step looks one place further up in f and g, so with n rounds left nothing
// above place n reaches the result, and v and r grow by one place per round.
func rqRecip3(out *fq, in *small) {
	var f, g, v, r [p + 1]int16
	r[0] = fqRecip(3)
	f[0], f[p-1], f[p] = 1, -1, -1
	for i, x := range in {
		g[p-1-i] = int16(x)
	}
	delta := int32(1)
	for round := range 2*p - 1 {
		nf, nv := min(p+1, 2*p-round), min(p+1, round+2)
		swap := negativeMask(-delta) & nonzeroMask(g[0])
		delta ^= swap & (delta ^ -delta)
		delta++
		s := int16(swap)
		t := s & (f[0] ^ g[0])
		f0, g0 := int32(f[0]^t), int32(g[0]^t)
		ff, gg := f[:nf], g[:nf]
		for i, x := range ff {
			y := gg[i]
			t := s & (x ^ y)
			x, y = x^t, y^t
			ff[i] = x
			gg[max(i, 1)-1] = fqFreeze(f0*int32(y) - g0*int32(x))
		}
		g[nf-1] = 0
		vv, rr := v[:nv], r[:nv]
		var last int16
		for i, y := range rr {
			x := last
			last = vv[i]
			t := s & (x ^ y)
			x, y = x^t, y^t
			vv[i] = x
			rr[i] = fqFreeze(f0*int32(y) - g0*int32(x))
		}
	}
	scale := int32(fqRecip(f[0]))
	for i := range out {
		out[i] = fqFreeze(scale * int32(v[p-1-i]))
	}
}

// --- encodings ----------------------------------------------------------------------

func encode(out []byte, r, m []uint16) []byte {
	n := len(r)
	if n == 1 {
		x, lim := r[0], uint32(m[0])
		for lim > 1 {
			out = append(out, byte(x))
			x >>= 8
			lim = (lim + 255) >> 8
		}
		return out
	}
	r2, m2 := make([]uint16, (n+1)/2), make([]uint16, (n+1)/2)
	i := 0
	for ; i < n-1; i += 2 {
		m0 := uint32(m[i])
		x := uint32(r[i]) + uint32(r[i+1])*m0
		lim := uint32(m[i+1]) * m0
		for lim >= 16384 {
			out = append(out, byte(x))
			x >>= 8
			lim = (lim + 255) >> 8
		}
		r2[i/2], m2[i/2] = uint16(x), uint16(lim)
	}
	if i < n {
		r2[i/2], m2[i/2] = r[i], m[i]
	}
	return encode(out, r2, m2)
}

func decode(out []uint16, s []byte, m []uint16) {
	n := len(m)
	if n == 1 {
		switch {
		case m[0] == 1:
			out[0] = 0
		case m[0] <= 256:
			out[0] = mod14(uint32(s[0]), m[0])
		default:
			out[0] = mod14(uint32(s[0])+uint32(s[1])<<8, m[0])
		}
		return
	}
	r2, m2 := make([]uint16, (n+1)/2), make([]uint16, (n+1)/2)
	bottomR, bottomT := make([]uint32, n/2), make([]uint32, n/2)
	i := 0
	for ; i < n-1; i += 2 {
		lim := uint32(m[i]) * uint32(m[i+1])
		switch {
		case lim > 256*16383:
			bottomT[i/2] = 256 * 256
			bottomR[i/2] = uint32(s[0]) + 256*uint32(s[1])
			s = s[2:]
			m2[i/2] = uint16((((lim + 255) >> 8) + 255) >> 8)
		case lim >= 16384:
			bottomT[i/2] = 256
			bottomR[i/2] = uint32(s[0])
			s = s[1:]
			m2[i/2] = uint16((lim + 255) >> 8)
		default:
			bottomT[i/2] = 1
			m2[i/2] = uint16(lim)
		}
	}
	if i < n {
		m2[i/2] = m[i]
	}
	decode(r2, s, m2)
	for i = 0; i < n-1; i += 2 {
		r1, r0 := divmod14(bottomR[i/2]+bottomT[i/2]*uint32(r2[i/2]), m[i])
		out[i], out[i+1] = r0, mod14(r1, m[i+1])
	}
	if i < n {
		out[i] = r2[i/2]
	}
}

func filled(m uint16) []uint16 {
	out := make([]uint16, p)
	for i := range out {
		out[i] = m
	}
	return out
}

func rqEncode(h *fq) []byte {
	r := make([]uint16, p)
	for i, x := range h {
		r[i] = uint16(x + q12)
	}
	return encode(make([]byte, 0, PublicKeySize), r, filled(q))
}

func rqDecode(h *fq, s []byte) {
	r := make([]uint16, p)
	decode(r, s, filled(q))
	for i, x := range r {
		h[i] = int16(x) - q12
	}
}

func roundedEncode(c *fq) []byte {
	r := make([]uint16, p)
	for i, x := range c {
		r[i] = uint16((int32(x+q12) * 10923) >> 15)
	}
	return encode(make([]byte, 0, CiphertextSize), r, filled((q+2)/3))
}

func roundedDecode(c *fq, s []byte) {
	r := make([]uint16, p)
	decode(r, s, filled((q+2)/3))
	for i, x := range r {
		c[i] = int16(x*3) - q12
	}
}

func smallEncode(f *small) []byte {
	out := make([]byte, smallBytes)
	for i, x := range f {
		out[i/4] |= byte(x+1) << (2 * (i % 4))
	}
	return out
}

func smallDecode(f *small, s []byte) {
	for i := range f {
		f[i] = int8(s[i/4]>>(2*(i%4))&3) - 1
	}
}

// --- the scheme ------------------------------------------------------------------------

func random32(rand io.Reader, l *[p]uint32) error {
	b := make([]byte, 4*p)
	if _, err := io.ReadFull(rand, b); err != nil {
		return err
	}
	for i := range l {
		l[i] = binary.LittleEndian.Uint32(b[4*i:])
	}
	clear(b)
	return nil
}

// shortRandom sets out to a random polynomial with w nonzero coefficients.
func shortRandom(rand io.Reader, out *small) error {
	var l [p]uint32
	if err := random32(rand, &l); err != nil {
		return err
	}
	var x [p]int32
	for i, v := range l {
		if i < w {
			v &^= 1
		} else {
			v = v&^2 | 1
		}
		x[i] = int32(v ^ 0x80000000) // sorts as unsigned
	}
	sortInt32(x[:])
	for i, v := range x {
		out[i] = int8(v&3) - 1
	}
	return nil
}

func smallRandom(rand io.Reader, out *small) error {
	var l [p]uint32
	if err := random32(rand, &l); err != nil {
		return err
	}
	for i, v := range l {
		out[i] = int8(((v&0x3fffffff)*3)>>30) - 1
	}
	return nil
}

func keyGen(rand io.Reader, h *fq, f, ginv *small) error {
	var g small
	for {
		if err := smallRandom(rand, &g); err != nil {
			return err
		}
		if r3Recip(ginv, &g) == 0 {
			break
		}
	}
	if err := shortRandom(rand, f); err != nil {
		return err
	}
	var finv fq
	rqRecip3(&finv, f)
	rqMultSmall(h, &finv, &g)
	return nil
}

func decrypt(r *small, c *fq, f, ginv *small) {
	var cf fq
	rqMultSmall(&cf, c, f)
	var e, ev small
	for i, x := range cf {
		e[i] = f3Freeze(fqFreeze(3 * int32(x)))
	}
	r3Mult(&ev, &e, ginv)
	weight := int16(0)
	for _, x := range ev {
		weight += int16(x & 1)
	}
	mask := int8(nonzeroMask(weight - w))
	for i, x := range ev {
		if i < w {
			r[i] = (x^1)&^mask ^ 1
		} else {
			r[i] = x &^ mask
		}
	}
}

// hide encrypts r for pk; cache is the hash of pk.
func hide(r *small, pk, cache []byte) (ct, rEnc []byte) {
	rEnc = smallEncode(r)
	var h, hr fq
	rqDecode(&h, pk)
	rqMultSmall(&hr, &h, r)
	for i, x := range hr {
		hr[i] = x - int16(f3Freeze(x))
	}
	ct = roundedEncode(&hr)
	confirm := hashPrefix(2, append(hashPrefix(3, rEnc), cache...))
	return append(ct, confirm...), rEnc
}

func hashPrefix(b byte, in []byte) []byte {
	h := sha512.New()
	h.Write([]byte{b})
	h.Write(in)
	return h.Sum(nil)[:hashBytes:hashBytes]
}

func hashSession(b byte, y, z []byte) []byte {
	return hashPrefix(b, append(hashPrefix(3, y), z...))
}
