package event

import (
	"context"
	"errors"
	"time"

	"github.com/wzaidev/gooq/message"
	datalinemodel "github.com/wzaidev/gooq/protocol/dataline"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
)

var (
	ErrMsgPushIdentityResolverRequired = errors.New("event: MsgPush identity resolver is required")
	ErrMsgPushNotificationsRequired    = errors.New("event: MsgPush group notification service is required")
	ErrMsgPushGroupExtraInfoRequired   = errors.New("event: MsgPush group extra-info service is required")
	ErrMsgPushFriendFileHashRequired   = errors.New("event: friend file upload has no file hash")
)

// MsgPushIdentityResolver is implemented directly by client.PCClient. The
// optional group hint is used for group-nudge UID lookups.
type MsgPushIdentityResolver interface {
	GetUinByUid(ctx context.Context, uid string) (int64, error)
	GetUidByUin(ctx context.Context, uin int64, mayComeFromGroupUin ...int64) (string, error)
}

// MsgPushNotificationService supplies the raw notifications returned by the
// existing group service. Matching is performed against their UIDs, avoiding a
// second round of identity lookups. client.PCClient implements this interface.
type MsgPushNotificationService interface {
	FetchGroupNotifications(ctx context.Context, isFiltered bool, startSequence int64, count int32) ([]groupservice.GroupNotification, error)
}

// MsgPushGroupExtraInfoService fetches the authoritative message-mask value.
// client.PCClient implements this interface.
type MsgPushGroupExtraInfoService interface {
	FetchGroupExtraInfo(ctx context.Context, groupUin int64) (groupservice.FetchGroupExtraInfoResult, error)
}

// MsgPushGroup is the cached state needed by MsgPushTransformer. Owner must be
// populated after EnsureGroupMembers for an administrator-change event.
type MsgPushGroup struct {
	Data  groupservice.GroupData
	Owner *groupservice.GroupMemberData
}

// MsgPushGroupPatch changes only non-nil fields in an already cached group.
type MsgPushGroupPatch struct {
	MemberCount *int32
	MsgMask     *groupservice.GroupMsgMask
}

// MsgPushGroupMemberPatch changes only non-nil fields in an already cached
// member. MutedUntil points to the new value; member mute events always supply
// a non-nil timestamp, including when Duration is zero.
type MsgPushGroupMemberPatch struct {
	Nickname     *string
	Card         *string
	Role         *groupservice.GroupMemberRole
	SpecialTitle *string
	Level        *int32
	LastSpokeAt  *int64
	MutedUntil   *int64
}

// MsgPushFriendPatch changes only non-nil fields in an already cached friend.
type MsgPushFriendPatch struct {
	IsDoNotDisturb *bool
}

// MsgPushCache isolates every cache mutation performed by MsgPushTransformer.
// UpdateCached* methods are no-ops when the addressed entity is not cached.
// CachedGroup returning found=false has the same effect as Acidify's null group
// lookup: admin changes are ignored and membership refreshes are skipped.
type MsgPushCache interface {
	CachedGroup(ctx context.Context, groupUIN int64) (group MsgPushGroup, found bool, err error)
	EnsureGroupMembers(ctx context.Context, groupUIN int64) error
	UpdateCachedGroup(ctx context.Context, groupUIN int64, patch MsgPushGroupPatch) error
	RefreshGroupMembers(ctx context.Context, groupUIN int64) error
	RefreshGroups(ctx context.Context) error
	UpdateCachedGroupMember(ctx context.Context, groupUIN, memberUIN int64, patch MsgPushGroupMemberPatch) error
	UpdateCachedFriend(ctx context.Context, userUIN int64, patch MsgPushFriendPatch) error
}

// MsgPushCacheFuncs is a convenient adapter and partial fake. Nil functions are
// safe no-ops; a nil CachedGroupFunc reports that the group is absent.
type MsgPushCacheFuncs struct {
	CachedGroupFunc             func(context.Context, int64) (MsgPushGroup, bool, error)
	EnsureGroupMembersFunc      func(context.Context, int64) error
	UpdateCachedGroupFunc       func(context.Context, int64, MsgPushGroupPatch) error
	RefreshGroupMembersFunc     func(context.Context, int64) error
	RefreshGroupsFunc           func(context.Context) error
	UpdateCachedGroupMemberFunc func(context.Context, int64, int64, MsgPushGroupMemberPatch) error
	UpdateCachedFriendFunc      func(context.Context, int64, MsgPushFriendPatch) error
}

func (f MsgPushCacheFuncs) CachedGroup(ctx context.Context, groupUIN int64) (MsgPushGroup, bool, error) {
	if f.CachedGroupFunc == nil {
		return MsgPushGroup{}, false, nil
	}
	return f.CachedGroupFunc(ctx, groupUIN)
}

func (f MsgPushCacheFuncs) EnsureGroupMembers(ctx context.Context, groupUIN int64) error {
	if f.EnsureGroupMembersFunc == nil {
		return nil
	}
	return f.EnsureGroupMembersFunc(ctx, groupUIN)
}

func (f MsgPushCacheFuncs) UpdateCachedGroup(ctx context.Context, groupUIN int64, patch MsgPushGroupPatch) error {
	if f.UpdateCachedGroupFunc == nil {
		return nil
	}
	return f.UpdateCachedGroupFunc(ctx, groupUIN, patch)
}

func (f MsgPushCacheFuncs) RefreshGroupMembers(ctx context.Context, groupUIN int64) error {
	if f.RefreshGroupMembersFunc == nil {
		return nil
	}
	return f.RefreshGroupMembersFunc(ctx, groupUIN)
}

func (f MsgPushCacheFuncs) RefreshGroups(ctx context.Context) error {
	if f.RefreshGroupsFunc == nil {
		return nil
	}
	return f.RefreshGroupsFunc(ctx)
}

func (f MsgPushCacheFuncs) UpdateCachedGroupMember(ctx context.Context, groupUIN, memberUIN int64, patch MsgPushGroupMemberPatch) error {
	if f.UpdateCachedGroupMemberFunc == nil {
		return nil
	}
	return f.UpdateCachedGroupMemberFunc(ctx, groupUIN, memberUIN, patch)
}

func (f MsgPushCacheFuncs) UpdateCachedFriend(ctx context.Context, userUIN int64, patch MsgPushFriendPatch) error {
	if f.UpdateCachedFriendFunc == nil {
		return nil
	}
	return f.UpdateCachedFriendFunc(ctx, userUIN, patch)
}

// MsgPushOptions contains bot-local parsing state and all side-effecting
// dependencies. Nil caches disable cache effects; resolvers/services are only
// required by branches that actually use them.
type MsgPushOptions struct {
	SelfUIN      int64
	ParseOptions message.ParseOptions

	IdentityResolver MsgPushIdentityResolver
	Notifications    MsgPushNotificationService
	GroupExtraInfo   MsgPushGroupExtraInfoService
	Cache            MsgPushCache

	// DatalineContext caches Dataline device instance mappings and reassembles
	// multi-packet text fragments. DatalineSelfDevice selects whether this
	// client is treated as a PC or phone for isSelfSend/peer resolution.
	DatalineContext    *datalinemodel.DatalineContext
	DatalineSelfDevice datalinemodel.DatalineDeviceType

	// Now controls member muted-until timestamps. Nil uses time.Now.
	Now func() time.Time
}

func (o MsgPushOptions) selfUIN() int64 {
	if o.SelfUIN != 0 {
		return o.SelfUIN
	}
	return o.ParseOptions.SelfUIN
}

func (o MsgPushOptions) messageParseOptions() message.ParseOptions {
	options := o.ParseOptions
	options.SelfUIN = o.selfUIN()
	return options
}

func (o MsgPushOptions) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}
