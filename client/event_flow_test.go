package client

import (
	"context"
	"testing"
	"time"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/event"
)

func TestPCEventFlowBeforeStartAndMultipleSubscribers(t *testing.T) {
	callback := make(chan event.Event, 1)
	client, err := NewPC(context.Background(), common.AppInfoLinux, nil, nil, PCOptions{AllowUnsignedCompatibility: true,
		OnEvent: func(value event.Event) { callback <- value },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.eventFlow.Close()
	subscription := client.SubscribeEvents()
	defer subscription.Close()
	client.emitEvent(event.QRCodeGeneratedEvent{URL: "https://example.invalid/qr"})
	for name, events := range map[string]<-chan event.Event{"callback": callback, "subscription": subscription.Events()} {
		select {
		case value := <-events:
			generated, ok := value.(event.QRCodeGeneratedEvent)
			if !ok || generated.URL != "https://example.invalid/qr" {
				t.Fatalf("%s event = %#v", name, value)
			}
		case <-time.After(time.Second):
			t.Fatalf("%s did not receive pre-Start login event", name)
		}
	}
}

func TestPCSlowOnEventDoesNotBlockPublishOrOtherSubscriber(t *testing.T) {
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	finished := make(chan struct{}, 2)
	client, err := NewPC(context.Background(), common.AppInfoLinux, nil, nil, PCOptions{AllowUnsignedCompatibility: true,
		OnEvent: func(event.Event) {
			started <- struct{}{}
			<-release
			finished <- struct{}{}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.eventFlow.Close()
	subscription := client.SubscribeEvents()
	defer subscription.Close()
	client.emitEvent(event.QRCodeGeneratedEvent{URL: "one"})
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("callback did not start")
	}
	// This publish must return even though OnEvent is still blocked on one.
	client.emitEvent(event.QRCodeGeneratedEvent{URL: "two"})
	close(release)
	for _, want := range []string{"one", "two"} {
		select {
		case value := <-subscription.Events():
			if value.(event.QRCodeGeneratedEvent).URL != want {
				t.Fatalf("event = %#v, want %q", value, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("missing independent event %q", want)
		}
	}
	for i := 0; i < 2; i++ {
		select {
		case <-finished:
		case <-time.After(time.Second):
			t.Fatal("callback did not finish")
		}
	}
}
