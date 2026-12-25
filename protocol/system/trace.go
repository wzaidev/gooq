package system

import (
	"crypto/rand"
	"fmt"
)

const traceAlphabet = "1234567890abcdef"

// GenerateTrace mirrors Acidify's 55-character SSO trace identifier.
func GenerateTrace() (string, error) {
	var random [48]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", fmt.Errorf("sso: generate trace: %w", err)
	}
	out := make([]byte, 0, 55)
	out = append(out, '0', '0', '-')
	for i := 0; i < 32; i++ {
		out = append(out, traceAlphabet[int(random[i])&0x0f])
	}
	out = append(out, '-')
	for i := 32; i < 48; i++ {
		out = append(out, traceAlphabet[int(random[i])&0x0f])
	}
	out = append(out, '-', '0', '1')
	return string(out), nil
}
