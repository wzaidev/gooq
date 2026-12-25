package file

import (
	"reflect"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func TestUploadGroupFileResponse(t *testing.T) {
	body := mustMarshal(t, acidifyschemas.OidbOidb0x6D6RespSchema, wire.Message{
		"uploadFile": wire.Message{
			"fileExist": true, "fileId": "group-file", "fileKey": []byte{1, 2}, "checkKey": []byte{3, 4},
			"uploadIp": "10.20.30.40", "uploadPort": int32(8080),
		},
	})
	got, err := UploadGroupFile.Parse(successfulOIDBPayload(t, 0x6d6, 0, body))
	if err != nil {
		t.Fatal(err)
	}
	want := UploadGroupFileResult{FileExist: true, FileId: "group-file", FileKey: []byte{1, 2}, CheckKey: []byte{3, 4}, UploadIp: "10.20.30.40", UploadPort: 8080}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("result = %#v, want %#v", got, want)
	}
}

func TestUploadPrivateFileResponse(t *testing.T) {
	body := mustMarshal(t, acidifyschemas.OidbOidb0xE37RespSchema, wire.Message{
		"uploadBody": wire.Message{
			"boolFileExist": true, "uuid": "private-uuid", "mediaPlatformUploadKey": []byte{9, 8, 7},
			"fileIdCrc": "crc-media",
			"rtpMediaPlatformUploadAddress": []wire.Message{
				{"inIP": int32(0x04030201), "inPort": int32(8080)},
				{"inIP": int32(-1), "inPort": int32(443)},
			},
		},
	})
	got, err := UploadPrivateFile.Parse(successfulOIDBPayload(t, 0xe37, 1700, body))
	if err != nil {
		t.Fatal(err)
	}
	want := UploadPrivateFileResult{
		FileExist: true, FileId: "private-uuid", UploadKey: []byte{9, 8, 7}, FileCrcMedia: "crc-media",
		IpAndPorts: []FileUploadAddress{{Ip: "1.2.3.4", Port: 8080}, {Ip: "255.255.255.255", Port: 443}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("result = %#v, want %#v", got, want)
	}
}

func TestDownloadUrlResponses(t *testing.T) {
	groupBody := mustMarshal(t, acidifyschemas.OidbOidb0x6D6RespSchema, wire.Message{
		"downloadFile": wire.Message{"downloadDns": "download.example", "downloadUrl": []byte{0x00, 0xab, 0xff}},
	})
	groupURL, err := GetGroupFileDownloadUrl.Parse(successfulOIDBPayload(t, 0x6d6, 2, groupBody))
	if err != nil {
		t.Fatal(err)
	}
	if want := "https://download.example/ftn_handler/00abff/?fname="; groupURL != want {
		t.Fatalf("group URL = %q, want %q", groupURL, want)
	}

	privateBody := mustMarshal(t, acidifyschemas.OidbOidb0xE37RespSchema, wire.Message{
		"downloadBody": wire.Message{
			"field10": int32(77), // Acidify does not interpret this as a return code.
			"result":  wire.Message{"server": "private.example", "port": int32(80), "url": "/ftn?x=1"},
		},
	})
	privateURL, err := GetPrivateFileDownloadUrl.Parse(successfulOIDBPayload(t, 0xe37, 1200, privateBody))
	if err != nil {
		t.Fatal(err)
	}
	if want := "http://private.example:80/ftn?x=1&isthumb=0"; privateURL != want {
		t.Fatalf("private URL = %q, want %q", privateURL, want)
	}
}

func TestGetGroupFileListResponseModels(t *testing.T) {
	body := mustMarshal(t, acidifyschemas.OidbGroupFileListRespSchema, wire.Message{
		"listResp": wire.Message{
			"isEnd": true,
			"items": []wire.Message{
				{
					"type": int32(1),
					"fileInfo": wire.Message{
						"fileId": "file-id", "fileName": "report.pdf", "parentDirectory": "/docs", "fileSize": int64(123456),
						"expireTime": int64(1700000001), "modifiedTime": int64(1700000002), "uploaderUin": int64(10002),
						"uploadedTime": int64(1700000003), "downloadedTimes": int32(42),
						"fileSha1": []byte{1}, "fileMd5": []byte{2}, "uploaderName": "not exposed",
					},
				},
				{
					"type": int32(2),
					"folderInfo": wire.Message{
						"folderId": "folder-id", "parentDirectoryId": "/", "folderName": "docs",
						"createTime": int64(1700000004), "modifiedTime": int64(1700000005), "creatorUin": int64(10003),
						"totalFileCount": int32(7), "creatorName": "not exposed",
					},
				},
				{"type": int32(3), "fileInfo": wire.Message{"fileId": "ignored"}},
			},
		},
	})
	got, err := GetGroupFileList.Parse(successfulOIDBPayload(t, 0x6d8, 1, body))
	if err != nil {
		t.Fatal(err)
	}
	want := GetGroupFileListResult{
		Files: []GroupFileEntry{{
			FileId: "file-id", FileName: "report.pdf", ParentFolderId: "/docs", FileSize: 123456,
			ExpireTime: 1700000001, ModifiedTime: 1700000002, UploaderUin: 10002, UploadedTime: 1700000003, DownloadedTimes: 42,
		}},
		Folders: []GroupFolderEntry{{
			FolderId: "folder-id", ParentFolderId: "/", FolderName: "docs", CreateTime: 1700000004,
			ModifiedTime: 1700000005, CreatorUin: 10003, TotalFileCount: 7,
		}},
		IsEnd: true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("result = %#v, want %#v", got, want)
	}
}

func TestGetGroupFileListEmptyListsAreInitialized(t *testing.T) {
	got, err := GetGroupFileList.Parse(successfulOIDBPayload(t, 0x6d8, 1, nil))
	if err != nil {
		t.Fatal(err)
	}
	if got.Files == nil || got.Folders == nil || len(got.Files) != 0 || len(got.Folders) != 0 || got.IsEnd {
		t.Fatalf("empty result = %#v", got)
	}
}

func TestCreateGroupFolderResponse(t *testing.T) {
	body := mustMarshal(t, acidifyschemas.OidbOidb0x6D7RespSchema, wire.Message{
		"createFolder": wire.Message{"folderId": "new-folder-id"},
	})
	got, err := CreateGroupFolder.Parse(successfulOIDBPayload(t, 0x6d7, 0, body))
	if err != nil {
		t.Fatal(err)
	}
	if got.FolderId != "new-folder-id" {
		t.Fatalf("FolderId = %q", got.FolderId)
	}
}

func TestMutationResponses(t *testing.T) {
	tests := []struct {
		name       string
		command    int32
		subcommand int32
		body       []byte
		parse      func([]byte) error
	}{
		{
			name: "RenameGroupFile", command: 0x6d6, subcommand: 4,
			body:  mustMarshal(t, acidifyschemas.OidbOidb0x6D6RespSchema, wire.Message{"renameFile": wire.Message{}}),
			parse: func(payload []byte) error { _, err := RenameGroupFile.Parse(payload); return err },
		},
		{
			name: "MoveGroupFile", command: 0x6d6, subcommand: 5,
			body:  mustMarshal(t, acidifyschemas.OidbOidb0x6D6RespSchema, wire.Message{"moveFile": wire.Message{"parentFolderId": "ignored"}}),
			parse: func(payload []byte) error { _, err := MoveGroupFile.Parse(payload); return err },
		},
		{
			name: "DeleteGroupFile", command: 0x6d6, subcommand: 3,
			body:  mustMarshal(t, acidifyschemas.OidbOidb0x6D6RespSchema, wire.Message{"deleteFile": wire.Message{}}),
			parse: func(payload []byte) error { _, err := DeleteGroupFile.Parse(payload); return err },
		},
		{
			name: "RenameGroupFolder", command: 0x6d7, subcommand: 2,
			body:  mustMarshal(t, acidifyschemas.OidbOidb0x6D7RespSchema, wire.Message{"renameFolder": wire.Message{}}),
			parse: func(payload []byte) error { _, err := RenameGroupFolder.Parse(payload); return err },
		},
		{
			name: "DeleteGroupFolder", command: 0x6d7, subcommand: 1,
			body:  mustMarshal(t, acidifyschemas.OidbOidb0x6D7RespSchema, wire.Message{"deleteFolder": wire.Message{}}),
			parse: func(payload []byte) error { _, err := DeleteGroupFolder.Parse(payload); return err },
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.parse(successfulOIDBPayload(t, test.command, test.subcommand, test.body)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestNoOutputServicesIgnoreOnlyInnerBody(t *testing.T) {
	if _, err := PersistGroupFile.Parse(successfulOIDBPayload(t, 0x6d9, 0, []byte{0x08})); err != nil {
		t.Fatalf("PersistGroupFile parsed inner body: %v", err)
	}
	if _, err := BroadcastGroupFile.Parse(successfulOIDBPayload(t, 0x6d9, 4, []byte{0x08})); err != nil {
		t.Fatalf("BroadcastGroupFile parsed inner body: %v", err)
	}
}

func TestBroadcastPrivateFileResponse(t *testing.T) {
	body := mustMarshal(t, acidifyschemas.MessageActionPbSendMsgRespSchema, wire.Message{
		"result": int32(123), "errMsg": "server notice", "sendTime": int64(1700000000),
		"sequence": int64(999), "clientSequence": int64(-777),
	})
	got, err := BroadcastPrivateFile.Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	want := BroadcastPrivateFileResult{Result: 123, ErrMsg: "server notice", SendTime: 1700000000, Sequence: -777}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("result = %#v, want %#v", got, want)
	}
}
