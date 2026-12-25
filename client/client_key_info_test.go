package client

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/protocol/ext"
	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/ticket"
	"github.com/wzaidev/gooq/wire"
)

func TestPCDefaultClientKeyPreservesDynamicKeyIndex(t *testing.T) {
	response, err := ext.EncodeOidbEnvelope(proton.OidbActionsBaseOidbClientKeyRespSchema, ext.OidbEnvelope{
		Command: 0x102a, SubCommand: 1,
		Body: wire.Message{"clientKey": "KEY", "keyIndex": uint32(7), "expireTime": uint32(600)},
	})
	if err != nil {
		t.Fatal(err)
	}
	sender := &contactSender{responses: []system.SsoResponse{{Response: response}}}
	queries := make(chan url.Values, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries <- r.URL.Query()
		w.Header().Add("Set-Cookie", "skey=abc")
		_, _ = io.WriteString(w, "ok")
	}))
	defer server.Close()
	target, _ := url.Parse(server.URL)
	session, err := common.EmptySessionStore()
	if err != nil {
		t.Fatal(err)
	}
	session.UIN = 10001
	client := &PCClient{Session: session, Dispatcher: service.NewDispatcher(sender, nil, service.WithAllowUnsignedCompatibility())}
	if err := client.initializeContexts(PCOptions{AllowUnsignedCompatibility: true, TicketConfig: &ticket.ManagerConfig{
		HTTPClient: &http.Client{Transport: rewriteTransport{target: target}},
	}}); err != nil {
		t.Fatal(err)
	}
	skey, err := client.tickets.GetSKey(context.Background())
	if err != nil || skey != "abc" {
		t.Fatalf("SKey = %q, %v", skey, err)
	}
	query := <-queries
	if query.Get("keyindex") != "7" || query.Get("clientkey") != "KEY" || query.Get("clientuin") != "10001" {
		t.Fatalf("jump query = %v", query)
	}
	if len(sender.requests) != 1 || sender.requests[0].Command != "OidbSvcTrpcTcp.0x102a_1" {
		t.Fatalf("client-key requests = %#v", sender.requests)
	}
}
