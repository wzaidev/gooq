package event

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

func TestKickAndUnknownPush(t *testing.T) {
	payload, err := wire.Marshal(acidifyschemas.SystemKickNTSchema, wire.Message{"title": "Kicked", "tip": "reason"})
	if err != nil {
		t.Fatal(err)
	}
	registry := NewRegistry(KickTransformer())
	events, err := registry.Parse(context.Background(), system.SsoResponse{Command: CommandKickNT, Response: payload})
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %#v, %v", events, err)
	}
	offline := events[0].(BotOfflineEvent)
	if offline.Reason != "Kicked: reason" || offline.Message != offline.Reason {
		t.Fatalf("offline event = %#v", offline)
	}
	events, err = registry.Parse(context.Background(), system.SsoResponse{Command: "unknown", Response: []byte{1}})
	if err != nil || events != nil {
		t.Fatalf("unknown push = %#v, %v", events, err)
	}
}

func TestKickReasonKeepsTitleTipAndEmptyState(t *testing.T) {
	for _, test := range []struct {
		name  string
		title string
		tip   string
		want  string
	}{
		{name: "both", title: "title", tip: "tip", want: "title: tip"},
		{name: "title only", title: "title", want: "title"},
		{name: "tip only", tip: "tip", want: "tip"},
		{name: "empty push", want: "Kicked by server"},
	} {
		t.Run(test.name, func(t *testing.T) {
			payload, err := wire.Marshal(acidifyschemas.SystemKickNTSchema, wire.Message{"title": test.title, "tip": test.tip})
			if err != nil {
				t.Fatal(err)
			}
			events, err := NewRegistry(KickTransformer()).Parse(context.Background(), system.SsoResponse{Command: CommandKickNT, Response: payload})
			if err != nil || len(events) != 1 {
				t.Fatalf("events = %#v, %v", events, err)
			}
			offline := events[0].(BotOfflineEvent)
			if offline.Reason != test.want || offline.Message != test.want || offline.KickInfo == nil || offline.KickInfo.Title != test.title || offline.KickInfo.Tip != test.tip {
				t.Fatalf("offline = %#v, want %q with structured kick info", offline, test.want)
			}
		})
	}
}

func TestSanitizeOfflineReasonBoundsAndRemovesControls(t *testing.T) {
	reason := SanitizeOfflineReason("first\r\nsecond\x00" + strings.Repeat("界", maxOfflineReasonRunes))
	if strings.ContainsAny(reason, "\r\n\x00") || len([]rune(reason)) != maxOfflineReasonRunes {
		t.Fatalf("sanitized reason length/controls = %d, %q", len([]rune(reason)), reason)
	}
	for _, r := range reason {
		if unicode.IsControl(r) {
			t.Fatalf("control rune retained: %q", r)
		}
	}
}

func TestRegistryRunContinuesAfterTransformerError(t *testing.T) {
	expected := errors.New("bad payload")
	registry := NewRegistry(
		TransformerFunc{Cmd: "bad", Build: func(context.Context, []byte) ([]Event, error) { return nil, expected }},
		KickTransformer(),
	)
	pushes := make(chan system.SsoResponse, 2)
	pushes <- system.SsoResponse{Command: "bad"}
	payload, err := wire.Marshal(acidifyschemas.SystemKickNTSchema, wire.Message{"title": "t", "tip": "p"})
	if err != nil {
		t.Fatal(err)
	}
	pushes <- system.SsoResponse{Command: CommandKickNT, Response: payload}
	close(pushes)
	var emitted []Event
	var observed error
	if err := registry.Run(context.Background(), pushes, func(event Event) { emitted = append(emitted, event) }, func(err error) { observed = err }); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(observed, expected) || len(emitted) != 1 {
		t.Fatalf("observed=%v emitted=%#v", observed, emitted)
	}
}
