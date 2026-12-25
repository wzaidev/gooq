package snowluma

import (
	"bytes"
	"context"
	"crypto/md5"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/wzaidev/gooq/highway"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func TestHighwayAdapterUsesRealStrictTransport(t *testing.T) {
	for _, test := range []struct {
		name    string
		retCode int32
		wantErr bool
	}{
		{name: "validated acknowledgement"},
		{name: "server rejection is not success", retCode: -7, wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			payload := []byte("real adapter payload")
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				frame, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					return
				}
				headBytes, body, err := highway.UnpackFrame(frame)
				if err != nil {
					t.Error(err)
					return
				}
				if !bytes.Equal(body, payload) {
					t.Errorf("upload body = %q", body)
				}
				head, err := wire.Unmarshal(acidifyschemas.MessageMediaReqDataHighwayHeadSchema, headBytes)
				if err != nil {
					t.Error(err)
					return
				}
				base := head["msgBaseHead"].(wire.Message)
				if base["uin"] != "10001" || base["commandId"] != int32(1001) {
					t.Errorf("base head = %#v", base)
				}
				segment := head["msgSegHead"].(wire.Message)
				responseBase := wire.Message{}
				if sequence, ok := base["seq"]; ok {
					responseBase["seq"] = sequence
				}
				responseSegment := wire.Message{"retCode": test.retCode}
				for _, name := range []string{"filesize", "dataOffset", "dataLength"} {
					if value, ok := segment[name]; ok {
						responseSegment[name] = value
					}
				}
				responseHead := wire.MustMarshal(acidifyschemas.MessageMediaRespDataHighwayHeadSchema, wire.Message{
					"msgBaseHead": responseBase, "msgSegHead": responseSegment, "errorCode": int32(0),
				})
				_, _ = w.Write(highway.PackFrame(responseHead, nil))
			}))
			defer server.Close()
			target, _ := url.Parse(server.URL)
			port, _ := strconv.Atoi(target.Port())
			uploader := &highway.Uploader{
				Host: target.Hostname(), Port: port, UIN: 10001,
				Client: server.Client(), History: highway.NewUploadNodeHistory(),
			}
			digest := md5.Sum(payload)
			err := (HighwayAdapter{Uploader: uploader}).UploadHighway(context.Background(), StrictHighwayRequest{
				CommandID: 1001, Body: MemoryBody(payload), MD5: digest[:], Concurrency: 1,
			})
			if test.wantErr {
				if !errors.Is(err, highway.ErrServerRejected) {
					t.Fatalf("error = %v, want ErrServerRejected", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatalf("Highway calls = %d, want 1", calls)
			}
		})
	}
}

func TestHighwayAdapterRequiresUploader(t *testing.T) {
	if err := (HighwayAdapter{}).UploadHighway(context.Background(), StrictHighwayRequest{Body: MemoryBody([]byte{1}), MD5: make([]byte, 16)}); err == nil {
		t.Fatal("nil uploader unexpectedly succeeded")
	}
}
