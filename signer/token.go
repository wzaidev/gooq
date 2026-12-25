package signer

import (
	"bytes"
	"errors"
	"fmt"
)

const maxTokenFileSize = 128

// ErrInvalidToken indicates a token that is not exactly 32 bytes of lowercase
// hexadecimal, optionally surrounded by whitespace in its file.
var ErrInvalidToken = errors.New("signer: token must be exactly 64 lowercase hexadecimal characters")

// LoadTokenFile reads a bounded token file without returning its contents in
// errors. Surrounding whitespace (including one conventional final newline) is
// ignored; whitespace inside the token is rejected.
func LoadTokenFile(path string) (string, error) {
	data, err := readBoundedFile(path, maxTokenFileSize)
	if errors.Is(err, errFileTooLarge) {
		return "", ErrInvalidToken
	}
	if err != nil {
		return "", fmt.Errorf("signer: read token file: %w", err)
	}
	token := string(bytes.TrimSpace(data))
	if !validToken(token) {
		return "", ErrInvalidToken
	}
	return token, nil
}

func validToken(token string) bool {
	if len(token) != 64 {
		return false
	}
	for i := 0; i < len(token); i++ {
		if token[i] >= '0' && token[i] <= '9' || token[i] >= 'a' && token[i] <= 'f' {
			continue
		}
		return false
	}
	return true
}
