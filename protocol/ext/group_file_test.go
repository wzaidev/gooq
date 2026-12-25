package ext

import (
	"bytes"
	"context"
	"testing"
)

func groupFileRequestOracle(command, subCommand int32, uinForm bool, body []byte) []byte {
	parts := [][]byte{oracleVarint(1, uint64(command))}
	if subCommand != 0 {
		parts = append(parts, oracleVarint(2, uint64(subCommand)))
	}
	parts = append(parts, oracleMessage(4, body))
	if uinForm {
		parts = append(parts, oracleVarint(12, 1))
	}
	return concatOracle(parts...)
}

func ntv2RequestOracle(requestID, requestType, businessType, sceneType uint32, target any) []byte {
	scene := concatOracle(
		oracleVarint(101, uint64(requestType)),
		oracleVarint(102, uint64(businessType)),
		oracleVarint(200, uint64(sceneType)),
	)
	switch value := target.(type) {
	case uint32:
		scene = append(scene, oracleMessage(202, oracleVarint(1, uint64(value)))...)
	case string:
		scene = append(scene, oracleMessage(201, concatOracle(
			oracleVarint(1, 2), oracleString(2, value),
		))...)
	}
	reqHead := concatOracle(
		oracleMessage(1, concatOracle(oracleVarint(1, uint64(requestID)), oracleVarint(2, 200))),
		oracleMessage(2, scene),
		oracleMessage(3, oracleVarint(1, 2)),
	)
	// normalizeMediaNode always emits info.type, even when every scalar is
	// absent/zero. The nested video extension is likewise a present empty message.
	node := concatOracle(
		oracleMessage(1, oracleMessage(5, nil)),
		oracleString(2, "uuid"),
	)
	download := concatOracle(
		oracleMessage(1, node),
		oracleMessage(2, oracleMessage(2, nil)),
	)
	return concatOracle(oracleMessage(1, reqHead), oracleMessage(3, download))
}

func TestGroupFileRequestByteOracles(t *testing.T) {
	originalRandom := publishGroupFileRandom
	publishGroupFileRandom = func() uint32 { return 0x12345 }
	t.Cleanup(func() { publishGroupFileRandom = originalRandom })

	groupUpload := concatOracle(
		oracleVarint(1, 12345), oracleVarint(2, 4), oracleVarint(3, 102), oracleVarint(4, 6),
		oracleString(5, "/"), oracleString(6, "doc.pdf"), oracleString(7, "/doc.pdf"),
		oracleVarint(8, 1024), oracleMessage(9, []byte{1, 2}), oracleMessage(11, []byte{3, 4}), oracleVarint(15, 1),
	)
	privateUploadBody := concatOracle(
		oracleString(10, "s"), oracleString(20, "r"), oracleVarint(30, 4096), oracleString(40, "f.pdf"),
		oracleMessage(50, []byte{9}), oracleMessage(60, []byte{1}), oracleString(70, "/"), oracleMessage(110, []byte{2}),
	)
	privateUpload := concatOracle(
		oracleVarint(1, 1700), oracleMessage(19, privateUploadBody),
		oracleVarint(101, 3), oracleVarint(102, 1), oracleVarint(200, 1),
	)
	privateDownloadBody := concatOracle(
		oracleString(10, "self"), oracleString(20, "fid"), oracleVarint(30, 2), oracleString(60, "h"),
	)
	finalizeBody := concatOracle(
		oracleString(10, "su"), oracleString(20, "ru"), oracleString(30, "uuid"), oracleString(40, "hh"),
	)

	tests := []struct {
		name       string
		command    int32
		subCommand int32
		uinForm    bool
		params     any
		body       []byte
	}{
		{
			name: "upload-group-file-request", command: 0x6d6, uinForm: true,
			params: UploadGroupFileRequestParams{
				GroupID: 12345, FileName: "doc.pdf", FolderID: "/", FileSize: 1024,
				FileSHA1: []byte{1, 2}, FileMD5: []byte{3, 4},
			},
			body: oracleMessage(1, groupUpload),
		},
		{
			name: "upload-private-file-request", command: 0xe37, subCommand: 1700,
			params: UploadPrivateFileRequestParams{
				SenderUID: "s", ReceiverUID: "r", FileName: "f.pdf", FileSize: 4096,
				FileSHA1: []byte{1}, FileMD5: []byte{2}, MD510MCheckSum: []byte{9},
			},
			body: privateUpload,
		},
		{
			name: "trans-group-file", command: 0x6d9,
			params: TransGroupFileParams{GroupID: 12345, FileID: "fid"},
			body: oracleMessage(1, concatOracle(
				oracleVarint(1, 12345), oracleVarint(2, 7), oracleVarint(3, 102), oracleString(4, "fid"),
			)),
		},
		{
			name: "rename-group-folder", command: 0x6d7, subCommand: 2, uinForm: true,
			params: RenameGroupFolderParams{GroupID: 12345, FolderID: "fid", NewFolderName: "newname"},
			body: oracleMessage(3, concatOracle(
				oracleVarint(1, 12345), oracleString(3, "fid"), oracleString(4, "newname"),
			)),
		},
		{
			name: "rename-group-file", command: 0x6d6, subCommand: 4, uinForm: true,
			params: RenameGroupFileParams{GroupID: 12345, FileID: "/abc", ParentDirectory: "/sub", NewFileName: "new.txt"},
			body: oracleMessage(5, concatOracle(
				oracleVarint(1, 12345), oracleVarint(3, 102), oracleString(4, "/abc"),
				oracleString(5, "/sub"), oracleString(6, "new.txt"),
			)),
		},
		{
			name: "publish-group-file", command: 0x6d9, subCommand: 4,
			params: PublishGroupFileParams{GroupID: 12345, FileID: "fid"},
			body: oracleMessage(5, concatOracle(
				oracleVarint(1, 12345), oracleVarint(2, 2),
				oracleMessage(3, concatOracle(
					oracleVarint(1, 102), oracleString(2, "fid"), oracleVarint(3, 0x12345), oracleVarint(5, 1),
				)),
			)),
		},
		{
			name: "move-group-file", command: 0x6d6, subCommand: 5, uinForm: true,
			params: MoveGroupFileParams{GroupID: 12345, FileID: "fid", ParentDirectory: "/a", TargetDirectory: "/b"},
			body: oracleMessage(6, concatOracle(
				oracleVarint(1, 12345), oracleVarint(2, 7), oracleVarint(3, 102), oracleString(4, "fid"),
				oracleString(5, "/a"), oracleString(6, "/b"),
			)),
		},
		{
			name: "list-group-files-page", command: 0x6d8, subCommand: 1, uinForm: true,
			params: ListGroupFilesPageParams{GroupID: 12345, TargetDirectory: "/a", StartIndex: 20, PageSize: 50},
			body: oracleMessage(2, concatOracle(
				oracleVarint(1, 12345), oracleVarint(2, 7), oracleString(3, "/a"), oracleVarint(5, 50),
				oracleVarint(9, 1), oracleVarint(13, 20), oracleVarint(17, 2),
			)),
		},
		{
			name: "get-private-video-url", command: 0x11e9, subCommand: 200, uinForm: true,
			params: GetPrivateVideoUrlParams{SelfUID: "self", Node: NtMediaIndex{FileUUID: "uuid"}},
			body:   ntv2RequestOracle(1, 2, 2, 1, "self"),
		},
		{
			name: "get-private-ptt-url", command: 0x126d, subCommand: 200, uinForm: true,
			params: GetPrivatePttUrlParams{SelfUID: "self", Node: NtMediaIndex{FileUUID: "uuid"}},
			body:   ntv2RequestOracle(1, 1, 3, 1, "self"),
		},
		{
			name: "get-private-file-url", command: 0xe37, subCommand: 1200,
			params: GetPrivateFileUrlParams{SelfUID: "self", FileID: "fid", FileHash: "h"},
			body: concatOracle(
				oracleVarint(1, 1200), oracleVarint(2, 1), oracleMessage(14, privateDownloadBody),
				oracleVarint(101, 3), oracleVarint(102, 103), oracleVarint(200, 1),
				oracleMessage(99999, []byte{0xc0, 0x85, 0x2c, 0x01}),
			),
		},
		{
			name: "get-group-video-url", command: 0x11ea, subCommand: 200, uinForm: true,
			params: GetGroupVideoUrlParams{GroupID: 12345, Node: NtMediaIndex{FileUUID: "uuid"}},
			body:   ntv2RequestOracle(1, 2, 2, 2, uint32(12345)),
		},
		{
			name: "get-group-ptt-url", command: 0x126e, subCommand: 200, uinForm: true,
			params: GetGroupPttUrlParams{GroupID: 12345, Node: NtMediaIndex{FileUUID: "uuid"}},
			body:   ntv2RequestOracle(4, 1, 3, 2, uint32(12345)),
		},
		{
			name: "get-group-file-url", command: 0x6d6, subCommand: 2, uinForm: true,
			params: GetGroupFileUrlParams{GroupID: 12345, FileID: "fid", BusID: 102},
			body: oracleMessage(3, concatOracle(
				oracleVarint(1, 12345), oracleVarint(2, 7), oracleVarint(3, 102), oracleString(4, "fid"),
			)),
		},
		{
			name: "get-group-file-space", command: 0x6d8, subCommand: 3,
			params: GetGroupFileSpaceParams{GroupID: 12345},
			body:   oracleMessage(4, concatOracle(oracleVarint(1, 12345), oracleVarint(2, 7))),
		},
		{
			name: "get-group-file-count", command: 0x6d8, subCommand: 2,
			params: GetGroupFileCountParams{GroupID: 12345},
			body:   oracleMessage(3, concatOracle(oracleVarint(1, 12345), oracleVarint(2, 7), oracleVarint(3, 6))),
		},
		{
			name: "finalize-offline-file", command: 0xe37, subCommand: 800,
			params: FinalizeOfflineFileParams{SenderUID: "su", ReceiverUID: "ru", FileUUID: "uuid", FileHash: "hh"},
			body: concatOracle(
				oracleVarint(1, 800), oracleMessage(10, finalizeBody),
				oracleVarint(101, 3), oracleVarint(102, 1), oracleVarint(200, 1),
			),
		},
		{
			name: "delete-group-folder", command: 0x6d7, subCommand: 1, uinForm: true,
			params: DeleteGroupFolderParams{GroupID: 12345, FolderID: "fid"},
			body:   oracleMessage(2, concatOracle(oracleVarint(1, 12345), oracleString(3, "fid"))),
		},
		{
			name: "delete-group-file", command: 0x6d6, subCommand: 3, uinForm: true,
			params: DeleteGroupFileParams{GroupID: 12345, FileID: "fid"},
			body:   oracleMessage(4, concatOracle(oracleVarint(1, 12345), oracleVarint(3, 102), oracleString(5, "fid"))),
		},
		{
			name: "create-group-folder", command: 0x6d7, uinForm: true,
			params: CreateGroupFolderParams{GroupID: 12345, ParentID: "/", FolderName: "docs"},
			body: oracleMessage(1, concatOracle(
				oracleVarint(1, 12345), oracleString(3, "/"), oracleString(4, "docs"),
			)),
		},
	}

	if len(tests) != 20 {
		t.Fatalf("test coverage has %d callable services, want 20", len(tests))
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			entry, ok := DefaultRegistry.Lookup("group-file", test.name)
			if !ok {
				t.Fatal("service is not registered")
			}
			if entry.Command != test.command || entry.SubCommand != test.subCommand || entry.UINForm != test.uinForm {
				t.Fatalf("metadata = command %#x sub %d uin %v", entry.Command, entry.SubCommand, entry.UINForm)
			}
			built, err := entry.Build(context.Background(), NewContext(successfulSender()), test.params)
			if err != nil {
				t.Fatal(err)
			}
			wantWire := OidbWireName(test.command, test.subCommand)
			if built.WireName != wantWire || built.Command != test.command || built.SubCommand != test.subCommand {
				t.Fatalf("built request = %#v, want wire %q", built, wantWire)
			}
			want := groupFileRequestOracle(test.command, test.subCommand, test.uinForm, test.body)
			if !bytes.Equal(built.Bytes, want) {
				t.Fatalf("request\n got %x\nwant %x", built.Bytes, want)
			}
		})
	}
}

func TestGroupFileOptionalBusIDs(t *testing.T) {
	for _, test := range []struct {
		name   string
		params any
	}{
		{"upload-group-file-request", UploadGroupFileRequestParams{GroupID: 1, FileName: "f", FolderID: "/", BusID: Ptr(uint32(104))}},
		{"publish-group-file", PublishGroupFileParams{GroupID: 1, FileID: "f", BusID: Ptr(uint32(104))}},
	} {
		t.Run(test.name, func(t *testing.T) {
			entry, _ := DefaultRegistry.Lookup("group-file", test.name)
			built, err := entry.Build(context.Background(), NewContext(successfulSender()), test.params)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(built.Bytes, oracleVarint(3, 104)) && !bytes.Contains(built.Bytes, oracleVarint(1, 104)) {
				t.Fatalf("request does not contain bus ID 104: %x", built.Bytes)
			}
		})
	}
}
