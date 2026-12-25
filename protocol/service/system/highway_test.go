package systemservice

import (
	"context"
	"reflect"
	"testing"

	"github.com/wzaidev/gooq/protocol/service"
)

func TestFetchHighwayInfoGoldenWire(t *testing.T) {
	sender, dispatcher := dispatcherWithGoldenResponse(t, `
		8a50340a03010203120209091a1a0801120a150102030418903f2001120a150100007f18bb032002
		1a0d08051209150506070818502003
	`)
	info, err := service.CallNoInput(context.Background(), dispatcher, FetchHighwayInfo(123456789, []byte{0xaa, 0xbb}))
	if err != nil {
		t.Fatal(err)
	}
	assertGoldenPacket(t, sender.request, CommandFetchHighwayInfo, 32, `
		8a502208959aef3a181020012a02aabb30033a0401050a154002480950087a05312e302e31
	`)
	want := FetchHighwayInfoResult{
		SigSession: []byte{1, 2, 3},
		Servers: map[int32][]HighwayServer{
			1: {{IP: "1.2.3.4", Port: 8080}, {IP: "1.0.0.127", Port: 443}},
			5: {{IP: "5.6.7.8", Port: 80}},
		},
	}
	if !reflect.DeepEqual(info, want) {
		t.Fatalf("Highway info = %#v, want %#v", info, want)
	}
}

func TestFetchHighwayInfoExplicitEmptyA2GoldenWire(t *testing.T) {
	sender, dispatcher := dispatcherWithGoldenResponse(t, ``)
	if _, err := service.CallNoInput(context.Background(), dispatcher, FetchHighwayInfo(123456789, []byte{})); err != nil {
		t.Fatal(err)
	}
	assertGoldenPacket(t, sender.request, CommandFetchHighwayInfo, 32, `
		8a502008959aef3a181020012a0030033a0401050a154002480950087a05312e302e31
	`)
}

func TestFetchHighwayInfoMalformedResponse(t *testing.T) {
	sender, dispatcher := dispatcherWithGoldenResponse(t, ``)
	sender.response.Response = []byte{0x8a, 0x50, 0x02, 0x0a}
	if _, err := service.CallNoInput(context.Background(), dispatcher, FetchHighwayInfo(1, nil)); err == nil {
		t.Fatal("malformed Highway response unexpectedly succeeded")
	}
}
