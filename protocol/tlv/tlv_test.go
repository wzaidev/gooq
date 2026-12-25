package tlv

import (
	"bytes"
	"errors"
	"testing"
)

func TestPCTLVByteGoldens(t *testing.T) {
	tests := []struct {
		name  string
		build func(*Tlv)
		want  string
	}{
		{"18", func(b *Tlv) { b.Tlv18() }, `
			0001 0018 0016 0000 00000005 00000000 00001f41 01020304 0000 0000`},
		{"100", func(b *Tlv) { b.Tlv100() }, `
			0001 0100 0016 0000 00000005 11121314 21222324 31323334 41424344`},
		{"106A2", func(b *Tlv) { b.Tlv106A2() }, `0001 0106 0003 112233`},
		{"107", func(b *Tlv) { b.Tlv107() }, `0001 0107 0006 0001 0d 0000 01`},
		{"116", func(b *Tlv) { b.Tlv116() }, `0001 0116 000a 00 00b7fffc 51525354 00`},
		{"124", func(b *Tlv) { b.Tlv124() }, `0001 0124 000c 000000000000000000000000`},
		{"128", func(b *Tlv) { b.Tlv128() }, `
			0001 0128 0021 0000 00 00 00 00000000 0002 6f73
			0010 000102030405060708090a0b0c0d0e0f 0000`},
		{"141", func(b *Tlv) { b.Tlv141() }, `
			0001 0141 000f 00000007 556e6b6e6f776e 00000000`},
		{"142", func(b *Tlv) { b.Tlv142() }, `0001 0142 0007 0000 0003 706b67`},
		{"145", func(b *Tlv) { b.Tlv145() }, `
			0001 0145 0010 000102030405060708090a0b0c0d0e0f`},
		{"147", func(b *Tlv) { b.Tlv147() }, `
			0001 0147 000d 11121314 0002 7074 0003 706b67`},
		{"166", func(b *Tlv) { b.Tlv166() }, `0001 0166 0001 05`},
		{"16a", func(b *Tlv) { b.Tlv16a() }, `0001 016a 0002 aabb`},
		{"16e", func(b *Tlv) { b.Tlv16e() }, `0001 016e 0003 646576`},
		{"177", func(b *Tlv) { b.Tlv177() }, `0001 0177 000a 01 00000000 0003 73646b`},
		{"191", func(b *Tlv) { b.Tlv191() }, `0001 0191 0001 00`},
		{"318", func(b *Tlv) { b.Tlv318() }, `0001 0318 0000`},
		{"521", func(b *Tlv) { b.Tlv521() }, `
			0001 0521 000d 00000013 0007 6261736963696d`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			builder := NewTlv(testPCParams())
			test.build(builder)
			got, err := builder.Build()
			requireGolden(t, got, err, test.want)
		})
	}
}

func TestPCTLV144GoldenAndNestedPlaintext(t *testing.T) {
	capture := &encryptionCapture{result: []byte{0xde, 0xad}}
	params := testPCParams()
	params.TGTGT = sequence(16)
	params.Encrypt = capture.encrypt
	builder := NewTlv(params)
	builder.Tlv144()
	got, err := builder.Build()
	requireGolden(t, got, err, `0001 0144 0002 dead`)
	if len(capture.plains) != 1 || len(capture.keys) != 1 {
		t.Fatalf("encryption calls = %d/%d, want 1/1", len(capture.plains), len(capture.keys))
	}
	if !bytes.Equal(capture.keys[0], params.TGTGT) {
		t.Fatalf("key = %x, want %x", capture.keys[0], params.TGTGT)
	}
	requireGolden(t, capture.plains[0], nil, `
		0004
		016e 0003 646576
		0147 000d 11121314 0002 7074 0003 706b67
		0128 0021 0000 00 00 00 00000000 0002 6f73
		     0010 000102030405060708090a0b0c0d0e0f 0000
		0124 000c 000000000000000000000000`)
}

func TestPCTLV144PropagatesEncryptionError(t *testing.T) {
	want := errors.New("encrypt failed")
	capture := &encryptionCapture{err: want}
	params := testPCParams()
	params.Encrypt = capture.encrypt
	builder := NewTlv(params)
	builder.Tlv144()
	if _, err := builder.Build(); !errors.Is(err, want) {
		t.Fatalf("error = %v, want %v", err, want)
	}
}

func TestQRCodeTLVByteGoldens(t *testing.T) {
	tests := []struct {
		name  string
		build func(*TlvQRCode)
		want  string
	}{
		{"11", func(b *TlvQRCode) { b.Tlv11([]byte{0x44, 0x55}) }, `0001 0011 0002 4455`},
		{"16", func(b *TlvQRCode) { b.Tlv16() }, `
			0001 0016 002a 00000000 11121314 21222324
			000102030405060708090a0b0c0d0e0f
			0003 706b67 0002 7074 0003 706b67`},
		{"1b", func(b *TlvQRCode) { b.Tlv1b() }, `
			0001 001b 001e 00000000 00000000 00000003 00000004
			00000048 00000002 00000002 0000`},
		{"1d", func(b *TlvQRCode) { b.Tlv1d() }, `
			0001 001d 000a 01 41424344 00000000 00`},
		{"33", func(b *TlvQRCode) { b.Tlv33() }, `
			0001 0033 0010 000102030405060708090a0b0c0d0e0f`},
		{"35", func(b *TlvQRCode) { b.Tlv35() }, `0001 0035 0004 03040506`},
		{"66", func(b *TlvQRCode) { b.Tlv66() }, `0001 0066 0004 03040506`},
		{"d1", func(b *TlvQRCode) { b.TlvD1() }, `
			0001 00d1 000f 0a09 0a02 6f73 1203 646576 2202 3001`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			builder := NewTlvQRCode(testQRParams())
			test.build(builder)
			got, err := builder.Build()
			requireGolden(t, got, err, test.want)
		})
	}
}
