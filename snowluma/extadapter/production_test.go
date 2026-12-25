package extadapter

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wzaidev/gooq/protocol/ext"
	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	snowprotocol "github.com/wzaidev/gooq/protocol/snowluma"
	"github.com/wzaidev/gooq/snowluma/identity"
	"github.com/wzaidev/gooq/wire"
)

type senderFunc func(context.Context, string, []byte, ...time.Duration) (ext.SendPacketResult, error)

func (f senderFunc) SendRawPacket(ctx context.Context, command string, body []byte, timeout ...time.Duration) (ext.SendPacketResult, error) {
	return f(ctx, command, body, timeout...)
}

func oidbResponse(t *testing.T, schema *wire.Schema, body wire.Message) ext.SendPacketResult {
	t.Helper()
	encoded, err := ext.EncodeOidbEnvelope(schema, ext.OidbEnvelope{Body: body})
	if err != nil {
		t.Fatal(err)
	}
	return ext.SendPacketResult{Success: true, GotResponse: true, ResponseData: encoded}
}

func invitationRequests(sequence uint64, comment string) wire.Message {
	return wire.Message{"requests": []wire.Message{{
		"sequence": sequence, "eventType": uint32(22), "state": uint32(1),
		"group":   wire.Message{"groupUin": uint32(12345), "groupName": "group"},
		"target":  wire.Message{"uid": "u_target", "name": "target"},
		"invitor": wire.Message{"uid": "u_inviter", "name": "inviter"},
		"comment": comment, "operateTransInfo": []byte{1, 2},
	}}}
}

func TestRequestInboxUsesRealNormalAndFilteredResponses(t *testing.T) {
	service := identity.NewMemory("10001")
	var mu sync.Mutex
	calls := make([]string, 0, 2)
	sender := senderFunc(func(_ context.Context, command string, _ []byte, _ ...time.Duration) (ext.SendPacketResult, error) {
		mu.Lock()
		calls = append(calls, command)
		mu.Unlock()
		switch command {
		case "OidbSvcTrpcTcp.0x10c0_1":
			return oidbResponse(t, schemas.OidbOidbSvcTrpcTcp0x10C0ResponseSchema, invitationRequests(42, "normal")), nil
		case "OidbSvcTrpcTcp.0x10c0_2":
			return oidbResponse(t, schemas.OidbOidbSvcTrpcTcp0x10C0ResponseSchema, invitationRequests(43, "filtered")), nil
		default:
			return ext.SendPacketResult{}, errors.New("unexpected command " + command)
		}
	})
	adapter, err := New(service, ext.NewContext(sender))
	if err != nil {
		t.Fatal(err)
	}
	request, err := adapter.ResolveGroupJoinRequest(context.Background(), 12345, "u_inviter", snowprotocol.GroupRequestInvite, "u_target")
	if err != nil {
		t.Fatalf("ResolveGroupJoinRequest: %v", err)
	}
	if request == nil || request.Sequence != 42 || request.Comment != "normal" || request.Filtered {
		t.Fatalf("normal winner = %#v", request)
	}
	if request.NotifyType == nil || *request.NotifyType != 5 || request.EventType != 22 || len(request.OperateTransInfo) != 2 {
		t.Fatalf("request metadata = %#v", request)
	}
	mu.Lock()
	if len(calls) != 2 {
		t.Fatalf("inbox calls = %v", calls)
	}
	mu.Unlock()
	if uin, found := service.FindUINByUID("u_inviter"); found || uin != 0 {
		// The UID-only response has no numeric account; no synthetic UIN is allowed.
		t.Fatalf("fabricated inviter UIN = %d, %v", uin, found)
	}
}

func TestRequestInboxFailureIsNotHiddenByNormalWinner(t *testing.T) {
	service := identity.NewMemory("10001")
	sender := senderFunc(func(_ context.Context, command string, _ []byte, _ ...time.Duration) (ext.SendPacketResult, error) {
		if command == "OidbSvcTrpcTcp.0x10c0_2" {
			return ext.SendPacketResult{}, errors.New("filtered transport down")
		}
		return oidbResponse(t, schemas.OidbOidbSvcTrpcTcp0x10C0ResponseSchema, invitationRequests(42, "normal")), nil
	})
	adapter, err := New(service, ext.NewContext(sender))
	if err != nil {
		t.Fatal(err)
	}
	request, err := adapter.ResolveGroupJoinRequest(context.Background(), 12345, "u_inviter", snowprotocol.GroupRequestInvite, "u_target")
	if err == nil || request != nil || !strings.Contains(err.Error(), "filtered transport down") {
		t.Fatalf("filtered failure = request %#v, err %v", request, err)
	}
}

func TestRosterRefresherObservesGroupsAndSingleFlightsMembers(t *testing.T) {
	service := identity.NewMemory("10001")
	var mu sync.Mutex
	memberCalls := 0
	started := make(chan struct{})
	release := make(chan struct{})
	var startOnce sync.Once
	sender := senderFunc(func(_ context.Context, command string, _ []byte, _ ...time.Duration) (ext.SendPacketResult, error) {
		switch command {
		case "OidbSvcTrpcTcp.0xfe5_2":
			return oidbResponse(t, schemas.OidbOidbSvcTrpcTcp0xFE52ResponseSchema, wire.Message{
				"groups": []wire.Message{{
					"groupUin":   uint32(42),
					"info":       wire.Message{"groupName": "group", "memberCount": uint32(1), "memberMax": uint32(500)},
					"customInfo": wire.Message{"remark": "remark"},
				}},
			}), nil
		case "OidbSvcTrpcTcp.0xfe7_3":
			mu.Lock()
			memberCalls++
			mu.Unlock()
			startOnce.Do(func() { close(started) })
			<-release
			return oidbResponse(t, schemas.OidbOidbSvcTrpcTcp0xFE73ResponseSchema, wire.Message{
				"members": []wire.Message{{
					"uin":        wire.Message{"uid": "u_member", "uin": uint32(222)},
					"memberName": "nick", "memberCard": wire.Message{"memberCard": []byte("card")},
					"permission": uint32(2),
				}},
			}), nil
		default:
			return ext.SendPacketResult{}, errors.New("unexpected command " + command)
		}
	})
	adapter, err := New(service, ext.NewContext(sender))
	if err != nil {
		t.Fatal(err)
	}
	groups, err := adapter.FetchGroupList(context.Background())
	if err != nil || len(groups) != 1 || groups[0].GroupName != "group" || groups[0].Remark != "remark" {
		t.Fatalf("groups = %#v, err=%v", groups, err)
	}
	roster := NewRosterRefresher(adapter)
	now := time.Unix(1000, 0)
	roster.now = func() time.Time { return now }
	first := make(chan error, 1)
	go func() { first <- roster.FetchGroupMemberList(context.Background(), 42) }()
	<-started
	second := make(chan error, 1)
	go func() { second <- roster.FetchGroupMemberList(context.Background(), 42) }()
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if err := <-second; err != nil {
		t.Fatal(err)
	}
	if err := roster.FetchGroupMemberList(context.Background(), 42); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if memberCalls != 1 {
		t.Fatalf("single-flight/TTL member calls = %d", memberCalls)
	}
	mu.Unlock()
	member, found := service.FindGroupMember(42, 222)
	if !found || member.Card != "card" || member.Role != "admin" {
		t.Fatalf("remembered member = %#v, %v", member, found)
	}
	now = now.Add(DefaultMemberListTTL)
	if err := roster.FetchGroupMemberList(context.Background(), 42); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if memberCalls != 2 {
		t.Fatalf("expired member cache was not refreshed: calls=%d", memberCalls)
	}
}
