package media

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func TestDownloadServiceForEveryMessageOpsAppID(t *testing.T) {
	tests := []struct {
		appID   int32
		command string
	}{
		{appID: AppIDPrivateRecord, command: CommandPrivateRecordDownload},
		{appID: AppIDGroupRecord, command: CommandGroupRecordDownload},
		{appID: AppIDPrivateImage, command: CommandPrivateImageDownload},
		{appID: AppIDGroupImage, command: CommandGroupImageDownload},
		{appID: AppIDPrivateVideo, command: CommandPrivateVideoDownload},
		{appID: AppIDGroupVideo, command: CommandGroupVideoDownload},
	}
	for _, test := range tests {
		selected, err := DownloadServiceForAppID(test.appID)
		if err != nil {
			t.Fatalf("appId %d: %v", test.appID, err)
		}
		if got := selected.Command(); got != test.command {
			t.Fatalf("appId %d selected %q, want %q", test.appID, got, test.command)
		}
	}
	_, err := DownloadServiceForAppID(9999)
	var unsupported *UnsupportedResourceTypeError
	if !errors.As(err, &unsupported) || unsupported.AppID != 9999 {
		t.Fatalf("unsupported appId error = %#v (%v)", unsupported, err)
	}
}

func TestResolveDownloadResourceIDAndDirectURL(t *testing.T) {
	fileID := wire.MustMarshal(acidifyschemas.MessageMediaFileIdSchema, wire.Message{
		"storeId": int32(123), "appId": AppIDGroupImage, "ttl": int32(456),
	})
	resourceID := strings.TrimRight(base64.URLEncoding.EncodeToString(fileID), "=")
	resolved, err := ResolveDownload(resourceID, "u_self")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.DirectURL != "" || resolved.Service != RichMediaDownload.GroupImage {
		t.Fatalf("resolved service = %#v", resolved)
	}
	if resolved.Request.SelfUID != "u_self" || resolved.Request.Node.FileUUID != resourceID ||
		resolved.Request.Node.StoreID != 123 || resolved.Request.Node.TTL != 456 || resolved.Request.Node.AppID != 0 {
		t.Fatalf("resolved request = %#v", resolved.Request)
	}
	encoded, err := resolved.Service.Build(resolved.Request)
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) == 0 {
		t.Fatal("resolved request did not build")
	}

	const direct = "https://cdn.example.test/already-a-url?x=1"
	directResult, err := ResolveDownload(direct, "ignored")
	if err != nil {
		t.Fatal(err)
	}
	if directResult.DirectURL != direct || directResult.Service != nil {
		t.Fatalf("direct resolution = %#v", directResult)
	}
}

func TestDecodeResourceIndexRejectsInvalidInput(t *testing.T) {
	if _, _, err := DecodeResourceIndex("not*base64"); err == nil {
		t.Fatal("invalid base64 unexpectedly succeeded")
	}
	truncated := base64.RawURLEncoding.EncodeToString([]byte{0x20, 0x05, 0x00})
	if _, _, err := DecodeResourceIndex(truncated); err == nil {
		t.Fatal("truncated FileId unexpectedly succeeded")
	}
}
