// Package extadapter wires the pure SnowLuma identity service to protocol/ext
// without modifying protocol/ext itself.
package extadapter

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/wzaidev/gooq/protocol/ext"
	"github.com/wzaidev/gooq/snowluma/identity"
)

// Adapter implements ext.Identity and all identity.Fetcher capabilities using
// the production OIDB extension services.
type Adapter struct {
	identity *identity.Service
	runtime  *ext.Context
}

var _ ext.Identity = (*Adapter)(nil)
var _ identity.Fetcher = (*Adapter)(nil)
var _ identity.UIDProfileFetcher = (*Adapter)(nil)
var _ identity.GroupRosterFetcher = (*Adapter)(nil)

// New binds both sides of the integration. Existing Context Sender and error
// hooks are preserved; Identity and ResolveUID are replaced as one unit.
func New(service *identity.Service, runtime *ext.Context) (*Adapter, error) {
	if service == nil {
		return nil, errors.New("snowluma ext identity: nil identity service")
	}
	if runtime == nil {
		return nil, errors.New("snowluma ext identity: nil extension context")
	}
	adapter := &Adapter{identity: service, runtime: runtime}
	runtime.Identity = adapter
	runtime.ResolveUID = func(ctx context.Context, uin uint64, groupID *uint64) (string, error) {
		if groupID == nil {
			return service.ResolveUID(ctx, uin)
		}
		return service.ResolveUID(ctx, uin, *groupID)
	}
	service.SetFetcher(adapter)
	return adapter, nil
}

func (a *Adapter) UIN() uint64 { return a.identity.UIN() }

// IdentityService returns the account store bound by New. Assembly layers use
// it to reject accidental cross-account adapter wiring.
func (a *Adapter) IdentityService() *identity.Service { return a.identity }

func (a *Adapter) SelfUID() string { return a.identity.SelfUID() }

func (a *Adapter) FindUINByUID(uid string) (uint64, bool) {
	return a.identity.FindUINByUID(uid)
}

// ResolveUIN preserves SnowLuma's inbound graceful-miss contract: unresolved
// IDs and network misses return found=false with no synthetic UIN.
func (a *Adapter) ResolveUIN(ctx context.Context, uid string) (uint64, bool, error) {
	uin, found := a.identity.ResolveUIN(ctx, uid)
	return uin, found, nil
}

func (a *Adapter) UpdateGroupRemark(groupID uint64, remark string) (bool, error) {
	return a.identity.UpdateGroupRemark(groupID, remark)
}

func (a *Adapter) UpdateFriendRemark(uid string, uin uint64, remark string) error {
	return a.identity.UpdateFriendRemark(uid, uin, remark)
}

func (a *Adapter) FetchProfile(ctx context.Context, uin uint64) (identity.Profile, error) {
	if uin > math.MaxUint32 {
		return identity.Profile{}, fmt.Errorf("snowluma ext identity: UIN %d exceeds the profile wire field", uin)
	}
	profile, err := ext.FetchUserProfile.Invoke(ctx, a.runtime, ext.FetchUserProfileParams{UIN: uint32(uin)})
	if err != nil {
		return identity.Profile{}, err
	}
	return profileFromExt(profile), nil
}

func (a *Adapter) FetchProfileByUID(ctx context.Context, uid string) (identity.Profile, error) {
	profile, err := ext.FetchUserProfileByUid.Invoke(ctx, a.runtime, ext.FetchUserProfileByUIDParams{UID: uid})
	if err != nil {
		return identity.Profile{}, err
	}
	return profileFromExt(profile), nil
}

// FetchGroupMemberList follows the same token pagination as the SnowLuma
// contacts API. Repeated tokens are rejected rather than looping forever.
func (a *Adapter) FetchGroupMemberList(ctx context.Context, groupID uint64) ([]identity.GroupMember, error) {
	if groupID > math.MaxUint32 {
		return nil, fmt.Errorf("snowluma ext identity: group %d exceeds the roster wire field", groupID)
	}
	members := []identity.GroupMember{}
	seenTokens := map[string]struct{}{}
	for token := ""; ; {
		page, err := ext.FetchGroupMemberListPage.Invoke(ctx, a.runtime, ext.FetchGroupMemberListPageParams{
			GroupID: uint32(groupID),
			Token:   token,
		})
		if err != nil {
			return nil, err
		}
		for _, member := range page.Members {
			members = append(members, identity.GroupMember{
				UID:          member.UID,
				UIN:          uint64(member.UIN),
				Nickname:     member.Nickname,
				Card:         member.Card,
				Role:         member.Role,
				Level:        member.Level,
				Title:        member.Title,
				JoinTime:     uint64(member.JoinTime),
				LastSentTime: uint64(member.LastSentTime),
				ShutUpTime:   uint64(member.ShutUpTime),
				// 0xfe7_3 does not provide robot classification; leave nil rather
				// than turning an unknown classification into false.
				IsRobot: nil,
			})
		}
		if page.Token == "" {
			return members, nil
		}
		if _, seen := seenTokens[page.Token]; seen {
			return nil, fmt.Errorf("snowluma ext identity: repeated group-member token %q", page.Token)
		}
		seenTokens[page.Token] = struct{}{}
		token = page.Token
	}
}

func profileFromExt(profile ext.UserProfileInfo) identity.Profile {
	return identity.Profile{
		UID:      profile.UID,
		UIN:      uint64(profile.UIN),
		Nickname: profile.Nickname,
		Remark:   profile.Remark,
		QID:      profile.QID,
		Sex:      profile.Sex,
		Age:      profile.Age,
		Sign:     profile.Sign,
		Avatar:   profile.Avatar,
		Level:    profile.Level,
	}
}
