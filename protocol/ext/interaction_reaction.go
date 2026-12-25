package ext

import (
	"context"
	"fmt"
	"unicode/utf16"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

type SetReactionParams struct {
	GroupID  uint32
	Sequence uint32
	Code     string
	IsSet    bool
}

var SetReaction = func() *ExtensionService[*Context, SetReactionParams, NoOutput] {
	service := ackService(0x9082, 0, proton.OidbActionsBaseOidbGroupReactionSchema,
		func(_ context.Context, _ *Context, p SetReactionParams) (wire.Message, error) {
			kind := uint32(1)
			// JavaScript's string length counts UTF-16 code units.
			if len(utf16.Encode([]rune(p.Code))) > 3 {
				kind = 2
			}
			return wire.Message{
				"groupUin": p.GroupID, "sequence": p.Sequence, "code": p.Code,
				"type": kind, "field6": false, "field7": false,
			}, nil
		})
	service.Spec.ResolveSubCommand = func(p SetReactionParams, _ *Context) int32 {
		if p.IsSet {
			return 1
		}
		return 2
	}
	return service
}()

type GetEmojiLikesParams struct {
	GroupID   uint64
	Sequence  uint64
	EmojiID   string
	EmojiType *uint32
	Count     *uint32
	Cookie    string
}

type EmojiLikeUser struct{ UIN uint64 }

type GetEmojiLikesResult struct {
	Users  []EmojiLikeUser
	Cookie string
	IsLast bool
}

var GetEmojiLikes = NewExtensionService(NewOidbCallSpec(0x9083, 1,
	proton.OidbActionsBaseOidb0x9083ReqSchema, proton.OidbActionsBaseOidb0x9083RespSchema,
	func(_ context.Context, _ *Context, p GetEmojiLikesParams) (wire.Message, error) {
		emojiType, count := uint32(1), uint32(10)
		if p.EmojiType != nil {
			emojiType = *p.EmojiType
		}
		if p.Count != nil {
			count = *p.Count
		}
		return wire.Message{
			"groupId": p.GroupID, "sequence": p.Sequence, "emojiType": emojiType,
			"emojiId": p.EmojiID, "cookie": p.Cookie, "count": count,
		}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (GetEmojiLikesResult, error) {
		result := GetEmojiLikesResult{Cookie: String(body, "cookie"), Users: []EmojiLikeUser{}}
		for _, user := range Messages(body, "users") {
			uin := Uint64(user, "uin")
			if uin > 0 {
				result.Users = append(result.Users, EmojiLikeUser{UIN: uin})
			}
		}
		result.IsLast = result.Cookie == ""
		if Has(body, "isLast") {
			result.IsLast = Bool(body, "isLast")
		}
		return result, nil
	}))

type FetchReactionSummaryParams struct {
	GroupID  uint64
	Sequence uint64
}

type ReactionSummaryEntry struct {
	EmojiID          string
	EmojiType        uint32
	Count            uint32
	LastReactionTime uint64
}

var FetchReactionSummary = NewExtensionService(NewOidbCallSpec(0x9084, 1,
	proton.OidbActionsBaseOidb0x9084ReqSchema, proton.OidbActionsBaseOidb0x9084RespSchema,
	func(_ context.Context, _ *Context, p FetchReactionSummaryParams) (wire.Message, error) {
		return wire.Message{
			"groupId": p.GroupID, "sequence": p.Sequence, "emojiId": "",
			"emojiType": uint32(0), "cookie": []byte{}, "count": uint32(0), "field12": uint32(1),
		}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) ([]ReactionSummaryEntry, error) {
		entries := []ReactionSummaryEntry{}
		for _, entry := range Messages(body, "entries") {
			count := Uint32(entry, "count")
			if count == 0 {
				continue
			}
			kind := uint32(1)
			if Has(entry, "emojiType") {
				kind = Uint32(entry, "emojiType")
			}
			entries = append(entries, ReactionSummaryEntry{
				EmojiID: String(entry, "emojiId"), EmojiType: kind, Count: count,
				LastReactionTime: Uint64(entry, "lastReactionTime"),
			})
		}
		return entries, nil
	}))

type SendPokeParams struct {
	IsGroup   bool
	PeerUIN   uint32
	TargetUIN *uint32
}

var SendPoke = ackService(0xed3, 1, proton.OidbActionsBaseOidbPokeSchema,
	func(_ context.Context, _ *Context, p SendPokeParams) (wire.Message, error) {
		target := p.PeerUIN
		if p.TargetUIN != nil {
			target = *p.TargetUIN
		}
		body := wire.Message{"uin": target, "ext": uint32(0)}
		if p.IsGroup {
			body["groupUin"] = p.PeerUIN
			body["friendUin"] = uint32(0)
		} else {
			body["groupUin"] = uint32(0)
			body["friendUin"] = p.PeerUIN
		}
		return body, nil
	})

type SendLikeParams struct {
	UserID uint64
	Count  uint32
}

var SendLike = ackService(0x7e5, 104, proton.OidbActionsBaseOidbLikeSchema,
	func(ctx context.Context, deps *Context, p SendLikeParams) (wire.Message, error) {
		uid, err := deps.ResolveUserUID(ctx, p.UserID)
		if err != nil {
			return nil, err
		}
		if uid == "" {
			return nil, fmt.Errorf("failed to resolve uid for %d", p.UserID)
		}
		return wire.Message{"targetUid": uid, "sourceId": uint32(71), "count": p.Count}, nil
	})

type SetEssenceParams struct {
	GroupID  uint32
	Sequence uint32
	Random   uint32
	Enable   bool
}

var SetEssence = func() *ExtensionService[*Context, SetEssenceParams, NoOutput] {
	service := ackService(0xeac, 0, proton.OidbActionsBaseOidbEssenceSchema,
		func(_ context.Context, _ *Context, p SetEssenceParams) (wire.Message, error) {
			return wire.Message{"groupUin": p.GroupID, "sequence": p.Sequence, "random": p.Random}, nil
		})
	service.Spec.ResolveSubCommand = func(p SetEssenceParams, _ *Context) int32 {
		if p.Enable {
			return 1
		}
		return 2
	}
	return service
}()
