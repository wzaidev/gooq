package client

import (
	"context"
	"testing"
	"time"

	"github.com/wzaidev/gooq/common"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

type contactSender struct {
	requests     []system.PacketRequest
	responses    []system.SsoResponse
	dispositions []system.RequestDisposition
}

func (s *contactSender) send(request system.PacketRequest) (system.SsoResponse, system.RequestDisposition) {
	s.requests = append(s.requests, request)
	var response system.SsoResponse
	if len(s.responses) != 0 {
		response = s.responses[0]
		s.responses = s.responses[1:]
	}
	var disposition system.RequestDisposition
	if len(s.dispositions) != 0 {
		disposition = s.dispositions[0]
		s.dispositions = s.dispositions[1:]
	}
	return response, disposition
}

func (s *contactSender) SendPacket(_ context.Context, request system.PacketRequest, _ ...time.Duration) (system.SsoResponse, error) {
	response, _ := s.send(request)
	return response, nil
}

func (s *contactSender) SendPacketWithDisposition(_ context.Context, request system.PacketRequest, _ ...time.Duration) (system.SsoResponse, system.RequestDisposition, error) {
	response, disposition := s.send(request)
	return response, disposition, nil
}

func oidbResponse(t *testing.T, command, subcommand int32, body []byte) system.SsoResponse {
	t.Helper()
	payload, err := service.EncodeOIDBEnvelope(command, subcommand, body, false)
	if err != nil {
		t.Fatal(err)
	}
	return system.SsoResponse{Response: payload}
}

func newContactTestClient(t *testing.T, sender *contactSender) *PCClient {
	t.Helper()
	session, err := common.EmptySessionStore()
	if err != nil {
		t.Fatal(err)
	}
	session.UIN = 90001
	session.UID = "self"
	return &PCClient{
		Session: session, Dispatcher: service.NewDispatcher(sender, nil, service.WithAllowUnsignedCompatibility()),
		uinToUID: map[int64]string{}, uidToUIN: map[string]int64{},
	}
}

func TestIdentityResolutionAndFriendActions(t *testing.T) {
	userBody, err := wire.Marshal(acidifyschemas.OidbFetchUserInfoRespSchema, wire.Message{
		"body": wire.Message{"uin": int64(10001), "properties": wire.Message{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	membersBody, err := wire.Marshal(acidifyschemas.OidbFetchGroupMembersRespSchema, wire.Message{
		"members": []wire.Message{{
			"id": wire.Message{"uid": "member", "uin": int64(10002)}, "memberName": "Member", "permission": int32(0),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	sender := &contactSender{responses: []system.SsoResponse{
		oidbResponse(t, 0xfe1, 2, userBody),
		oidbResponse(t, 0xfe7, 3, membersBody),
		oidbResponse(t, 0x7e5, 104, nil),
		oidbResponse(t, 0x126b, 0, nil),
	}}
	client := newContactTestClient(t, sender)
	uin, err := client.GetUinByUid(context.Background(), "user")
	if err != nil || uin != 10001 {
		t.Fatalf("UIN = %d, %v", uin, err)
	}
	if _, err := client.GetUinByUid(context.Background(), "user"); err != nil {
		t.Fatal(err)
	}
	uid, err := client.GetUidByUin(context.Background(), 10002, 20002)
	if err != nil || uid != "member" {
		t.Fatalf("UID = %q, %v", uid, err)
	}
	if err := client.SendProfileLike(context.Background(), 10002, 5); err != nil {
		t.Fatal(err)
	}
	if err := client.DeleteFriend(context.Background(), 10002, true); err != nil {
		t.Fatal(err)
	}
	if len(sender.requests) != 4 {
		t.Fatalf("requests = %d, want 4 (cache prevented duplicate lookups)", len(sender.requests))
	}
	likeBody, err := wire.Unmarshal(acidifyschemas.OidbProfileLikeReqSchema, oidbBody(t, sender.requests[2]))
	if err != nil || likeBody["targetUid"] != "member" || likeBody["field3"] != int32(5) {
		t.Fatalf("like body = %#v, %v", likeBody, err)
	}
	deleteBody, err := wire.Unmarshal(acidifyschemas.OidbDeleteFriendReqSchema, oidbBody(t, sender.requests[3]))
	if err != nil {
		t.Fatal(err)
	}
	if deleteBody["body"].(wire.Message)["targetUid"] != "member" {
		t.Fatalf("delete body = %#v", deleteBody)
	}
}

func oidbBody(t *testing.T, request system.PacketRequest) []byte {
	t.Helper()
	envelope, err := service.DecodeOIDBEnvelope(request.Payload)
	if err != nil {
		t.Fatal(err)
	}
	return envelope.Body
}
