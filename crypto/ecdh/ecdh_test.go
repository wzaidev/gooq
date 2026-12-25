package ecdh

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"math/big"
	"testing"
)

type knownVector struct {
	curve              Curve
	private            string
	peer               string
	publicCompressed   string
	publicUncompressed string
	shared             string
	twoCompressed      string
	twoUncompressed    string
}

// These fixtures were generated independently with affine big-integer point
// addition and doubling, rather than with the Jacobian implementation above.
var knownVectors = []knownVector{
	{
		curve:              Secp192K1,
		private:            "0123456789abcdef",
		peer:               "0fedcba987654321",
		publicCompressed:   "02ae33dd92adf41c78fd6823fabb298ba17a0b7f6360bc0bfc",
		publicUncompressed: "04ae33dd92adf41c78fd6823fabb298ba17a0b7f6360bc0bfcbebb04cd87be12bf762f00441f75ea57d3ed1fcd1c7291da",
		shared:             "c4cf98ab7787aad8b03351931239494ccfcfb1df74755dd5",
		twoCompressed:      "03f091cf6331b1747684f5d2549cd1d4b3a8bed93b94f93cb6",
		twoUncompressed:    "04f091cf6331b1747684f5d2549cd1d4b3a8bed93b94f93cb6fd7af42e1e7565a02e6268661c5e42e603da2d98a18f2ed5",
	},
	{
		curve:              Prime256V1,
		private:            "0123456789abcdef",
		peer:               "0fedcba987654321",
		publicCompressed:   "023988322ab9f52c7f11d5d1aa92a2ac0b00275bcad8e934682257323fda672482",
		publicUncompressed: "043988322ab9f52c7f11d5d1aa92a2ac0b00275bcad8e934682257323fda672482855b7389f116c19c0014311c3d57dc02001e3a0ec8bd90c797732034aacd9918",
		shared:             "af63d94b658133fdfcf48a473d136e30e075bc1eb943a38f55c7a445367ffe5a",
		twoCompressed:      "037cf27b188d034f7e8a52380304b51ac3c08969e277f21b35a60b48fc47669978",
		twoUncompressed:    "047cf27b188d034f7e8a52380304b51ac3c08969e277f21b35a60b48fc4766997807775510db8ed040293d9ac69f7430dbba7dade63ce982299e04b79d227873d1",
	},
}

func decodeHex(t *testing.T, value string) []byte {
	t.Helper()
	decoded, err := hex.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}

func encodeSecret(raw []byte) []byte {
	encoded := make([]byte, len(raw)+4)
	encoded[3] = byte(len(raw))
	copy(encoded[4:], raw)
	return encoded
}

func providerFromHex(t *testing.T, curve Curve, scalar string) *Provider {
	t.Helper()
	provider, err := FromSecret(curve, encodeSecret(decodeHex(t, scalar)))
	if err != nil {
		t.Fatal(err)
	}
	return provider
}

func TestIndependentKnownVectors(t *testing.T) {
	for _, vector := range knownVectors {
		t.Run(vectorCurveName(vector.curve), func(t *testing.T) {
			alice := providerFromHex(t, vector.curve, vector.private)
			bob := providerFromHex(t, vector.curve, vector.peer)
			if got := alice.PackPublic(true); !bytes.Equal(got, decodeHex(t, vector.publicCompressed)) {
				t.Fatalf("compressed public key\n got %x\nwant %s", got, vector.publicCompressed)
			}
			if got := alice.PackPublic(false); !bytes.Equal(got, decodeHex(t, vector.publicUncompressed)) {
				t.Fatalf("uncompressed public key\n got %x\nwant %s", got, vector.publicUncompressed)
			}
			if got, want := alice.PackSecret(), encodeSecret(decodeHex(t, vector.private)); !bytes.Equal(got, want) {
				t.Fatalf("packed secret %x != %x", got, want)
			}

			wantShared := decodeHex(t, vector.shared)
			for _, compressed := range []bool{false, true} {
				shared, err := alice.KeyExchange(bob.PackPublic(compressed))
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(shared, wantShared) {
					t.Fatalf("shared secret %x != %x", shared, wantShared)
				}
				reciprocal, err := bob.KeyExchange(alice.PackPublic(compressed))
				if err != nil || !bytes.Equal(reciprocal, wantShared) {
					t.Fatalf("reciprocal shared secret %x, %v", reciprocal, err)
				}
			}
			packSize := alice.def.packSize
			wantHash := md5.Sum(wantShared[:packSize])
			hashed, err := alice.KeyExchange(bob.PackPublic(true), true)
			if err != nil || !bytes.Equal(hashed, wantHash[:]) {
				t.Fatalf("hashed secret %x, %v; want %x", hashed, err, wantHash)
			}

			two := providerFromHex(t, vector.curve, "02")
			if got := two.PackPublic(true); !bytes.Equal(got, decodeHex(t, vector.twoCompressed)) {
				t.Fatalf("2G compressed %x != %s", got, vector.twoCompressed)
			}
			if got := two.PackPublic(false); !bytes.Equal(got, decodeHex(t, vector.twoUncompressed)) {
				t.Fatalf("2G uncompressed %x != %s", got, vector.twoUncompressed)
			}
			one := providerFromHex(t, vector.curve, "01")
			twoX := decodeHex(t, vector.twoUncompressed)[1 : 1+two.def.byteSize]
			shared, err := one.KeyExchange(two.PackPublic(true))
			if err != nil || !bytes.Equal(shared, twoX) {
				t.Fatalf("decompressed 2G x %x, %v != %x", shared, err, twoX)
			}
		})
	}
}

func vectorCurveName(curve Curve) string {
	if curve == Secp192K1 {
		return "secp192k1"
	}
	return "prime256v1"
}

func TestKotlinServerFixtures(t *testing.T) {
	tests := []struct {
		curve Curve
		key   string
	}{
		{Secp192K1, "04928D8850673088B343264E0C6BACB8496D697799F37211DEB25BB73906CB089FEA9639B4E0260498B51A992D50813DA8"},
		{Prime256V1, "049d1423332735980edabe7e9ea451b3395b6f35250db8fc56f25889f628cbae3e8e73077914071eeebc108f4e0170057792bb17aa303af652313d17c1ac815e79"},
	}
	for _, test := range tests {
		provider := providerFromHex(t, test.curve, "01")
		publicKey := decodeHex(t, test.key)
		shared, err := provider.KeyExchange(publicKey)
		if err != nil {
			t.Fatal(err)
		}
		want := publicKey[1 : 1+provider.def.byteSize]
		if !bytes.Equal(shared, want) {
			t.Fatalf("%s shared %x != fixture x %x", provider.def.name, shared, want)
		}
		hashed, err := KeyExchange(provider, publicKey, true)
		if err != nil {
			t.Fatal(err)
		}
		wantHash := md5.Sum(want[:provider.def.packSize])
		if !bytes.Equal(hashed, wantHash[:]) {
			t.Fatalf("%s hashed %x != %x", provider.def.name, hashed, wantHash)
		}
	}
}

func TestRandomRoundTrips(t *testing.T) {
	for _, curve := range []Curve{Secp192K1, Prime256V1} {
		t.Run(vectorCurveName(curve), func(t *testing.T) {
			for i := 0; i < 3; i++ {
				alice, err := GenerateKeyPair(curve)
				if err != nil {
					t.Fatal(err)
				}
				bob, err := GenerateKeyPair(curve)
				if err != nil {
					t.Fatal(err)
				}
				for _, compressed := range []bool{false, true} {
					a, err := alice.KeyExchange(bob.PackPublic(compressed))
					if err != nil {
						t.Fatal(err)
					}
					b, err := bob.KeyExchange(alice.PackPublic(compressed))
					if err != nil {
						t.Fatal(err)
					}
					if !bytes.Equal(a, b) || len(a) != alice.def.byteSize {
						t.Fatalf("round trip %d: %x != %x", i, a, b)
					}
					ah, err := alice.KeyExchange(bob.PackPublic(compressed), true)
					if err != nil {
						t.Fatal(err)
					}
					bh, err := bob.KeyExchange(alice.PackPublic(compressed), true)
					if err != nil || !bytes.Equal(ah, bh) || len(ah) != md5.Size {
						t.Fatalf("hashed round trip %d: %x != %x (%v)", i, ah, bh, err)
					}
				}
			}
		})
	}
}

func TestSecretReductionAndGeneration(t *testing.T) {
	for _, curve := range []Curve{Secp192K1, Prime256V1} {
		def, _ := curve.definition()
		nPlusOne := new(big.Int).Add(def.n, big.NewInt(1)).Bytes()
		provider, err := FromSecret(curve, encodeSecret(nPlusOne))
		if err != nil {
			t.Fatal(err)
		}
		if provider.secret.Cmp(big.NewInt(1)) != 0 || !bytes.Equal(provider.PackSecret(), encodeSecret([]byte{1})) {
			t.Fatalf("%s did not reduce n+1", def.name)
		}

		overlong := append([]byte{1}, make([]byte, def.byteSize)...)
		provider, err = FromSecret(curve, encodeSecret(overlong))
		if err != nil {
			t.Fatalf("%s overlong scalar: %v", def.name, err)
		}
		want := new(big.Int).Mod(new(big.Int).SetBytes(overlong), def.n)
		if provider.secret.Cmp(want) != 0 {
			t.Fatalf("%s overlong reduction = %x, want %x", def.name, provider.secret, want)
		}

		for _, raw := range [][]byte{nil, make([]byte, def.byteSize), def.n.Bytes()} {
			if _, err := FromSecret(curve, encodeSecret(raw)); !errors.Is(err, ErrGeneratedPublicKey) {
				t.Fatalf("%s accepted zero scalar: %v", def.name, err)
			}
		}
		if _, err := FromSecret(curve, []byte{0, 0, 0}); !errors.Is(err, ErrInvalidSecretFormat) {
			t.Fatal(err)
		}
		if _, err := FromSecret(curve, []byte{0, 0, 0, 2, 1}); !errors.Is(err, ErrLengthMismatch) {
			t.Fatal(err)
		}

		zero := make([]byte, def.byteSize)
		atOrder := def.n.FillBytes(make([]byte, def.byteSize))
		one := make([]byte, def.byteSize)
		one[len(one)-1] = 1
		random := bytes.NewReader(append(append(append([]byte{}, zero...), atOrder...), one...))
		generated, err := generateKeyPair(def, random)
		if err != nil || generated.secret.Cmp(big.NewInt(1)) != 0 {
			t.Fatalf("%s rejection sampling = %v, %v", def.name, generated, err)
		}
	}

	provider, err := GenerateKeyPair()
	if err != nil || provider.Curve() != Prime256V1 {
		t.Fatalf("default curve = %v, %v", provider, err)
	}
	if _, err := GenerateKeyPair(Curve(99)); err == nil {
		t.Fatal("accepted unknown curve")
	}
}

func TestInvalidPublicPoints(t *testing.T) {
	for _, curve := range []Curve{Secp192K1, Prime256V1} {
		t.Run(vectorCurveName(curve), func(t *testing.T) {
			provider := providerFromHex(t, curve, "01")
			size := provider.def.byteSize
			valid := provider.PackPublic(false)
			offCurve := append([]byte(nil), valid...)
			offCurve[len(offCurve)-1] ^= 1
			xAtP := make([]byte, size*2+1)
			xAtP[0] = 4
			provider.def.p.FillBytes(xAtP[1 : size+1])
			compressedAtP := make([]byte, size+1)
			compressedAtP[0] = 2
			provider.def.p.FillBytes(compressedAtP[1:])

			tests := []struct {
				key  []byte
				want error
			}{
				{nil, ErrLengthMismatch},
				{make([]byte, size), ErrLengthMismatch},
				{append([]byte{5}, make([]byte, size)...), ErrInvalidPublicKeyFormat},
				{append([]byte{4}, make([]byte, size)...), ErrInvalidUncompressedLength},
				{append([]byte{2}, make([]byte, size*2)...), ErrInvalidCompressedLength},
				{offCurve, ErrPointNotOnCurve},
				{xAtP, ErrPointNotOnCurve},
				{compressedAtP, ErrCompressedX},
			}
			for _, test := range tests {
				if _, err := provider.KeyExchange(test.key); !errors.Is(err, test.want) {
					t.Fatalf("error = %v, want %v", err, test.want)
				}
			}

			foundNonResidue := false
			for i := 0; i < 100 && !foundNonResidue; i++ {
				x := big.NewInt(int64(i))
				if _, err := provider.def.decompressY(x, false); err == nil {
					continue
				}
				encoded := make([]byte, size+1)
				encoded[0] = 2
				x.FillBytes(encoded[1:])
				if _, err := provider.KeyExchange(encoded); !errors.Is(err, ErrCompressedPointNotOnCurve) {
					t.Fatalf("non-residue error = %v", err)
				}
				foundNonResidue = true
			}
			if !foundNonResidue {
				t.Fatal("could not find deterministic non-residue")
			}
		})
	}
}
