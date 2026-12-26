package signer

import (
	"bytes"
	"errors"
	"testing"
)

func TestDecodeNativeOutputExtractsBoundedFields(t *testing.T) {
	output := make([]byte, nativeOutputSize)
	output[0xff] = 2
	copy(output[0:], []byte{0xa1, 0xa2})
	output[0x1ff] = 3
	copy(output[0x100:], []byte{0xb1, 0xb2, 0xb3})
	output[0x2ff] = 4
	copy(output[0x200:], []byte{0xc1, 0xc2, 0xc3, 0xc4})
	signature, err := decodeNativeOutput(output)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(signature.Token, []byte{0xa1, 0xa2}) ||
		!bytes.Equal(signature.Extra, []byte{0xb1, 0xb2, 0xb3}) ||
		!bytes.Equal(signature.Sign, []byte{0xc1, 0xc2, 0xc3, 0xc4}) {
		t.Fatalf("signature = %+v", signature)
	}
}

func TestDecodeNativeOutputPreservesNilForEmptyTokenAndExtra(t *testing.T) {
	output := make([]byte, nativeOutputSize)
	output[0x2ff] = 1
	output[0x200] = 0x7f
	signature, err := decodeNativeOutput(output)
	if err != nil {
		t.Fatal(err)
	}
	if signature.Token != nil || signature.Extra != nil || !bytes.Equal(signature.Sign, []byte{0x7f}) {
		t.Fatalf("signature = %+v", signature)
	}
}

func TestDecodeNativeOutputRejectsEmptyOrShortOutput(t *testing.T) {
	output := make([]byte, nativeOutputSize)
	if _, err := decodeNativeOutput(output); !errors.Is(err, ErrSignatureUnavailable) {
		t.Fatalf("empty sign error = %v", err)
	}
	if _, err := decodeNativeOutput(output[:nativeOutputSize-1]); !errors.Is(err, ErrSignatureUnavailable) {
		t.Fatalf("short output error = %v", err)
	}
}

func TestDecodeNativeOutputSupportsMaximumFieldLengths(t *testing.T) {
	output := make([]byte, nativeOutputSize)
	output[0xff] = 0xff
	output[0x1ff] = 0xff
	output[0x2ff] = 0xff
	for i := 0; i < 0xff; i++ {
		output[i] = 0x11
		output[0x100+i] = 0x22
		output[0x200+i] = 0x33
	}
	signature, err := decodeNativeOutput(output)
	if err != nil {
		t.Fatal(err)
	}
	if len(signature.Token) != 0xff || len(signature.Extra) != 0xff || len(signature.Sign) != 0xff {
		t.Fatalf("lengths = %d/%d/%d", len(signature.Token), len(signature.Extra), len(signature.Sign))
	}
	if signature.Token[0] != 0x11 || signature.Extra[0] != 0x22 || signature.Sign[0] != 0x33 {
		t.Fatalf("unexpected payload")
	}
}
