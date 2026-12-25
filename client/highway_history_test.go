package client

import (
	"context"
	"testing"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/highway"
)

func TestPCHighwaySnapshotsShareHistoryButNotCandidateStorage(t *testing.T) {
	client, err := NewPC(context.Background(), common.AppInfoLinux, nil, nil, PCOptions{AllowUnsignedCompatibility: true})
	if err != nil {
		t.Fatal(err)
	}
	defer client.eventFlow.Close()
	client.highway.Host = "127.0.0.1"
	client.highway.Port = 8080
	client.highway.Servers = []highway.Server{{Host: "127.0.0.1", Port: 8080}}
	first, err := client.HighwayUploader()
	if err != nil {
		t.Fatal(err)
	}
	second, err := client.HighwayUploader()
	if err != nil {
		t.Fatal(err)
	}
	if first.History == nil || first.History != second.History || first.History != client.highway.History {
		t.Fatal("account Highway history is not shared across snapshots")
	}
	first.Servers[0].Host = "changed"
	if second.Servers[0].Host != "127.0.0.1" || client.highway.Servers[0].Host != "127.0.0.1" {
		t.Fatal("candidate slice is shared across snapshots")
	}
}
