package ext

import (
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func groupFileResponseSender(t *testing.T, schema *wire.Schema, body wire.Message) *fakeSender {
	t.Helper()
	response, err := EncodeOidbEnvelope(schema, OidbEnvelope{Body: body})
	if err != nil {
		t.Fatal(err)
	}
	sender := successfulSender()
	sender.result.ResponseData = response
	return sender
}

func TestGroupFileUploadResponses(t *testing.T) {
	t.Run("group", func(t *testing.T) {
		sender := groupFileResponseSender(t, proton.OidbActionsGroupFileOidbGroupFileRespSchema, wire.Message{
			"upload": wire.Message{"fileId": "fid-X", "boolFileExist": true, "retCode": int32(9)},
		})
		upload, err := UploadGroupFileRequest.Invoke(context.Background(), NewContext(sender), UploadGroupFileRequestParams{
			GroupID: 1, FileName: "f", FolderID: "/",
		})
		if err != nil {
			t.Fatal(err)
		}
		// The source service returns the upload block unchanged; its inner
		// retCode is deliberately left to the facade rather than checked here.
		if String(upload, "fileId") != "fid-X" || !Bool(upload, "boolFileExist") || Int64(upload, "retCode") != 9 {
			t.Fatalf("upload = %#v", upload)
		}
		missing := groupFileResponseSender(t, proton.OidbActionsGroupFileOidbGroupFileRespSchema, wire.Message{})
		_, err = UploadGroupFileRequest.Invoke(context.Background(), NewContext(missing), UploadGroupFileRequestParams{})
		if err == nil || !strings.Contains(err.Error(), "group file upload response missing") {
			t.Fatalf("missing response error = %v", err)
		}
	})

	t.Run("private", func(t *testing.T) {
		sender := groupFileResponseSender(t, proton.OidbActionsMediaOidbPrivateFileUploadRespSchema, wire.Message{
			"upload": wire.Message{
				"uuid": "fid-Y", "fileAddon": "hash", "boolFileExist": true,
				"uploadIpList":                  []string{"one", "two"},
				"rtpMediaPlatformUploadAddress": []wire.Message{{"outIP": int32(127), "outPort": int32(8080)}},
			},
		})
		upload, err := UploadPrivateFileRequest.Invoke(context.Background(), NewContext(sender), UploadPrivateFileRequestParams{})
		if err != nil {
			t.Fatal(err)
		}
		if String(upload, "uuid") != "fid-Y" || String(upload, "fileAddon") != "hash" || !Bool(upload, "boolFileExist") {
			t.Fatalf("upload = %#v", upload)
		}
		if got := Strings(upload, "uploadIpList"); !reflect.DeepEqual(got, []string{"one", "two"}) {
			t.Fatalf("upload IP list = %#v", got)
		}
		addresses := Messages(upload, "rtpMediaPlatformUploadAddress")
		if len(addresses) != 1 || Int64(addresses[0], "outIP") != 127 || Int64(addresses[0], "outPort") != 8080 {
			t.Fatalf("media platform addresses = %#v", addresses)
		}
		missing := groupFileResponseSender(t, proton.OidbActionsMediaOidbPrivateFileUploadRespSchema, wire.Message{})
		_, err = UploadPrivateFileRequest.Invoke(context.Background(), NewContext(missing), UploadPrivateFileRequestParams{})
		if err == nil || !strings.Contains(err.Error(), "private file upload response missing") {
			t.Fatalf("missing response error = %v", err)
		}
	})
}

func TestGroupFileDownloadUrlsAndErrors(t *testing.T) {
	params := GetGroupFileUrlParams{GroupID: 1, FileID: "fid-xyz", BusID: 102}
	sender := groupFileResponseSender(t, proton.OidbActionsGroupFileOidbGroupFileRespSchema, wire.Message{
		"download": wire.Message{"downloadDns": "cdn", "downloadUrl": []byte{0x01, 0xab}},
	})
	url, err := GetGroupFileUrl.Invoke(context.Background(), NewContext(sender), params)
	if err != nil || url != "https://cdn/ftn_handler/01AB/?fname=fid-xyz" {
		t.Fatalf("url = %q, err = %v", url, err)
	}

	fallback := groupFileResponseSender(t, proton.OidbActionsGroupFileOidbGroupFileRespSchema, wire.Message{
		"download": wire.Message{"downloadIp": "1.2.3.4", "downloadUrl": []byte{0xab}},
	})
	url, err = GetGroupFileUrl.Invoke(context.Background(), NewContext(fallback), params)
	if err != nil || url != "https://1.2.3.4/ftn_handler/AB/?fname=fid-xyz" {
		t.Fatalf("fallback url = %q, err = %v", url, err)
	}

	denied := groupFileResponseSender(t, proton.OidbActionsGroupFileOidbGroupFileRespSchema, wire.Message{
		"download": wire.Message{
			"retCode": uint32(1), "retMsg": "denied", "clientWording": "wording",
			"downloadDns": "cdn", "downloadUrl": []byte{1},
		},
	})
	_, err = GetGroupFileUrl.Invoke(context.Background(), NewContext(denied), params)
	if err == nil || err.Error() != "group file url failed: code=1 msg=wording" {
		t.Fatalf("return-code error = %v", err)
	}

	missing := groupFileResponseSender(t, proton.OidbActionsGroupFileOidbGroupFileRespSchema, wire.Message{})
	_, err = GetGroupFileUrl.Invoke(context.Background(), NewContext(missing), params)
	if err == nil || !strings.Contains(err.Error(), "group file url response missing") {
		t.Fatalf("missing response error = %v", err)
	}
}

func TestPrivateFileUrlResponseAndDefaultTimeout(t *testing.T) {
	sender := groupFileResponseSender(t, proton.OidbActionsMediaOidbPrivateFileDownloadRespSchema, wire.Message{
		"body": wire.Message{"result": wire.Message{"server": "srv", "port": uint32(8080), "url": "/path"}},
	})
	url, err := GetPrivateFileUrl.Invoke(context.Background(), NewContext(sender), GetPrivateFileUrlParams{
		SelfUID: "s", FileID: "f", FileHash: "h",
	})
	if err != nil || url != "http://srv:8080/path&isthumb=0" {
		t.Fatalf("url = %q, err = %v", url, err)
	}
	if len(sender.calls) != 1 || !reflect.DeepEqual(sender.calls[0].timeout, []time.Duration{5 * time.Second}) {
		t.Fatalf("timeout = %v", sender.calls[0].timeout)
	}

	custom := groupFileResponseSender(t, proton.OidbActionsMediaOidbPrivateFileDownloadRespSchema, wire.Message{
		"body": wire.Message{"result": wire.Message{"server": "srv", "port": uint32(80), "url": "/u"}},
	})
	_, err = GetPrivateFileUrl.Invoke(context.Background(), NewContext(custom), GetPrivateFileUrlParams{}, 2*time.Second)
	if err != nil || !reflect.DeepEqual(custom.calls[0].timeout, []time.Duration{2 * time.Second}) {
		t.Fatalf("custom timeout = %v, err = %v", custom.calls[0].timeout, err)
	}

	invalid := groupFileResponseSender(t, proton.OidbActionsMediaOidbPrivateFileDownloadRespSchema, wire.Message{
		"body": wire.Message{"result": wire.Message{"server": "srv", "port": uint32(0), "url": "/path"}},
	})
	_, err = GetPrivateFileUrl.Invoke(context.Background(), NewContext(invalid), GetPrivateFileUrlParams{})
	if err == nil || !strings.Contains(err.Error(), "private file url response invalid") {
		t.Fatalf("invalid response error = %v", err)
	}
	missing := groupFileResponseSender(t, proton.OidbActionsMediaOidbPrivateFileDownloadRespSchema, wire.Message{"body": wire.Message{}})
	_, err = GetPrivateFileUrl.Invoke(context.Background(), NewContext(missing), GetPrivateFileUrlParams{})
	if err == nil || !strings.Contains(err.Error(), "private file url response invalid") {
		t.Fatalf("missing result error = %v", err)
	}
}

func TestNtv2DownloadResponseAndNormalization(t *testing.T) {
	sender := groupFileResponseSender(t, proton.OidbActionsMediaNTV2RichMediaRespSchema, wire.Message{
		"respHead": wire.Message{"retCode": uint32(0)},
		"download": wire.Message{
			"info": wire.Message{"domain": "cdn.qq", "urlPath": "/x"}, "rKeyParam": "?r=1",
		},
	})
	url, err := GetGroupPttUrl.Invoke(context.Background(), NewContext(sender), GetGroupPttUrlParams{
		GroupID: 1, Node: NtMediaIndex{FileUUID: "uuid"},
	})
	if err != nil || url != "https://cdn.qq/x?r=1" {
		t.Fatalf("url = %q, err = %v", url, err)
	}

	denied := groupFileResponseSender(t, proton.OidbActionsMediaNTV2RichMediaRespSchema, wire.Message{
		"respHead": wire.Message{"retCode": uint32(99), "message": "gone"},
		"download": wire.Message{"info": wire.Message{"domain": "d", "urlPath": "/p"}},
	})
	_, err = GetGroupVideoUrl.Invoke(context.Background(), NewContext(denied), GetGroupVideoUrlParams{
		GroupID: 1, Node: NtMediaIndex{FileUUID: "uuid"},
	})
	if err == nil || err.Error() != "ntv2 download failed: code=99 msg=gone" {
		t.Fatalf("return-code error = %v", err)
	}

	invalid := groupFileResponseSender(t, proton.OidbActionsMediaNTV2RichMediaRespSchema, wire.Message{})
	_, err = GetPrivatePttUrl.Invoke(context.Background(), NewContext(invalid), GetPrivatePttUrlParams{
		SelfUID: "self", Node: NtMediaIndex{FileUUID: "uuid"},
	})
	if err == nil || !strings.Contains(err.Error(), "ntv2 download response invalid") {
		t.Fatalf("invalid response error = %v", err)
	}

	missingUUID := successfulSender()
	_, err = GetPrivateVideoUrl.Invoke(context.Background(), NewContext(missingUUID), GetPrivateVideoUrlParams{})
	if err == nil || !strings.Contains(err.Error(), "media node fileUuid is required") || len(missingUUID.calls) != 0 {
		t.Fatalf("missing UUID error = %v, sends = %d", err, len(missingUUID.calls))
	}

	node, err := NormalizeMediaNode(NtMediaIndex{
		Info: &NtMediaInfo{
			FileSize: 100, FileHash: "md5", FileSHA1: "sha1", FileName: "movie",
			Type:  &NtMediaType{Type: 2, PicFormat: 3, VideoFormat: 4, VoiceFormat: 5},
			Width: 640, Height: 480, Time: 12, Original: 1,
		},
		FileUUID: "uuid", StoreID: 6, UploadTime: 7, TTL: 8, SubType: 9,
	})
	if err != nil {
		t.Fatal(err)
	}
	info := Message(node, "info")
	format := Message(info, "type")
	if Uint32(info, "fileSize") != 100 || String(info, "fileHash") != "md5" || String(info, "fileSha1") != "sha1" || String(info, "fileName") != "movie" ||
		Uint32(info, "width") != 640 || Uint32(info, "height") != 480 || Uint32(info, "time") != 12 || Uint32(info, "original") != 1 ||
		Uint32(format, "type") != 2 || Uint32(format, "picFormat") != 3 || Uint32(format, "videoFormat") != 4 || Uint32(format, "voiceFormat") != 5 ||
		String(node, "fileUuid") != "uuid" || Uint32(node, "storeId") != 6 || Uint32(node, "uploadTime") != 7 || Uint32(node, "ttl") != 8 || Uint32(node, "subType") != 9 {
		t.Fatalf("normalized node = %#v", node)
	}
}

func TestListGroupFilesPageResponseAndPagination(t *testing.T) {
	folder := concatOracle(
		oracleString(1, "d1"), oracleString(3, "dir"), oracleVarint(4, 100), oracleVarint(5, 200),
		oracleVarint(6, 123), oracleString(7, "creator"), oracleVarint(8, 2),
		oracleVarint(9, 5000000001), oracleString(10, "uploader"),
	)
	item := concatOracle(oracleVarint(1, 2), oracleMessage(2, folder))
	list := concatOracle(oracleVarint(4, 1), oracleMessage(5, item))
	sender := successfulSender()
	sender.result.ResponseData = oracleMessage(4, oracleMessage(2, list))
	page, err := ListGroupFilesPage.Invoke(context.Background(), NewContext(sender), ListGroupFilesPageParams{
		GroupID: 1, TargetDirectory: "/", PageSize: 10,
	})
	if err != nil || page == nil || !page.IsEnd || len(page.Items) != 1 {
		t.Fatalf("page = %#v, err = %v", page, err)
	}
	folderInfo := Message(page.Items[0], "folderInfo")
	if Uint32(folderInfo, "modifiedTime") != 200 || Uint64(folderInfo, "modifierUin") != 5000000001 || String(folderInfo, "modifierName") != "uploader" {
		t.Fatalf("folder info = %#v", folderInfo)
	}

	empty := groupFileResponseSender(t, proton.OidbActionsGroupFileOidbGroupFileViewRespSchema, wire.Message{"list": wire.Message{}})
	page, err = ListGroupFilesPage.Invoke(context.Background(), NewContext(empty), ListGroupFilesPageParams{})
	if err != nil || page == nil || page.IsEnd || page.Items == nil || len(page.Items) != 0 {
		t.Fatalf("empty page = %#v, err = %v", page, err)
	}

	missing := groupFileResponseSender(t, proton.OidbActionsGroupFileOidbGroupFileViewRespSchema, wire.Message{})
	page, err = ListGroupFilesPage.Invoke(context.Background(), NewContext(missing), ListGroupFilesPageParams{})
	if err != nil || page != nil {
		t.Fatalf("elided list page = %#v, err = %v", page, err)
	}

	denied := groupFileResponseSender(t, proton.OidbActionsGroupFileOidbGroupFileViewRespSchema, wire.Message{
		"list": wire.Message{"retCode": uint32(2), "retMsg": "busy", "isEnd": true},
	})
	_, err = ListGroupFilesPage.Invoke(context.Background(), NewContext(denied), ListGroupFilesPageParams{})
	if err == nil || err.Error() != "group file list failed: code=2 msg=busy" {
		t.Fatalf("return-code error = %v", err)
	}
}

func TestGroupFileMutationResponses(t *testing.T) {
	tests := []struct {
		name      string
		operation string
		schema    *wire.Schema
		slot      string
		retField  string
		bodyTag   int
		invoke    func(*fakeSender) error
	}{
		{
			name: "delete file", operation: "group file delete", schema: proton.OidbActionsGroupFileOidbGroupFileRespSchema,
			slot: "delete", retField: "retCode", bodyTag: 4,
			invoke: func(sender *fakeSender) error {
				_, err := DeleteGroupFile.Invoke(context.Background(), NewContext(sender), DeleteGroupFileParams{GroupID: 1, FileID: "f"})
				return err
			},
		},
		{
			name: "rename file", operation: "group file rename", schema: proton.OidbActionsGroupFileOidbGroupFileRespSchema,
			slot: "rename", retField: "retCode", bodyTag: 5,
			invoke: func(sender *fakeSender) error {
				_, err := RenameGroupFile.Invoke(context.Background(), NewContext(sender), RenameGroupFileParams{})
				return err
			},
		},
		{
			name: "move file", operation: "group file move", schema: proton.OidbActionsGroupFileOidbGroupFileRespSchema,
			slot: "move", retField: "retCode", bodyTag: 6,
			invoke: func(sender *fakeSender) error {
				_, err := MoveGroupFile.Invoke(context.Background(), NewContext(sender), MoveGroupFileParams{})
				return err
			},
		},
		{
			name: "delete folder", operation: "group folder delete", schema: proton.OidbActionsGroupFileOidbGroupFileFolderRespSchema,
			slot: "delete", retField: "retcode", bodyTag: 2,
			invoke: func(sender *fakeSender) error {
				_, err := DeleteGroupFolder.Invoke(context.Background(), NewContext(sender), DeleteGroupFolderParams{})
				return err
			},
		},
		{
			name: "rename folder", operation: "group folder rename", schema: proton.OidbActionsGroupFileOidbGroupFileFolderRespSchema,
			slot: "rename", retField: "retcode", bodyTag: 3,
			invoke: func(sender *fakeSender) error {
				_, err := RenameGroupFolder.Invoke(context.Background(), NewContext(sender), RenameGroupFolderParams{})
				return err
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			success := groupFileResponseSender(t, test.schema, wire.Message{test.slot: wire.Message{test.retField: uint32(0)}})
			if err := test.invoke(success); err != nil {
				t.Fatal(err)
			}

			missing := groupFileResponseSender(t, test.schema, wire.Message{})
			if err := test.invoke(missing); err == nil || err.Error() != test.operation+" response missing" {
				t.Fatalf("missing response error = %v", err)
			}

			denied := groupFileResponseSender(t, test.schema, wire.Message{test.slot: wire.Message{
				test.retField: uint32(7), "retMsg": "denied", "clientWording": "wording",
			}})
			if err := test.invoke(denied); err == nil || err.Error() != test.operation+" failed: code=7 msg=wording" {
				t.Fatalf("return-code error = %v", err)
			}

			// Independent envelope/body tags prevent accidentally validating a
			// response against the wrong mutation slot.
			raw := successfulSender()
			raw.result.ResponseData = oracleMessage(4, oracleMessage(test.bodyTag, nil))
			if err := test.invoke(raw); err != nil {
				t.Fatalf("raw success response: %v", err)
			}
		})
	}
}

func TestCreateGroupFolderResponse(t *testing.T) {
	sender := groupFileResponseSender(t, proton.OidbActionsGroupFileOidbGroupFileFolderRespSchema, wire.Message{
		"create": wire.Message{"folderInfo": wire.Message{
			"folderId": "/0f1e2d", "folderPath": "/docs", "folderName": "docs",
			"createTime": uint32(100), "modifyTime": uint32(200), "createUin": uint32(111), "modifyUin": uint32(222),
		}},
	})
	folder, err := CreateGroupFolder.Invoke(context.Background(), NewContext(sender), CreateGroupFolderParams{
		GroupID: 1, ParentID: "/", FolderName: "docs",
	})
	want := CreateGroupFolderResult{
		FolderID: "/0f1e2d", FolderName: "docs", FolderPath: "/docs",
		CreateTime: 100, ModifyTime: 200, CreateUIN: 111, ModifyUIN: 222,
	}
	if err != nil || folder != want {
		t.Fatalf("folder = %#v, err = %v", folder, err)
	}

	defaults := groupFileResponseSender(t, proton.OidbActionsGroupFileOidbGroupFileFolderRespSchema, wire.Message{"create": wire.Message{}})
	folder, err = CreateGroupFolder.Invoke(context.Background(), NewContext(defaults), CreateGroupFolderParams{})
	if err != nil || folder != (CreateGroupFolderResult{}) {
		t.Fatalf("default folder = %#v, err = %v", folder, err)
	}

	denied := groupFileResponseSender(t, proton.OidbActionsGroupFileOidbGroupFileFolderRespSchema, wire.Message{
		"create": wire.Message{"retcode": uint32(7), "retMsg": "denied"},
	})
	_, err = CreateGroupFolder.Invoke(context.Background(), NewContext(denied), CreateGroupFolderParams{})
	if err == nil || err.Error() != "group folder create failed: code=7 msg=denied" {
		t.Fatalf("return-code error = %v", err)
	}
	missing := groupFileResponseSender(t, proton.OidbActionsGroupFileOidbGroupFileFolderRespSchema, wire.Message{})
	_, err = CreateGroupFolder.Invoke(context.Background(), NewContext(missing), CreateGroupFolderParams{})
	if err == nil || err.Error() != "group folder create response missing" {
		t.Fatalf("missing response error = %v", err)
	}
}

func TestTransAndPublishGroupFileResponses(t *testing.T) {
	sender := groupFileResponseSender(t, proton.OidbActionsGroupFileOidbGroupSendFileRespSchema, wire.Message{
		"transFile": wire.Message{"saveBusId": uint32(102), "saveFilePath": "/abc"},
	})
	result, err := TransGroupFile.Invoke(context.Background(), NewContext(sender), TransGroupFileParams{GroupID: 12345, FileID: "fid"})
	if err != nil || result != (TransGroupFileResult{SaveBusID: 102, SaveFilePath: "/abc"}) {
		t.Fatalf("transfer = %#v, err = %v", result, err)
	}
	missing := groupFileResponseSender(t, proton.OidbActionsGroupFileOidbGroupSendFileRespSchema, wire.Message{})
	_, err = TransGroupFile.Invoke(context.Background(), NewContext(missing), TransGroupFileParams{})
	if err == nil || err.Error() != "group file transfer response missing" {
		t.Fatalf("missing response error = %v", err)
	}
	denied := groupFileResponseSender(t, proton.OidbActionsGroupFileOidbGroupSendFileRespSchema, wire.Message{
		"transFile": wire.Message{"retCode": int32(7), "retMsg": "denied"},
	})
	_, err = TransGroupFile.Invoke(context.Background(), NewContext(denied), TransGroupFileParams{})
	if err == nil || err.Error() != "group file transfer failed: code=7 msg=denied" {
		t.Fatalf("return-code error = %v", err)
	}

	ack := successfulSender()
	if _, err = PublishGroupFile.Invoke(context.Background(), NewContext(ack), PublishGroupFileParams{GroupID: 1, FileID: "f"}); err != nil {
		t.Fatalf("empty publish acknowledgment: %v", err)
	}
}

func TestGroupFileCountAndSpaceResponses(t *testing.T) {
	countSender := groupFileResponseSender(t, proton.OidbActionsGroupFileOidbGroupFileCountViewRespSchema, wire.Message{
		"count": wire.Message{"fileCount": uint32(42), "maxCount": uint32(1000)},
	})
	count, err := GetGroupFileCount.Invoke(context.Background(), NewContext(countSender), GetGroupFileCountParams{GroupID: 1})
	if err != nil || count != (GroupFileCount{FileCount: 42, MaxCount: 1000}) {
		t.Fatalf("count = %#v, err = %v", count, err)
	}
	defaultCount := groupFileResponseSender(t, proton.OidbActionsGroupFileOidbGroupFileCountViewRespSchema, wire.Message{"count": wire.Message{}})
	count, err = GetGroupFileCount.Invoke(context.Background(), NewContext(defaultCount), GetGroupFileCountParams{})
	if err != nil || count != (GroupFileCount{MaxCount: 10000}) {
		t.Fatalf("default count = %#v, err = %v", count, err)
	}

	spaceSender := groupFileResponseSender(t, proton.OidbActionsGroupFileOidbGroupFileCountViewRespSchema, wire.Message{
		"space": wire.Message{"usedSpace": uint64(20103729), "totalSpace": uint64(10737418240)},
	})
	space, err := GetGroupFileSpace.Invoke(context.Background(), NewContext(spaceSender), GetGroupFileSpaceParams{GroupID: 1})
	if err != nil || space != (GroupFileSpace{UsedSpace: 20103729, TotalSpace: 10737418240}) {
		t.Fatalf("space = %#v, err = %v", space, err)
	}
	defaultSpace := groupFileResponseSender(t, proton.OidbActionsGroupFileOidbGroupFileCountViewRespSchema, wire.Message{})
	space, err = GetGroupFileSpace.Invoke(context.Background(), NewContext(defaultSpace), GetGroupFileSpaceParams{})
	if err != nil || space != (GroupFileSpace{}) {
		t.Fatalf("default space = %#v, err = %v", space, err)
	}
}

func TestFinalizeOfflineFileResponse(t *testing.T) {
	sender := groupFileResponseSender(t, proton.OidbActionsMediaOidbOfflineFileFinalizeRespSchema, wire.Message{
		"body": wire.Message{"metadata": wire.Message{
			"field3": uint32(5), "field100": []byte{9, 9}, "field101": []byte{8},
			"field110": uint32(7), "timestamp1": uint32(42),
		}},
	})
	metadata, err := FinalizeOfflineFile.Invoke(context.Background(), NewContext(sender), FinalizeOfflineFileParams{
		SenderUID: "su", ReceiverUID: "ru", FileUUID: "uuid", FileHash: "hh",
	})
	if err != nil {
		t.Fatal(err)
	}
	if Uint32(metadata, "field3") != 5 || Uint32(metadata, "field110") != 7 || Uint32(metadata, "timestamp1") != 42 ||
		!bytes.Equal(Bytes(metadata, "field100"), []byte{9, 9}) || !bytes.Equal(Bytes(metadata, "field101"), []byte{8}) {
		t.Fatalf("metadata = %#v", metadata)
	}
	missing := groupFileResponseSender(t, proton.OidbActionsMediaOidbOfflineFileFinalizeRespSchema, wire.Message{})
	metadata, err = FinalizeOfflineFile.Invoke(context.Background(), NewContext(missing), FinalizeOfflineFileParams{})
	if err != nil || metadata == nil || len(metadata) != 0 {
		t.Fatalf("default metadata = %#v, err = %v", metadata, err)
	}
}
