package androidlogin

import (
	"testing"

	"github.com/wzaidev/gooq/highway"
)

func TestAndroidHighwaySnapshotsShareHistoryButNotCandidateStorage(t *testing.T) {
	h := newLoginHarness(t)
	defer h.client.eventFlow.Close()
	h.client.Highway.Host = "127.0.0.1"
	h.client.Highway.Port = 8080
	h.client.Highway.Servers = []highway.Server{{Host: "127.0.0.1", Port: 8080}}
	first, err := h.client.HighwayUploader()
	if err != nil {
		t.Fatal(err)
	}
	second, err := h.client.HighwayUploader()
	if err != nil {
		t.Fatal(err)
	}
	if first.History == nil || first.History != second.History || first.History != h.client.Highway.History {
		t.Fatal("account Highway history is not shared across snapshots")
	}
	first.Servers[0].Host = "changed"
	if second.Servers[0].Host != "127.0.0.1" || h.client.Highway.Servers[0].Host != "127.0.0.1" {
		t.Fatal("candidate slice is shared across snapshots")
	}
}
