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

func gzipUncompress(input []byte) ([]byte, error) {
	reader, err := gzip.NewReader(bytes.NewReader(input))
	if err != nil {
		return nil, fmt.Errorf("message: open gzip: %w", err)
	}
	reader.Multistream(false)
	output, readErr := io.ReadAll(reader)
	closeErr := reader.Close()
	if readErr != nil {
		return nil, fmt.Errorf("message: decompress gzip: %w", readErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("message: validate gzip trailer: %w", closeErr)
	}
	return output, nil
}
