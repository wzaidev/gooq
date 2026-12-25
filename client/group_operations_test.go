package client

import (
	"context"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

func TestPCSetGroupInvitationUsesNormalRequest(t *testing.T) {
	for _, test := range []struct {
		name       string
		accept     bool
		wantAccept int32
	}{
		{name: "accept", accept: true, wantAccept: 1},
		{name: "reject", accept: false, wantAccept: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			sender := &contactSender{responses: []system.SsoResponse{oidbResponse(t, 0x10c8, 1, nil)}}
			client := newContactTestClient(t, sender)
			if err := client.SetGroupInvitation(context.Background(), 20002, 77, test.accept); err != nil {
				t.Fatal(err)
			}
			if len(sender.requests) != 1 {
				t.Fatalf("requests = %d", len(sender.requests))
			}
			envelope, err := service.DecodeOIDBEnvelope(sender.requests[0].Payload)
			if err != nil {
				t.Fatal(err)
			}
			if envelope.Command != 0x10c8 || envelope.Service != 1 {
				t.Fatalf("OIDB command/subcommand = %#x/%d", envelope.Command, envelope.Service)
			}
			request, err := wire.Unmarshal(acidifyschemas.OidbSetGroupRequestReqSchema, envelope.Body)
			if err != nil {
				t.Fatal(err)
			}
			body := request["body"].(wire.Message)
			if request["accept"] != test.wantAccept || body["eventType"] != int32(2) ||
				body["groupUin"] != int64(20002) || body["sequence"] != int64(77) {
				t.Fatalf("invitation request = %#v", request)
			}
		})
	}
}

func TestPCPublicOperationDefaults(t *testing.T) {
	t.Run("profile like", func(t *testing.T) {
		sender := &contactSender{responses: []system.SsoResponse{oidbResponse(t, 0x7e5, 104, nil), oidbResponse(t, 0x7e5, 104, nil)}}
		client := newContactTestClient(t, sender)
		client.cacheIdentity(10002, "friend")
		if err := client.SendProfileLike(context.Background(), 10002); err != nil {
			t.Fatal(err)
		}
		if err := client.SendProfileLike(context.Background(), 10002, 0); err != nil {
			t.Fatal(err)
		}
		for index, want := range []int32{1, 0} {
			request, err := wire.Unmarshal(acidifyschemas.OidbProfileLikeReqSchema, oidbBody(t, sender.requests[index]))
			value, present := request["field3"]
			if err != nil || (want == 0 && present) || (want != 0 && value != want) {
				t.Fatalf("profile-like request %d = %#v, %v; want %d (zero omitted)", index, request, err, want)
			}
		}
	})

	t.Run("reaction users", func(t *testing.T) {
		body, err := wire.Marshal(acidifyschemas.OidbFetchGroupMessageReactionUsersRespSchema, wire.Message{
			"users": []wire.Message{{"uin": int64(10002), "nick": "Friend"}}, "isLast": true,
		})
		if err != nil {
			t.Fatal(err)
		}
		sender := &contactSender{responses: []system.SsoResponse{oidbResponse(t, 0x9083, 1, body), oidbResponse(t, 0x9083, 1, body)}}
		client := newContactTestClient(t, sender)
		users, err := client.GetGroupMessageReactionUsers(context.Background(), 20002, 88, "128077")
		if err != nil || len(users) != 1 {
			t.Fatalf("users = %#v, %v", users, err)
		}
		if _, err := client.FetchGroupMessageReactionUsers(context.Background(), groupservice.FetchGroupMessageReactionUsersInput{
			GroupUin: 20002, Sequence: 88, Code: "128077", Type: 0,
		}); err != nil {
			t.Fatal(err)
		}
		for index, want := range []int32{1, 0} {
			request, err := wire.Unmarshal(acidifyschemas.OidbFetchGroupMessageReactionUsersReqSchema, oidbBody(t, sender.requests[index]))
			value, present := request["type"]
			if err != nil || (want == 0 && present) || (want != 0 && value != want) {
				t.Fatalf("reaction-users request %d = %#v, %v; want %d", index, request, err, want)
			}
		}
	})

	t.Run("set reaction", func(t *testing.T) {
		sender := &contactSender{responses: []system.SsoResponse{oidbResponse(t, 0x9082, 1, nil), oidbResponse(t, 0x9082, 1, nil)}}
		client := newContactTestClient(t, sender)
		if err := client.SetGroupMessageReactionDefault(context.Background(), 20002, 88, "128077", true); err != nil {
			t.Fatal(err)
		}
		if err := client.SetGroupMessageReaction(context.Background(), 20002, 88, "128077", 0, true); err != nil {
			t.Fatal(err)
		}
		for index, want := range []int32{1, 0} {
			request, err := wire.Unmarshal(acidifyschemas.OidbSetGroupMessageReactionReqSchema, oidbBody(t, sender.requests[index]))
			value, present := request["type"]
			if err != nil || (want == 0 && present) || (want != 0 && value != want) {
				t.Fatalf("set-reaction request %d = %#v, %v; want %d", index, request, err, want)
			}
		}
	})
}
