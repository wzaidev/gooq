package systemservice

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/wzaidev/gooq/protocol/service"
)

func TestFetchPinsGoldenWire(t *testing.T) {
	sender, dispatcher := dispatcherWithGoldenResponse(t, `
		08b325221c0a070a05755f6f6e650a070a05755f74776f1a0308914e1a0308924e
	`)
	pins, err := service.CallNoInput(context.Background(), dispatcher, FetchPins)
	if err != nil {
		t.Fatal(err)
	}
	assertGoldenPacket(t, sender.request, "OidbSvcTrpcTcp.0x12b3_0", 32, `08b3252200`)
	want := FetchPinsResult{FriendUids: []string{"u_one", "u_two"}, GroupUins: []int64{10001, 10002}}
	if !reflect.DeepEqual(pins, want) {
		t.Fatalf("pins = %#v, want %#v", pins, want)
	}
}

func TestSetFriendPinGoldenWire(t *testing.T) {
	clock := func() time.Time { return time.Unix(1700000000, 999) }
	svc := newSetFriendPinService(clock)
	for _, test := range []struct {
		name    string
		request SetFriendPinRequest
		body    string
	}{
		{
			name: "pin", request: SetFriendPinRequest{FriendUid: "u_friend", IsPinned: true},
			body: `08d60b1012221a12160a08755f667269656e64821909088a6a12046553f1001801`,
		},
		{
			name: "unpin", request: SetFriendPinRequest{FriendUid: "u_friend", IsPinned: false},
			body: `08d60b1012221612120a08755f667269656e64821905088a6a12001801`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			sender, dispatcher := dispatcherWithGoldenResponse(t, `08d60b1012`)
			if err := service.CallNoOutput(context.Background(), dispatcher, svc, test.request); err != nil {
				t.Fatal(err)
			}
			assertGoldenPacket(t, sender.request, service.OIDBCommand(0x5d6, 18), 32, test.body)
		})
	}
}

func TestSetGroupPinGoldenWire(t *testing.T) {
	clock := func() time.Time { return time.Unix(1700000000, 999) }
	svc := newSetGroupPinService(clock)
	for _, test := range []struct {
		name    string
		request SetGroupPinRequest
		body    string
	}{
		{
			name: "pin", request: SetGroupPinRequest{GroupUin: 10001, IsPinned: true},
			body: `08d60b10012213120f10914e82190908816a12046553f100180b`,
		},
		{
			name: "unpin", request: SetGroupPinRequest{GroupUin: 10001, IsPinned: false},
			body: `08d60b1001220f120b10914e82190508816a1200180b`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			sender, dispatcher := dispatcherWithGoldenResponse(t, `08d60b1001`)
			if err := service.CallNoOutput(context.Background(), dispatcher, svc, test.request); err != nil {
				t.Fatal(err)
			}
			assertGoldenPacket(t, sender.request, "OidbSvcTrpcTcp.0x5d6_1", 32, test.body)
		})
	}
}

func TestUnpinDoesNotReadClock(t *testing.T) {
	clock := func() time.Time {
		t.Fatal("unpin read the clock")
		return time.Time{}
	}
	if _, err := newSetFriendPinService(clock).Build(SetFriendPinRequest{}); err != nil {
		t.Fatal(err)
	}
	if _, err := newSetGroupPinService(clock).Build(SetGroupPinRequest{}); err != nil {
		t.Fatal(err)
	}
}
