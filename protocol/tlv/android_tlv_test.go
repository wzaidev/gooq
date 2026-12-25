package tlv

import (
	"bytes"
	"errors"
	"testing"
)

const android52DValueGolden = `
	0a12 563831362e302e362e302e544b48434e584d
	12eb01 4c696e75782076657273696f6e20342e31392e3135372d706572662d6739326330383966633264333720286275696c6465724070616e67752d6275696c642d636f6d706f6e656e742d76656e646f722d3237323039322d716e6362762d7674746c332d363172396d292028636c616e672076657273696f6e2031302e302e3720666f7220416e64726f6964204e444b2c20474e55206c64202862696e7574696c732d322e32372d62643234643233662920322e32372e302e323031373033313529203120534d5020505245454d505420576564204a756e20352031333a32373a3038205554432032303234
	1a03 52454c
	2a4b 5265646d692f616c696f74682f616c696f74683a31332f544b51312e3232313131342e3030312f563831362e302e362e302e544b48434e584d3a757365722f72656c656173652d6b657973
	3207 756e6b6e6f776e
	3a0a 616e64726f69642d6964
	4a12 563831362e302e362e302e544b48434e584d`

const android52DRecordGolden = `052d 017d` + android52DValueGolden

func TestAndroidTLVByteGoldens(t *testing.T) {
	tests := []struct {
		name  string
		build func(*AndroidTlv)
		want  string
	}{
		{"1", func(b *AndroidTlv) { b.Tlv1() }, `
			0001 0001 0014 0001 00010203 01020304 55667788 00000000 0000`},
		{"8", func(b *AndroidTlv) { b.Tlv8() }, `0001 0008 0008 0000 00000804 0000`},
		{"18", func(b *AndroidTlv) { b.Tlv18() }, `
			0001 0018 0016 0001 00000600 11121314 31323334 01020304 0000 0000`},
		{"100", func(b *AndroidTlv) { b.Tlv100() }, `
			0001 0100 0016 0001 03040506 11121314 21222324 31323334 41424344`},
		{"104", func(b *AndroidTlv) { b.Tlv104([]byte{1, 2}) }, `0001 0104 0002 0102`},
		{"106EncryptedA1", func(b *AndroidTlv) { b.Tlv106EncryptedA1() }, `0001 0106 0002 a1a2`},
		{"107", func(b *AndroidTlv) { b.Tlv107() }, `0001 0107 0006 0000 00 0000 01`},
		{"109", func(b *AndroidTlv) { b.Tlv109() }, `
			0001 0109 0010 b9833271804407ef8b71e643f7014364`},
		{"112", func(b *AndroidTlv) { b.Tlv112("qid") }, `0001 0112 0003 716964`},
		{"116", func(b *AndroidTlv) { b.Tlv116() }, `
			0001 0116 000a 00 45464748 51525354 00`},
		{"11b", func(b *AndroidTlv) { b.Tlv11b() }, `0001 011b 0001 02`},
		{"124", func(b *AndroidTlv) { b.Tlv124() }, `
			0001 0124 0019 0007 616e64726f6964 0002 3133 0002 0000 00000004 77696669`},
		{"128", func(b *AndroidTlv) { b.Tlv128() }, `
			0001 0128 0021 0000 00 00 00 00000000 0002 6f73
			0010 000102030405060708090a0b0c0d0e0f 0000`},
		{"141", func(b *AndroidTlv) { b.Tlv141() }, `
			0001 0141 000c 0001 0000 0000 0004 77696669`},
		{"142", func(b *AndroidTlv) { b.Tlv142() }, `0001 0142 0007 0000 0003 706b67`},
		{"145", func(b *AndroidTlv) { b.Tlv145() }, `
			0001 0145 0010 000102030405060708090a0b0c0d0e0f`},
		{"147", func(b *AndroidTlv) { b.Tlv147() }, `
			0001 0147 000e 11121314 0002 7074 0004 a0a1a2a3`},
		{"154", func(b *AndroidTlv) { b.Tlv154() }, `0001 0154 0004 00000000`},
		{"166", func(b *AndroidTlv) { b.Tlv166() }, `0001 0166 0001 05`},
		{"16a", func(b *AndroidTlv) { b.Tlv16a() }, `0001 016a 0002 bbcc`},
		{"16e", func(b *AndroidTlv) { b.Tlv16e() }, `0001 016e 0003 646576`},
		{"174", func(b *AndroidTlv) { b.Tlv174([]byte{0x74, 0x75}) }, `0001 0174 0002 7475`},
		{"177", func(b *AndroidTlv) { b.Tlv177() }, `0001 0177 000a 01 00000000 0003 73646b`},
		{"17a", func(b *AndroidTlv) { b.Tlv17a() }, `0001 017a 0004 00000009`},
		{"17c", func(b *AndroidTlv) { b.Tlv17c("1234") }, `0001 017c 0006 0004 31323334`},
		{"187", func(b *AndroidTlv) { b.Tlv187() }, `
			0001 0187 0010 d39b280d3958aae310aa8f6b930867bd`},
		{"188", func(b *AndroidTlv) { b.Tlv188() }, `
			0001 0188 0010 b9833271804407ef8b71e643f7014364`},
		{"191Default", func(b *AndroidTlv) { b.Tlv191() }, `0001 0191 0001 00`},
		{"191Override", func(b *AndroidTlv) { b.Tlv191(0x82) }, `0001 0191 0001 82`},
		{"193", func(b *AndroidTlv) { b.Tlv193([]byte{0x99}) }, `0001 0193 0001 99`},
		{"197", func(b *AndroidTlv) { b.Tlv197() }, `0001 0197 0001 00`},
		{"198", func(b *AndroidTlv) { b.Tlv198() }, `0001 0198 0001 00`},
		{"318", func(b *AndroidTlv) { b.Tlv318() }, `0001 0318 0000`},
		{"401", func(b *AndroidTlv) { b.Tlv401() }, `
			0001 0401 0010 000102030405060708090a0b0c0d0e0f`},
		{"511", func(b *AndroidTlv) { b.Tlv511() }, `
			0001 0511 00e0 000f
			01 000d 6f66666963652e71712e636f6d
			01 000a 71756e2e71712e636f6d
			01 0011 67616d6563656e7465722e71712e636f6d
			01 000b 646f63732e71712e636f6d
			01 000b 6d61696c2e71712e636f6d
			01 000a 74696d2e71712e636f6d
			01 0009 74692e71712e636f6d
			01 000a 7669702e71712e636f6d
			01 000a 74656e7061792e636f6d
			01 000c 71717765622e71712e636f6d
			01 000c 717a6f6e652e71712e636f6d
			01 000a 6d6d612e71712e636f6d
			01 000b 67616d652e71712e636f6d
			01 0011 6f70656e6d6f62696c652e71712e636f6d
			01 000e 636f6e6e6563742e71712e636f6d`},
		{"516", func(b *AndroidTlv) { b.Tlv516() }, `0001 0516 0004 00000000`},
		{"521", func(b *AndroidTlv) { b.Tlv521() }, `0001 0521 0006 00000000 0000`},
		{"525", func(b *AndroidTlv) { b.Tlv525() }, `0001 0525 0009 0001 0536 0003 020100`},
		{"52d", func(b *AndroidTlv) { b.Tlv52d() }, `0001 ` + android52DRecordGolden},
		{"542", func(b *AndroidTlv) { b.Tlv542() }, `
			0001 0542 0009 4a04 6001 7801 8801 01`},
		{"544", func(b *AndroidTlv) { b.Tlv544([]byte{0xe0, 0xe1}) }, `0001 0544 0002 e0e1`},
		{"545", func(b *AndroidTlv) { b.Tlv545() }, `0001 0545 0005 71696d6569`},
		{"547", func(b *AndroidTlv) { b.Tlv547([]byte{0x51}) }, `0001 0547 0001 51`},
		{"548", func(b *AndroidTlv) { b.Tlv548([]byte{0x52}) }, `0001 0548 0001 52`},
		{"553", func(b *AndroidTlv) { b.Tlv553([]byte{0x53}) }, `0001 0553 0001 53`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			builder := NewAndroidTlv(testAndroidParams())
			test.build(builder)
			got, err := builder.Build()
			requireGolden(t, got, err, test.want)
		})
	}
}

func TestAndroidTLV100MainSigMapOverride(t *testing.T) {
	builder := NewAndroidTlv(testAndroidParams())
	builder.Tlv100(0x01020304)
	got, err := builder.Build()
	requireGolden(t, got, err, `
		0001 0100 0016 0001 03040506 11121314 21222324 31323334 01020304`)
}

func TestAndroidTLV106PasswordGoldenPlaintextAndKey(t *testing.T) {
	capture := &encryptionCapture{result: []byte{0xde, 0xad}}
	params := testAndroidParams()
	params.Encrypt = capture.encrypt
	builder := NewAndroidTlv(params)
	builder.Tlv106Pwd()
	got, err := builder.Build()
	requireGolden(t, got, err, `0001 0106 0002 dead`)
	if len(capture.plains) != 1 {
		t.Fatalf("encryption calls = %d, want 1", len(capture.plains))
	}
	requireGolden(t, capture.keys[0], nil, `ee1ae10305516f5549d18d9d922375be`)
	requireGolden(t, capture.plains[0], nil, `
		0004 00010203 03040506 11121314 31323334 0000000001020304
		55667788 00000000 01 8fe4c11451281c094a6578e6ddbf5eed
		000102030405060708090a0b0c0d0e0f 00000000 01
		000102030405060708090a0b0c0d0e0f 21222324 00000001
		0008 3136393039303630 0000`)
}

func TestAndroidTLV106PasswordOverride(t *testing.T) {
	capture := &encryptionCapture{result: []byte{0xde, 0xad}}
	params := testAndroidParams()
	params.Password = "not-used"
	params.Encrypt = capture.encrypt
	builder := NewAndroidTlv(params)
	builder.Tlv106Pwd("pw")
	_, err := builder.Build()
	if err != nil {
		t.Fatal(err)
	}
	requireGolden(t, capture.plains[0][35:51], nil, `8fe4c11451281c094a6578e6ddbf5eed`)
}

func TestAndroidTLV144ReportGoldenNestedAndKeys(t *testing.T) {
	for _, test := range []struct {
		name  string
		useA1 bool
		key   []byte
	}{
		{name: "TGTGT", key: sequence(16)},
		{name: "A1", useA1: true, key: []byte{0xa0, 0xa1, 0xa2, 0xa3}},
	} {
		t.Run(test.name, func(t *testing.T) {
			capture := &encryptionCapture{result: []byte{0xde, 0xad}}
			params := testAndroidParams()
			params.A1Key = []byte{0xa0, 0xa1, 0xa2, 0xa3}
			params.Encrypt = capture.encrypt
			builder := NewAndroidTlv(params)
			builder.Tlv144Report(test.useA1)
			got, err := builder.Build()
			requireGolden(t, got, err, `0001 0144 0002 dead`)
			if !bytes.Equal(capture.keys[0], test.key) {
				t.Fatalf("key = %x, want %x", capture.keys[0], test.key)
			}
			requireGolden(t, capture.plains[0], nil, `
				0005
				0109 0010 b9833271804407ef8b71e643f7014364
				`+android52DRecordGolden+`
				0124 0019 0007 616e64726f6964 0002 3133 0002 0000 00000004 77696669
				0128 0021 0000 00 00 00 00000000 0002 6f73
				     0010 000102030405060708090a0b0c0d0e0f 0000
				016e 0003 646576`)
		})
	}
}

func TestAndroidTLV400GoldenPlaintextAndKey(t *testing.T) {
	capture := &encryptionCapture{result: []byte{0xde, 0xad}}
	params := testAndroidParams()
	params.Encrypt = capture.encrypt
	builder := NewAndroidTlv(params)
	builder.Tlv400()
	got, err := builder.Build()
	requireGolden(t, got, err, `0001 0400 0002 dead`)
	requireGolden(t, capture.keys[0], nil, `000102030405060708090a0b0c0d0e0f`)
	requireGolden(t, capture.plains[0], nil, `
		0001 0000000001020304 000102030405060708090a0b0c0d0e0f
		000102030405060708090a0b0c0d0e0f 00000010 00000001
		55667788 1011121314151617`)
}

func TestAndroidTLVRandomAndEncryptionErrors(t *testing.T) {
	params := testAndroidParams()
	params.Rand = bytes.NewReader([]byte{1, 2})
	builder := NewAndroidTlv(params)
	builder.Tlv401()
	if _, err := builder.Build(); err == nil {
		t.Fatal("expected random source error")
	}

	want := errors.New("encrypt failed")
	capture := &encryptionCapture{err: want}
	params = testAndroidParams()
	params.Encrypt = capture.encrypt
	builder = NewAndroidTlv(params)
	builder.Tlv400()
	if _, err := builder.Build(); !errors.Is(err, want) {
		t.Fatalf("error = %v, want %v", err, want)
	}
}
