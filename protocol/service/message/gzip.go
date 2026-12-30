package message

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
)

func gzipCompress(input []byte) ([]byte, error) {
	var out bytes.Buffer
	writer := gzip.NewWriter(&out)
	if _, err := writer.Write(input); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// MaxLongMessageBytes bounds the decompressed payload of a fetched long
// message/forward archive to prevent gzip bombs from exhausting memory.
const MaxLongMessageBytes = 32 << 20

func gzipUncompress(input []byte) ([]byte, error) {
	reader, err := gzip.NewReader(bytes.NewReader(input))
	if err != nil {
		return nil, fmt.Errorf("message: open gzip: %w", err)
	}
	reader.Multistream(false)
	limited := &io.LimitedReader{R: reader, N: MaxLongMessageBytes + 1}
	output, readErr := io.ReadAll(limited)
	closeErr := reader.Close()
	if len(output) > MaxLongMessageBytes {
		return nil, fmt.Errorf("message: decompressed long message exceeds %d bytes", MaxLongMessageBytes)
	}
	if readErr != nil {
		return nil, fmt.Errorf("message: decompress gzip: %w", readErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("message: validate gzip trailer: %w", closeErr)
	}
	return output, nil
}
