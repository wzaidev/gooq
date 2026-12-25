package client

import (
	"context"
	"testing"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/entity"
	friendservice "github.com/wzaidev/gooq/protocol/service/friend"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
)

func TestPCEntitiesRetainOwningBot(t *testing.T) {
	client, err := NewPC(context.Background(), common.AppInfoLinux, nil, nil, PCOptions{AllowUnsignedCompatibility: true})
	if err != nil {
		t.Fatal(err)
	}
	defer client.eventFlow.Close()
	client.friendCache.AcceptData([]entity.Pair[int64, friendservice.BotFriendData]{{Key: 10001, Data: friendservice.BotFriendData{UIN: 10001}}})
	client.groupCache.AcceptData([]entity.Pair[int64, groupservice.GroupData]{{Key: 20001, Data: groupservice.GroupData{Uin: 20001}}})
	friend, _, err := client.GetFriend(context.Background(), 10001, false)
	if err != nil {
		t.Fatal(err)
	}
	group, _, err := client.GetGroup(context.Background(), 20001, false)
	if err != nil {
		t.Fatal(err)
	}
	group.Members.AcceptData([]entity.Pair[int64, groupservice.GroupMemberData]{{Key: 10002, Data: groupservice.GroupMemberData{Uin: 10002}}})
	member, _, err := client.GetGroupMember(context.Background(), 20001, 10002, false)
	if err != nil {
		t.Fatal(err)
	}
	if friend.Bot != client || group.Bot != client || member.Bot != client || member.Group != group {
		t.Fatalf("owner references = friend %#v group %#v member %#v", friend.Bot, group.Bot, member.Bot)
	}
}
