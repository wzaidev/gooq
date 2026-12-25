package highway

import (
	"bytes"
	"context"
	"crypto/md5"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"sync"
	"testing"
	"time"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func TestFrameRoundTripAndMalformedInput(t *testing.T) {
	head := []byte{1, 2, 3}
	body := []byte{4, 5}
	frame := PackFrame(head, body)
	gotHead, gotBody, err := UnpackFrame(frame)
	if err != nil || !bytes.Equal(gotHead, head) || !bytes.Equal(gotBody, body) {
		t.Fatalf("head=%x body=%x err=%v", gotHead, gotBody, err)
	}
	for _, invalid := range [][]byte{nil, {0x28}, append([]byte{0x28, 0, 0, 0, 0, 0, 0, 0, 0, 0}, 0x29), {0x27, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0x29}} {
		if _, _, err := UnpackFrame(invalid); !errors.Is(err, ErrInvalidFrame) {
			t.Fatalf("accepted frame %x: %v", invalid, err)
		}
	}
	frame[1]++
	if _, _, err := UnpackFrame(frame); !errors.Is(err, ErrInvalidFrame) {
		t.Fatalf("accepted inconsistent lengths: %v", err)
	}
}

func int64Field(message wire.Message, name string) int64 {
	value, _ := message[name].(int64)
	return value
}

type capturedBlock struct {
	offset     int64
	length     int32
	dataLength int64
	body       []byte
	bodyMD5    []byte
	fileMD5    []byte
	ticket     []byte
	extend     []byte
	commandID  int32
}

func responseFrame(t *testing.T, errorCode int32) []byte {
	t.Helper()
	head, err := wire.Marshal(acidifyschemas.MessageMediaRespDataHighwayHeadSchema, wire.Message{"errorCode": errorCode})
	if err != nil {
		t.Fatal(err)
	}
	return PackFrame(head, nil)
}

func TestUploadBlocksAndRequestHeads(t *testing.T) {
	data := make([]byte, 19)
	for i := range data {
		data[i] = byte(i*31 + 7)
	}
	var mu sync.Mutex
	var blocks []capturedBlock
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cgi-bin/httpconn" || r.URL.Query().Get("htcmd") != "0x6FF0087" || r.URL.Query().Get("uin") != "10001" {
			t.Errorf("unexpected URL: %s", r.URL)
		}
		if r.Header.Get("Accept-Encoding") != "identity" || r.Header.Get("User-Agent") != "Mozilla/5.0 (compatible; MSIE 10.0; Windows NT 6.2)" {
			t.Errorf("headers = %#v", r.Header)
		}
		frame, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		headBytes, body, err := UnpackFrame(frame)
		if err != nil {
			t.Error(err)
			return
		}
		message, err := wire.Unmarshal(acidifyschemas.MessageMediaReqDataHighwayHeadSchema, headBytes)
		if err != nil {
			t.Error(err)
			return
		}
		base := message["msgBaseHead"].(wire.Message)
		seg := message["msgSegHead"].(wire.Message)
		bodyHash := md5.Sum(body)
		mu.Lock()
		blocks = append(blocks, capturedBlock{
			offset: int64Field(seg, "dataOffset"), length: seg["dataLength"].(int32), dataLength: int64Field(seg, "filesize"),
			body: append([]byte(nil), body...), bodyMD5: seg["md5"].([]byte), fileMD5: seg["fileMd5"].([]byte),
			ticket: seg["serviceTicket"].([]byte), extend: message["bytesReqExtendInfo"].([]byte), commandID: base["commandId"].(int32),
		})
		mu.Unlock()
		if !bytes.Equal(seg["md5"].([]byte), bodyHash[:]) {
			t.Errorf("block MD5 mismatch")
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(responseFrame(t, 0))
	}))
	defer server.Close()
	u, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(u.Port())
	var progress []int64
	uploader := &Uploader{
		Host: u.Hostname(), Port: port, UIN: 10001, SigSession: []byte{9, 9}, BlockSize: 7,
		OnProgress: func(offset int64) { progress = append(progress, offset) },
	}
	smallData := append([]byte(nil), data[:19]...)
	smallMD5 := md5.Sum(smallData)
	if err := uploader.Upload(context.Background(), UploadRequest{
		CommandID: 1003, Source: bytes.NewReader(smallData), DataSize: int64(len(smallData)), MD5: smallMD5[:], ExtendInfo: []byte{8, 8},
	}); err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 3 {
		t.Fatalf("blocks = %d, want 3", len(blocks))
	}
	for i, wantLength := range []int32{7, 7, 5} {
		block := blocks[i]
		if block.length != wantLength || block.offset != int64(i*7) || block.dataLength != 19 || block.commandID != 1003 || !bytes.Equal(block.fileMD5, smallMD5[:]) || !bytes.Equal(block.ticket, []byte{9, 9}) || !bytes.Equal(block.extend, []byte{8, 8}) {
			t.Errorf("block %d = %#v", i, block)
		}
		if !bytes.Equal(block.body, smallData[i*7:int64(i*7)+int64(wantLength)]) {
			t.Errorf("block %d body mismatch", i)
		}
	}
	if len(progress) != 3 || progress[0] != 7 || progress[1] != 14 || progress[2] != 19 {
		t.Fatalf("progress = %v", progress)
	}
}

func TestBuildRequestHeadUsesCurrentIdentityAndKotlinDefaults(t *testing.T) {
	fileMD5 := []byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}
	blockMD5 := []byte{15, 14, 13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1, 0}
	for _, test := range []struct {
		name      string
		staticUIN int64
		uinFunc   func() int64
		commandID int32
		wantUIN   string
	}{
		{name: "image uses provider", uinFunc: func() int64 { return 90001 }, commandID: 1003, wantUIN: "90001"},
		{name: "record provider overrides stale static value", staticUIN: 1, uinFunc: func() int64 { return 90002 }, commandID: 1007, wantUIN: "90002"},
		{name: "video thumbnail uses provider", uinFunc: func() int64 { return 90003 }, commandID: 1002, wantUIN: "90003"},
		{name: "group file uses provider", uinFunc: func() int64 { return 90004 }, commandID: 71, wantUIN: "90004"},
		{name: "private file falls back to static value", staticUIN: 90005, commandID: 95, wantUIN: "90005"},
	} {
		t.Run(test.name, func(t *testing.T) {
			uploader := &Uploader{UIN: test.staticUIN, UINFunc: test.uinFunc, SigSession: []byte{9, 9}}
			encoded, err := uploader.buildRequestHead(UploadRequest{
				CommandID: test.commandID, DataSize: 19, MD5: fileMD5, ExtendInfo: []byte{8, 8},
			}, 7, blockMD5, 5)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := wire.Unmarshal(acidifyschemas.MessageMediaReqDataHighwayHeadSchema, encoded)
			if err != nil {
				t.Fatal(err)
			}
			want := wire.Message{
				"msgBaseHead": wire.Message{
					"version": int32(1), "uin": test.wantUIN, "command": "PicUp.DataUp",
					"appId": int32(1600001604), "dataFlag": int32(16), "commandId": test.commandID,
					"buildVer": []byte(nil),
				},
				"msgSegHead": wire.Message{
					"filesize": int64(19), "dataOffset": int64(7), "dataLength": int32(5),
					"serviceTicket": []byte{9, 9}, "md5": blockMD5, "fileMd5": fileMD5,
				},
				"bytesReqExtendInfo": []byte{8, 8},
				"msgLoginSigHead": wire.Message{
					"uint32LoginSigType": int32(8), "bytesLoginSig": []byte(nil), "appId": int32(1600001604),
				},
			}
			if !reflect.DeepEqual(decoded, want) {
				t.Fatalf("decoded request head mismatch:\n got: %#v\nwant: %#v", decoded, want)
			}
			base := decoded["msgBaseHead"].(wire.Message)
			login := decoded["msgLoginSigHead"].(wire.Message)
			if buildVer, present := base["buildVer"]; !present || len(buildVer.([]byte)) != 0 {
				t.Fatalf("buildVer is not a present empty byte field: %#v", base)
			}
			if loginSig, present := login["bytesLoginSig"]; !present || len(loginSig.([]byte)) != 0 {
				t.Fatalf("bytesLoginSig is not a present empty byte field: %#v", login)
			}
		})
	}
}

func TestUploadErrorsAndCancellation(t *testing.T) {
	validMD5 := make([]byte, md5.Size)
	t.Run("short source", func(t *testing.T) {
		uploader := &Uploader{Host: "127.0.0.1", Port: 8080, BlockSize: 8}
		if err := uploader.Upload(context.Background(), UploadRequest{Source: bytes.NewReader([]byte{1}), DataSize: 2, MD5: validMD5}); err == nil {
			t.Fatal("accepted truncated source")
		}
	})
	t.Run("business error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(responseFrame(t, 42))
		}))
		defer server.Close()
		u, _ := url.Parse(server.URL)
		port, _ := strconv.Atoi(u.Port())
		uploader := &Uploader{Host: u.Hostname(), Port: port, BlockSize: 1}
		if err := uploader.Upload(context.Background(), UploadRequest{Source: bytes.NewReader([]byte{1}), DataSize: 1, MD5: validMD5}); err == nil {
			t.Fatal("accepted Highway errorCode")
		}
	})
	t.Run("deadline", func(t *testing.T) {
		release := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			<-release
		}))
		defer server.Close()
		defer close(release)
		u, _ := url.Parse(server.URL)
		port, _ := strconv.Atoi(u.Port())
		uploader := &Uploader{Host: u.Hostname(), Port: port, Timeout: 30 * time.Millisecond}
		if err := uploader.Upload(context.Background(), UploadRequest{Source: bytes.NewReader([]byte{1}), DataSize: 1, MD5: validMD5}); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("deadline error = %v", err)
		}
	})
}
