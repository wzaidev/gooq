package event

import (
	"context"
	"strings"
	"unicode"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

const CommandKickNT = "trpc.qq_new_tech.status_svc.StatusService.KickNT"

type KickedType int

const (
	KickedTypeMultiInst KickedType = iota
	KickedTypeMobile
	KickedTypePasswordChange
	KickedTypeLowVersion
	KickedTypeUnknown KickedType = -1
)

func ParseKickedType(value int) KickedType {
	switch value {
	case 0:
		return KickedTypeMultiInst
	case 1:
		return KickedTypeMobile
	case 2:
		return KickedTypePasswordChange
	case 3:
		return KickedTypeLowVersion
	default:
		return KickedTypeUnknown
	}
}

type KickInfo struct {
	UIN                int64
	SameDevice         bool
	Title              string
	Tip                string
	AppID              int32
	InstanceID         int32
	KickedType         KickedType
	SecurityKickedType int32
}

type BotOfflineEvent struct {
	Reason string
	// Message is the pre-Reason Go name retained for source compatibility.
	// New producers set both fields to the same value.
	Message  string
	KickInfo *KickInfo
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

func NewBotOfflineEventWithKick(reason string, info *KickInfo) BotOfflineEvent {
	event := NewBotOfflineEvent(reason)
	event.KickInfo = info
	return event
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
		if title == "" && tip == "" {
			reason = "Kicked by server"
		} else if title == "" {
			reason = tip
		} else if tip == "" {
			reason = title
		}
		asUint32 := func(key string) uint32 {
			switch value := message[key].(type) {
			case uint32:
				return value
			case uint64:
				return uint32(value)
			case int32:
				return uint32(value)
			}
			return 0
		}
		uin, _ := message["uin"].(uint64)
		info := &KickInfo{
			UIN: int64(uin), SameDevice: asUint32("sameDevice") == 1, Title: title, Tip: tip,
			AppID: int32(asUint32("appId")), InstanceID: int32(asUint32("instanceId")),
			KickedType: ParseKickedType(int(int32(asUint32("kickedType")))), SecurityKickedType: int32(asUint32("securityKickedType")),
		}
		return []Event{NewBotOfflineEventWithKick(reason, info)}, nil
	}}
}
