package ext

import (
	"context"
	"encoding/hex"
	"errors"
	"reflect"
	"testing"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func TestClickInlineKeyboardButtonRealServiceRequestAndResponse(t *testing.T) {
	sender := successfulSender()
	contractRespond(t, sender, proton.OidbActionsBaseOidb0x112eRespSchema, wire.Message{
		"result": uint64(7), "errMsg": "denied", "promptText": "try again",
	})
	got := invokeContract(t, ClickInlineKeyboardButton, NewContext(sender), ClickInlineKeyboardButtonParams{
		GroupID: 12345, BotAppid: 67890, ButtonID: "b", CallbackData: "c", MsgSeq: 999,
	})
	want := InlineButtonClickResult{Result: 7, ErrMsg: "denied", PromptText: "try again"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("click result = %#v, want %#v", got, want)
	}
	envelope := checkContractCall(t, sender, proton.OidbActionsBaseOidb0x112eReqSchema, "OidbSvcTrpcTcp.0x112e_1", 0x112e, 1, false, wire.Message{
		"botAppid": uint64(67890), "msgSeq": uint64(999), "buttonId": "b", "callbackData": "c", "groupId": uint64(12345), "unknown9": uint32(1),
	})
	if Uint32(envelope.Body, "unknown7") != 0 {
		t.Errorf("unknown7 = %d", Uint32(envelope.Body, "unknown7"))
	}
}

func TestImageOcrRealServiceByteOracleResponseAndFailure(t *testing.T) {
	sender := successfulSender()
	contractRespond(t, sender, proton.OidbActionsOcrImageOcrRespSchema, wire.Message{
		"retCode": int64(0),
		"ocrRspBody": wire.Message{
			"language": "zh",
			"textDetections": []wire.Message{{
				"detectedText": "你好", "confidence": uint32(95),
				"polygon": wire.Message{"coordinates": []wire.Message{{"x": int32(1), "y": int32(2)}, {"x": int32(3), "y": int32(4)}}},
			}},
		},
	})
	got := invokeContract(t, ImageOcr, NewContext(sender), ImageOcrParams{ImageURL: "https://x/a.jpg"})
	want := OcrResult{Language: "zh", Texts: []OcrText{{Text: "你好", Confidence: 95, Coordinates: []OcrCoordinate{{X: 1, Y: 2}, {X: 3, Y: 4}}}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("OCR = %#v, want %#v", got, want)
	}
	if sender.calls[0].command != "OidbSvcTrpcTcp.0xe07_0" {
		t.Errorf("command = %q", sender.calls[0].command)
	}
	const captured = "08871c22170801180152110a0f68747470733a2f2f782f612e6a7067"
	if hex.EncodeToString(sender.calls[0].body) != captured {
		t.Errorf("request\n got %x\nwant %s", sender.calls[0].body, captured)
	}

	failed := successfulSender()
	contractRespond(t, failed, proton.OidbActionsOcrImageOcrRespSchema, wire.Message{"retCode": int64(5), "errMsg": "bad", "wording": "nope"})
	_, err := ImageOcr.Invoke(context.Background(), NewContext(failed), ImageOcrParams{ImageURL: "https://x/a.jpg"})
	checkContractError(t, err, "image ocr failed: code=5 msg=nope")
}

func TestRequestDbKeyRealServiceRequestAndServerFailures(t *testing.T) {
	t.Run("session data and successful key", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsBaseOidb0xcdeRespSchema, wire.Message{"info": wire.Message{"dbKey": "database-key"}})
		got, err := RequestDbKey.Invoke(context.Background(), NewContext(sender), RequestDbKeyParams{DBSalt: "salt", SessionData: []byte{1, 0, 2}})
		if err != nil {
			t.Fatal(err)
		}
		if !got.Success || got.DBKey != "database-key" || got.ErrorCode != nil {
			t.Errorf("result = %#v", got)
		}
		checkContractCall(t, sender, proton.OidbActionsBaseOidb0xcdeReqSchema, "OidbSvcTrpcTcp.0xcde_2", 0xcde, 2, false, wire.Message{
			"info": wire.Message{"db_salt": "salt"}, "sessionData": []byte{1, 0, 2},
		})
	})

	for _, test := range []struct {
		name    string
		code    int64
		message string
		want    string
	}{
		{"wrong database", 1006, "server detail", "数据库不匹配！检查数据库是否属于当前帐号"},
		{"other server error", 1201, "decrypt refused", "decrypt refused"},
	} {
		t.Run(test.name, func(t *testing.T) {
			sender := successfulSender()
			payload, err := EncodeOidbEnvelope(proton.OidbActionsBaseOidb0xcdeRespSchema, OidbEnvelope{ErrorCode: test.code, ErrorMsg: test.message, Body: wire.Message{}})
			if err != nil {
				t.Fatal(err)
			}
			sender.result.ResponseData = payload
			got, err := RequestDbKey.Invoke(context.Background(), NewContext(sender), RequestDbKeyParams{DBSalt: "salt"})
			if err != nil {
				t.Fatalf("result-form failure returned Go error: %v", err)
			}
			if got.Success || got.ErrorCode == nil || *got.ErrorCode != test.code || got.ErrorMsg != test.want {
				t.Errorf("result = %#v, want code=%d message=%q", got, test.code, test.want)
			}
		})
	}

	t.Run("transport failure is also a visible result", func(t *testing.T) {
		expected := errors.New("socket closed")
		sender := &fakeSender{err: expected}
		got, err := RequestDbKey.Invoke(context.Background(), NewContext(sender), RequestDbKeyParams{DBSalt: "salt"})
		if err != nil || got.Success || got.ErrorCode == nil || *got.ErrorCode != -1 || got.ErrorMsg != "socket closed" {
			t.Errorf("result=%#v err=%v", got, err)
		}
	})
}

func TestSendGroupSignRealServiceUppercaseWireAndStrings(t *testing.T) {
	sender := successfulSender()
	invokeContract(t, SendGroupSign, contractDeps(sender), SendGroupSignParams{GroupID: 12345})
	checkContractCall(t, sender, proton.OidbActionsBaseOidb0xeb7ReqSchema, "OidbSvcTrpcTcp.0xEB7_1", 0xeb7, 1, false, wire.Message{
		"signInInfo": wire.Message{"uin": "10001", "groupId": "12345", "version": "9.0.90"},
	})
}

func TestGetStrangerStatusRealServiceStatusWords(t *testing.T) {
	for _, test := range []struct {
		name  string
		value uint64
		want  *StrangerStatus
	}{
		{"low band", 7, &StrangerStatus{Status: 70}},
		{"high band", 0x42f100, &StrangerStatus{Status: 10, ExtStatus: 0xf142}},
		{"zero is present", 0, &StrangerStatus{Status: 0}},
	} {
		t.Run(test.name, func(t *testing.T) {
			sender := successfulSender()
			if test.value == 0 {
				// A non-optional zero is normally omitted by the encoder. Keep an
				// independent raw fixture with the zero field physically present.
				sender.result.ResponseData = oracleMessage(4, oracleMessage(1, oracleMessage(2, oracleMessage(1, concatOracle(
					oracleVarint(1, 27372), oracleVarint(2, 0),
				)))))
			} else {
				contractRespond(t, sender, proton.OidbActionsBaseOidbStrangerStatusRespSchema, wire.Message{
					"data": wire.Message{"properties": wire.Message{"entries": []wire.Message{{"key": uint32(10000), "value": uint64(1)}, {"key": uint32(27372), "value": test.value}}}},
				})
			}
			got := invokeContract(t, GetStrangerStatus, NewContext(sender), GetStrangerStatusParams{UIN: 100200})
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("status = %#v, want %#v", got, test.want)
			}
			checkContractCall(t, sender, proton.OidbActionsBaseOidbStrangerStatusReqSchema, OidbWireName(0xfe1, 2), 0xfe1, 2, true, wire.Message{
				"uin": uint32(100200), "key": []wire.Message{{"key": uint32(27372)}},
			})
		})
	}

	t.Run("missing requested property is nil", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsBaseOidbStrangerStatusRespSchema, wire.Message{"data": wire.Message{"properties": wire.Message{"entries": []wire.Message{{"key": uint32(10000), "value": uint64(7)}}}}})
		got := invokeContract(t, GetStrangerStatus, NewContext(sender), GetStrangerStatusParams{UIN: 100200})
		if got != nil {
			t.Errorf("status = %#v, want nil", got)
		}
	})
}

func TestFetchAiVoiceListRealServiceRequestAndTypedConversion(t *testing.T) {
	sender := successfulSender()
	contractRespond(t, sender, proton.OidbActionsMediaOidbAiVoiceListRespSchema, wire.Message{"content": []wire.Message{{
		"category": "cute", "voices": []wire.Message{{"voiceId": "v1", "voiceDisplayName": "V1", "voiceExampleUrl": "http://x"}},
	}}})
	got := invokeContract(t, FetchAiVoiceList, NewContext(sender), FetchAiVoiceListParams{GroupID: 4242, ChatType: 2})
	if len(got) != 1 || got[0].Category != "cute" || len(got[0].Voices) != 1 || got[0].Voices[0].VoiceID != "v1" || got[0].Voices[0].VoiceDisplayName != "V1" || got[0].Voices[0].VoiceExampleURL != "http://x" || got[0].Raw == nil || got[0].Voices[0].Raw == nil {
		t.Errorf("categories = %#v", got)
	}
	checkContractCall(t, sender, proton.OidbActionsMediaOidbAiVoiceListReqSchema, "OidbSvcTrpcTcp.0x929d_0", 0x929d, 0, false, wire.Message{"groupUin": uint32(4242), "chatType": uint32(2)})
}

func TestFetchAiVoiceRealServiceMediaNodeAndPolling(t *testing.T) {
	t.Run("first media index", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsMediaOidbAiVoiceRespSchema, wire.Message{
			"field2": uint32(319), "field3": uint32(20),
			"msgInfo": wire.Message{"msgInfoBody": []wire.Message{{"index": wire.Message{"fileUuid": "uuid", "subType": uint32(1)}}}},
		})
		got := invokeContract(t, FetchAiVoice, NewContext(sender), FetchAiVoiceParams{GroupID: 100, VoiceID: "v", Text: "hi", ChatType: 1, SessionID: 0xcafebabe})
		if String(got, "fileUuid") != "uuid" || Uint32(got, "subType") != 1 {
			t.Errorf("media node = %#v", got)
		}
		checkContractCall(t, sender, proton.OidbActionsMediaOidbAiVoiceReqSchema, "OidbSvcTrpcTcp.0x929b_0", 0x929b, 0, false, wire.Message{
			"groupUin": uint32(100), "voiceId": "v", "text": "hi", "chatType": uint32(1), "session": wire.Message{"sessionId": uint32(0xcafebabe)},
		})
	})

	t.Run("empty polling response", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsMediaOidbAiVoiceRespSchema, wire.Message{"msgInfo": wire.Message{}})
		got := invokeContract(t, FetchAiVoice, NewContext(sender), FetchAiVoiceParams{GroupID: 1, VoiceID: "v", Text: "t", ChatType: 1, SessionID: 1})
		if got != nil {
			t.Errorf("media node = %#v, want nil", got)
		}
	})
}

func TestGroupTodoRealServiceActionsAndValidation(t *testing.T) {
	for _, test := range []struct {
		action GroupTodoAction
		sub    int32
	}{{GroupTodoSet, 1}, {GroupTodoComplete, 2}, {GroupTodoCancel, 3}} {
		t.Run(string(test.action), func(t *testing.T) {
			sender := successfulSender()
			invokeContract(t, GroupTodo, NewContext(sender), GroupTodoParams{GroupID: 12345, MsgSeq: 9876543210, Action: test.action})
			checkContractCall(t, sender, proton.OidbActionsBaseOidbGroupTodoSchema, OidbWireName(0xf90, test.sub), 0xf90, test.sub, false, wire.Message{
				"groupUin": uint32(12345), "msgSeq": uint64(9876543210),
			})
		})
	}

	sender := successfulSender()
	_, err := GroupTodo.Invoke(context.Background(), NewContext(sender), GroupTodoParams{GroupID: 1, MsgSeq: 1, Action: "invalid"})
	checkContractError(t, err, "unknown group todo action")
	if len(sender.calls) != 0 {
		t.Fatal("invalid group todo action sent a packet")
	}
}

const activeTodoResponseHex = "08f4a802100018002291010a8e01080f10021a06353633315f3040d09ba8bb06" +
	"a2016a0a3f0a1d68747470733a2f2f6578616d706c652e746573742f746f646f" +
	"2e706e67120ce7bea4e5be85e58a9eefbd9c1a0ce6b58be8af95e5be85e58a9e" +
	"28023003121b08031a177b22736571223a353633312c2272616e646f6d223a307d" +
	"18c0ffa7bb0620c1ffa7bb06c802a29c01d002c801e80201f002012a006000"

func TestGetGroupTodoListRealServiceCapturedFixtureAndRequest(t *testing.T) {
	payload, err := hex.DecodeString(activeTodoResponseHex)
	if err != nil {
		t.Fatal(err)
	}
	sender := successfulSender()
	sender.result.ResponseData = payload
	got := invokeContract(t, GetGroupTodoList, NewContext(sender), GetGroupTodoListParams{GroupID: 941657197})
	want := []GroupTodoListItem{{SourceID: "5631_0", Sequence: 5631, Random: 0, Text: "测试待办", CreatedAt: 1735000000, UpdatedAt: 1735000001}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("todos = %#v, want %#v", got, want)
	}
	checkContractCall(t, sender, proton.OidbActionsBaseOidbQueryGroupTopBannersReqSchema, "OidbSvcTrpcTcp.0x9474_0", 0x9474, 0, false, wire.Message{
		"groupId": uint64(941657197), "bannerFlag": uint32(1),
	})
}

func TestGetGroupTodoListRealServiceLegacyFilteringAndIdentityErrors(t *testing.T) {
	t.Run("legacy text and disappeared tombstone", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsBaseOidbQueryGroupTopBannersRespSchema, wire.Message{"banners": []wire.Message{
			{"isDisappear": true, "msgId": []byte("bad")},
			{"msgId": []byte("88_0"), "todoBanner": wire.Message{"text": "旧版待办"}},
		}})
		got := invokeContract(t, GetGroupTodoList, NewContext(sender), GetGroupTodoListParams{GroupID: 1})
		want := []GroupTodoListItem{{SourceID: "88_0", Sequence: 88, Text: "旧版待办"}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("todos = %#v, want %#v", got, want)
		}
	})

	for _, test := range []struct {
		name string
		body wire.Message
		want string
	}{
		{"invalid source", wire.Message{"banners": []wire.Message{{"msgId": []byte("not-a-message-id")}}}, "invalid group todo message identity"},
		{"jump mismatch", wire.Message{"banners": []wire.Message{{"msgId": []byte("5631_0"), "commonBanner": wire.Message{"jumpInfo": wire.Message{"jumpParam": []byte(`{"seq":5632,"random":0}`)}}}}}, "identity mismatch"},
	} {
		t.Run(test.name, func(t *testing.T) {
			sender := successfulSender()
			contractRespond(t, sender, proton.OidbActionsBaseOidbQueryGroupTopBannersRespSchema, test.body)
			_, err := GetGroupTodoList.Invoke(context.Background(), NewContext(sender), GetGroupTodoListParams{GroupID: 1})
			checkContractError(t, err, test.want)
		})
	}

	t.Run("invalid group ID does not send", func(t *testing.T) {
		sender := successfulSender()
		_, err := GetGroupTodoList.Invoke(context.Background(), NewContext(sender), GetGroupTodoListParams{})
		checkContractError(t, err, "invalid group id")
		if len(sender.calls) != 0 {
			t.Fatal("invalid group ID sent a packet")
		}
	})
}
