package event

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
	"github.com/wzaidev/gooq/wire"
)

func mustEventWire(t *testing.T, schema *wire.Schema, message wire.Message) []byte {
	t.Helper()
	encoded, err := wire.Marshal(schema, message)
	if err != nil {
		t.Fatalf("wire.Marshal(%s): %v", schema.Name, err)
	}
	return encoded
}

func testCommonMessage(messageType, subType int32, msgContent []byte) wire.Message {
	return wire.Message{
		"routingHead": wire.Message{
			"fromUin": int64(10001), "fromUid": "u_sender", "toUin": int64(20002), "toUid": "u_peer",
			"group": wire.Message{"groupCode": int64(30003)},
		},
		"contentHead": wire.Message{
			"type": messageType, "subType": subType, "sequence": int64(101), "clientSequence": int64(202),
			"time": int64(1700000000), "random": int32(-55), "msgUid": int64(900000000001),
		},
		"messageBody": wire.Message{"msgContent": msgContent},
	}
}

func testPush(t *testing.T, messageType, subType int32, msgContent []byte) []byte {
	t.Helper()
	return mustEventWire(t, schemas.MessagePushMsgSchema, wire.Message{
		"message": testCommonMessage(messageType, subType, msgContent),
	})
}

func testPushCommon(t *testing.T, common wire.Message) []byte {
	t.Helper()
	return mustEventWire(t, schemas.MessagePushMsgSchema, wire.Message{"message": common})
}

func testGeneral0x2DC(t *testing.T, groupUIN uint32, body wire.Message) []byte {
	t.Helper()
	encoded := mustEventWire(t, schemas.MessageExtraGroupGeneral0x2DCBodySchema, body)
	content := make([]byte, groupGeneral0x2DCHeaderSize, groupGeneral0x2DCHeaderSize+len(encoded))
	binary.BigEndian.PutUint32(content[:4], groupUIN)
	content[4] = 1
	binary.BigEndian.PutUint16(content[5:7], uint16(len(encoded)))
	return append(content, encoded...)
}

func testLightApp(t *testing.T, payload string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	buffer.WriteByte(1)
	writer := zlib.NewWriter(&buffer)
	if _, err := writer.Write([]byte(payload)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

type fakeIdentityResolver struct {
	uinByUID map[string]int64
	uidByUIN map[int64]string
	err      error

	mu       sync.Mutex
	uinCalls []string
	uidCalls []int64
	uidHints [][]int64
	uinHook  func(string) error
	uidHook  func(int64, []int64) error
}

func (f *fakeIdentityResolver) GetUinByUid(_ context.Context, uid string) (int64, error) {
	f.mu.Lock()
	f.uinCalls = append(f.uinCalls, uid)
	hook := f.uinHook
	f.mu.Unlock()
	if hook != nil {
		if err := hook(uid); err != nil {
			return 0, err
		}
	}
	if f.err != nil {
		return 0, f.err
	}
	uin, ok := f.uinByUID[uid]
	if !ok {
		return 0, fmt.Errorf("unknown UID %q", uid)
	}
	return uin, nil
}

func (f *fakeIdentityResolver) GetUidByUin(_ context.Context, uin int64, group ...int64) (string, error) {
	f.mu.Lock()
	f.uidCalls = append(f.uidCalls, uin)
	f.uidHints = append(f.uidHints, append([]int64(nil), group...))
	hook := f.uidHook
	f.mu.Unlock()
	if hook != nil {
		if err := hook(uin, group); err != nil {
			return "", err
		}
	}
	if f.err != nil {
		return "", f.err
	}
	uid, ok := f.uidByUIN[uin]
	if !ok {
		return "", fmt.Errorf("unknown UIN %d", uin)
	}
	return uid, nil
}

type fakeNotificationService struct {
	normal   []groupservice.GroupNotification
	filtered []groupservice.GroupNotification
	err      error
	calls    []bool
}

func (f *fakeNotificationService) FetchGroupNotifications(_ context.Context, filtered bool, _ int64, count int32) ([]groupservice.GroupNotification, error) {
	f.calls = append(f.calls, filtered)
	if f.err != nil {
		return nil, f.err
	}
	if (filtered && count != 10) || (!filtered && count != 30) {
		return nil, errors.New("unexpected notification count")
	}
	if filtered {
		return f.filtered, nil
	}
	return f.normal, nil
}

type fakeExtraInfoService struct {
	result groupservice.FetchGroupExtraInfoResult
	err    error
	calls  []int64
}

func (f *fakeExtraInfoService) FetchGroupExtraInfo(_ context.Context, groupUIN int64) (groupservice.FetchGroupExtraInfoResult, error) {
	f.calls = append(f.calls, groupUIN)
	return f.result, f.err
}

type memberPatchRecord struct {
	groupUIN  int64
	memberUIN int64
	patch     MsgPushGroupMemberPatch
}

type fakeEventCache struct {
	group      MsgPushGroup
	groupFound bool

	ensureCalls   []int64
	refreshCalls  []int64
	refreshGroups int
	groupPatches  []MsgPushGroupPatch
	memberPatches []memberPatchRecord
	friendUINs    []int64
	friendPatches []MsgPushFriendPatch
}

func (f *fakeEventCache) CachedGroup(context.Context, int64) (MsgPushGroup, bool, error) {
	return f.group, f.groupFound, nil
}

func (f *fakeEventCache) EnsureGroupMembers(_ context.Context, groupUIN int64) error {
	f.ensureCalls = append(f.ensureCalls, groupUIN)
	return nil
}

func (f *fakeEventCache) UpdateCachedGroup(_ context.Context, _ int64, patch MsgPushGroupPatch) error {
	f.groupPatches = append(f.groupPatches, patch)
	if patch.MemberCount != nil {
		f.group.Data.MemberCount = *patch.MemberCount
	}
	if patch.MsgMask != nil {
		f.group.Data.MsgMask = *patch.MsgMask
	}
	return nil
}

func (f *fakeEventCache) RefreshGroupMembers(_ context.Context, groupUIN int64) error {
	f.refreshCalls = append(f.refreshCalls, groupUIN)
	return nil
}

func (f *fakeEventCache) RefreshGroups(context.Context) error {
	f.refreshGroups++
	return nil
}

func (f *fakeEventCache) UpdateCachedGroupMember(_ context.Context, groupUIN, memberUIN int64, patch MsgPushGroupMemberPatch) error {
	f.memberPatches = append(f.memberPatches, memberPatchRecord{groupUIN: groupUIN, memberUIN: memberUIN, patch: patch})
	return nil
}

func (f *fakeEventCache) UpdateCachedFriend(_ context.Context, userUIN int64, patch MsgPushFriendPatch) error {
	f.friendUINs = append(f.friendUINs, userUIN)
	f.friendPatches = append(f.friendPatches, patch)
	return nil
}
