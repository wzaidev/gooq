package androidlogin

import (
	"context"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wzaidev/gooq/common/android"
	androidsign "github.com/wzaidev/gooq/common/sign/android"
	"github.com/wzaidev/gooq/event"
	"github.com/wzaidev/gooq/protocol/service"
	systemservice "github.com/wzaidev/gooq/protocol/service/system"
	"github.com/wzaidev/gooq/protocol/system"
)

type forcedOfflineSigner struct {
	calls atomic.Int32
}

func (s *forcedOfflineSigner) Sign(context.Context, int64, string, []byte, string, int32, string, string) (*androidsign.SignResult, error) {
	s.calls.Add(1)
	return nil, nil
}

func (s *forcedOfflineSigner) Energy(context.Context, int64, string, string, string, string, string) ([]byte, error) {
	return nil, nil
}

func (s *forcedOfflineSigner) GetDebugXwid(context.Context, int64, string, string, string, string) ([]byte, error) {
	return nil, nil
}

func TestAndroidForcedOfflineConcurrentTransitionBlocksLateWork(t *testing.T) {
	session, err := android.EmptySessionStore(10001, "")
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan event.Event, 64)
	var dials atomic.Int32
	signer := &forcedOfflineSigner{}
	bot, err := NewAndroidBot(context.Background(), android.AppInfo{CurrentVersion: "test"}, session, signer, Options{
		AllowUnsignedCompatibility: true,
		Transport: system.TransportConfig{DialContext: func(context.Context, string, string) (net.Conn, error) {
			dials.Add(1)
			return nil, errors.New("unexpected dial")
		}},
		OnEvent: func(value event.Event) { events <- value },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = bot.Close(context.Background()) }()
	bot.loggedIn.Store(true)

	const workers = 16
	var wg sync.WaitGroup
	for range workers {
		wg.Add(2)
		go func() {
			defer wg.Done()
			bot.emitEvent(event.BotOfflineEvent{Reason: "kick"})
		}()
		go func() {
			defer wg.Done()
			_ = bot.commitLoggedIn()
		}()
	}
	wg.Wait()
	select {
	case value := <-events:
		if offline, ok := value.(event.BotOfflineEvent); !ok || offline.Reason != "kick" {
			t.Fatalf("event = %#v", value)
		}
	case <-time.After(time.Second):
		t.Fatal("missing forced-offline event")
	}
	select {
	case value := <-events:
		t.Fatalf("duplicate forced-offline event: %#v", value)
	case <-time.After(20 * time.Millisecond):
	}
	if bot.IsLoggedIn() || bot.Transport.State() != system.TransportClosed {
		t.Fatalf("loggedIn=%v state=%v", bot.IsLoggedIn(), bot.Transport.State())
	}
	if err := bot.completeOnline(context.Background(), false); !errors.Is(err, system.ErrForcedOffline) {
		t.Fatalf("late online completion error = %v", err)
	}
	bot.startFaceRefresh()
	if err := service.CallNoOutput(context.Background(), bot.Dispatcher, systemservice.Alive, service.NoInput{}); !errors.Is(err, system.ErrForcedOffline) {
		t.Fatalf("post-offline service error = %v", err)
	}
	if _, err := bot.SendPacket(context.Background(), "Example.Command", nil); !errors.Is(err, system.ErrForcedOffline) {
		t.Fatalf("post-offline raw error = %v", err)
	}
	if got := signer.calls.Load(); got != 0 {
		t.Fatalf("post-offline operations reached signing %d times", got)
	}
	if err := bot.Offline(context.Background()); err != nil {
		t.Fatalf("post-kick Offline cleanup = %v", err)
	}
	if got := dials.Load(); got != 0 {
		t.Fatalf("late work dialed %d times", got)
	}
}
