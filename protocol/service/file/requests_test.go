package file

import (
	"bytes"
	"encoding/hex"
	"reflect"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func mustHex(t *testing.T, value string) []byte {
	t.Helper()
	decoded, err := hex.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}

func TestOIDBRequestBodiesExactWire(t *testing.T) {
	tests := []struct {
		name       string
		command    int32
		subcommand int32
		reserved   bool
		build      func(*testing.T) []byte
		wantHex    string
	}{
		{
			name: "UploadGroupFile", command: 0x6d6, subcommand: 0, reserved: true,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, UploadGroupFile, UploadGroupFileInput{
					GroupUin: 10001, FileName: "a.txt", FileSize: 4096,
					FileMd5: []byte{1, 2, 3}, FileSha1: []byte{4, 5}, FileTriSha1: []byte{0xaa, 0xbb}, ParentFolderId: "/docs",
				}, 0x6d6, 0, true)
			},
			wantHex: "0a2f08914e1007186620062a052f646f63733205612e7478743a062f612e7478744080204a0204055202aabb5a030102031a0022002a003200",
		},
		{
			name: "UploadPrivateFile", command: 0xe37, subcommand: 1700, reserved: false,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, UploadPrivateFile, UploadPrivateFileInput{
					SenderUid: "u_sender", ReceiverUid: "u_receiver", FileName: "p.bin", FileSize: 12345,
					FileMd5: []byte{1, 2, 3}, FileSha1: []byte{4, 5}, Md510M: []byte{6, 7, 8, 9}, FileTriSha1: []byte{0xaa, 0xbb},
				}, 0xe37, 1700, false)
			},
			wantHex: "08a40d72009a013e5208755f73656e646572a2010a755f7265636569766572f001b960c20205702e62696e92030406070809e203020405b204012ff20603010203c20702aabba80603b00601c00c01fae93000",
		},
		{
			name: "GetGroupFileDownloadUrl", command: 0x6d6, subcommand: 2, reserved: true,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, GetGroupFileDownloadUrl, GetGroupFileDownloadUrlInput{GroupUin: 10001, FileId: "group-file"}, 0x6d6, 2, true)
			},
			wantHex: "0a001a1308914e10071866220a67726f75702d66696c6522002a003200",
		},
		{
			name: "GetPrivateFileDownloadUrl", command: 0xe37, subcommand: 1200, reserved: true,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, GetPrivateFileDownloadUrl, GetPrivateFileDownloadUrlInput{ReceiverUid: "u_receiver", FileUuid: "private-uuid", FileHash: "tri-sha1"}, 0xe37, 1200, true)
			},
			wantHex: "08b00910017229520a755f7265636569766572a2010c707269766174652d75756964f00102e203087472692d736861319a0100a80603b00667c00c01fae93004c0852c01",
		},
		{
			name: "GetGroupFileList", command: 0x6d8, subcommand: 1, reserved: true,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, GetGroupFileList, GetGroupFileListInput{GroupUin: 10001, TargetDirectory: "/docs", StartIndex: 200, BatchSize: 100}, 0x6d8, 1, true)
			},
			wantHex: "121608914e10071a052f646f63732864480168c801880102",
		},
		{
			name: "RenameGroupFile", command: 0x6d6, subcommand: 4, reserved: true,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, RenameGroupFile, RenameGroupFileInput{GroupUin: 10001, FileId: "group-file", ParentFolderId: "/docs", NewFileName: "renamed.txt"}, 0x6d6, 4, true)
			},
			wantHex: "0a001a0022002a2708914e10071866220a67726f75702d66696c652a052f646f6373320b72656e616d65642e7478743200",
		},
		{
			name: "MoveGroupFile", command: 0x6d6, subcommand: 5, reserved: true,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, MoveGroupFile, MoveGroupFileInput{GroupUin: 10001, FileId: "group-file", ParentFolderId: "/docs", TargetFolderId: "/archive"}, 0x6d6, 5, true)
			},
			wantHex: "0a001a0022002a00322408914e10071866220a67726f75702d66696c652a052f646f637332082f61726368697665",
		},
		{
			name: "DeleteGroupFile", command: 0x6d6, subcommand: 3, reserved: true,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, DeleteGroupFile, DeleteGroupFileInput{GroupUin: 10001, FileId: "group-file"}, 0x6d6, 3, true)
			},
			wantHex: "0a001a00221608914e1007186622012f2a0a67726f75702d66696c652a003200",
		},
		{
			name: "PersistGroupFile", command: 0x6d9, subcommand: 0, reserved: true,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, PersistGroupFile, PersistGroupFileInput{GroupUin: 10001, FileId: "group-file"}, 0x6d9, 0, true)
			},
			wantHex: "0a1108914e1866220a67726f75702d66696c65",
		},
		{
			name: "CreateGroupFolder", command: 0x6d7, subcommand: 0, reserved: true,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, CreateGroupFolder, CreateGroupFolderInput{GroupUin: 10001, FolderName: "new folder"}, 0x6d7, 0, true)
			},
			wantHex: "0a1208914e1a012f220a6e657720666f6c64657212001a00",
		},
		{
			name: "RenameGroupFolder", command: 0x6d7, subcommand: 2, reserved: true,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, RenameGroupFolder, RenameGroupFolderInput{GroupUin: 10001, FolderId: "folder-id", NewFolderName: "renamed folder"}, 0x6d7, 2, true)
			},
			wantHex: "0a0012001a1e08914e1a09666f6c6465722d6964220e72656e616d656420666f6c646572",
		},
		{
			name: "DeleteGroupFolder", command: 0x6d7, subcommand: 1, reserved: true,
			build: func(t *testing.T) []byte {
				return buildOIDBBody(t, DeleteGroupFolder, DeleteGroupFolderInput{GroupUin: 10001, FolderId: "folder-id"}, 0x6d7, 1, true)
			},
			wantHex: "0a00120e08914e1a09666f6c6465722d69641a00",
		},
		{
			name: "BroadcastGroupFile", command: 0x6d9, subcommand: 4, reserved: false,
			build: func(t *testing.T) []byte {
				svc := newBroadcastGroupFileService(func() int32 { return -123456789 })
				return buildOIDBBody(t, svc, BroadcastGroupFileInput{GroupUin: 10001, FileId: "group-file"}, 0x6d9, 4, false)
			},
			wantHex: "2a2208914e10021a1b0866120a67726f75702d66696c6518ebe590c5ffffffffff012801",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			body := test.build(t)
			if want := mustHex(t, test.wantHex); !bytes.Equal(body, want) {
				t.Fatalf("body = %x, want %x", body, want)
			}
		})
	}
}

func TestBroadcastPrivateFileRequestExactWireAndFields(t *testing.T) {
	svc := newBroadcastPrivateFileService(
		func() int64 { return 1700000000 },
		func() int64 { return -0x0102030405060708 },
		func() int32 { return -123456789 },
	)
	input := BroadcastPrivateFileInput{
		FriendUin: 10002, FriendUid: "u_friend", FileId: "private-uuid",
		FileMd510M: []byte{6, 7, 8, 9}, FileName: "p.bin", FileSize: 12345, CrcMedia: "crc-media",
	}
	body, err := svc.Build(input)
	if err != nil {
		t.Fatal(err)
	}
	if svc.Command() != CommandBroadcastPrivateFile {
		t.Fatalf("Command() = %q", svc.Command())
	}
	want := mustHex(t, "0a117a0f08924e10044208755f667269656e64120208011a420a00123c0a3a12001a0c707269766174652d757569642204060708092a05702e62696e30b9603a004801b80380d7f4aa06c20300ca03096372632d6d656469611a0020f8f1e7d7bf9ffffefe0128ebe590c5ffffffffff01")
	if !bytes.Equal(body, want) {
		t.Fatalf("body = %x, want %x", body, want)
	}

	request := decodeBody(t, acidifyschemas.MessageActionPbSendMsgReqSchema, body)
	if got := int64Value(request, "clientSequence"); got != -0x0102030405060708 {
		t.Fatalf("clientSequence = %d", got)
	}
	if got := int32Value(request, "random"); got != -123456789 {
		t.Fatalf("random = %d", got)
	}
	routing := childMessage(childMessage(request, "routingHead"), "trans211")
	if !reflect.DeepEqual(routing, wire.Message{"toUin": int64(10002), "ccCmd": int32(4), "uid": "u_friend"}) {
		t.Fatalf("trans211 = %#v", routing)
	}
	content := decodeBody(t, acidifyschemas.MessageExtraPrivateFileExtraSchema, bytesValue(childMessage(request, "messageBody"), "msgContent"))
	notOnline := childMessage(content, "notOnlineFile")
	if got, want := int64Value(notOnline, "expireTime"), int64(1700604800); got != want {
		t.Fatalf("expireTime = %d, want %d", got, want)
	}
	if got := int32Value(notOnline, "subCmd"); got != 1 {
		t.Fatalf("subCmd = %d, want 1", got)
	}
	if got := stringValue(notOnline, "fileIdCrcMedia"); got != "crc-media" {
		t.Fatalf("fileIdCrcMedia = %q", got)
	}
}
