package flash

import (
	"encoding/base64"
	"encoding/hex"
	"testing"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/protocol/service"
)

const prepareUploadOracleHex = "0a180a0408081064120ca80602b00604b80616c00c051a0208011298020a6b0a6708a0d2e40212001a28643138333762626336666131653031396136326330343734616332386563363131343565656138612222e5b18fe5b995e5bd95e588b620323032352d31322d3232203135313432392e6d70342a08080010001800200030003800400048011000100118002000280032120a040800120012021a001a045a0062005000380040004a88010a2432383564346530622d363465342d343961642d396430632d666234383938393930626162122432383564346530622d363465342d343961642d396430632d6662343839383939306261621a2432343166356438382d333637352d623030612d303261302d30633035306138343032656520012800300038024200480150005800600068007000"

func TestPrepareUploadByteOracle(t *testing.T) {
	payload, err := PrepareUpload.Build(PrepareUploadInput{
		Sequence: 8, FilesetUUID: "285d4e0b-64e4-49ad-9d0c-fb4898990bab",
		FileUUID: "241f5d88-3675-b00a-02a0-0c050a8402ee", FileName: "屏幕录制 2025-12-22 151429.mp4",
		FileSize: 5843232, SHA1: "d1837bbc6fa1e019a62c0474ac28ec61145eea8a", FileIndex: 1, FormatCode: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := service.DecodeOIDBEnvelope(payload)
	if err != nil {
		t.Fatal(err)
	}
	if envelope.Command != 0x12a9 || envelope.Service != 100 || !envelope.Reserved {
		t.Fatalf("wrong prepare envelope: %#v", envelope)
	}
	expected, _ := hex.DecodeString(prepareUploadOracleHex)
	if string(envelope.Body) != string(expected) {
		t.Fatalf("prepare request differs from captured request\n got: %x\nwant: %x", envelope.Body, expected)
	}
}

func TestApplyUploadRequestFieldTreeAndExplicitZeros(t *testing.T) {
	payload, err := ApplyUpload.Build(ApplyUploadInput{
		Sequence: 172, Timestamp: 1781871226,
		FilesetUUID: "868fc431-3ca7-4a0c-8582-fa5ecea0bfa4", FileUUID: "6ef91af2-6800-763c-196d-852105755640",
		FileID:   "EhQPYrT3zdx54vv9FA7eEtHETdt5ehi0zcwBILV0KKKQi8yjk5UDMgRwcm9kUIDqSVoQIo8TkVELrwoELWFTLjC2hXoDYGP_ggECZ3o",
		FileName: "屏幕录制 2025-01-15 002130.mp4", FileSize: 3352244,
		MD5: "c9f1034f0b041e93539e97f895cc319b", SHA1: "0f62b4f7cddc79e2fbfd140ede12d1c44ddb797a",
		FileIndex: 1, FormatCode: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := service.DecodeOIDBEnvelope(payload)
	if err != nil {
		t.Fatal(err)
	}
	if envelope.Command != 0x12a9 || envelope.Service != 103 || !envelope.Reserved {
		t.Fatalf("wrong apply envelope: %#v", envelope)
	}
	request := testUnmarshal(t, schemas.OidbActionsFlashTransferFlashApplyUploadReqSchema, envelope.Body)
	head := child(request, "head")
	if uint32Value(child(head, "sub"), "seq") != 172 || uint32Value(child(head, "sub"), "sub") != 103 ||
		uint32Value(child(head, "config"), "field103") != 22 {
		t.Fatalf("wrong apply head: %#v", head)
	}
	body := child(request, "payload")
	wrapper := child(body, "wrapper")
	info := child(wrapper, "fileInfo")
	if uint32Value(info, "fileSize") != 3352244 || stringValue(info, "md5") != "c9f1034f0b041e93539e97f895cc319b" ||
		stringValue(info, "fileName") != "屏幕录制 2025-01-15 002130.mp4" || uint32Value(info, "field9") != 1 {
		t.Fatalf("wrong apply file info: %#v", info)
	}
	for _, name := range []string{"field1", "field2", "field3", "field4"} {
		if _, present := child(info, "field5")[name]; !present {
			t.Errorf("explicit zero FileInfo.f5.%s was omitted", name)
		}
	}
	if uint32Value(wrapper, "field4") != 1781871226 || uint32Value(wrapper, "field5") != FileIDTTL {
		t.Fatalf("wrong apply wrapper: %#v", wrapper)
	}
	files := child(body, "filesetWrap")
	if uint32Value(files, "field4") != 1 || uint32Value(files, "field6") != 0 || uint32Value(files, "field7") != 2 {
		t.Fatalf("wrong apply fileset wrapper: %#v", files)
	}
	if _, present := files["field10"]; !present {
		t.Error("explicit zero filesetWrap.f10 was omitted")
	}
}

func TestSendFlashByteOracles(t *testing.T) {
	for _, test := range []struct {
		name  string
		input SendInput
		hex   string
	}{
		{
			"private",
			SendInput{FilesetUUID: "e7453377-c8ea-404e-9285-53aa5fad1982", TargetUID: "u_0aHrwL1tyskEWkhChJoeJg"},
			"0a1e0801121a0a18755f30614872774c317479736b45576b6843684a6f654a67122465373435333337372d633865612d343034652d393238352d353361613566616431393832",
		},
		{
			"group",
			SendInput{FilesetUUID: "e7453377-c8ea-404e-9285-53aa5fad1982", GroupUin: 1017438661},
			"0a0a08021a0608c5c393e503122465373435333337372d633865612d343034652d393238352d353361613566616431393832",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			payload, err := SendFlash.Build(test.input)
			if err != nil {
				t.Fatal(err)
			}
			envelope, err := service.DecodeOIDBEnvelope(payload)
			if err != nil {
				t.Fatal(err)
			}
			expected, _ := hex.DecodeString(test.hex)
			if string(envelope.Body) != string(expected) {
				t.Fatalf("send request differs\n got: %x\nwant: %x", envelope.Body, expected)
			}
		})
	}
}

func TestThumbnailApplyVariant(t *testing.T) {
	payload, err := ApplyUpload.Build(ApplyUploadInput{
		Sequence: 1, Timestamp: 2, FilesetUUID: "set", FileUUID: "file", FileID: "id", FileName: "thumb.jpg",
		FileSize: 100, MD5: "00000000000000000000000000000000", SHA1: "0000000000000000000000000000000000000000",
		FileIndex: 2, FormatCode: 2, Thumbnail: ThumbnailJPG, Width: 526, Height: 360,
	})
	if err != nil {
		t.Fatal(err)
	}
	envelope, _ := service.DecodeOIDBEnvelope(payload)
	request := testUnmarshal(t, schemas.OidbActionsFlashTransferFlashApplyUploadReqSchema, envelope.Body)
	body := child(request, "payload")
	info := child(child(body, "wrapper"), "fileInfo")
	files := child(body, "filesetWrap")
	if uint32Value(child(child(request, "head"), "config"), "field103") != 24 ||
		uint32Value(child(info, "field5"), "field1") != 1 || uint32Value(info, "field9") != 0 ||
		uint32Value(files, "field6") != 1 || uint32Value(files, "field7") != 2 {
		t.Fatalf("wrong JPG thumbnail fields: info=%#v wrap=%#v", info, files)
	}
}

func TestFileIDRoundTrip(t *testing.T) {
	sha := make([]byte, 20)
	for index := range sha {
		sha[index] = byte(index)
	}
	encoded, err := BuildFileID(sha, 1234, MainAppID, 1781871226000000, make([]byte, 16), []byte{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	message := testUnmarshal(t, schemas.OidbActionsFlashTransferFlashFileIdSchema, decoded)
	if uint32Value(message, "fileSize") != 1234 || uint32Value(message, "appid") != MainAppID ||
		uint64Value(message, "timestamp") != 1781871226000000 || stringValue(message, "env") != "prod" ||
		uint32Value(message, "ttl") != FileIDTTL || stringValue(message, "region") != "gz" {
		t.Fatalf("wrong file ID: %#v", message)
	}
}

func TestRequestValidationDoesNotSend(t *testing.T) {
	if _, err := SendFlash.Build(SendInput{FilesetUUID: "set"}); err == nil {
		t.Fatal("missing send target accepted")
	}
	if _, err := PrepareUpload.Build(PrepareUploadInput{
		FilesetUUID: "set", FileUUID: "file", FileName: "a", FileSize: 1, SHA1: "bad", FileIndex: 1,
	}); err == nil {
		t.Fatal("invalid SHA1 accepted")
	}
	if _, err := ApplyFileset.Build(ApplyFilesetInput{
		FileName: "a", OrigName: "a", FileSize: 1, TypeCode: 7, Uploader: UploaderInfo{UIN: "1"},
	}); err == nil {
		t.Fatal("empty uploader UID accepted")
	}
}
