package entity

import (
	"context"
	"fmt"
	"sync"
	"time"

	friendservice "github.com/wzaidev/gooq/protocol/service/friend"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
)

type Friend struct {
	Bot     any
	binding *Binding[friendservice.BotFriendData]
}

func NewFriend(data friendservice.BotFriendData, owners ...any) *Friend {
	return &Friend{Bot: entityOwner(owners), binding: NewBinding(data)}
}

func entityOwner(owners []any) any {
	if len(owners) == 0 {
		return nil
	}
	return owners[0]
}

func (f *Friend) Data() friendservice.BotFriendData { return f.binding.Data() }
func (f *Friend) UpdateBinding(data friendservice.BotFriendData) {
	f.binding.Update(data)
}
func (f *Friend) String() string {
	data := f.Data()
	name := data.Remark
	if name == "" {
		name = data.Nickname
	}
	return fmt.Sprintf("%s (%d)", name, data.UIN)
}

type Group struct {
	Bot     any
	binding *Binding[groupservice.GroupData]
	Members *Cache[int64, *GroupMember, groupservice.GroupMemberData]
	ownerMu sync.RWMutex
	owner   *GroupMember
}

func NewGroup(data groupservice.GroupData, loader func(context.Context) ([]Pair[int64, groupservice.GroupMemberData], error), onError func(error), owners ...any) *Group {
	group := &Group{Bot: entityOwner(owners), binding: NewBinding(data)}
	group.Members = NewCache(loader, func(data groupservice.GroupMemberData) *GroupMember {
		member := &GroupMember{Bot: group.Bot, binding: NewBinding(data), Group: group}
		if data.Role == groupservice.GroupMemberRoleOwner {
			group.ownerMu.Lock()
			group.owner = member
			group.ownerMu.Unlock()
		}
		return member
	}, func(member *GroupMember, data groupservice.GroupMemberData) {
		member.UpdateBinding(data)
	}, onError)
	return group
}

func (g *Group) Data() groupservice.GroupData { return g.binding.Data() }
func (g *Group) UpdateBinding(data groupservice.GroupData) {
	g.binding.Update(data)
}
func (g *Group) OwnerMember() *GroupMember {
	g.ownerMu.RLock()
	defer g.ownerMu.RUnlock()
	return g.owner
}
func (g *Group) String() string {
	data := g.Data()
	return fmt.Sprintf("%s (%d)", data.Name, data.Uin)
}

type GroupMember struct {
	Bot     any
	binding *Binding[groupservice.GroupMemberData]
	Group   *Group
}

func (m *GroupMember) Data() groupservice.GroupMemberData { return m.binding.Data() }
func (m *GroupMember) UpdateBinding(data groupservice.GroupMemberData) {
	m.binding.Update(data)
}
func (m *GroupMember) MutedUntil(now time.Time) *int64 {
	value := m.Data().MutedUntil
	if value != nil && *value > now.Unix() {
		copy := *value
		return &copy
	}
	return nil
}
func (m *GroupMember) String() string {
	data := m.Data()
	name := data.Card
	if name == "" {
		name = data.Nickname
	}
	return fmt.Sprintf("%s (%d)", name, data.Uin)
}
