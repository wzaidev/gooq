package client

import (
	"context"
	"testing"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/logging"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

func TestCreateLogger(t *testing.T) {
	client, err := NewPC(context.Background(), common.AppInfoLinux, nil, nil, PCOptions{AllowUnsignedCompatibility: true,
		MinLogLevel: logging.Warn,
		LogHandler: logging.HandlerFunc(func(level logging.Level, tag, message string, throwable error) {
			if level != logging.Warn || tag != "custom" || message != "visible" {
				t.Errorf("log = %v %q %q %v", level, tag, message, throwable)
			}
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	logger := client.CreateLogger("custom")
	logger.D(func() string { return "hidden" })
	logger.W(func() string { return "visible" })
}

func TestCreateLoggerDefaultInfoAndExplicitVerbose(t *testing.T) {
	var levels []logging.Level
	handler := logging.HandlerFunc(func(level logging.Level, _, _ string, _ error) {
		levels = append(levels, level)
	})
	client, err := NewPC(context.Background(), common.AppInfoLinux, nil, nil, PCOptions{AllowUnsignedCompatibility: true, LogHandler: handler})
	if err != nil {
		t.Fatal(err)
	}
	logger := client.CreateLogger("default")
	logger.V(func() string { return "hidden" })
	logger.I(func() string { return "visible" })

	verboseClient, err := NewPC(context.Background(), common.AppInfoLinux, nil, nil, PCOptions{AllowUnsignedCompatibility: true,
		MinLogLevel: logging.Verbose, MinLogLevelSet: true, LogHandler: handler,
	})
	if err != nil {
		t.Fatal(err)
	}
	verboseClient.CreateLogger("verbose").V(func() string { return "verbose" })
	if len(levels) != 2 || levels[0] != logging.Info || levels[1] != logging.Verbose {
		t.Fatalf("log levels = %#v, want [INFO VERBOSE]", levels)
	}
}

func TestPinsProfileAndCustomFaceOperations(t *testing.T) {
	pinsBody, err := wire.Marshal(acidifyschemas.OidbFetchPinsRespSchema, wire.Message{
		"friends": []wire.Message{{"uid": "friend"}}, "groups": []wire.Message{{"uin": int64(20002)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	userBody, err := wire.Marshal(acidifyschemas.OidbFetchUserInfoRespSchema, wire.Message{
		"body": wire.Message{"uin": int64(10001), "properties": wire.Message{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	faceBody, err := wire.Marshal(acidifyschemas.MiscFaceRoamResponseSchema, wire.Message{
		"retCode": int32(0), "userInfo": wire.Message{"bid": "bid", "fileName": []string{"a.png"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	sender := &contactSender{responses: []system.SsoResponse{
		oidbResponse(t, 0x12b3, 0, pinsBody), oidbResponse(t, 0xfe1, 2, userBody),
		oidbResponse(t, 0x112a, 2, nil), oidbResponse(t, 0x5d6, 18, nil), {Response: faceBody},
	}}
	client := newContactTestClient(t, sender)
	pins, err := client.GetPins(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(pins.FriendUins) != 1 || pins.FriendUins[0] != 10001 || len(pins.GroupUins) != 1 || pins.GroupUins[0] != 20002 {
		t.Fatalf("pins = %#v", pins)
	}
	if err := client.SetNickname(context.Background(), "NewNick"); err != nil {
		t.Fatal(err)
	}
	profileBody, err := wire.Unmarshal(acidifyschemas.OidbSetUserProfileReqSchema, oidbBody(t, sender.requests[2]))
	if err != nil {
		t.Fatal(err)
	}
	props := profileBody["stringProps"].([]wire.Message)
	if len(props) != 1 || props[0]["key"] != int32(20002) || props[0]["value"] != "NewNick" {
		t.Fatalf("profile = %#v", props)
	}
	if err := client.SetFriendPin(context.Background(), 10001, true); err != nil {
		t.Fatal(err)
	}
	pinBody, err := wire.Unmarshal(acidifyschemas.OidbSetFriendPinReqSchema, oidbBody(t, sender.requests[3]))
	if err != nil || pinBody["info"].(wire.Message)["friendUid"] != "friend" {
		t.Fatalf("pin = %#v, %v", pinBody, err)
	}
	urls, err := client.GetCustomFaceURL(context.Background())
	if err != nil || len(urls) != 1 || urls[0] != "https://p.qpic.cn/bid/90001/a.png/0" {
		t.Fatalf("custom face URLs = %v, %v", urls, err)
	}
}
