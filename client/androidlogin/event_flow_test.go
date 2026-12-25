package androidlogin

import (
	"context"
	"testing"
	"time"

	"github.com/wzaidev/gooq/common/android"
	"github.com/wzaidev/gooq/event"
)

func TestAndroidEventFlowBeforeStartAndMultipleSubscribers(t *testing.T) {
	session, err := android.EmptySessionStore(10001, "password")
	if err != nil {
		t.Fatal(err)
	}
	callback := make(chan event.Event, 1)
	client, err := New(context.Background(), android.AppInfoAndroidPhone, session, nil, Options{
		OnEvent: func(value event.Event) { callback <- value },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.eventFlow.Close()
	subscription := client.SubscribeEvents()
	defer subscription.Close()
	client.emitEvent(event.AndroidSessionStoreUpdatedEvent{SessionStore: session})
	for name, events := range map[string]<-chan event.Event{"callback": callback, "subscription": subscription.Events()} {
		select {
		case value := <-events:
			updated, ok := value.(event.AndroidSessionStoreUpdatedEvent)
			if !ok || updated.SessionStore != session {
				t.Fatalf("%s event = %#v", name, value)
			}
		case <-time.After(time.Second):
			t.Fatalf("%s did not receive pre-Start session event", name)
		}
	}
}
