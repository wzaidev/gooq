package event

import (
	"context"
	"strings"
	"unicode"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

const CommandKickNT = "trpc.qq_new_tech.status_svc.StatusService.KickNT"

type BotOfflineEvent struct {
	Reason string
	// Message is the pre-Reason Go name retained for source compatibility.
	// New producers set both fields to the same value.
	Message string
}

func (BotOfflineEvent) event() {}

const maxOfflineReasonRunes = 512

// SanitizeOfflineReason bounds untrusted server text and removes control
// characters which could otherwise forge multiline logs. Whitespace is not
// trimmed: in particular, KickNT's empty title and tip intentionally remain
// ": ", allowing consumers to distinguish an empty push from missing fields.
func SanitizeOfflineReason(reason string) string {
	reason = strings.ToValidUTF8(reason, "�")
	reason = strings.Map(func(r rune) rune {
		switch {
		case r == '\r' || r == '\n':
			return ' '
		case unicode.IsControl(r):
			return -1
		default:
			return r
		}
	}, reason)
	runes := []rune(reason)
	if len(runes) > maxOfflineReasonRunes {
		reason = string(runes[:maxOfflineReasonRunes])
	}
	return reason
}

// NewBotOfflineEvent constructs an offline event with synchronized Reason and
// legacy Message fields after applying SanitizeOfflineReason.
func NewBotOfflineEvent(reason string) BotOfflineEvent {
	reason = SanitizeOfflineReason(reason)
	return BotOfflineEvent{Reason: reason, Message: reason}
}

func KickTransformer() Transformer {
	return TransformerFunc{Cmd: CommandKickNT, Build: func(_ context.Context, payload []byte) ([]Event, error) {
		message, err := wire.Unmarshal(acidifyschemas.SystemKickNTSchema, payload)
		if err != nil {
			return nil, err
		}
		title, _ := message["title"].(string)
		tip, _ := message["tip"].(string)
		reason := title + ": " + tip
		return []Event{NewBotOfflineEvent(reason)}, nil
	}}
}
