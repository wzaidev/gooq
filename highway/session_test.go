package highway

import (
	"bytes"
	"testing"

	systemservice "github.com/wzaidev/gooq/protocol/service/system"
)

func TestNewSnowLumaUploaderRetainsAllCandidates(t *testing.T) {
	result := systemservice.FetchHighwayInfoResult{
		SigSession: []byte{1, 2},
		Servers: map[int32][]systemservice.HighwayServer{1: {
			{IP: "127.0.0.1", Port: 8080}, {IP: "127.0.0.2", Port: 8081},
		}},
	}
	uploader, err := NewSnowLumaUploader(result, SnowLumaSessionOptions{UIN: 10001, Concurrency: 4})
	if err != nil {
		t.Fatal(err)
	}
	if len(uploader.Servers) != 2 || uploader.Servers[1] != (Server{Host: "127.0.0.2", Port: 8081}) {
		t.Fatalf("candidates = %#v", uploader.Servers)
	}
	if uploader.Host != "127.0.0.1" || uploader.Port != 8080 || uploader.UIN != 10001 || uploader.Concurrency != 4 || uploader.History == nil {
		t.Fatalf("session = %#v", uploader)
	}
	if !bytes.Equal(uploader.SigSession, result.SigSession) {
		t.Fatalf("sigSession = %x", uploader.SigSession)
	}
	result.SigSession[0] = 9
	if uploader.SigSession[0] != 1 {
		t.Fatal("session ticket aliases response storage")
	}
}

func TestNewSnowLumaUploaderRejectsMissingOrInvalidCandidates(t *testing.T) {
	if _, err := NewSnowLumaUploader(systemservice.FetchHighwayInfoResult{}, SnowLumaSessionOptions{}); err == nil {
		t.Fatal("missing candidates unexpectedly succeeded")
	}
	result := systemservice.FetchHighwayInfoResult{Servers: map[int32][]systemservice.HighwayServer{1: {{IP: "", Port: 8080}}}}
	if _, err := NewSnowLumaUploader(result, SnowLumaSessionOptions{}); err == nil {
		t.Fatal("invalid candidate unexpectedly succeeded")
	}
}
