package systemservice

import (
	"context"
	"testing"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/protocol/service"
)

func TestFetchClientKeyGoldenWire(t *testing.T) {
	sender, dispatcher := dispatcherWithGoldenResponse(t, `08aa201001220c1a0670632d6b65792080a305`)
	key, err := service.CallNoInput(context.Background(), dispatcher, FetchClientKey)
	if err != nil {
		t.Fatal(err)
	}
	assertGoldenPacket(t, sender.request, "OidbSvcTrpcTcp.0x102a_1", 32, `08aa2010012200`)
	if key != "pc-key" {
		t.Fatalf("client key = %q", key)
	}
}

func TestAndroidFetchClientKeyGoldenWire(t *testing.T) {
	sender, dispatcher := dispatcherWithGoldenResponse(t, `08a213100c22065204000fa0ff`)
	svc := AndroidFetchClientKey(common.AppInfo{AppID: 1600001615, SubAppID: 537313942}, []byte{0, 1, 0xab, 0xff})
	key, err := service.CallNoInput(context.Background(), dispatcher, svc)
	if err != nil {
		t.Fatal(err)
	}
	assertGoldenPacket(t, sender.request, "OidbSvcTrpcTcp.0x9a2_12", 32, `
		08a213100c221a10cfacf8fa051a002000420830303031616266666096859b80026001
	`)
	if key != "000fa0ff" {
		t.Fatalf("Android client key = %q", key)
	}
}

func TestAndroidFetchClientKeyEncodesEveryDefault(t *testing.T) {
	body, err := AndroidFetchClientKey(common.AppInfo{}, nil).Build(service.NoInput{})
	if err != nil {
		t.Fatal(err)
	}
	want := goldenBytes(t, `08a213100c220a10001a002000420060006001`)
	if string(body) != string(want) {
		t.Fatalf("default Android request = %x, want %x", body, want)
	}
}
