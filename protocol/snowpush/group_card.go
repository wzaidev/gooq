package snowpush

import (
	"bytes"
	"fmt"
	"unicode/utf8"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

// IsBinaryCardText rejects protobuf framing controls while preserving ordinary
// whitespace, including tab, LF and CR.
func IsBinaryCardText(text string) bool {
	for _, r := range text {
		if (r >= 0 && r <= 8) || r == 11 || r == 12 || (r >= 14 && r <= 31) || r == 127 {
			return true
		}
	}
	return false
}

func displayText(data []byte) (string, error) {
	if !utf8.Valid(data) {
		return "", fmt.Errorf("group card contains invalid UTF-8")
	}
	text := string(data)
	if IsBinaryCardText(text) {
		return "", fmt.Errorf("group card text contains binary control characters")
	}
	return text, nil
}

// DecodeGroupMemberCard accepts both the legacy raw-text representation and
// RichGroupCard. A control field, even an empty one, suppresses text in its part.
func DecodeGroupMemberCard(data []byte) (string, error) {
	if len(data) == 0 {
		return "", nil
	}
	if !bytes.Contains(data, []byte{0x0a}) {
		return displayText(data)
	}
	card, err := wire.Unmarshal(schemas.MessageRichGroupCardSchema, data)
	if err != nil {
		// A newline in a literal name is also tag 0x0a. Only valid display text
		// is accepted as the fallback, never arbitrary malformed binary.
		return displayText(data)
	}
	parts := children(card, "parts")
	if len(parts) == 0 {
		return displayText(data)
	}
	var text []byte
	for _, part := range parts {
		if present(part, "control") {
			continue
		}
		if present(part, "text") {
			text = append(text, bytesField(part, "text")...)
		}
	}
	return displayText(text)
}

// DecodeGroupDisplayName makes malformed optional metadata non-fatal. Type 2
// is a literal nickname, not a RichGroupCard envelope.
func DecodeGroupDisplayName(group wire.Message) (string, bool) {
	data := bytesField(group, "memberCard")
	if len(data) == 0 {
		return "", false
	}
	var (
		text string
		err  error
	)
	if int64Field(group, "memberCardType") == 2 {
		text, err = displayText(data)
	} else {
		text, err = DecodeGroupMemberCard(data)
	}
	if err != nil {
		return "", false
	}
	return text, true
}
