package ext

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/wzaidev/gooq/protocol/service"
)

// Identity is the narrow account/identity surface used by extension services.
// Implementations normally adapt the owning client's per-account identity
// store. Methods must not share mutable state between QQ accounts.
type Identity interface {
	UIN() uint64
	SelfUID() string
	FindUINByUID(uid string) (uin uint64, found bool)
	ResolveUIN(context.Context, string) (uin uint64, found bool, err error)
	UpdateGroupRemark(groupID uint64, remark string) (updated bool, err error)
	UpdateFriendRemark(uid string, uin uint64, remark string) error
}

// ResolveUserUIDFunc resolves a numeric QQ account to its opaque UID. groupID
// is a roster lookup hint and is nil for ordinary friend/user resolution.
type ResolveUserUIDFunc func(ctx context.Context, uin uint64, groupID *uint64) (string, error)

// Context is the standard dependency set for bundled extension services. A
// wire-only call only needs Sender. Generic OidbCallSpec users may instead
// define their own context type implementing OidbSender.
type Context struct {
	Sender         OidbSender
	Identity       Identity
	ResolveUID     ResolveUserUIDFunc
	OnLocalError   func(operation string, err error)
	OnLocalWarning func(operation string)
}

func NewContext(sender OidbSender) *Context { return &Context{Sender: sender} }

func NewDispatcherContext(dispatcher *service.Dispatcher) *Context {
	return NewContext(DispatcherSender{Dispatcher: dispatcher})
}

func (c *Context) SendRawPacket(ctx context.Context, command string, body []byte, timeout ...time.Duration) (SendPacketResult, error) {
	if c == nil || c.Sender == nil {
		return SendPacketResult{}, errors.New("ext: nil OIDB sender")
	}
	return c.Sender.SendRawPacket(ctx, command, body, timeout...)
}

// ResolveUserUid retains SnowLuma's exported spelling as a convenience alias.
func (c *Context) ResolveUserUid(ctx context.Context, uin uint64, groupID ...uint64) (string, error) {
	return c.ResolveUserUID(ctx, uin, groupID...)
}

func (c *Context) ResolveUserUID(ctx context.Context, uin uint64, groupID ...uint64) (string, error) {
	if c == nil || c.ResolveUID == nil {
		return "", errors.New("ext: UID resolver is unavailable")
	}
	if len(groupID) > 1 {
		return "", errors.New("ext: multiple group hints")
	}
	var hint *uint64
	if len(groupID) == 1 {
		hint = &groupID[0]
	}
	return c.ResolveUID(ctx, uin, hint)
}

func (c *Context) SelfUIN() (uint64, error) {
	if c == nil || c.Identity == nil || c.Identity.UIN() == 0 {
		return 0, errors.New("self uid is unavailable")
	}
	return c.Identity.UIN(), nil
}

func ResolveSelfUID(ctx context.Context, c *Context) (string, error) {
	if c != nil && c.Identity != nil {
		if uid := c.Identity.SelfUID(); uid != "" {
			return uid, nil
		}
	}
	uin, err := c.SelfUIN()
	if err != nil {
		return "", err
	}
	return c.ResolveUserUID(ctx, uin)
}

func (c *Context) localError(operation string, err error) {
	if err != nil && c != nil && c.OnLocalError != nil {
		c.OnLocalError(operation, err)
	}
}

func (c *Context) localWarning(operation string) {
	if c != nil && c.OnLocalWarning != nil {
		c.OnLocalWarning(operation)
	}
}

func requireIdentity(c *Context) (Identity, error) {
	if c == nil || c.Identity == nil {
		return nil, fmt.Errorf("ext: identity is unavailable")
	}
	return c.Identity, nil
}
