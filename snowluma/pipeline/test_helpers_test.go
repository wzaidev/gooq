package pipeline

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/protocol/snowpush"
	"github.com/wzaidev/gooq/snowluma/bridge"
	"github.com/wzaidev/gooq/snowluma/eventbus"
	"github.com/wzaidev/gooq/snowluma/identity"
	"github.com/wzaidev/gooq/wire"
)

const (
	testSelfUIN = int64(10001)
	testGroupID = int64(12345)
)

type eventCapture struct {
	mu     sync.Mutex
	events []snowpush.Event
}

func (c *eventCapture) add(event snowpush.Event) {
	c.mu.Lock()
	c.events = append(c.events, event)
	c.mu.Unlock()
}

func (c *eventCapture) snapshot() []snowpush.Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]snowpush.Event(nil), c.events...)
}

func (c *eventCapture) ofKind(kind string) []snowpush.Event {
	var result []snowpush.Event
	for _, event := range c.snapshot() {
		if event.CommonFields().Kind == kind {
			result = append(result, event)
		}
	}
	return result
}

type errorCapture struct {
	mu     sync.Mutex
	errors []error
}

func (c *errorCapture) add(err error) {
	c.mu.Lock()
	c.errors = append(c.errors, err)
	c.mu.Unlock()
}

func (c *errorCapture) snapshot() []error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]error(nil), c.errors...)
}

func newTestPipeline(t *testing.T, options Options) (*Pipeline, *identity.Service, *eventCapture, *errorCapture, *errorCapture) {
	t.Helper()
	service := identity.NewMemory("10001")
	if err := service.RememberUserProfile(identity.Profile{UID: "u_self", UIN: 10001}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.Close() })
	busErrors := &errorCapture{}
	account := bridge.NewContext(service, eventbus.New(eventbus.WithErrorReporter(func(kind string, err error) {
		busErrors.add(errors.New(kind + ": " + err.Error()))
	})), testTime)
	capture := &eventCapture{}
	account.Events.OnAny(eventbus.NewHandler(func(_ context.Context, event any) error {
		capture.add(event.(snowpush.Event))
		return nil
	}))
	pipelineErrors := &errorCapture{}
	previousOnError := options.OnError
	options.OnError = func(err error) {
		pipelineErrors.add(err)
		if previousOnError != nil {
			previousOnError(err)
		}
	}
	pipeline, err := New(account, options)
	if err != nil {
		t.Fatal(err)
	}
	return pipeline, service, capture, busErrors, pipelineErrors
}

var testTime = time.Unix(1700000000, 0)

func rawPush(
	t *testing.T,
	msgType, subType uint32,
	response wire.Message,
	body wire.Message,
	content []byte,
) snowpush.Packet {
	t.Helper()
	if response == nil {
		response = wire.Message{}
	}
	if body == nil && content != nil {
		body = wire.Message{"msgContent": content}
	}
	message := wire.Message{
		"responseHead": response,
		"contentHead": wire.Message{
			"msgType": msgType, "subType": subType, "sequence": uint32(41),
			"ntMsgSeq": uint32(42), "timestamp": uint32(1700000000), "msgId": uint32(99),
		},
		"body": body,
	}
	return snowpush.Packet{
		ServiceCmd: snowpush.MsgPushCmd, Uin: "10001", SeqId: 7,
		Body: wire.MustMarshal(schemas.MessagePushMsgSchema, wire.Message{"message": message}),
	}
}

func textBody(text string) wire.Message {
	return wire.Message{"richText": wire.Message{
		"elems": []wire.Message{{"text": wire.Message{"str": text}}},
	}}
}

func processEvents(t *testing.T, pipeline *Pipeline, events ...snowpush.Event) Terminal {
	t.Helper()
	terminal, err := pipeline.ProcessEvents(context.Background(), snowpush.Packet{ServiceCmd: "test.events", SeqId: 1}, events)
	if err != nil {
		t.Fatalf("ProcessEvents: %v", err)
	}
	return terminal
}
