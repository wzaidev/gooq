package snowpush

import (
	"errors"
	"strings"
	"testing"
	"time"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func TestRegistryDuplicateAndDecodeModes(t *testing.T) {
	registry := NewRegistry()
	calls := 0
	decoder := func(ctx *Context) ([]Event, error) {
		calls++
		return nil, nil
	}
	if err := registry.RegisterMany([]int64{7, 8}, decoder); err != nil {
		t.Fatal(err)
	}
	if err := registry.RegisterMany([]int64{9, 7}, decoder); err == nil || !strings.Contains(err.Error(), "already registered") {
		t.Fatalf("duplicate error = %v", err)
	}
	if events, err := registry.DecodeOrThrow(&Context{Head: Head{MsgType: 9}}); err != nil || events != nil {
		t.Fatalf("failed multi-register was partial: %#v, %v", events, err)
	}
	if err := registry.RegisterMany([]int64{10, 10}, decoder); err == nil {
		t.Fatal("expected duplicate within one registration to fail")
	}
	if events, err := registry.DecodeOrThrow(&Context{Head: Head{MsgType: 7}}); err != nil || events != nil || calls != 1 {
		t.Fatalf("registered decode = %#v, %v, calls=%d", events, err, calls)
	}

	failure := errors.New("broken fixture")
	if err := registry.Register(99, func(ctx *Context) ([]Event, error) { return nil, failure }); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.DecodeOrThrow(&Context{Head: Head{MsgType: 99, SubType: 4}}); !errors.Is(err, failure) {
		t.Fatalf("DecodeOrThrow error = %v", err)
	}
	var reported error
	registry.onError = func(err error) { reported = err }
	if events := registry.Decode(&Context{Head: Head{MsgType: 99}}); events != nil || !errors.Is(reported, failure) {
		t.Fatalf("graceful decode = %#v, reported=%v", events, reported)
	}
}

func TestParserDedupAndMessageFilterHooks(t *testing.T) {
	deps := fixtureDeps()
	decoderCalls := 0
	deps.Dedup = dedupFunc(func(ctx *Context) (bool, error) { return true, nil })
	parser := NewParser(deps)
	parser.Registry = NewRegistry()
	if err := parser.Registry.Register(9, func(ctx *Context) ([]Event, error) {
		decoderCalls++
		return DecodeFriendMessage(ctx)
	}); err != nil {
		t.Fatal(err)
	}
	message := fixtureMessage(9, 0, wire.Message{"fromUin": uint32(222)}, fixtureTextBody("x"), nil)
	if events, err := parser.ParseOrThrow(fixturePush(t, message)); err != nil || len(events) != 0 || decoderCalls != 0 {
		t.Fatalf("dedup = %#v, %v, calls=%d", events, err, decoderCalls)
	}

	deps.Dedup = nil
	parser = NewParser(deps)
	message["contentHead"].(wire.Message)["c2cCmd"] = uint32(1)
	if events, err := parser.ParseOrThrow(fixturePush(t, message)); err != nil || len(events) != 0 {
		t.Fatalf("filter = %#v, %v", events, err)
	}
}

type dedupFunc func(*Context) (bool, error)

func (f dedupFunc) Duplicate(ctx *Context) (bool, error) { return f(ctx) }

func TestKickNTSourceFixtureTitleTipsAndCommonFields(t *testing.T) {
	body := wire.MustMarshal(schemas.NotifyKickNTResponseSchema, wire.Message{
		"title": "Logged in elsewhere",
		"tips":  "This session was kicked by another device",
	})
	now := time.Unix(1700000777, 999)
	events, err := ParseKickNTAt(Packet{Uin: "10002", Body: body}, Dependencies{SelfUin: 10001}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("events = %#v", events)
	}
	event, ok := events[0].(*BotOffline)
	if !ok {
		t.Fatalf("event type = %T", events[0])
	}
	if event.Kind != "bot_offline" || event.Time != 1700000777 || event.SelfUin != 10002 || event.Tag != "Logged in elsewhere" || event.Message != "This session was kicked by another device" {
		t.Fatalf("offline = %#v", event)
	}
}
