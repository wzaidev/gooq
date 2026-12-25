package group

import (
	"bytes"
	"encoding/hex"
	"reflect"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func TestMutationRequestBodies(t *testing.T) {
	tests := []struct {
		name   string
		schema *wire.Schema
		build  func(*testing.T) []byte
		want   wire.Message
	}{
		{
			name:   "send group nudge",
			schema: acidifyschemas.OidbPokeReqSchema,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, SendGroupNudge, SendGroupNudgeInput{GroupUin: 10001, TargetUin: 10002}, 0xed3, 1)
			},
			want: wire.Message{"groupUin": int64(10001), "targetUin": int64(10002)},
		},
		{
			name:   "set essence",
			schema: acidifyschemas.OidbSetGroupEssenceMessageReqSchema,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, SetGroupEssenceMessage(true), SetGroupEssenceMessageInput{GroupUin: 10001, Sequence: 88, Random: -777}, 0xeac, 1)
			},
			want: wire.Message{"groupCode": int64(10001), "sequence": int64(88), "random": int32(-777)},
		},
		{
			name:   "unset essence",
			schema: acidifyschemas.OidbSetGroupEssenceMessageReqSchema,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, SetGroupEssenceMessage(false), SetGroupEssenceMessageInput{GroupUin: 10001, Sequence: 88, Random: 777}, 0xeac, 2)
			},
			want: wire.Message{"groupCode": int64(10001), "sequence": int64(88), "random": int32(777)},
		},
		{
			name:   "add reaction",
			schema: acidifyschemas.OidbSetGroupMessageReactionReqSchema,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, SetGroupMessageReaction(true), SetGroupMessageReactionInput{GroupUin: 10001, Sequence: 88, Code: "128077", Type: 1}, 0x9082, 1)
			},
			want: wire.Message{"groupCode": int64(10001), "sequence": int64(88), "code": "128077", "type": int32(1)},
		},
		{
			name:   "remove reaction",
			schema: acidifyschemas.OidbSetGroupMessageReactionReqSchema,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, SetGroupMessageReaction(false), SetGroupMessageReactionInput{GroupUin: 10001, Sequence: 88, Code: "1f600", Type: 2}, 0x9082, 2)
			},
			want: wire.Message{"groupCode": int64(10001), "sequence": int64(88), "code": "1f600", "type": int32(2)},
		},
		{
			name:   "set group name",
			schema: acidifyschemas.OidbSetGroupNameReqSchema,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, SetGroupName, SetGroupNameInput{GroupUin: 10001, GroupName: "new name"}, 0x89a, 15)
			},
			want: wire.Message{"groupCode": int64(10001), "targetName": "new name"},
		},
		{
			name:   "accept normal request",
			schema: acidifyschemas.OidbSetGroupRequestReqSchema,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, SetGroupRequest(false), SetGroupRequestInput{GroupUin: 10001, Sequence: 77, EventType: 1, Accept: 1}, 0x10c8, 1)
			},
			want: wire.Message{"accept": int32(1), "body": wire.Message{"sequence": int64(77), "eventType": int32(1), "groupUin": int64(10001)}},
		},
		{
			name:   "reject filtered request",
			schema: acidifyschemas.OidbSetGroupRequestReqSchema,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, SetGroupRequest(true), SetGroupRequestInput{GroupUin: 10001, Sequence: 78, EventType: 22, Accept: 2, Reason: "spam"}, 0x10c8, 2)
			},
			want: wire.Message{"accept": int32(2), "body": wire.Message{"sequence": int64(78), "eventType": int32(22), "groupUin": int64(10001), "message": "spam"}},
		},
		{
			name:   "whole mute",
			schema: acidifyschemas.OidbSetGroupWholeMuteReqSchema,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, SetGroupWholeMute, SetGroupWholeMuteInput{GroupUin: 10001, IsMute: true}, 0x89a, 0)
			},
			want: wire.Message{"groupCode": int64(10001), "state": wire.Message{"isMute": int32(-1)}},
		},
		{
			name:   "whole unmute encodes explicit zero",
			schema: acidifyschemas.OidbSetGroupWholeMuteReqSchema,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, SetGroupWholeMute, SetGroupWholeMuteInput{GroupUin: 10001, IsMute: false}, 0x89a, 0)
			},
			want: wire.Message{"groupCode": int64(10001), "state": wire.Message{"isMute": int32(0)}},
		},
		{
			name:   "set member admin",
			schema: acidifyschemas.OidbSetMemberAdminReqSchema,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, SetMemberAdmin, SetMemberAdminInput{GroupUin: 10001, MemberUid: "u_member", IsAdmin: true}, 0x1096, 1)
			},
			want: wire.Message{"groupCode": int64(10001), "targetUid": "u_member", "isAdmin": true},
		},
		{
			name:   "set member card",
			schema: acidifyschemas.OidbOidb0x8FCReqSchema,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, SetMemberCard, SetMemberCardInput{GroupUin: 10001, MemberUid: "u_member", Card: "名片"}, 0x8fc, 3)
			},
			want: wire.Message{
				"groupCode": int64(10001),
				"memLevelInfo": []wire.Message{{
					"uid": "u_member", "specialTitle": []byte(nil), "uinName": []byte(nil),
					"memberCardName": []byte("名片"), "phone": []byte(nil), "email": []byte(nil), "remark": []byte(nil),
				}},
				"client": wire.Message{}, "authKey": []byte(nil),
			},
		},
		{
			name:   "set member mute",
			schema: acidifyschemas.OidbSetMemberMuteReqSchema,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, SetMemberMute, SetMemberMuteInput{GroupUin: 10001, MemberUid: "u_member", Duration: 300}, 0x1253, 1)
			},
			want: wire.Message{"groupCode": int64(10001), "type": int32(1), "body": wire.Message{"targetUid": "u_member", "duration": int32(300)}},
		},
		{
			name:   "set member title",
			schema: acidifyschemas.OidbOidb0x8FCReqSchema,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, SetMemberTitle, SetMemberTitleInput{GroupUin: 10001, MemberUid: "u_member", SpecialTitle: "六个汉字头衔"}, 0x8fc, 2)
			},
			want: wire.Message{
				"groupCode": int64(10001),
				"memLevelInfo": []wire.Message{{
					"uid": "u_member", "specialTitle": []byte("六个汉字头衔"), "specialTitleExpireTime": int32(-1),
					"uinName": []byte(nil), "memberCardName": []byte(nil), "phone": []byte(nil), "email": []byte(nil), "remark": []byte(nil),
				}},
				"client": wire.Message{}, "authKey": []byte(nil),
			},
		},
		{
			name:   "quit group",
			schema: acidifyschemas.OidbQuitGroupReqSchema,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, QuitGroup, QuitGroupInput{GroupUin: 10001}, 0x1097, 1)
			},
			want: wire.Message{"groupCode": int64(10001)},
		},
		{
			name:   "kick member",
			schema: acidifyschemas.OidbKickMemberReqSchema,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, KickMember, KickMemberInput{GroupUin: 10001, MemberUid: "u_member", RejectAddRequest: true, Reason: "rules"}, 0x8a0, 1)
			},
			want: wire.Message{"groupCode": int64(10001), "targetUid": "u_member", "rejectAddRequest": true, "reason": "rules"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			body := test.build(t)
			got := decodeBody(t, test.schema, body)
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("body = %#v, want %#v", got, test.want)
			}
		})
	}
}

func TestSetGroupWholeMuteUnmuteLiteralWire(t *testing.T) {
	for _, test := range []struct {
		name     string
		groupUin int64
		want     []byte
	}{
		{
			name: "unmute", groupUin: 1,
			want: []byte{0x08, 0x01, 0x12, 0x03, 0x88, 0x01, 0x00},
		},
		{
			name: "zero group is also explicit", groupUin: 0,
			want: []byte{0x08, 0x00, 0x12, 0x03, 0x88, 0x01, 0x00},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := buildOIDBBody(t, SetGroupWholeMute, SetGroupWholeMuteInput{GroupUin: test.groupUin, IsMute: false}, 0x89a, 0)
			// Field 1 groupCode and state field 17 isMute=0 are deliberately
			// present because this Kotlin service uses encodeDefaults=true.
			if !bytes.Equal(body, test.want) {
				t.Fatalf("unmute body = %x, want %x", body, test.want)
			}
		})
	}
}

func TestSetMemberCardAndTitleNonNullDefaultsExactWire(t *testing.T) {
	tests := []struct {
		name    string
		build   func(*testing.T) []byte
		wantHex string
	}{
		{
			name: "card",
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, SetMemberCard, SetMemberCardInput{GroupUin: 1, MemberUid: "u", Card: "c"}, 0x8fc, 3)
			},
			wantHex: "08011a100a01752a003a004201634a0052005a0042004a00",
		},
		{
			name: "title",
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, SetMemberTitle, SetMemberTitleInput{GroupUin: 1, MemberUid: "u", SpecialTitle: "t"}, 0x8fc, 2)
			},
			wantHex: "08011a1b0a01752a017430ffffffffffffffffff013a0042004a0052005a0042004a00",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			want, err := hex.DecodeString(test.wantHex)
			if err != nil {
				t.Fatal(err)
			}
			if got := test.build(t); !bytes.Equal(got, want) {
				t.Fatalf("body = %x, want %x", got, want)
			}
		})
	}
}

func TestSetGroupMessageReactionAllowsEmptyCodeLikeGroupOps(t *testing.T) {
	body := buildOIDBBody(t, SetGroupMessageReactionAdd, SetGroupMessageReactionInput{
		GroupUin: 1,
		Sequence: 2,
		Code:     "",
		Type:     1,
	}, 0x9082, 1)
	got := decodeBody(t, acidifyschemas.OidbSetGroupMessageReactionReqSchema, body)
	if _, present := got["code"]; present {
		t.Fatalf("empty code should use default protobuf omission: %#v", got)
	}
}
