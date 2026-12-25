package snowpush

import (
	"strconv"
	"time"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
)

// ParseKickNT decodes a forced-offline push into this package's independent
// bot_offline event. now is injected by ParseKickNTAt for deterministic users.
func ParseKickNT(pkt Packet, deps Dependencies) ([]Event, error) {
	return ParseKickNTAt(pkt, deps, time.Now())
}

func ParseKickNTAt(pkt Packet, deps Dependencies, now time.Time) ([]Event, error) {
	response, err := decode(schemas.NotifyKickNTResponseSchema, pkt.Body, "KickNTResponse")
	if err != nil {
		return nil, err
	}
	selfUin := deps.SelfUin
	if parsed, parseErr := strconv.ParseInt(pkt.Uin, 10, 64); parseErr == nil && parsed != 0 {
		selfUin = parsed
	}
	return []Event{&BotOffline{
		Common:  common("bot_offline", now.Unix(), selfUin),
		Tag:     stringField(response, "title"),
		Message: stringField(response, "tips"),
	}}, nil
}
