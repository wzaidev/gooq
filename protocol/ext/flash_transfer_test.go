package ext

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"testing"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

const flashPrepareCaptureHex = "0a180a0408081064120ca80602b00604b80616c00c051a0208011298020a6b0a6708a0d2e40212001a28643138333762626336666131653031396136326330343734616332386563363131343565656138612222e5b18fe5b995e5bd95e588b620323032352d31322d3232203135313432392e6d70342a08080010001800200030003800400048011000100118002000280032120a040800120012021a001a045a0062005000380040004a88010a2432383564346530622d363465342d343961642d396430632d666234383938393930626162122432383564346530622d363465342d343961642d396430632d6662343839383939306261621a2432343166356438382d333637352d623030612d303261302d30633035306138343032656520012800300038024200480150005800600068007000"

const flashApplyCaptureHex = "0a190a0508ac011067120ca80602b00604b80616c00c051a020801629d030a81020a870108b4cdcc01122063396631303334663062303431653933353339653937663839356363333139621a28306636326234663763646463373965326662666431343065646531326431633434646462373937612222e5b18fe5b995e5bd95e588b620323032352d30312d3135203030323133302e6d70342a0808001000180020003000380040004801126745685150597254337a64783534767639464137654574484554647435656869307a637742494c56304b4b4b516938796a6b3555444d675277636d396b5549447153566f51496f38546b56454c72776f454c5746544c6a433268586f445947505f676745435a336f180120fae4d4d1062880ea493000120208021a0808001000180022005288010a2438363866633433312d336361372d346130632d383538322d666135656365613062666134122438363866633433312d336361372d346130632d383538322d6661356563656130626661341a2436656639316166322d363830302d373633632d313936642d38353231303537353536343020012800300138024200480150005800600068007000"

func decodeFlashCapture(t *testing.T, value string) []byte {
	t.Helper()
	decoded, err := hex.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}

func TestFlashPrepareUploadByteOracle(t *testing.T) {
	built, err := PrepareUpload.Build(context.Background(), NewContext(successfulSender()), PrepareUploadParams{
		Sequence: Ptr(uint32(8)), FilesetUUID: "285d4e0b-64e4-49ad-9d0c-fb4898990bab",
		FileUUID: "241f5d88-3675-b00a-02a0-0c050a8402ee", FileName: "屏幕录制 2025-12-22 151429.mp4",
		FileSize: 5843232, SHA1: "d1837bbc6fa1e019a62c0474ac28ec61145eea8a",
		FileIndex: 1, FormatCode: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := concatOracle(
		oracleVarint(1, 0x12a9), oracleVarint(2, 100),
		oracleMessage(4, decodeFlashCapture(t, flashPrepareCaptureHex)), oracleVarint(12, 1),
	)
	if built.WireName != "OidbSvcTrpcTcp.0x12a9_100" || !bytes.Equal(built.Bytes, want) {
		t.Fatalf("prepare request\n got %x\nwant %x", built.Bytes, want)
	}
}

func TestFlashApplyUploadCaptureAndExplicitZeros(t *testing.T) {
	params := ApplyUploadParams{
		Sequence: Ptr(uint32(172)), Timestamp: Ptr(uint32(1781871226)),
		FilesetUUID: "868fc431-3ca7-4a0c-8582-fa5ecea0bfa4", FileUUID: "6ef91af2-6800-763c-196d-852105755640",
		FileID:   "EhQPYrT3zdx54vv9FA7eEtHETdt5ehi0zcwBILV0KKKQi8yjk5UDMgRwcm9kUIDqSVoQIo8TkVELrwoELWFTLjC2hXoDYGP_ggECZ3o",
		FileName: "屏幕录制 2025-01-15 002130.mp4", FileSize: 3352244,
		MD5: "c9f1034f0b041e93539e97f895cc319b", SHA1: "0f62b4f7cddc79e2fbfd140ede12d1c44ddb797a",
		FileIndex: 1, FormatCode: 2,
	}
	body, err := ApplyUpload.Spec.Serialize(context.Background(), NewContext(successfulSender()), params)
	if err != nil {
		t.Fatal(err)
	}
	payload := Message(body, "payload")
	wrap := Message(payload, "filesetWrap")
	// The current SnowLuma serializer uses f6=0 for a main file. ENC#8 was
	// captured from a client variant with f6=1; set that one captured variant
	// field before applying the independent byte oracle, exactly as the TS
	// byte-oracle fixture constructs its captured request tree directly.
	if Uint32(wrap, "field6") != 0 {
		t.Fatalf("main-file serializer changed filesetWrap.f6: %#v", wrap)
	}
	wrap["field6"] = uint32(1)
	encoded, err := wire.Marshal(proton.OidbActionsFlashTransferFlashApplyUploadReqSchema, body)
	if err != nil {
		t.Fatal(err)
	}
	if want := decodeFlashCapture(t, flashApplyCaptureHex); !bytes.Equal(encoded, want) {
		t.Fatalf("apply capture\n got %x\nwant %x", encoded, want)
	}
	decoded, err := wire.Unmarshal(proton.OidbActionsFlashTransferFlashApplyUploadReqSchema, encoded)
	if err != nil {
		t.Fatal(err)
	}
	info := Message(Message(Message(decoded, "payload"), "wrapper"), "fileInfo")
	for _, field := range []string{"field1", "field2", "field3", "field4"} {
		if !Has(Message(info, "field5"), field) {
			t.Errorf("FileInfo.f5.%s explicit zero was omitted", field)
		}
	}
	for _, field := range []string{"fileSize", "md5", "sha1", "fileName", "field6", "field7", "field8", "field9"} {
		if !Has(info, field) {
			t.Errorf("FileInfo.%s was omitted", field)
		}
	}
	files := Message(Message(decoded, "payload"), "filesetWrap")
	for _, field := range []string{"field4", "field5", "field6", "field7", "field9", "field10", "field11", "field12", "field13", "field14"} {
		if !Has(files, field) {
			t.Errorf("filesetWrap.%s explicit scalar was omitted", field)
		}
	}
}

func TestFlashSendByteOraclesAndGroupPresence(t *testing.T) {
	for _, test := range []struct {
		name   string
		params SendFlashMsgParams
		hex    string
	}{
		{
			name: "private",
			params: SendFlashMsgParams{
				TargetUID: "u_0aHrwL1tyskEWkhChJoeJg", FilesetUUID: "e7453377-c8ea-404e-9285-53aa5fad1982",
			},
			hex: "0a1e0801121a0a18755f30614872774c317479736b45576b6843684a6f654a67122465373435333337372d633865612d343034652d393238352d353361613566616431393832",
		},
		{
			name: "group",
			params: SendFlashMsgParams{
				GroupID: Ptr(uint32(1017438661)), FilesetUUID: "e7453377-c8ea-404e-9285-53aa5fad1982",
			},
			hex: "0a0a08021a0608c5c393e503122465373435333337372d633865612d343034652d393238352d353361613566616431393832",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			built, err := SendFlashMsg.Build(context.Background(), NewContext(successfulSender()), test.params)
			if err != nil {
				t.Fatal(err)
			}
			want := concatOracle(
				oracleVarint(1, 0x93d7), oracleVarint(2, 1),
				oracleMessage(4, decodeFlashCapture(t, test.hex)),
			)
			if !bytes.Equal(built.Bytes, want) {
				t.Fatalf("send request\n got %x\nwant %x", built.Bytes, want)
			}
		})
	}

	built, err := SendFlashMsg.Build(context.Background(), NewContext(successfulSender()), SendFlashMsgParams{
		TargetUID: "must-not-win", GroupID: Ptr(uint32(0)), FilesetUUID: "set",
	})
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := DecodeOidbEnvelope(proton.OidbActionsFlashTransferFlashSendReqSchema, built.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	target := Message(envelope.Body, "target")
	if Uint32(target, "field1") != 2 || Message(target, "targetGroup") == nil || Message(target, "targetUid") != nil {
		t.Fatalf("present zero group did not select group target: %#v", target)
	}
}

func TestFlashCommitAndOptionalZeroRequests(t *testing.T) {
	built, err := CommitFile.Build(context.Background(), NewContext(successfulSender()), CommitFileParams{
		FilesetUUID: "set", Entries: []CommitFileEntry{{FileUUID: "file", FileName: "zero.bin"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := DecodeOidbEnvelope(proton.OidbActionsFlashTransferFlashCommitFileReqSchema, built.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	entries := Messages(envelope.Body, "commitInfo")
	if len(entries) != 1 {
		t.Fatalf("commit entries = %#v", entries)
	}
	for _, field := range []string{"field3", "field5", "field6", "formatCode", "field10", "field12"} {
		if !Has(entries[0], field) {
			t.Errorf("commit %s explicit zero was omitted", field)
		}
	}

	zero := uint32(0)
	status, err := SetFilesetStatus.Build(context.Background(), NewContext(successfulSender()), SetFilesetStatusParams{
		FilesetUUID: "set", Status: &zero,
	})
	if err != nil {
		t.Fatal(err)
	}
	statusEnvelope, err := DecodeOidbEnvelope(proton.OidbActionsFlashTransferFlashSetStatusReqSchema, status.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if Has(statusEnvelope.Body, "status") {
		t.Fatalf("ordinary protobuf zero should be omitted, not replaced by default 6: %#v", statusEnvelope.Body)
	}

	list, err := ListFilesets.Build(context.Background(), NewContext(successfulSender()), ListFilesetsParams{Field1: &zero, Field3: &zero})
	if err != nil {
		t.Fatal(err)
	}
	listEnvelope, err := DecodeOidbEnvelope(proton.OidbActionsFlashTransferFlashListFilesetsReqSchema, list.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(listEnvelope.Body) != 0 {
		t.Fatalf("explicit zero list values were replaced by defaults: %#v", listEnvelope.Body)
	}
}

func TestFlashDownloadMetadataAndOpaqueURL(t *testing.T) {
	first := concatOracle(
		oracleString(1, "set"), oracleString(2, "file-1"), oracleVarint(6, 0),
		oracleString(8, "one.mp4"), oracleVarint(11, 41),
		oracleMessage(14, oracleString(1, "main-id-1")),
	)
	second := concatOracle(
		oracleString(1, "set"), oracleString(2, "file-2"),
		oracleString(8, "two.mp4"), oracleVarint(11, 42),
		oracleMessage(14, oracleString(1, "main-id-2")),
	)
	body := oracleMessage(1, concatOracle(oracleMessage(3, first), oracleMessage(3, second)))
	sender := successfulSender()
	sender.result.ResponseData = concatOracle(
		oracleVarint(1, 0x93d4), oracleVarint(2, 1), oracleMessage(4, body),
	)
	metas, err := GetDownloadUrl.Invoke(context.Background(), NewContext(sender), GetDownloadUrlParams{FilesetUUID: "set"})
	if err != nil {
		t.Fatal(err)
	}
	if len(metas) != 2 || metas[0].FileIndex != 0 || metas[0].FileID != "main-id-1" ||
		metas[1].FileIndex != 2 || metas[1].FileName != "two.mp4" || metas[1].FileSize != 42 {
		t.Fatalf("download metadata = %#v", metas)
	}

	raw := []byte("prefix\x00multimedia.qfile.qq.com/download?appid=14901&fileid=main-id\x00rkey=abc_DEF-123")
	response, err := EncodeOidbEnvelope(proton.OidbActionsFlashTransferFlashGetDownloadRespSchema, OidbEnvelope{
		Command: 0x12a9, SubCommand: 200, Body: wire.Message{"body": raw},
	})
	if err != nil {
		t.Fatal(err)
	}
	sender.result.ResponseData = response
	url, err := GetFlashDownload.Invoke(context.Background(), NewContext(sender), GetFlashDownloadParams{
		FilesetUUID: "set", FileUUID: "file-1", FileID: "main-id-1", FileName: "one.mp4", Sequence: Ptr(uint32(300)),
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "https://multimedia.qfile.qq.com/download?appid=14901&fileid=main-id&rkey=abc_DEF-123"
	if url == nil || *url != want {
		t.Fatalf("download URL = %v, want %q", url, want)
	}

	invalidResponse, err := EncodeOidbEnvelope(proton.OidbActionsFlashTransferFlashGetDownloadRespSchema, OidbEnvelope{
		Body: wire.Message{"body": []byte("not a main-file URL")},
	})
	if err != nil {
		t.Fatal(err)
	}
	sender.result.ResponseData = invalidResponse
	url, err = GetFlashDownload.Invoke(context.Background(), NewContext(sender), GetFlashDownloadParams{})
	if err != nil || url != nil {
		t.Fatalf("unparseable download response URL=%v err=%v", url, err)
	}

	sender.result.ResponseData = response[:0]
	url, err = GetFlashDownload.Invoke(context.Background(), NewContext(sender), GetFlashDownloadParams{})
	if err != nil || url != nil {
		t.Fatalf("empty download response URL=%v err=%v", url, err)
	}
}

func TestFlashPrepareSecondsPassAndEnvelopeErrors(t *testing.T) {
	sender := successfulSender()
	rkey, err := PrepareUpload.Invoke(context.Background(), NewContext(sender), PrepareUploadParams{Sequence: Ptr(uint32(200))})
	if err != nil || rkey != nil {
		t.Fatalf("seconds-pass rkey=%v err=%v", rkey, err)
	}

	// Nullish (??), not truthiness, controls SnowLuma's seconds-pass result:
	// an explicitly present empty rkey remains present and empty.
	sender.result.ResponseData = concatOracle(oracleMessage(4, oracleMessage(2, oracleString(1, ""))))
	rkey, err = PrepareUpload.Invoke(context.Background(), NewContext(sender), PrepareUploadParams{Sequence: Ptr(uint32(201))})
	if err != nil || rkey == nil || *rkey != "" {
		t.Fatalf("present empty rkey=%v err=%v", rkey, err)
	}

	response, err := EncodeOidbEnvelope(proton.OidbActionsFlashTransferFlashPrepareUploadRespSchema, OidbEnvelope{
		Body: wire.Message{"rkeyWrap": wire.Message{"rkey": "slice-key"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	sender.result.ResponseData = response
	rkey, err = PrepareUpload.Invoke(context.Background(), NewContext(sender), PrepareUploadParams{Sequence: Ptr(uint32(201))})
	if err != nil || rkey == nil || *rkey != "slice-key" {
		t.Fatalf("rkey=%v err=%v", rkey, err)
	}

	errorResponse, err := EncodeOidbEnvelope(proton.OidbActionsFlashTransferFlashDeleteFileRespSchema, OidbEnvelope{
		Command: 0x9407, SubCommand: 1, ErrorCode: 170019002, ErrorMsg: "Service Failure",
	})
	if err != nil {
		t.Fatal(err)
	}
	sender.result.ResponseData = errorResponse
	_, err = DeleteFlashFile.Invoke(context.Background(), NewContext(sender), DeleteFlashFileParams{FilesetUUID: "set"})
	var oidbErr *OidbError
	if !errors.As(err, &oidbErr) || oidbErr.Code != 170019002 || oidbErr.ServerMsg != "Service Failure" {
		t.Fatalf("delete error = %#v", err)
	}
}

func TestFlashFilesetRequestFields(t *testing.T) {
	deps := NewContext(successfulSender())
	apply, err := ApplyFileset.Build(context.Background(), deps, ApplyFilesetParams{
		FileName: "set-title", OrigName: "set-original", FileSize: 1234, TypeCode: 7,
		Uploader: FlashUploaderInfo{UIN: "10001", Nickname: "nick", UID: "u_self"},
	})
	if err != nil {
		t.Fatal(err)
	}
	applyEnvelope, err := DecodeOidbEnvelope(proton.OidbActionsFlashTransferFlashApplyFilesetReqSchema, apply.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	info := Message(applyEnvelope.Body, "fileInfo")
	uploader := Message(info, "uploader")
	if Uint32(applyEnvelope.Body, "field1") != 1 || Uint32(applyEnvelope.Body, "typeCode") != 7 ||
		Uint32(applyEnvelope.Body, "field12") != 1 || String(info, "fileName") != "set-title" ||
		String(info, "origName") != "set-original" || Uint32(info, "fileType") != 1 || Uint64(info, "fileSize") != 1234 ||
		String(uploader, "uin") != "10001" || String(uploader, "nickname") != "nick" || String(uploader, "uid") != "u_self" ||
		Message(uploader, "field4") == nil || Uint32(info, "field16") != 1 {
		t.Fatalf("apply-fileset request = %#v", applyEnvelope.Body)
	}

	status, err := SetFilesetStatus.Build(context.Background(), deps, SetFilesetStatusParams{FilesetUUID: "set"})
	if err != nil {
		t.Fatal(err)
	}
	statusEnvelope, err := DecodeOidbEnvelope(proton.OidbActionsFlashTransferFlashSetStatusReqSchema, status.Bytes)
	if err != nil || Uint32(statusEnvelope.Body, "status") != 6 {
		t.Fatalf("default status = %#v, %v", statusEnvelope.Body, err)
	}

	complete, err := CompleteFileset.Build(context.Background(), deps, CompleteFilesetParams{FilesetUUID: "set"})
	if err != nil {
		t.Fatal(err)
	}
	completeEnvelope, err := DecodeOidbEnvelope(proton.OidbActionsFlashTransferFlashCompleteFilesetReqSchema, complete.Bytes)
	if err != nil || String(completeEnvelope.Body, "filesetUuid") != "set" {
		t.Fatalf("complete request = %#v, %v", completeEnvelope.Body, err)
	}

	deleted, err := DeleteFlashFile.Build(context.Background(), deps, DeleteFlashFileParams{FilesetUUID: "set"})
	if err != nil {
		t.Fatal(err)
	}
	deleteEnvelope, err := DecodeOidbEnvelope(proton.OidbActionsFlashTransferFlashDeleteFileReqSchema, deleted.Bytes)
	if err != nil || String(deleteEnvelope.Body, "filesetUuid") != "set" || Uint32(deleteEnvelope.Body, "field3") != 7 {
		t.Fatalf("delete request = %#v, %v", deleteEnvelope.Body, err)
	}

	renamed, err := RenameFlashFile.Build(context.Background(), deps, RenameFlashFileParams{FilesetUUID: "set", NewName: "new-name"})
	if err != nil {
		t.Fatal(err)
	}
	renameEnvelope, err := DecodeOidbEnvelope(proton.OidbActionsFlashTransferFlashRenameFileReqSchema, renamed.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	name := Message(renameEnvelope.Body, "name")
	if renameEnvelope.Reserved != 1 || String(name, "newName") != "new-name" || String(name, "displayName") != "new-name" ||
		Message(renameEnvelope.Body, "flag") == nil {
		t.Fatalf("rename request = %#v", renameEnvelope)
	}

	list, err := ListFilesets.Build(context.Background(), deps, ListFilesetsParams{})
	if err != nil {
		t.Fatal(err)
	}
	listEnvelope, err := DecodeOidbEnvelope(proton.OidbActionsFlashTransferFlashListFilesetsReqSchema, list.Bytes)
	if err != nil || Uint32(listEnvelope.Body, "field1") != 3 || Uint32(listEnvelope.Body, "field3") != 10 {
		t.Fatalf("default list request = %#v, %v", listEnvelope.Body, err)
	}

	detail, err := GetFilesetDetail.Build(context.Background(), deps, GetFilesetDetailParams{FilesetUUID: "set"})
	if err != nil {
		t.Fatal(err)
	}
	detailEnvelope, err := DecodeOidbEnvelope(proton.OidbActionsFlashTransferFlashGetDetailReqSchema, detail.Bytes)
	if err != nil || String(detailEnvelope.Body, "filesetUuid") != "set" || Uint32(detailEnvelope.Body, "field2") != 7 {
		t.Fatalf("detail request = %#v, %v", detailEnvelope.Body, err)
	}
}

func TestFlashDownloadRequestFixedFields(t *testing.T) {
	built, err := GetFlashDownload.Build(context.Background(), NewContext(successfulSender()), GetFlashDownloadParams{
		Sequence: Ptr(uint32(300)), FilesetUUID: "set", FileUUID: "file-uuid", FileID: "main-id", FileName: "main.mp4",
	})
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := DecodeOidbEnvelope(proton.OidbActionsFlashTransferFlashGetDownloadReqSchema, built.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	head := Message(envelope.Body, "head")
	payload := Message(envelope.Body, "payload")
	wrapper := Message(payload, "wrapper")
	params := Message(Message(payload, "field2"), "field2")
	wrap := Message(Message(payload, "field2"), "filesetWrap")
	if envelope.Reserved != 1 || Uint32(Message(head, "sub"), "seq") != 300 || Uint32(Message(head, "sub"), "sub") != 200 ||
		Uint32(Message(head, "config"), "field103") != 22 || String(Message(wrapper, "fileInfo"), "field4") != "main.mp4" ||
		String(wrapper, "fileId") != "main-id" || Uint32(params, "field1") != 4294967294 ||
		Uint32(params, "field3") != 4294967295 || Uint32(params, "field5") != 111 ||
		Uint32(Message(params, "field6"), "field1") != 3403722988 || String(wrap, "filesetUuid") != "set" ||
		String(wrap, "fileUuid") != "file-uuid" || Uint32(wrap, "field3") != 26 || String(wrap, "field4") != "file-uuid" {
		t.Fatalf("get-download request = %#v", envelope.Body)
	}
}

func TestFlashRawResponsesAndListEntries(t *testing.T) {
	applyResponse, err := EncodeOidbEnvelope(proton.OidbActionsFlashTransferFlashApplyFilesetRespSchema, OidbEnvelope{Body: wire.Message{
		"filesetUuid": "set", "uploadKey": "key", "uploadUrl": "https://qfile.qq.com/q/share",
		"expire": uint64(123), "ttl": uint32(456),
	}})
	if err != nil {
		t.Fatal(err)
	}
	sender := successfulSender()
	sender.result.ResponseData = applyResponse
	apply, err := ApplyFileset.Invoke(context.Background(), NewContext(sender), ApplyFilesetParams{})
	if err != nil || String(apply, "filesetUuid") != "set" || String(apply, "uploadKey") != "key" ||
		String(apply, "uploadUrl") != "https://qfile.qq.com/q/share" || Uint64(apply, "expire") != 123 || Uint32(apply, "ttl") != 456 {
		t.Fatalf("apply response = %#v, %v", apply, err)
	}

	entry := wire.Message{
		"filesetUuid": "set", "fileName": "file", "origName": "original", "fileType": uint32(1), "fileSize": uint64(99),
		"uploadUrlWrap": wire.Message{"uploadUrl": "share"},
		"fileIdWrap": wire.Message{
			"fileId": "id", "download": wire.Message{"field1": uint32(2), "downloadUrl": "download"},
		},
	}
	listResponse, err := EncodeOidbEnvelope(proton.OidbActionsFlashTransferFlashListFilesetsRespSchema, OidbEnvelope{
		Body: wire.Message{"entries": []wire.Message{entry}},
	})
	if err != nil {
		t.Fatal(err)
	}
	sender.result.ResponseData = listResponse
	entries, err := ListFilesets.Invoke(context.Background(), NewContext(sender), ListFilesetsParams{})
	if err != nil || len(entries) != 1 {
		t.Fatalf("list response = %#v, %v", entries, err)
	}
	got := entries[0]
	if String(got, "filesetUuid") != "set" || String(got, "fileName") != "file" || String(got, "origName") != "original" ||
		Uint32(got, "fileType") != 1 || Uint64(got, "fileSize") != 99 ||
		String(Message(got, "uploadUrlWrap"), "uploadUrl") != "share" ||
		String(Message(got, "fileIdWrap"), "fileId") != "id" ||
		String(Message(Message(got, "fileIdWrap"), "download"), "downloadUrl") != "download" {
		t.Fatalf("list entry = %#v", got)
	}

	sender.result.ResponseData = nil
	entries, err = GetFilesetDetail.Invoke(context.Background(), NewContext(sender), GetFilesetDetailParams{})
	if err != nil || entries == nil || len(entries) != 0 {
		t.Fatalf("absent detail entries = %#v, %v", entries, err)
	}
}

func TestFlashTransferRegistryFakeSender(t *testing.T) {
	zero := uint32(0)
	for _, test := range []struct {
		name       string
		params     any
		command    int32
		subcommand int32
		uinForm    bool
	}{
		{"apply-fileset", ApplyFilesetParams{}, 0x93cf, 1, false},
		{"commit-file", CommitFileParams{}, 0x93d0, 1, false},
		{"complete-fileset", CompleteFilesetParams{}, 0x93db, 1, false},
		{"set-status", SetFilesetStatusParams{Status: &zero}, 0x93d1, 1, false},
		{"delete-file", DeleteFlashFileParams{}, 0x9407, 1, false},
		{"rename-file", RenameFlashFileParams{}, 0x9427, 0, true},
		{"list-filesets", ListFilesetsParams{}, 0x93d2, 1, false},
		{"get-fileset-detail", GetFilesetDetailParams{}, 0x93d3, 1, false},
		{"get-download-url", GetDownloadUrlParams{}, 0x93d4, 1, false},
		{"prepare-upload", PrepareUploadParams{Sequence: &zero}, 0x12a9, 100, true},
		{"apply-upload", ApplyUploadParams{Sequence: &zero, Timestamp: &zero}, 0x12a9, 103, true},
		{"send-flash", SendFlashMsgParams{}, 0x93d7, 1, false},
		{"get-flash-download", GetFlashDownloadParams{Sequence: &zero}, 0x12a9, 200, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			entry, ok := DefaultRegistry.Lookup("flash-transfer", test.name)
			if !ok {
				t.Fatal("service is not registered")
			}
			if entry.Command != test.command || entry.SubCommand != test.subcommand || entry.UINForm != test.uinForm {
				t.Fatalf("registry metadata = %#v", entry)
			}
			sender := successfulSender()
			if _, err := entry.Invoke(context.Background(), NewContext(sender), test.params); err != nil {
				t.Fatal(err)
			}
			if len(sender.calls) != 1 || sender.calls[0].command != OidbWireName(test.command, test.subcommand) {
				t.Fatalf("calls = %#v", sender.calls)
			}
		})
	}
}
