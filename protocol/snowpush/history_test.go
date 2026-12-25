package snowpush

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func okPacket(data []byte) PacketResult {
	return PacketResult{Success: true, GotResponse: true, ResponseData: data}
}

func historyGroupMessage(groupId, sequence int64, text string) wire.Message {
	message := fixtureMessage(82, 0, wire.Message{
		"fromUin": uint32(222),
		"grp":     wire.Message{"groupUin": uint32(groupId)},
	}, fixtureTextBody(text), nil)
	head := message["contentHead"].(wire.Message)
	head["sequence"] = uint32(sequence)
	head["timestamp"] = uint32(fixtureTime + sequence)
	return message
}

func historyFriendMessage(sender, ntSequence, clientSequence int64, text string) wire.Message {
	message := fixtureMessage(166, 0, wire.Message{
		"fromUin": uint32(sender),
		"fromUid": "u_friend",
		"toUin":   uint32(333),
		"toUid":   "u_peer",
		"forward": wire.Message{"friendName": "Fixture"},
	}, fixtureTextBody(text), nil)
	head := message["contentHead"].(wire.Message)
	head["sequence"] = uint32(clientSequence)
	head["ntMsgSeq"] = uint32(ntSequence)
	head["timestamp"] = uint32(fixtureTime + ntSequence)
	return message
}

func TestGroupHistorySourceFixtureRequestFilterAndSort(t *testing.T) {
	blank := historyGroupMessage(40004, 110, "")
	blank["body"] = wire.Message{"richText": wire.Message{"elems": []wire.Message{}}}
	null := historyGroupMessage(40004, 105, "[已删除]")
	null["responseHead"] = wire.Message{"grp": wire.Message{"groupUin": uint32(40004)}}
	null["contentHead"].(wire.Message)["timestamp"] = uint32(0)
	response := wire.MustMarshal(schemas.GetGroupMsgSsoGetGroupMsgResponseSchema, wire.Message{
		"body": wire.Message{
			"groupUin": uint32(40004),
			"messages": []wire.Message{
				historyGroupMessage(40004, 120, "new"),
				null,
				blank,
				historyGroupMessage(40004, 100, "old"),
			},
		},
	})
	var capturedCmd string
	var capturedBody []byte
	sender := PacketSenderFunc(func(ctx context.Context, cmd string, body []byte, timeout time.Duration) (PacketResult, error) {
		capturedCmd, capturedBody = cmd, append([]byte(nil), body...)
		return okPacket(response), nil
	})
	service := NewService(sender, fixtureDeps())
	messages, err := service.FetchGroupMessageRange(context.Background(), 40004, 100, 120)
	if err != nil {
		t.Fatal(err)
	}
	if capturedCmd != SsoGetGroupMsgCmd {
		t.Fatalf("command = %s", capturedCmd)
	}
	request, err := wire.Unmarshal(schemas.GetGroupMsgSsoGetGroupMsgSchema, capturedBody)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := child(request, "info")
	if int64Field(info, "groupUin") != 40004 || int64Field(info, "startSequence") != 100 || int64Field(info, "endSequence") != 120 || !boolField(request, "direction") {
		t.Fatalf("request = %#v", request)
	}
	if len(messages) != 2 || messages[0].MsgSeq != 100 || messages[1].MsgSeq != 120 || messages[0].SelfUin != fixtureSelf {
		t.Fatalf("history = %#v", messages)
	}
}

func TestGroupHistorySourceFixtureErrors(t *testing.T) {
	tests := []struct {
		name    string
		message wire.Message
		want    string
	}{
		{name: "missing content head", message: wire.Message{}, want: "no content head"},
		{name: "wrong group", message: historyGroupMessage(1, 100, "x"), want: "belongs to group"},
		{name: "invalid sequence", message: historyGroupMessage(40004, 0, "x"), want: "invalid sequence"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := wire.MustMarshal(schemas.GetGroupMsgSsoGetGroupMsgResponseSchema, wire.Message{
				"body": wire.Message{"messages": []wire.Message{test.message}},
			})
			service := NewService(PacketSenderFunc(func(context.Context, string, []byte, time.Duration) (PacketResult, error) {
				return okPacket(response), nil
			}), fixtureDeps())
			_, err := service.FetchGroupMessageRange(context.Background(), 40004, 1, 120)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}

	sent := false
	service := NewService(PacketSenderFunc(func(context.Context, string, []byte, time.Duration) (PacketResult, error) {
		sent = true
		return PacketResult{}, nil
	}), fixtureDeps())
	messages, err := service.FetchGroupMessageRange(context.Background(), 0, 1, 2)
	if err != nil || len(messages) != 0 || sent {
		t.Fatalf("invalid input sent request: %#v, %v, sent=%t", messages, err, sent)
	}
}

func TestC2cHistorySourceFixtureRequestFilterAndSort(t *testing.T) {
	blank := historyFriendMessage(111, 110, 9110, "")
	blank["body"] = wire.Message{"richText": wire.Message{"elems": []wire.Message{}}}
	response := wire.MustMarshal(schemas.GetC2cMsgSsoGetC2cMsgResponseSchema, wire.Message{
		"friendUid": "u_friend",
		"messages": []wire.Message{
			historyFriendMessage(222, 120, 9120, "new"),
			blank,
			historyFriendMessage(10001, 115, 9115, "self"),
			historyFriendMessage(111, 110, 9110, "old"),
		},
	})
	var requestData []byte
	service := NewService(PacketSenderFunc(func(ctx context.Context, cmd string, body []byte, timeout time.Duration) (PacketResult, error) {
		if cmd != SsoGetC2cMsgCmd {
			t.Errorf("command = %s", cmd)
		}
		requestData = append([]byte(nil), body...)
		return okPacket(response), nil
	}), fixtureDeps())
	messages, err := service.FetchC2cMessageRange(context.Background(), "u_friend", 100, 120)
	if err != nil {
		t.Fatal(err)
	}
	request, _ := wire.Unmarshal(schemas.GetC2cMsgSsoGetC2cMsgSchema, requestData)
	if stringField(request, "friendUid") != "u_friend" || int64Field(request, "startSequence") != 100 || int64Field(request, "endSequence") != 120 {
		t.Fatalf("request = %#v", request)
	}
	if len(messages) != 3 || messages[0].NtMsgSeq != 110 || messages[1].NtMsgSeq != 115 || messages[2].NtMsgSeq != 120 {
		t.Fatalf("history order = %#v", messages)
	}
	if messages[1].PeerUin != 333 || messages[1].ClientSeq != 9115 || messages[0].ClientSeq != 9110 {
		t.Fatalf("history identities = %#v", messages)
	}
}

func TestC2cHistorySourceFixtureErrors(t *testing.T) {
	missingSequence := historyFriendMessage(222, 120, 9120, "visible")
	delete(missingSequence["contentHead"].(wire.Message), "ntMsgSeq")
	tests := []struct {
		name     string
		response wire.Message
		want     string
	}{
		{name: "peer mismatch", response: wire.Message{"friendUid": "u_other"}, want: "friend uid mismatch"},
		{name: "canonical sequence", response: wire.Message{"friendUid": "u_friend", "messages": []wire.Message{missingSequence}}, want: "canonical NT sequence"},
		{name: "content head", response: wire.Message{"friendUid": "u_friend", "messages": []wire.Message{{}}}, want: "without a content head"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data := wire.MustMarshal(schemas.GetC2cMsgSsoGetC2cMsgResponseSchema, test.response)
			service := NewService(PacketSenderFunc(func(context.Context, string, []byte, time.Duration) (PacketResult, error) {
				return okPacket(data), nil
			}), fixtureDeps())
			_, err := service.FetchC2cMessageRange(context.Background(), "u_friend", 100, 120)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v", err)
			}
		})
	}

	transport := errors.New("offline")
	service := NewService(PacketSenderFunc(func(context.Context, string, []byte, time.Duration) (PacketResult, error) {
		return PacketResult{}, transport
	}), fixtureDeps())
	if _, err := service.FetchC2cMessageRange(context.Background(), "u_friend", 100, 120); !errors.Is(err, transport) {
		t.Fatalf("transport error = %v", err)
	}
	service.Sender = PacketSenderFunc(func(context.Context, string, []byte, time.Duration) (PacketResult, error) {
		return PacketResult{Success: false, ErrorMessage: "send failed"}, nil
	})
	if _, err := service.FetchC2cMessageRange(context.Background(), "u_friend", 100, 120); err == nil || !strings.Contains(err.Error(), "send failed") {
		t.Fatalf("failed result = %v", err)
	}
}

func TestRoamHistorySourceFixtureCursorSortEndAndErrors(t *testing.T) {
	response := wire.MustMarshal(schemas.GetC2cMsgSsoGetRoamMsgResponseSchema, wire.Message{
		"friendUid": "u_friend", "timestamp": uint32(1699999999), "random": uint32(77), "isComplete": true,
		"messages": []wire.Message{
			historyFriendMessage(10001, 63214, 32743, "out"),
			historyFriendMessage(222, 63213, 32742, "in"),
		},
	})
	var requestData []byte
	service := NewService(PacketSenderFunc(func(ctx context.Context, cmd string, body []byte, timeout time.Duration) (PacketResult, error) {
		if cmd != SsoGetRoamMsgCmd {
			t.Errorf("command = %s", cmd)
		}
		requestData = append([]byte(nil), body...)
		return okPacket(response), nil
	}), fixtureDeps())
	page, err := service.FetchC2cRoamMessagePage(context.Background(), "u_friend", 1700000100, 20, 9)
	if err != nil {
		t.Fatal(err)
	}
	request, _ := wire.Unmarshal(schemas.GetC2cMsgSsoGetRoamMsgSchema, requestData)
	if stringField(request, "friendUid") != "u_friend" || int64Field(request, "time") != 1700000100 || int64Field(request, "random") != 9 || int64Field(request, "count") != 20 || !boolField(request, "direction") {
		t.Fatalf("roam request = %#v", request)
	}
	if page.Cursor.Time != 1699999999 || page.Cursor.Random != 77 || !page.IsComplete || len(page.Messages) != 2 || page.Messages[0].NtMsgSeq != 63213 {
		t.Fatalf("roam page = %#v", page)
	}

	for _, test := range []struct {
		name     string
		response wire.Message
		want     string
		complete bool
	}{
		{name: "end", response: wire.Message{"result": uint32(historyNotYetStored)}, complete: true},
		{name: "business", response: wire.Message{"result": uint32(123), "errorMessage": "request rejected"}, want: "result=123 request rejected"},
		{name: "peer", response: wire.Message{"friendUid": "u_other"}, want: "friend uid mismatch"},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := wire.MustMarshal(schemas.GetC2cMsgSsoGetRoamMsgResponseSchema, test.response)
			service.Sender = PacketSenderFunc(func(context.Context, string, []byte, time.Duration) (PacketResult, error) {
				return okPacket(data), nil
			})
			page, err := service.FetchC2cRoamMessagePage(context.Background(), "u_friend", 100, 20)
			if test.want == "" {
				if err != nil || !page.IsComplete || page.Cursor != (RoamCursor{}) || len(page.Messages) != 0 {
					t.Fatalf("end page = %#v, %v", page, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v", err)
			}
		})
	}

	service.Sender = PacketSenderFunc(func(context.Context, string, []byte, time.Duration) (PacketResult, error) {
		t.Fatal("invalid cursor/count must not send")
		return PacketResult{}, nil
	})
	for _, call := range []func() error{
		func() error { _, err := service.FetchC2cRoamMessagePage(context.Background(), "", 100, 20); return err },
		func() error {
			_, err := service.FetchC2cRoamMessagePage(context.Background(), "u_friend", -1, 20)
			return err
		},
		func() error {
			_, err := service.FetchC2cRoamMessagePage(context.Background(), "u_friend", 100, 0)
			return err
		},
		func() error {
			_, err := service.FetchC2cRoamMessagePage(context.Background(), "u_friend", 100, 201)
			return err
		},
	} {
		if err := call(); err == nil {
			t.Fatal("expected validation error")
		}
	}
}
