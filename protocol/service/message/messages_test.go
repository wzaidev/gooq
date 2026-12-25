package message

import (
	"bytes"
	"errors"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

func TestSendFriendAndGroupMessage(t *testing.T) {
	elems := []wire.Message{{"text": wire.Message{"str": "hello"}}}
	friendRequest := SendFriendMessageRequest{FriendUin: 10001, FriendUid: "friend", Elems: elems, ClientSequence: 123, Random: 456}
	friend := SendFriendMessage(friendRequest)
	body, err := friend.Build(friendRequest)
	if err != nil {
		t.Fatal(err)
	}
	message, err := wire.Unmarshal(acidifyschemas.MessageActionPbSendMsgReqSchema, body)
	if err != nil {
		t.Fatal(err)
	}
	routing := message["routingHead"].(wire.Message)
	c2c := routing["c2c"].(wire.Message)
	if c2c["peerUin"] != int64(10001) || c2c["peerUid"] != "friend" {
		t.Fatalf("friend routing = %#v", c2c)
	}
	if message["contentHead"].(wire.Message)["pkgNum"] != int32(1) || message["clientSequence"] != int64(123) || message["random"] != int32(456) {
		t.Fatalf("send fields = %#v", message)
	}
	responseBytes, err := wire.Marshal(acidifyschemas.MessageActionPbSendMsgRespSchema, wire.Message{
		"result": int32(0), "errMsg": "", "sendTime": int64(999), "clientSequence": int64(123), "sequence": int64(888),
	})
	if err != nil {
		t.Fatal(err)
	}
	friendResponse, err := friend.Parse(responseBytes)
	if err != nil || friendResponse.Sequence != 123 || friendResponse.SendTime != 999 {
		t.Fatalf("friend response = %#v, %v", friendResponse, err)
	}

	groupRequest := SendGroupMessageRequest{GroupUin: 20002, Elems: elems, ClientSequence: 123, Random: 456}
	group := SendGroupMessage(groupRequest)
	body, err = group.Build(groupRequest)
	if err != nil {
		t.Fatal(err)
	}
	message, err = wire.Unmarshal(acidifyschemas.MessageActionPbSendMsgReqSchema, body)
	if err != nil {
		t.Fatal(err)
	}
	if got := message["routingHead"].(wire.Message)["group"].(wire.Message)["groupUin"]; got != int64(20002) {
		t.Fatalf("groupUin = %v", got)
	}
	groupResponse, err := group.Parse(responseBytes)
	if err != nil || groupResponse.Sequence != 888 {
		t.Fatalf("group response = %#v, %v", groupResponse, err)
	}
}

func TestSendMessageBodyEmptyBytesGoldenWire(t *testing.T) {
	got, err := sendMessageRequest(wire.Message{}, nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{
		0x0a, 0x00, 0x12, 0x02, 0x08, 0x01,
		0x1a, 0x06, 0x0a, 0x00, 0x12, 0x00, 0x1a, 0x00,
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("send request wire = %x, want %x", got, want)
	}
}

func TestSendFriendNudgeOIDB(t *testing.T) {
	request := SendFriendNudgeRequest{FriendUin: 10001, SelfUin: 20002, IsSelf: true}
	svc := SendFriendNudge(request)
	payload, err := svc.Build(request)
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := service.DecodeOIDBEnvelope(payload)
	if err != nil {
		t.Fatal(err)
	}
	if envelope.Command != 0xed3 || envelope.Service != 1 || envelope.Reserved {
		t.Fatalf("envelope = %#v", envelope)
	}
	body, err := wire.Unmarshal(acidifyschemas.OidbPokeReqSchema, envelope.Body)
	if err != nil {
		t.Fatal(err)
	}
	groupUin, groupPresent := body["groupUin"]
	if body["targetUin"] != int64(20002) || body["friendUin"] != int64(10001) || (groupPresent && groupUin != int64(0)) {
		t.Fatalf("poke = %#v", body)
	}
}

func TestHistoryAndLatestSequence(t *testing.T) {
	friendRequest := FetchFriendMessagesRequest{PeerUid: "peer", StartSequence: 10, EndSequence: 20}
	friend := FetchFriendMessages(friendRequest)
	body, err := friend.Build(friendRequest)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := wire.Unmarshal(acidifyschemas.MessageActionSsoGetC2cMsgReqSchema, body)
	if err != nil || decoded["peerUid"] != "peer" || decoded["startSequence"] != int64(10) || decoded["endSequence"] != int64(20) {
		t.Fatalf("history request = %#v, %v", decoded, err)
	}
	response, err := wire.Marshal(acidifyschemas.MessageActionSsoGetC2cMsgRespSchema, wire.Message{
		"retcode": int32(0), "messages": []wire.Message{{"contentHead": wire.Message{"sequence": int64(11)}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	messages, err := friend.Parse(response)
	if err != nil || len(messages) != 1 {
		t.Fatalf("messages = %#v, %v", messages, err)
	}
	failure, err := wire.Marshal(acidifyschemas.MessageActionSsoGetC2cMsgRespSchema, wire.Message{"retcode": int32(1001), "errorMsg": "denied"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := friend.Parse(failure); err == nil {
		t.Fatal("accepted business error")
	} else {
		var internal *service.ServiceInternalException
		if !errors.As(err, &internal) || internal.RetCode != 1001 || internal.ServiceName != CommandFetchFriendMessages {
			t.Fatalf("error = %v", err)
		}
	}

	filter := int32(0)
	groupRequest := FetchGroupMessagesRequest{GroupUin: 30003, StartSequence: 1, EndSequence: 2, Filter: &filter}
	group := FetchGroupMessages(groupRequest)
	body, err = group.Build(groupRequest)
	if err != nil {
		t.Fatal(err)
	}
	groupDecoded, err := wire.Unmarshal(acidifyschemas.MessageActionSsoGetGroupMsgReqSchema, body)
	filterValue, filterPresent := groupDecoded["filter"]
	if err != nil || (filterPresent && filterValue != int32(0)) {
		t.Fatalf("group request = %#v, %v", groupDecoded, err)
	}
	messages, err = group.Parse(nil)
	if err != nil || messages == nil || len(messages) != 0 {
		t.Fatalf("missing group response body = %#v, %v; want non-nil empty messages", messages, err)
	}

	latest := GetFriendLatestSequence("peer")
	latestResponse, err := wire.Marshal(acidifyschemas.MessageActionSsoGetPeerSeqRespSchema, wire.Message{"seq1": int64(10), "seq2": int64(20)})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := latest.Parse(latestResponse); err != nil || got != 20 {
		t.Fatalf("latest = %d, %v", got, err)
	}
}

func TestRecallAndReadReport(t *testing.T) {
	recallRequest := RecallFriendMessageRequest{TargetUid: "peer", ClientSequence: 1, MessageSequence: 2, Random: -1, Timestamp: 3}
	recall := RecallFriendMessage(recallRequest)
	body, err := recall.Build(recallRequest)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := wire.Unmarshal(acidifyschemas.MessageActionC2CRecallMsgSchema, body)
	if err != nil {
		t.Fatal(err)
	}
	info := decoded["info"].(wire.Message)
	if info["messageId"] != int64(-1) || info["messageSequence"] != int64(2) {
		t.Fatalf("recall info = %#v", info)
	}
	friendUID := "peer"
	readFriend := ReportMessageRead(ReportMessageReadRequest{TargetUid: &friendUID, StartSequence: 4, Time: 5})
	readBody, err := readFriend.Build(ReportMessageReadRequest{})
	if err != nil {
		t.Fatal(err)
	}
	readDecoded, err := wire.Unmarshal(acidifyschemas.MessageActionSsoReadedReportReqSchema, readBody)
	if err != nil || readDecoded["c2c"].(wire.Message)["targetUid"] != "peer" {
		t.Fatalf("friend read = %#v, %v", readDecoded, err)
	}
	groupUin := int64(100)
	readGroup := ReportMessageRead(ReportMessageReadRequest{GroupUin: &groupUin, StartSequence: 4})
	readBody, err = readGroup.Build(ReportMessageReadRequest{})
	if err != nil || len(readBody) == 0 {
		t.Fatalf("group read = %x, %v", readBody, err)
	}
	missing := ReportMessageRead(ReportMessageReadRequest{})
	if _, err := missing.Build(ReportMessageReadRequest{}); err == nil {
		t.Fatal("accepted read report without target")
	}
}
