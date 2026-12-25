package androidlogin

import (
	"context"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
	"github.com/wzaidev/gooq/wire"
)

func TestAndroidSetGroupInvitationUsesNormalRequest(t *testing.T) {
	for _, test := range []struct {
		name       string
		accept     bool
		wantAccept int32
	}{
		{name: "accept", accept: true, wantAccept: 1},
		{name: "reject", accept: false, wantAccept: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := newLoginHarness(t)
			bot := newAndroidOperationBot(h)
			queueAndroidResponses(h, androidOIDBResponse(t, 0x10c8, 1, nil, false))
			if err := bot.SetGroupInvitation(context.Background(), 20002, 77, test.accept); err != nil {
				t.Fatal(err)
			}
			if len(h.transport.requests) != 1 {
				t.Fatalf("requests = %d", len(h.transport.requests))
			}
			envelope, err := service.DecodeOIDBEnvelope(h.transport.requests[0].Payload)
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

func TestAndroidPublicOperationDefaults(t *testing.T) {
	t.Run("profile like", func(t *testing.T) {
		h := newLoginHarness(t)
		bot := newAndroidOperationBot(h)
		bot.cacheIdentity(10002, "friend")
		queueAndroidResponses(h,
			androidOIDBResponse(t, 0x7e5, 104, nil, false), androidOIDBResponse(t, 0x7e5, 104, nil, false))
		if err := bot.SendProfileLike(context.Background(), 10002); err != nil {
			t.Fatal(err)
		}
		if err := bot.SendProfileLike(context.Background(), 10002, 0); err != nil {
			t.Fatal(err)
		}
		for index, want := range []int32{1, 0} {
			envelope, err := service.DecodeOIDBEnvelope(h.transport.requests[index].Payload)
			if err != nil {
				t.Fatal(err)
			}
			request, err := wire.Unmarshal(acidifyschemas.OidbProfileLikeReqSchema, envelope.Body)
			value, present := request["field3"]
			if err != nil || (want == 0 && present) || (want != 0 && value != want) {
				t.Fatalf("profile-like request %d = %#v, %v; want %d (zero omitted)", index, request, err, want)
			}
		}
	})

	t.Run("reaction users", func(t *testing.T) {
		h := newLoginHarness(t)
		bot := newAndroidOperationBot(h)
		body, err := wire.Marshal(acidifyschemas.OidbFetchGroupMessageReactionUsersRespSchema, wire.Message{
			"users": []wire.Message{{"uin": int64(10002), "nick": "Friend"}}, "isLast": true,
		})
		if err != nil {
			t.Fatal(err)
		}
		queueAndroidResponses(h,
			androidOIDBResponse(t, 0x9083, 1, body, false), androidOIDBResponse(t, 0x9083, 1, body, false))
		users, err := bot.GetGroupMessageReactionUsers(context.Background(), 20002, 88, "128077")
		if err != nil || len(users) != 1 {
			t.Fatalf("users = %#v, %v", users, err)
		}
		if _, err := bot.FetchGroupMessageReactionUsers(context.Background(), groupservice.FetchGroupMessageReactionUsersInput{
			GroupUin: 20002, Sequence: 88, Code: "128077", Type: 0,
		}); err != nil {
			t.Fatal(err)
		}
		for index, want := range []int32{1, 0} {
			envelope, err := service.DecodeOIDBEnvelope(h.transport.requests[index].Payload)
			if err != nil {
				t.Fatal(err)
			}
			request, err := wire.Unmarshal(acidifyschemas.OidbFetchGroupMessageReactionUsersReqSchema, envelope.Body)
			value, present := request["type"]
			if err != nil || (want == 0 && present) || (want != 0 && value != want) {
				t.Fatalf("reaction-users request %d = %#v, %v; want %d", index, request, err, want)
			}
		}
	})

	t.Run("set reaction", func(t *testing.T) {
		h := newLoginHarness(t)
		bot := newAndroidOperationBot(h)
		queueAndroidResponses(h,
			androidOIDBResponse(t, 0x9082, 1, nil, false), androidOIDBResponse(t, 0x9082, 1, nil, false))
		if err := bot.SetGroupMessageReactionDefault(context.Background(), 20002, 88, "128077", true); err != nil {
			t.Fatal(err)
		}
		if err := bot.SetGroupMessageReaction(context.Background(), 20002, 88, "128077", 0, true); err != nil {
			t.Fatal(err)
		}
		for index, want := range []int32{1, 0} {
			envelope, err := service.DecodeOIDBEnvelope(h.transport.requests[index].Payload)
			if err != nil {
				t.Fatal(err)
			}
			request, err := wire.Unmarshal(acidifyschemas.OidbSetGroupMessageReactionReqSchema, envelope.Body)
			value, present := request["type"]
			if err != nil || (want == 0 && present) || (want != 0 && value != want) {
				t.Fatalf("set-reaction request %d = %#v, %v; want %d", index, request, err, want)
			}
		}
	})
}
