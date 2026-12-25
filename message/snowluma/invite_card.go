package snowluma

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
)

// GroupInviteCard is the authoritative approval tuple carried by a private
// com.tencent.qun.invite/com.tencent.tuwen.lua card.
type GroupInviteCard struct {
	GroupUIN int64
	Sequence int64
}

// ParseGroupInviteCard extracts a group invitation approval tuple. Non-invite
// JSON and unrelated jump URLs return found=false. Once an invite_join URL is
// recognized, an absent or invalid tuple is an error instead of an unactionable
// synthetic invitation.
func ParseGroupInviteCard(text string) (card GroupInviteCard, found bool, err error) {
	var root any
	if err := json.Unmarshal([]byte(text), &root); err != nil {
		return GroupInviteCard{}, false, fmt.Errorf("snowluma: decode group invitation JSON: %w", err)
	}
	object, ok := root.(map[string]any)
	if !ok {
		return GroupInviteCard{}, false, nil
	}
	app, _ := object["app"].(string)
	if app != "com.tencent.qun.invite" && app != "com.tencent.tuwen.lua" {
		return GroupInviteCard{}, false, nil
	}
	meta, _ := object["meta"].(map[string]any)
	news, _ := meta["news"].(map[string]any)
	jumpURL, _ := news["jumpUrl"].(string)
	if jumpURL == "" {
		return GroupInviteCard{}, false, nil
	}
	parsed, parseErr := url.Parse(jumpURL)
	if parseErr != nil || !strings.EqualFold(parsed.Scheme, "mqqapi") || !strings.EqualFold(parsed.Hostname(), "group") || parsed.Path != "/invite_join" {
		return GroupInviteCard{}, false, nil
	}
	query, queryErr := url.ParseQuery(parsed.RawQuery)
	if queryErr != nil {
		return GroupInviteCard{}, false, fmt.Errorf("snowluma: group invitation card has an invalid approval tuple: %w", queryErr)
	}
	groupUIN, groupOK := cardPositiveInteger(query.Get("groupcode"))
	sequence, sequenceOK := cardPositiveInteger(query.Get("msgseq"))
	if !groupOK || !sequenceOK {
		return GroupInviteCard{}, false, fmt.Errorf("snowluma: group invitation card has an invalid approval tuple")
	}
	return GroupInviteCard{GroupUIN: groupUIN, Sequence: sequence}, true, nil
}

func cardPositiveInteger(text string) (int64, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, false
	}
	if len(text) > 2 && text[0] == '0' {
		base := 0
		switch text[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 0 {
			value, err := strconv.ParseUint(text[2:], base, 53)
			return int64(value), err == nil && value > 0
		}
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 || value > 1<<53-1 || math.Trunc(value) != value {
		return 0, false
	}
	return int64(value), true
}
