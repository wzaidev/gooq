package flash

import (
	"context"
	"errors"
	"strings"
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

func TestPrepareUploadResponseModes(t *testing.T) {
	secondsPass, err := PrepareUpload.Parse(successfulOIDBPayload(t, 0x12a9, 100, nil))
	if err != nil || secondsPass != nil {
		t.Fatalf("seconds-pass = %v, %v; want nil, nil", secondsPass, err)
	}
	body := testMarshal(t, schemas.OidbActionsFlashTransferFlashPrepareUploadRespSchema, wire.Message{
		"rkeyWrap": wire.Message{"rkey": "CAES_test"},
	})
	rkey, err := PrepareUpload.Parse(successfulOIDBPayload(t, 0x12a9, 100, body))
	if err != nil || rkey == nil || *rkey != "CAES_test" {
		t.Fatalf("rkey = %v, %v", rkey, err)
	}
}

func TestFilesetEntryResponseMapping(t *testing.T) {
	body := testMarshal(t, schemas.OidbActionsFlashTransferFlashListFilesetsRespSchema, wire.Message{
		"entries": []wire.Message{{
			"filesetUuid": "set", "fileName": "name.mp4", "origName": "original.mp4",
			"fileType": uint32(7), "fileSize": uint64(1234),
			"uploadUrlWrap": wire.Message{"uploadUrl": "https://qfile.qq.com/q/code"},
			"fileIdWrap": wire.Message{
				"fileId": "id", "download": wire.Message{"field1": uint32(1), "downloadUrl": "https://example.invalid/thumb"},
			},
		}},
	})
	entries, err := ListFilesets.Parse(successfulOIDBPayload(t, 0x93d2, 1, body))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].FilesetUUID != "set" || entries[0].FileName != "name.mp4" ||
		entries[0].FileSize != 1234 || entries[0].FileID != "id" || entries[0].ShareURL == "" || entries[0].DownloadURL == "" {
		t.Fatalf("wrong entries: %#v", entries)
	}
}

func TestDownloadMetadataUsesMainFileField14(t *testing.T) {
	body := testMarshal(t, schemas.OidbActionsFlashTransferFlashGetDownloadUrlRespSchema, wire.Message{
		"entry": wire.Message{"fileInfo": []wire.Message{
			{
				"filesetUuid": "set", "fileUuid": "one", "field6": uint32(1), "fileName": "one.mp4", "fileSize": uint64(10),
				"downloadInfo": wire.Message{"fileId": "thumbnail-id", "download": wire.Message{"downloadUrl": "https://example.invalid/thumb"}},
				"mainFile":     wire.Message{"fileId": "main-one", "field3": uint32(2)},
			},
			{"filesetUuid": "set", "fileUuid": "two", "field6": uint32(2), "fileName": "two.zip", "fileSize": uint64(20)},
		}},
	})
	metas, err := GetDownloadURL.Parse(successfulOIDBPayload(t, 0x93d4, 1, body))
	if err != nil {
		t.Fatal(err)
	}
	if len(metas) != 2 || metas[0].FileID != "main-one" || metas[1].FileID != "" || metas[1].FileIndex != 2 {
		t.Fatalf("wrong metadata: %#v", metas)
	}
}

func TestGetDownloadExtractsValidatedMainURL(t *testing.T) {
	raw := append([]byte{0, 1}, "multimedia.qfile.qq.com"...)
	raw = append(raw, 0)
	raw = append(raw, "/download?appid=14901&fileid=main-file-id&fldc=fldc"...)
	raw = append(raw, 0)
	raw = append(raw, "rkey=CAES_test-key"...)
	body := testMarshal(t, schemas.OidbActionsFlashTransferFlashGetDownloadRespSchema, wire.Message{"body": raw})
	result, err := GetDownload.Parse(successfulOIDBPayload(t, 0x12a9, 200, body))
	if err != nil {
		t.Fatal(err)
	}
	want := "https://multimedia.qfile.qq.com/download?appid=14901&fileid=main-file-id&fldc=fldc&rkey=CAES_test-key"
	if result != want {
		t.Fatalf("URL = %q, want %q", result, want)
	}
	if strings.Contains(result, "thumbnail") {
		t.Fatal("thumbnail URL used as main download")
	}
}

func TestGetDownloadRejectsMalformedBody(t *testing.T) {
	body := testMarshal(t, schemas.OidbActionsFlashTransferFlashGetDownloadRespSchema, wire.Message{"body": []byte("not a URL")})
	if _, err := GetDownload.Parse(successfulOIDBPayload(t, 0x12a9, 200, body)); err == nil {
		t.Fatal("malformed nonempty sub-200 body accepted")
	}
}

func TestAckResponseStillValidatesProtobuf(t *testing.T) {
	_, err := DeleteFile.Parse(successfulOIDBPayload(t, 0x9407, 1, []byte{0x0a, 0xff}))
	if err == nil {
		t.Fatal("malformed ack body accepted")
	}
}

func TestOIDBAndSSOErrorsPropagate(t *testing.T) {
	t.Run("OIDB", func(t *testing.T) {
		sender := &fakeSender{handle: func(_ context.Context, request system.PacketRequest) (system.SsoResponse, error) {
			envelope := requestEnvelope(t, request)
			return oidbResponse(t, envelope.Command, envelope.Service, 170019002, "Service Failure", nil), nil
		}}
		err := CallDeleteFile(context.Background(), newFakeDispatcher(sender), FilesetInput{FilesetUUID: "set"})
		var oidbError *service.OidbException
		if !errors.As(err, &oidbError) || oidbError.OidbResult != 170019002 {
			t.Fatalf("error = %T %v", err, err)
		}
	})
	t.Run("SSO", func(t *testing.T) {
		sender := &fakeSender{handle: func(_ context.Context, _ system.PacketRequest) (system.SsoResponse, error) {
			return system.SsoResponse{RetCode: 403}, nil
		}}
		err := CallDeleteFile(context.Background(), newFakeDispatcher(sender), FilesetInput{FilesetUUID: "set"})
		var serviceError *service.ServiceException
		if !errors.As(err, &serviceError) || serviceError.RetCode != 403 {
			t.Fatalf("error = %T %v", err, err)
		}
	})
}
