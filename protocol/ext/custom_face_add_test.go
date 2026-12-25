package ext

import (
	"context"
	"crypto/md5"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func TestAddCustomFaceFakeTransportAndLoopbackHTTP(t *testing.T) {
	frames := make(chan []byte, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cgi-bin/httpconn" || r.URL.Query().Get("htcmd") != "0x6FF0087" || r.URL.Query().Get("uin") != "10001" {
			http.Error(w, "wrong request", http.StatusBadRequest)
			return
		}
		body, _ := io.ReadAll(r.Body)
		frames <- body
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	_, portText, err := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.ParseUint(portText, 10, 32)
	if err != nil {
		t.Fatal(err)
	}
	highwayResponse, err := wire.Marshal(proton.HighwayHttpConn0x6FF501ResponseSchema, wire.Message{
		"httpConn": wire.Message{
			"sigSession": []byte{1, 2}, "sessionKey": []byte{},
			"serverInfos": []wire.Message{{
				"serviceType": uint32(1),
				"serverAddrs": []wire.Message{{"ip": uint32(0x0100007f), "port": uint32(port)}},
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	bdhResponse, err := wire.Marshal(proton.OidbActionsBaseBDHExpressionRoamRespSchema, wire.Message{
		"inner": wire.Message{"token": []byte("ticket")},
	})
	if err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{handler: func(call rawCall) (SendPacketResult, error) {
		result := SendPacketResult{Success: true, GotResponse: true}
		switch call.command {
		case HighwaySessionCommand:
			result.ResponseData = highwayResponse
		case BDHExpressionRoamService:
			result.ResponseData = bdhResponse
		default:
			return SendPacketResult{}, fmt.Errorf("unexpected command %s", call.command)
		}
		return result, nil
	}}
	emojiID, err := InvokeAddCustomFace(context.Background(), NewContext(sender), AddCustomFaceParams{
		UIN: "10001", ImageBytes: []byte("abc"), HTTPClient: server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	digest := md5.Sum([]byte("abc"))
	wantID := fmt.Sprintf("10001_0_0_0_%X_0_0", digest)
	if emojiID != wantID || len(sender.calls) != 2 {
		t.Fatalf("emoji=%q calls=%d", emojiID, len(sender.calls))
	}
	frame := <-frames
	if len(frame) < 10 || frame[0] != 0x28 || frame[len(frame)-1] != 0x29 {
		t.Fatalf("invalid highway frame %x", frame)
	}
}
