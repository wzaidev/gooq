package systemservice

import (
	"context"
	"reflect"
	"testing"

	"github.com/wzaidev/gooq/protocol/service"
)

func TestFetchPSKeyGoldenWire(t *testing.T) {
	sender, dispatcher := dispatcherWithGoldenResponse(t, `
		08aa2022270a150a0c717a6f6e652e71712e636f6d1205712d6b65790a0e0a05612e636f6d1205612d6b6579
	`)
	keys, err := service.Call(context.Background(), dispatcher, FetchPSKey, []string{"qzone.qq.com", "a.com"})
	if err != nil {
		t.Fatal(err)
	}
	assertGoldenPacket(t, sender.request, "OidbSvcTrpcTcp.0x102a_0", 32, `
		08aa2022150a0c717a6f6e652e71712e636f6d0a05612e636f6d
	`)
	want := map[string]string{"qzone.qq.com": "q-key", "a.com": "a-key"}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("PS keys = %#v, want %#v", keys, want)
	}
}
