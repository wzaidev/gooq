// Package ecdh implements the ECDH conventions used by Acidify login.
package ecdh

import (
	"crypto/elliptic"
	"crypto/md5"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"math/big"
	"sync"
)

// Curve identifies one of the two curves used by Acidify.
type Curve uint8

const (
	Secp192K1 Curve = iota
	Prime256V1
)

var (
	ErrInvalidSecretFormat       = errors.New("Invalid secret key format")
	ErrLengthMismatch            = errors.New("Length does not match")
	ErrGeneratedPublicKey        = errors.New("Generated public key is not on the curve")
	ErrSharedSecretInfinity      = errors.New("Shared secret resulted in point at infinity")
	ErrInvalidUncompressedLength = errors.New("Invalid uncompressed public key length")
	ErrInvalidCompressedLength   = errors.New("Invalid compressed public key length")
	ErrPointNotOnCurve           = errors.New("Input point is not on the curve")
	ErrCompressedX               = errors.New("Invalid compressed public key: x >= p")
	ErrCompressedPointNotOnCurve = errors.New("Invalid compressed public key: point not on curve")
	ErrInvalidPublicKeyFormat    = errors.New("Invalid public key format")
	ErrProviderCleared           = errors.New("ecdh: provider has been cleared")
)

type curveDefinition struct {
	curve    Curve
	name     string
	p        *big.Int
	a        *big.Int
	b        *big.Int
	gx       *big.Int
	gy       *big.Int
	n        *big.Int
	byteSize int
	packSize int
	native   elliptic.Curve
}

var (
	secp192k1 = &curveDefinition{
		curve:    Secp192K1,
		name:     "secp192k1",
		p:        mustHex("FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFEFFFFEE37"),
		a:        new(big.Int),
		b:        big.NewInt(3),
		gx:       mustHex("DB4FF10EC057E9AE26B07D0280B7F4341DA5D1B1EAE06C7D"),
		gy:       mustHex("9B2F2F6D9C5628A7844163D015BE86344082AA88D95E2F9D"),
		n:        mustHex("FFFFFFFFFFFFFFFFFFFFFFFE26F2FC170F69466A74DEFD8D"),
		byteSize: 24,
		packSize: 24,
	}
	prime256v1 = &curveDefinition{
		curve:    Prime256V1,
		name:     "prime256v1",
		p:        mustHex("FFFFFFFF00000001000000000000000000000000FFFFFFFFFFFFFFFFFFFFFFFF"),
		a:        mustHex("FFFFFFFF00000001000000000000000000000000FFFFFFFFFFFFFFFFFFFFFFFC"),
		b:        mustHex("5AC635D8AA3A93E7B3EBBD55769886BC651D06B0CC53B0F63BCE3C3E27D2604B"),
		gx:       mustHex("6B17D1F2E12C4247F8BCE6E563A440F277037D812DEB33A0F4A13945D898C296"),
		gy:       mustHex("4FE342E2FE1A7F9B8EE7EB4A7C0F9E162BCE33576B315ECECBB6406837BF51F5"),
		n:        mustHex("FFFFFFFF00000000FFFFFFFFFFFFFFFFBCE6FAADA7179E84F3B9CAC2FC632551"),
		byteSize: 32,
		packSize: 16,
		native:   elliptic.P256(),
	}
)

func mustHex(s string) *big.Int {
	n, ok := new(big.Int).SetString(s, 16)
	if !ok {
		panic("ecdh: invalid curve constant")
	}
	return n
}

func (c Curve) definition() (*curveDefinition, error) {
	switch c {
	case Secp192K1:
		return secp192k1, nil
	case Prime256V1:
		return prime256v1, nil
	default:
		return nil, fmt.Errorf("ecdh: unsupported curve %d", c)
	}
}

// Provider owns an ECDH private scalar and its corresponding public point.
// Clear invalidates the provider and waits for in-flight operations. Providers
// must not be copied; construction returns the single owning pointer.
type Provider struct {
	mu      sync.RWMutex
	def     *curveDefinition
	secret  *big.Int
	x       *big.Int
	y       *big.Int
	cleared bool
}

// GenerateKeyPair generates a key pair. With no argument it uses Prime256V1,
// matching the Kotlin API's default.
func GenerateKeyPair(curves ...Curve) (*Provider, error) {
	if len(curves) > 1 {
		return nil, errors.New("ecdh: expected at most one curve")
	}
	curve := Prime256V1
	if len(curves) == 1 {
		curve = curves[0]
	}
	def, err := curve.definition()
	if err != nil {
		return nil, err
	}
	return generateKeyPair(def, rand.Reader)
}

func generateKeyPair(def *curveDefinition, random io.Reader) (*Provider, error) {
	bytes := make([]byte, def.byteSize)
	defer wipeBytes(bytes)
	for {
		if _, err := io.ReadFull(random, bytes); err != nil {
			return nil, err
		}
		secret := new(big.Int).SetBytes(bytes)
		if secret.Sign() != 0 && secret.Cmp(def.n) < 0 {
			provider, err := newProvider(def, secret)
			wipeBigInt(secret)
			return provider, err
		}
		wipeBigInt(secret)
	}
}

// FromSecret loads Acidify's four-byte-header secret representation. The raw
// big-endian integer is reduced modulo the curve order, as in the source.
func FromSecret(curve Curve, encoded []byte) (*Provider, error) {
	def, err := curve.definition()
	if err != nil {
		return nil, err
	}
	if len(encoded) < 4 {
		return nil, ErrInvalidSecretFormat
	}
	length := int(encoded[3])
	if len(encoded)-4 != length {
		return nil, ErrLengthMismatch
	}
	secret := new(big.Int).SetBytes(encoded[4:])
	secret.Mod(secret, def.n)
	provider, err := newProvider(def, secret)
	wipeBigInt(secret)
	return provider, err
}

func newProvider(def *curveDefinition, secret *big.Int) (*Provider, error) {
	secret = new(big.Int).Set(secret)
	if secret.Sign() == 0 {
		return nil, ErrGeneratedPublicKey
	}
	var x, y *big.Int
	if def.native != nil {
		scalar := secret.FillBytes(make([]byte, def.byteSize))
		x, y = def.native.ScalarBaseMult(scalar)
		wipeBytes(scalar)
	} else {
		x, y = def.scalarBaseMult(secret)
	}
	if x == nil || y == nil || !def.isOnCurve(x, y) {
		return nil, ErrGeneratedPublicKey
	}
	return &Provider{def: def, secret: secret, x: x, y: y}, nil
}

// Curve returns the provider's curve, including after Clear.
func (p *Provider) Curve() Curve { return p.def.curve }

// Clear overwrites the private scalar's currently accessible words and
// permanently invalidates this provider. It is idempotent and safe concurrently
// with packing and key exchange. This cannot erase big.Int/library temporaries,
// prior PackSecret/KeyExchange results, or copies made by a Go runtime/GC.
func (p *Provider) Clear() {
	if p == nil {
		return
	}
	p.mu.Lock()
	if !p.cleared {
		wipeBigInt(p.secret)
		p.cleared = true
	}
	p.mu.Unlock()
}

func wipeBigInt(value *big.Int) {
	if value == nil {
		return
	}
	words := value.Bits()
	for i := range words {
		words[i] = 0
	}
	value.SetInt64(0)
}

func wipeBytes(value []byte) {
	for i := range value {
		value[i] = 0
	}
}

// PackPublic returns a SEC 1 compressed or uncompressed public point. It
// returns nil after Clear.
func (p *Provider) PackPublic(compress bool) []byte {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.cleared {
		return nil
	}
	size := p.def.byteSize
	if compress {
		out := make([]byte, size+1)
		out[0] = 0x02 + byte(p.y.Bit(0))
		p.x.FillBytes(out[1:])
		return out
	}
	out := make([]byte, size*2+1)
	out[0] = 0x04
	p.x.FillBytes(out[1 : size+1])
	p.y.FillBytes(out[size+1:])
	return out
}

// PackSecret returns three zero bytes, a one-byte raw length, and the shortest
// big-endian representation of the scalar. The caller owns the returned secret
// copy. PackSecret returns nil after Clear.
func (p *Provider) PackSecret() []byte {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.cleared {
		return nil
	}
	full := p.secret.FillBytes(make([]byte, p.def.byteSize))
	defer wipeBytes(full)
	start := 0
	for start < len(full) && full[start] == 0 {
		start++
	}
	if start == len(full) {
		start = len(full) - 1
	}
	rawLength := len(full) - start
	out := make([]byte, rawLength+4)
	out[3] = byte(rawLength)
	copy(out[4:], full[start:])
	return out
}

// KeyExchange computes the shared x-coordinate. If hash is true, it returns
// MD5(x[:packSize]), where packSize is 24 for secp192k1 and 16 for prime256v1.
func KeyExchange(alice *Provider, bobPublicKey []byte, hash ...bool) ([]byte, error) {
	if alice == nil {
		return nil, errors.New("ecdh: nil provider")
	}
	return alice.KeyExchange(bobPublicKey, hash...)
}

// KeyExchange computes ECDH with a SEC 1 compressed or uncompressed peer point.
func (p *Provider) KeyExchange(publicKey []byte, hash ...bool) ([]byte, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.cleared {
		return nil, ErrProviderCleared
	}
	if len(hash) > 1 {
		return nil, errors.New("ecdh: expected at most one hash option")
	}
	x, y, err := p.def.unpackPublic(publicKey)
	if err != nil {
		return nil, err
	}
	if p.def.native != nil {
		scalar := p.secret.FillBytes(make([]byte, p.def.byteSize))
		x, y = p.def.native.ScalarMult(x, y, scalar)
		wipeBytes(scalar)
	} else {
		x, y = p.def.scalarMult(p.secret, x, y)
	}
	if x == nil || y == nil {
		return nil, ErrSharedSecretInfinity
	}
	xBytes := x.FillBytes(make([]byte, p.def.byteSize))
	wipeBigInt(x)
	wipeBigInt(y)
	if len(hash) == 1 && hash[0] {
		digest := md5.Sum(xBytes[:p.def.packSize])
		wipeBytes(xBytes)
		return digest[:], nil
	}
	return xBytes, nil
}

func (def *curveDefinition) unpackPublic(publicKey []byte) (*big.Int, *big.Int, error) {
	size := def.byteSize
	length := len(publicKey)
	if length != size*2+1 && length != size+1 {
		return nil, nil, ErrLengthMismatch
	}
	switch publicKey[0] {
	case 0x04:
		if length != size*2+1 {
			return nil, nil, ErrInvalidUncompressedLength
		}
		x := new(big.Int).SetBytes(publicKey[1 : size+1])
		y := new(big.Int).SetBytes(publicKey[size+1:])
		if !def.isOnCurve(x, y) {
			return nil, nil, ErrPointNotOnCurve
		}
		return x, y, nil
	case 0x02, 0x03:
		if length != size+1 {
			return nil, nil, ErrInvalidCompressedLength
		}
		x := new(big.Int).SetBytes(publicKey[1:])
		if x.Cmp(def.p) >= 0 {
			return nil, nil, ErrCompressedX
		}
		y, err := def.decompressY(x, publicKey[0] == 0x03)
		if err != nil {
			return nil, nil, err
		}
		return x, y, nil
	default:
		return nil, nil, ErrInvalidPublicKeyFormat
	}
}

func (def *curveDefinition) isOnCurve(x, y *big.Int) bool {
	if x == nil || y == nil || x.Sign() < 0 || y.Sign() < 0 || x.Cmp(def.p) >= 0 || y.Cmp(def.p) >= 0 {
		return false
	}
	lhs := new(big.Int).Mul(y, y)
	lhs.Mod(lhs, def.p)
	rhs := new(big.Int).Mul(x, x)
	rhs.Mul(rhs, x)
	ax := new(big.Int).Mul(def.a, x)
	rhs.Add(rhs, ax)
	rhs.Add(rhs, def.b)
	rhs.Mod(rhs, def.p)
	return lhs.Cmp(rhs) == 0
}

func (def *curveDefinition) decompressY(x *big.Int, odd bool) (*big.Int, error) {
	rhs := new(big.Int).Mul(x, x)
	rhs.Mul(rhs, x)
	rhs.Add(rhs, new(big.Int).Mul(def.a, x))
	rhs.Add(rhs, def.b)
	rhs.Mod(rhs, def.p)

	// Both supported primes are 3 modulo 4, so sqrt(rhs) is rhs^((p+1)/4).
	exponent := new(big.Int).Add(def.p, big.NewInt(1))
	exponent.Rsh(exponent, 2)
	y := new(big.Int).Exp(rhs, exponent, def.p)
	check := new(big.Int).Mul(y, y)
	check.Mod(check, def.p)
	if check.Cmp(rhs) != 0 {
		return nil, ErrCompressedPointNotOnCurve
	}
	if (y.Bit(0) == 0) == odd {
		y.Sub(def.p, y)
	}
	return y, nil
}

// selectBigInt selects b when choice is one and a when it is zero. The input
// coordinates are always fixed-width, reduced field elements.
func selectBigInt(a, b *big.Int, choice, size int) *big.Int {
	aa := a.FillBytes(make([]byte, size))
	bb := b.FillBytes(make([]byte, size))
	for i := range aa {
		aa[i] = byte(subtle.ConstantTimeSelect(choice, int(bb[i]), int(aa[i])))
	}
	return new(big.Int).SetBytes(aa)
}
