package tlv

import (
	"bytes"
	"errors"
	"testing"

	binaryio "github.com/wzaidev/gooq/binary"
)

func TestTLVBuilderGoldenAndConsumingBuild(t *testing.T) {
	var builder TlvBuilder
	builder.Add(1, []byte{0xaa})
	builder.Add(0x203, []byte{0xbb, 0xcc})
	first, err := builder.Build()
	requireGolden(t, first, err, `0002 0001 0001 aa 0203 0002 bbcc`)
	second, err := builder.Build()
	requireGolden(t, second, err, `0002`)
}

func TestTLVBuilderWrapsOversizeValueAndCountLikeKotlin(t *testing.T) {
	var valueBuilder TlvBuilder
	valueBuilder.Add(1, make([]byte, 65536))
	value, err := valueBuilder.Build()
	if err != nil {
		t.Fatal(err)
	}
	if len(value) != 2+4+65536 || !bytes.Equal(value[:6], []byte{0, 1, 0, 1, 0, 0}) {
		t.Fatalf("wrapped value header = %x, length = %d", value[:6], len(value))
	}

	var countBuilder TlvBuilder
	for i := 0; i < 1<<16; i++ {
		countBuilder.Add(uint16(i), nil)
	}
	counted, err := countBuilder.Build()
	if err != nil {
		t.Fatal(err)
	}
	if len(counted) != 2+4*(1<<16) || !bytes.Equal(counted[:2], []byte{0, 0}) {
		t.Fatalf("wrapped count = %x, length = %d", counted[:2], len(counted))
	}
}

func TestTLVWriteStringUsesUTF16LengthPrefix(t *testing.T) {
	var writer binaryio.Writer
	if err := writeString(&writer, "设备", binaryio.U16); err != nil {
		t.Fatal(err)
	}
	requireGolden(t, writer.Bytes(), nil, `0002 e8aebee5a487`)
}

func TestParseTLVMalformedInputs(t *testing.T) {
	valid := goldenBytes(t, `0002 0001 0001 aa 0203 0002 bbcc`)
	for length := 0; length < len(valid); length++ {
		if _, err := Parse(valid[:length]); !errors.Is(err, binaryio.ErrUnderflow) {
			t.Errorf("Parse(valid[:%d]) error = %v, want ErrUnderflow", length, err)
		}
	}
}

func TestParseTLVDuplicateAndTrailingCompatibility(t *testing.T) {
	pack, err := Parse(goldenBytes(t, `0002 0001 0001 aa 0001 0001 bb ffff`))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pack[1], []byte{0xbb}) {
		t.Fatalf("duplicate tag value = %x, want bb", pack[1])
	}
}
