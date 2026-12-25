package media

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"testing"
)

func TestScanMetadataDeterministicVectors(t *testing.T) {
	large := make([]byte, int(TriSHA1SampleSize)+12345)
	for index := range large {
		large[index] = byte(index % 251)
	}
	tests := []struct {
		name    string
		data    []byte
		md5     string
		sha1    string
		md510M  string
		triSHA1 string
	}{
		{
			name:    "empty includes little-endian zero size in TriSHA1",
			data:    []byte{},
			md5:     "d41d8cd98f00b204e9800998ecf8427e",
			sha1:    "da39a3ee5e6b4b0d3255bfef95601890afd80709",
			md510M:  "d41d8cd98f00b204e9800998ecf8427e",
			triSHA1: "05fe405753166f125559e7c9ac558654f107c7e9",
		},
		{
			name:    "abc",
			data:    []byte("abc"),
			md5:     "900150983cd24fb0d6963f7d28e17f72",
			sha1:    "a9993e364706816aba3e25717850c26c9cd0d89d",
			md510M:  "900150983cd24fb0d6963f7d28e17f72",
			triSHA1: "22bf365e786dabc54fd81ee41a6ae4ed23ea5df7",
		},
		{
			name:    "binary",
			data:    []byte{0x00, 0x01, 0x02, 0x03, 0xfe, 0xff},
			md5:     "03d7c0cbcad34b0bcace4967ca60a08c",
			sha1:    "7a3b229ae6d9bfdefc3f737260bf9e232e8f04c5",
			md510M:  "03d7c0cbcad34b0bcace4967ca60a08c",
			triSHA1: "f2245daa6746862348a7bdcbd9a306374ea122c9",
		},
		{
			name:    "first middle tail 10MiB and 10002432-byte head",
			data:    large,
			md5:     "33c1687ad507bed617fe2a74eb6f6dc7",
			sha1:    "886d6c35f3c2e3b2059fdeb3b297a55cc34ac3d9",
			md510M:  "3c682fb6393c683cc61125db835d198d",
			triSHA1: "7a3b637ddbee9a310fb8384cb11f7d93390f12f4",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			metadata, err := ScanMetadata(context.Background(), NewByteArrayMediaSource(test.data))
			if err != nil {
				t.Fatal(err)
			}
			if metadata.Size != int64(len(test.data)) {
				t.Fatalf("Size = %d, want %d", metadata.Size, len(test.data))
			}
			assertDigestHex(t, "MD5", metadata.MD5, test.md5)
			assertDigestHex(t, "SHA1", metadata.SHA1, test.sha1)
			assertDigestHex(t, "MD510M", metadata.MD510M, test.md510M)
			assertDigestHex(t, "TriSHA1", metadata.TriSHA1, test.triSHA1)
			if metadata.MD5Hex() != test.md5 || metadata.SHA1Hex() != test.sha1 ||
				metadata.MD510MHex() != test.md510M || metadata.TriSHA1Hex() != test.triSHA1 {
				t.Fatal("hex helper does not match digest bytes")
			}
		})
	}
}

func assertDigestHex(t *testing.T, name string, got []byte, wantHex string) {
	t.Helper()
	want, err := hex.DecodeString(wantHex)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s = %x, want %s", name, got, wantHex)
	}
}

func TestScanMetadataReopensSource(t *testing.T) {
	source := &reopenSource{data: []byte("hash me more than once")}
	first, err := MetadataFromSource(context.Background(), source)
	if err != nil {
		t.Fatal(err)
	}
	second, err := MetadataFromSource(context.Background(), source)
	if err != nil {
		t.Fatal(err)
	}
	if source.opens != 2 || source.closes != 2 {
		t.Fatalf("opens/closes = %d/%d, want 2/2", source.opens, source.closes)
	}
	if first.Size != second.Size || !bytes.Equal(first.MD5, second.MD5) ||
		!bytes.Equal(first.SHA1, second.SHA1) || !bytes.Equal(first.TriSHA1, second.TriSHA1) ||
		!bytes.Equal(first.MD510M, second.MD510M) {
		t.Fatal("metadata changed after reopening identical source")
	}
}

type oversizedSource struct {
	data []byte
}

func (s oversizedSource) Size() int64 { return int64(len(s.data)) + 1 }
func (s oversizedSource) Open(context.Context) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(s.data)), nil
}

func TestScanMetadataRejectsTruncatedSource(t *testing.T) {
	_, err := ScanMetadata(context.Background(), oversizedSource{data: []byte("short")})
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("error = %v, want io.ErrUnexpectedEOF", err)
	}
}

type negativeSizeSource struct{}

func (negativeSizeSource) Size() int64 { return -1 }
func (negativeSizeSource) Open(context.Context) (io.ReadCloser, error) {
	return nil, errors.New("must not open")
}

func TestScanMetadataRejectsNegativeSize(t *testing.T) {
	_, err := ScanMetadata(context.Background(), negativeSizeSource{})
	if err == nil {
		t.Fatal("negative source size unexpectedly succeeded")
	}
}
