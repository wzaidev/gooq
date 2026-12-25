package snowpush

import (
	"fmt"
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

const (
	fixtureSelf = int64(10001)
	fixtureTime = int64(1700000000)
)

type fixtureIdentity struct {
	uids    map[string]int64
	friends map[int64]FriendInfo
	groups  map[int64]GroupInfo
	members map[string]GroupMemberInfo
}

func newFixtureIdentity() *fixtureIdentity {
	return &fixtureIdentity{
		uids:    make(map[string]int64),
		friends: make(map[int64]FriendInfo),
		groups:  make(map[int64]GroupInfo),
		members: make(map[string]GroupMemberInfo),
	}
}

func (i *fixtureIdentity) FindUinByUid(uid string, groupId int64) (int64, bool) {
	uin, ok := i.uids[uid]
	return uin, ok
}

func (i *fixtureIdentity) FindFriend(uin int64) (FriendInfo, bool) {
	friend, ok := i.friends[uin]
	return friend, ok
}

func (i *fixtureIdentity) FindGroup(groupId int64) (GroupInfo, bool) {
	group, ok := i.groups[groupId]
	return group, ok
}

func memberKey(groupId, uin int64) string {
	return fmt.Sprintf("%d/%d", groupId, uin)
}

func (i *fixtureIdentity) FindGroupMember(groupId, uin int64) (GroupMemberInfo, bool) {
	member, ok := i.members[memberKey(groupId, uin)]
	return member, ok
}

func fixtureDeps() Dependencies {
	identity := newFixtureIdentity()
	return Dependencies{
		SelfUin:  fixtureSelf,
		SelfUid:  "u_self",
		Identity: identity,
		Friends:  identity,
		Groups:   identity,
		Members:  identity,
		BodyDecoder: BodyDecoderFunc(func(body wire.Message, group bool) ([]Element, error) {
			richText, ok := child(body, "richText")
			if !ok {
				return nil, nil
			}
			var out []Element
			for _, raw := range children(richText, "elems") {
				if text, ok := child(raw, "text"); ok {
					out = append(out, Element{Type: "text", Text: stringField(text, "str")})
				} else if face, ok := child(raw, "face"); ok {
					out = append(out, Element{Type: "face", FaceId: int64Field(face, "index")})
				}
			}
			return out, nil
		}),
		Filter: MessageFilterFunc(func(ctx *Context, elements []Element) MessageDecision {
			if ctx.Head.C2cCmd != 0 {
				return DropControl
			}
			if len(elements) != 0 {
				return Keep
			}
			richText, _ := child(ctx.Body, "richText")
			if len(children(richText, "elems")) != 0 || len(bytesField(ctx.Body, "msgContent")) != 0 {
				return KeepUndecoded
			}
			return DropBlank
		}),
	}
}

func fixtureTextBody(text string) wire.Message {
	return wire.Message{
		"richText": wire.Message{
			"elems": []wire.Message{{"text": wire.Message{"str": text}}},
		},
	}
}

func fixtureMessage(msgType, subType int64, response, body wire.Message, content []byte) wire.Message {
	if body == nil && content != nil {
		body = wire.Message{"msgContent": content}
	}
	return wire.Message{
		"responseHead": response,
		"contentHead": wire.Message{
			"msgType":   uint32(msgType),
			"subType":   uint32(subType),
			"sequence":  uint32(41),
			"ntMsgSeq":  uint32(42),
			"timestamp": uint32(fixtureTime),
			"msgId":     uint32(0x80000001),
		},
		"body": body,
	}
}

func fixturePush(t *testing.T, message wire.Message) Packet {
	t.Helper()
	return Packet{
		ServiceCmd: MsgPushCmd,
		Uin:        "10001",
		Body:       wire.MustMarshal(schemas.MessagePushMsgSchema, wire.Message{"message": message}),
	}
}

func fixtureEvent(t *testing.T, deps Dependencies, message wire.Message) Event {
	t.Helper()
	events, err := NewParser(deps).ParseOrThrow(fixturePush(t, message))
	if err != nil {
		t.Fatalf("ParseOrThrow: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1: %#v", len(events), events)
	}
	return events[0]
}

func fixtureContent(t *testing.T, schema *wire.Schema, message wire.Message) []byte {
	t.Helper()
	return wire.MustMarshal(schema, message)
}

func fixtureGroupNotify(t *testing.T, notify wire.Message) []byte {
	t.Helper()
	payload := fixtureContent(t, schemas.NotifyNotifyMessageBodySchema, notify)
	content := make([]byte, 7, 7+len(payload))
	content[5] = byte(len(payload) >> 8)
	content[6] = byte(len(payload))
	return append(content, payload...)
}
