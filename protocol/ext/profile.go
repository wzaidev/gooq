package ext

import (
	"context"
	"fmt"
	"time"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

type SetInputStatusParams struct {
	UserID    uint64
	EventType uint32
}

var SetInputStatus = NewExtensionService(NewOidbCallSpec(0xcd4, 1,
	proton.OidbActionsBaseOidb0xcd4ReqSchema, proton.OidbActionsBaseOidb0xcd4RespSchema,
	func(ctx context.Context, deps *Context, p SetInputStatusParams) (wire.Message, error) {
		uid, err := deps.ResolveUserUID(ctx, p.UserID)
		if err != nil {
			return nil, err
		}
		if uid == "" {
			return nil, fmt.Errorf("target uid not found")
		}
		return wire.Message{"reqBody": wire.Message{"uid": uid, "chatType": uint32(0), "eventType": p.EventType}}, nil
	}, IgnoreBody[*Context]))

type SetProfileParams struct {
	Nickname     *string
	PersonalNote *string
	Sex          *uint64
}

var SetProfile = func() *ExtensionService[*Context, SetProfileParams, NoOutput] {
	service := NewExtensionService(NewOidbCallSpec(0x112a, 2,
		proton.OidbActionsBaseOidbSetProfileSchema, proton.OidbActionsBaseOidb0x112aRespSchema,
		func(_ context.Context, deps *Context, p SetProfileParams) (wire.Message, error) {
			uin, err := deps.SelfUIN()
			if err != nil {
				return nil, err
			}
			body := wire.Message{"uin": uin}
			strings := []wire.Message{}
			if p.Nickname != nil {
				strings = append(strings, wire.Message{"fieldId": uint32(20002), "value": *p.Nickname})
			}
			if p.PersonalNote != nil {
				strings = append(strings, wire.Message{"fieldId": uint32(102), "value": *p.PersonalNote})
			}
			if len(strings) > 0 {
				body["stringProfiles"] = strings
			}
			if p.Sex != nil {
				body["intProfiles"] = []wire.Message{{"fieldId": uint32(20009), "value": *p.Sex}}
			}
			return body, nil
		}, IgnoreBody[*Context]))
	service.InvokeFunc = func(ctx context.Context, deps *Context, p SetProfileParams, timeout ...time.Duration) (NoOutput, error) {
		if p.Nickname == nil && p.PersonalNote == nil && p.Sex == nil {
			return NoOutput{}, nil
		}
		return InvokeOidb(ctx, deps, service.Spec, p, timeout...)
	}
	return service
}()

type SetSelfLongNickParams struct{ LongNick string }

var SetSelfLongNick = NewExtensionService(NewOidbCallSpec(0x112a, 2,
	proton.OidbActionsBaseOidb0x112aReqSchema, proton.OidbActionsBaseOidb0x112aRespSchema,
	func(_ context.Context, deps *Context, p SetSelfLongNickParams) (wire.Message, error) {
		uin, err := deps.SelfUIN()
		if err != nil {
			return nil, err
		}
		return wire.Message{"uin": uin, "profile": wire.Message{"tag": uint32(102), "value": p.LongNick}}, nil
	}, IgnoreBody[*Context]))

type ProfileLikeUserInfo struct {
	UID            string
	UIN            uint64
	Src            uint32
	LatestTime     uint32
	Count          uint32
	GiftCount      uint32
	CustomID       uint32
	LastCharged    uint32
	BAvailableCnt  uint32
	BTodayVotedCnt uint32
	Nick           string
	Gender         uint32
	Age            uint32
	IsFriend       bool
	IsVIP          bool
	IsSVIP         bool
}

type FavoriteInfo struct {
	TotalCount uint32
	LastTime   uint32
	TodayCount uint32
	UserInfos  []ProfileLikeUserInfo
}

type VoteInfo struct {
	TotalCount     uint32
	NewCount       uint32
	NewNearbyCount uint32
	LastVisitTime  uint32
	UserInfos      []ProfileLikeUserInfo
}

type LikeInfo struct {
	UID          string
	Time         uint32
	FavoriteInfo FavoriteInfo
	VoteInfo     VoteInfo
}

type GetLikeParams struct {
	UserID *uint64
	Start  *uint32
	Limit  *uint32
}

func decodeLikeUsers(body wire.Message, deps *Context) ([]ProfileLikeUserInfo, error) {
	users := []ProfileLikeUserInfo{}
	for _, data := range Messages(body, "userInfos") {
		uid := String(data, "uid")
		if uid == "" {
			return nil, fmt.Errorf("get profile like user uid missing")
		}
		var uin uint64
		if deps != nil && deps.Identity != nil {
			uin, _ = deps.Identity.FindUINByUID(uid)
		}
		users = append(users, ProfileLikeUserInfo{
			UID: uid, UIN: uin, Src: Uint32(data, "src"), LatestTime: Uint32(data, "latestTime"),
			Count: Uint32(data, "count"), GiftCount: Uint32(data, "giftCount"), CustomID: Uint32(data, "customId"),
			LastCharged: Uint32(data, "lastCharged"), BAvailableCnt: Uint32(data, "availableCount"),
			BTodayVotedCnt: Uint32(data, "todayVotedCount"), Nick: String(data, "nick"),
			Gender: Uint32(data, "gender"), Age: Uint32(data, "age"), IsFriend: Bool(data, "isFriend"),
			IsVIP: Bool(data, "isVip"), IsSVIP: Bool(data, "isSvip"),
		})
	}
	return users, nil
}

var GetLike = func() *ExtensionService[*Context, GetLikeParams, LikeInfo] {
	isSelf := func(deps *Context, p GetLikeParams) bool {
		if p.UserID == nil || *p.UserID == 0 {
			return true
		}
		return deps != nil && deps.Identity != nil && *p.UserID == deps.Identity.UIN()
	}
	service := NewExtensionService(NewOidbCallSpec(0x7ed, 0,
		proton.OidbActionsBaseOidb0x7edReqSchema, proton.OidbActionsBaseOidb0x7edRespSchema,
		func(ctx context.Context, deps *Context, p GetLikeParams) (wire.Message, error) {
			var uid string
			var err error
			if isSelf(deps, p) {
				uid, err = ResolveSelfUID(ctx, deps)
			} else {
				uid, err = deps.ResolveUserUID(ctx, *p.UserID)
			}
			if err != nil {
				return nil, err
			}
			if uid == "" {
				return nil, fmt.Errorf("target uid not found")
			}
			start, limit := uint32(0), uint32(10)
			if p.Start != nil {
				start = *p.Start
			}
			if p.Limit != nil {
				limit = *p.Limit
			}
			return wire.Message{
				"targetUids": []string{uid}, "basic": uint32(1), "vote": uint32(1), "favorite": uint32(0),
				"userProfile": uint32(1), "start": start, "limit": limit,
			}, nil
		},
		func(_ context.Context, deps *Context, body wire.Message) (LikeInfo, error) {
			infos := Messages(body, "userLikeInfos")
			if len(infos) == 0 {
				return LikeInfo{}, fmt.Errorf("get profile like info empty")
			}
			data := infos[0]
			favoriteUsers, err := decodeLikeUsers(Message(data, "favoriteInfo"), deps)
			if err != nil {
				return LikeInfo{}, err
			}
			voteUsers, err := decodeLikeUsers(Message(data, "voteInfo"), deps)
			if err != nil {
				return LikeInfo{}, err
			}
			favorite := Message(data, "favoriteInfo")
			vote := Message(data, "voteInfo")
			return LikeInfo{
				UID: String(data, "uid"), Time: Uint32(data, "time"),
				FavoriteInfo: FavoriteInfo{TotalCount: Uint32(favorite, "totalCount"), LastTime: Uint32(favorite, "lastTime"), TodayCount: Uint32(favorite, "todayCount"), UserInfos: favoriteUsers},
				VoteInfo:     VoteInfo{TotalCount: Uint32(vote, "totalCount"), NewCount: Uint32(vote, "newCount"), NewNearbyCount: Uint32(vote, "newNearbyCount"), LastVisitTime: Uint32(vote, "lastVisitTime"), UserInfos: voteUsers},
			}, nil
		}))
	service.Spec.ResolveSubCommand = func(p GetLikeParams, deps *Context) int32 {
		if isSelf(deps, p) {
			return 13
		}
		return 12
	}
	service.InvokeFunc = func(ctx context.Context, deps *Context, p GetLikeParams, timeout ...time.Duration) (LikeInfo, error) {
		info, err := InvokeOidb(ctx, deps, service.Spec, p, timeout...)
		if err != nil {
			return info, err
		}
		identity, err := requireIdentity(deps)
		if err != nil {
			return info, err
		}
		unresolved := map[string][]*ProfileLikeUserInfo{}
		for i := range info.FavoriteInfo.UserInfos {
			user := &info.FavoriteInfo.UserInfos[i]
			if user.UIN == 0 {
				unresolved[user.UID] = append(unresolved[user.UID], user)
			}
		}
		for i := range info.VoteInfo.UserInfos {
			user := &info.VoteInfo.UserInfos[i]
			if user.UIN == 0 {
				unresolved[user.UID] = append(unresolved[user.UID], user)
			}
		}
		for uid, users := range unresolved {
			uin, found, resolveErr := identity.ResolveUIN(ctx, uid)
			if resolveErr != nil {
				return info, resolveErr
			}
			if !found || uin == 0 {
				continue
			}
			for _, user := range users {
				user.UIN = uin
			}
		}
		return info, nil
	}
	return service
}()
