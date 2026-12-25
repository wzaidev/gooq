package androidlogin

import (
	"context"
	"errors"
	"testing"

	"github.com/wzaidev/gooq/entity"
	"github.com/wzaidev/gooq/message"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	friendservice "github.com/wzaidev/gooq/protocol/service/friend"
	groupservice "github.com/wzaidev/gooq/protocol/service/group"
	messageservice "github.com/wzaidev/gooq/protocol/service/message"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

func androidOIDBResponse(t *testing.T, command, subcommand int32, body []byte, reserved bool) system.SsoResponse {
	t.Helper()
	payload, err := service.EncodeOIDBEnvelope(command, subcommand, body, reserved)
	if err != nil {
		t.Fatal(err)
	}
	return system.SsoResponse{Response: payload}
}

func androidSendResponse(t *testing.T, sequence int64) system.SsoResponse {
	t.Helper()
	body, err := wire.Marshal(acidifyschemas.MessageActionPbSendMsgRespSchema, wire.Message{
		"result": int32(0), "sendTime": int64(1234), "clientSequence": sequence, "sequence": sequence,
	})
	if err != nil {
		t.Fatal(err)
	}
	return system.SsoResponse{Response: body}
}

func queueAndroidResponses(h *loginHarness, responses ...system.SsoResponse) {
	index := 0
	h.transport.handler = func(request system.PacketRequest) (system.SsoResponse, error) {
		if index >= len(responses) {
			return system.SsoResponse{}, errors.New("unexpected fake Android request: " + request.Command)
		}
		response := responses[index]
		index++
		return response, nil
	}
}

func newAndroidOperationBot(h *loginHarness) *AndroidBot {
	h.client.Session.UID = "self"
	return newAndroidBot(h.client, nil)
}

func TestAndroidBotFriendTextUsesAndroidSignBoundary(t *testing.T) {
	h := newLoginHarness(t)
	bot := newAndroidOperationBot(h)
	bot.cacheIdentity(10001, "friend")
	queueAndroidResponses(h, androidSendResponse(t, 77))
	sequence, random := int64(77), int32(99)
	result, err := bot.SendFriendMessage(context.Background(), 10001, []message.OutgoingSegment{
		message.OutgoingText{Text: "hello"},
	}, MessageSendOptions{ClientSequence: &sequence, Random: &random})
	if err != nil {
		t.Fatal(err)
	}
	if result.Sequence != 77 || result.SendTime != 1234 ||
		result.ClientSequence == nil || *result.ClientSequence != sequence ||
		result.Random == nil || *result.Random != random {
		t.Fatalf("result = %#v", result)
	}
	if len(h.transport.requests) != 1 {
		t.Fatalf("requests = %d", len(h.transport.requests))
	}
	request := h.transport.requests[0]
	if request.Command != messageservice.CommandSendMessage || request.SsoSecureInfo == nil {
		t.Fatalf("signed send request = %#v", request)
	}
	if len(h.signer.calls) != 1 || h.signer.calls[0].command != messageservice.CommandSendMessage {
		t.Fatalf("sign calls = %#v", h.signer.calls)
	}
	decoded, err := wire.Unmarshal(acidifyschemas.MessageActionPbSendMsgReqSchema, request.Payload)
	if err != nil {
		t.Fatal(err)
	}
	routing := decoded["routingHead"].(wire.Message)["c2c"].(wire.Message)
	if routing["peerUid"] != "friend" || routing["peerUin"] != int64(10001) {
		t.Fatalf("routing = %#v", routing)
	}
	elems := decoded["messageBody"].(wire.Message)["richText"].(wire.Message)["elems"].([]wire.Message)
	if len(elems) != 1 || elems[0]["text"].(wire.Message)["textMsg"] != "hello" {
		t.Fatalf("elements = %#v", elems)
	}
}

func TestAndroidBotForwardUsesAndroidLongMessageAttributes(t *testing.T) {
	h := newLoginHarness(t)
	h.client.AppInfo.OS = "AndroidPhone"
	bot := newAndroidOperationBot(h)
	bot.cacheIdentity(10001, "friend")
	longBody, err := wire.Marshal(acidifyschemas.MessageActionLongMsgInterfaceRespSchema, wire.Message{
		"sendResp": wire.Message{"resId": "server-res-id"},
	})
	if err != nil {
		t.Fatal(err)
	}
	queueAndroidResponses(h, system.SsoResponse{Response: longBody}, androidSendResponse(t, 78))
	sequence, random := int64(78), int32(100)
	_, err = bot.SendFriendMessage(context.Background(), 10001, []message.OutgoingSegment{
		message.NewOutgoingForward([]message.OutgoingForwardNode{{
			SenderUIN: 10002, SenderName: "member", Timestamp: 123,
			Segments: []message.OutgoingSegment{message.OutgoingText{Text: "forwarded"}},
		}}),
	}, MessageSendOptions{ClientSequence: &sequence, Random: &random})
	if err != nil {
		t.Fatal(err)
	}
	if len(h.transport.requests) != 2 || h.transport.requests[0].Command != messageservice.CommandSendLongMessage {
		t.Fatalf("requests = %#v", h.transport.requests)
	}
	longRequest, err := wire.Unmarshal(acidifyschemas.MessageActionLongMsgInterfaceReqSchema, h.transport.requests[0].Payload)
	if err != nil {
		t.Fatal(err)
	}
	attr := longRequest["attr"].(wire.Message)
	if attr["clientType"] != int32(1) || attr["platform"] != int32(9) {
		t.Fatalf("Android long-message attributes = %#v", attr)
	}
	if h.transport.requests[0].SsoSecureInfo != nil {
		t.Fatal("SsoSendLongMsg must not be added to Android's 508-command sign set")
	}
	if h.transport.requests[1].SsoSecureInfo == nil {
		t.Fatal("MessageSvc.PbSendMsg was not signed")
	}
}

func TestAndroidBotEntityCachesContainRealEntities(t *testing.T) {
	h := newLoginHarness(t)
	bot := newAndroidOperationBot(h)
	bot.friendCache.AcceptData([]entity.Pair[int64, friendservice.BotFriendData]{
		{Key: 10001, Data: friendservice.BotFriendData{UIN: 10001, UID: "friend", Nickname: "Friend"}},
	})
	bot.groupCache.AcceptData([]entity.Pair[int64, groupservice.GroupData]{
		{Key: 20001, Data: groupservice.GroupData{Uin: 20001, Name: "Group", MemberCount: 1}},
	})
	group, ok, err := bot.GetGroup(context.Background(), 20001, false)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("cached group was not returned")
	}
	group.Members.AcceptData([]entity.Pair[int64, groupservice.GroupMemberData]{
		{Key: 10002, Data: groupservice.GroupMemberData{Uin: 10002, Uid: "member", Nickname: "Member"}},
	})
	friend, ok, err := bot.GetFriend(context.Background(), 10001, false)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || friend.Data().UID != "friend" {
		t.Fatalf("friend = %#v, %v", friend, ok)
	}
	member, ok, err := bot.GetGroupMember(context.Background(), 20001, 10002, false)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || member.Group != group || member.Data().Uid != "member" {
		t.Fatalf("member = %#v, %v", member, ok)
	}
	if friend.Bot != bot || group.Bot != bot || member.Bot != bot {
		t.Fatal("entity does not retain its owning AndroidBot")
	}
	if !bot.UpdateCachedGroup(20001, func(data groupservice.GroupData) groupservice.GroupData {
		data.MemberCount = 2
		return data
	}) || group.Data().MemberCount != 2 {
		t.Fatal("group cache update did not mutate the exposed entity")
	}
	if len(h.transport.requests) != 0 {
		t.Fatal("cached lookups unexpectedly sent requests")
	}
}

func TestAndroidBotRecallAndReadUseResolvedFriendIdentity(t *testing.T) {
	h := newLoginHarness(t)
	bot := newAndroidOperationBot(h)
	bot.cacheIdentity(10001, "friend")
	fetchBody, err := wire.Marshal(acidifyschemas.MessageActionSsoGetC2cMsgRespSchema, wire.Message{
		"retcode": int32(0),
		"messages": []wire.Message{{
			"contentHead": wire.Message{"random": int32(123), "time": int64(456), "sequence": int64(777)},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	queueAndroidResponses(h,
		system.SsoResponse{Response: fetchBody},
		system.SsoResponse{},
		system.SsoResponse{},
	)
	if err := bot.RecallFriendMessage(context.Background(), 10001, 900); err != nil {
		t.Fatal(err)
	}
	if err := bot.MarkFriendMessagesAsRead(context.Background(), 10001, 900, 456); err != nil {
		t.Fatal(err)
	}
	if len(h.transport.requests) != 3 {
		t.Fatalf("requests = %d", len(h.transport.requests))
	}
	recall, err := wire.Unmarshal(acidifyschemas.MessageActionC2CRecallMsgSchema, h.transport.requests[1].Payload)
	if err != nil {
		t.Fatal(err)
	}
	info := recall["info"].(wire.Message)
	if recall["targetUid"] != "friend" || info["clientSequence"] != int64(777) || info["messageSequence"] != int64(900) || info["random"] != int32(123) || info["timestamp"] != int64(456) {
		t.Fatalf("recall request = %#v", recall)
	}
	read, err := wire.Unmarshal(acidifyschemas.MessageActionSsoReadedReportReqSchema, h.transport.requests[2].Payload)
	if err != nil {
		t.Fatal(err)
	}
	c2c := read["c2c"].(wire.Message)
	if c2c["targetUid"] != "friend" || c2c["startSequence"] != int64(900) || c2c["time"] != int64(456) {
		t.Fatalf("read request = %#v", read)
	}
}

func TestNewAndroidBotInstallsPublicServices(t *testing.T) {
	h := newLoginHarness(t)
	bot, err := NewAndroidBot(context.Background(), h.client.AppInfo, h.client.Session, h.signer, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if bot.friendCache == nil || bot.groupCache == nil || bot.Client.preload == nil {
		t.Fatal("entity caches or contact preload were not initialized")
	}
	if _, ok := bot.MediaUploader().(*AndroidMediaUploader); !ok {
		t.Fatalf("MediaUploader = %T", bot.MediaUploader())
	}
}

func TestAndroidBotMessageSendBusinessError(t *testing.T) {
	h := newLoginHarness(t)
	bot := newAndroidOperationBot(h)
	bot.cacheIdentity(10001, "friend")
	body, err := wire.Marshal(acidifyschemas.MessageActionPbSendMsgRespSchema, wire.Message{
		"result": int32(1001), "errMsg": "denied",
	})
	if err != nil {
		t.Fatal(err)
	}
	queueAndroidResponses(h, system.SsoResponse{Response: body})
	sequence, random := int64(1), int32(2)
	_, err = bot.SendFriendMessage(context.Background(), 10001, []message.OutgoingSegment{message.OutgoingText{Text: "x"}}, MessageSendOptions{
		ClientSequence: &sequence, Random: &random,
	})
	var sendError *MessageSendError
	if !errors.As(err, &sendError) || sendError.ResultCode != 1001 || sendError.ErrorMessage != "denied" {
		t.Fatalf("error = %v", err)
	}
}
