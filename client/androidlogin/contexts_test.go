package androidlogin

import (
	"context"
	"testing"
	"time"

	"github.com/wzaidev/gooq/common/android"
	"github.com/wzaidev/gooq/event"
	"github.com/wzaidev/gooq/logging"
)

func TestAndroidBotCreateLogger(t *testing.T) {
	session, err := android.EmptySessionStore(10001, "password")
	if err != nil {
		t.Fatal(err)
	}
	bot, err := NewAndroidBotWithOptions(context.Background(), android.AppInfoAndroidPhone, session, nil, AndroidBotOptions{
		MinLogLevel: logging.Warn,
		LogHandler: logging.HandlerFunc(func(level logging.Level, tag, message string, throwable error) {
			if level != logging.Warn || tag != "android" || message != "visible" {
				t.Errorf("log = %v %q %q %v", level, tag, message, throwable)
			}
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if bot.Flash == nil || bot.Web == nil || bot.Tickets == nil || bot.Highway == nil || bot.Events() == nil ||
		bot.friendCache == nil || bot.groupCache == nil || bot.MediaUploader() == nil {
		t.Fatal("AndroidBot runtime dependencies are incomplete")
	}
	logger := bot.CreateLogger("android")
	logger.D(func() string { return "hidden" })
	logger.W(func() string { return "visible" })
}

func TestAndroidBotLoggerDefaultInfoAndExplicitVerbose(t *testing.T) {
	var levels []logging.Level
	handler := logging.HandlerFunc(func(level logging.Level, _, _ string, _ error) {
		levels = append(levels, level)
	})
	newBot := func(options AndroidBotOptions) *AndroidBot {
		t.Helper()
		session, err := android.EmptySessionStore(10001, "password")
		if err != nil {
			t.Fatal(err)
		}
		options.LogHandler = handler
		bot, err := NewAndroidBotWithOptions(context.Background(), android.AppInfoAndroidPhone, session, nil, options)
		if err != nil {
			t.Fatal(err)
		}
		return bot
	}
	logger := newBot(AndroidBotOptions{}).CreateLogger("default")
	logger.V(func() string { return "hidden" })
	logger.I(func() string { return "visible" })
	newBot(AndroidBotOptions{MinLogLevel: logging.Verbose, MinLogLevelSet: true}).CreateLogger("verbose").V(func() string {
		return "verbose"
	})
	if len(levels) != 2 || levels[0] != logging.Info || levels[1] != logging.Verbose {
		t.Fatalf("log levels = %#v, want [INFO VERBOSE]", levels)
	}
}

func TestAndroidCheckedIdentityAccessorsAndDynamicSelfUIN(t *testing.T) {
	session, err := android.EmptySessionStore(10001, "password")
	if err != nil {
		t.Fatal(err)
	}
	session.UID = "uid"
	bot, err := NewAndroidBot(context.Background(), android.AppInfoAndroidPhone, session, nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if uin, err := bot.UIN(); err != nil || uin != 10001 {
		t.Fatalf("UIN = %d, %v", uin, err)
	}
	if uid, err := bot.UID(); err != nil || uid != "uid" {
		t.Fatalf("UID = %q, %v", uid, err)
	}
	bot.sessionMu.Lock()
	session.UIN = 0
	session.UID = ""
	bot.sessionMu.Unlock()
	if _, err := bot.UIN(); err == nil {
		t.Fatal("UIN accepted zero")
	}
	if _, err := bot.UID(); err == nil {
		t.Fatal("UID accepted an empty value")
	}
	if got := bot.SelfUIN(); got != 0 {
		t.Fatalf("SelfUIN = %d, want dynamic zero", got)
	}
	bot.sessionMu.Lock()
	session.UIN = 20002
	bot.sessionMu.Unlock()
	if got := bot.SelfUIN(); got != 20002 {
		t.Fatalf("SelfUIN after update = %d, want 20002", got)
	}
}

func TestClientContextsAndSessionUpdatedEvent(t *testing.T) {
	session, err := android.EmptySessionStore(10001, "password")
	if err != nil {
		t.Fatal(err)
	}
	client, err := New(context.Background(), android.AppInfoAndroidPhone, session, nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if client.Tickets == nil || client.Highway == nil || client.Events() == nil {
		t.Fatal("Android online contexts were not initialized")
	}
	parameters := client.parameters(false)
	if parameters.NtCoreVersion == nil || *parameters.NtCoreVersion != 100 {
		t.Fatalf("NtCoreVersion = %v", parameters.NtCoreVersion)
	}
	if _, err := client.HighwayUploader(); err == nil {
		t.Fatal("HighwayUploader succeeded before online configuration")
	}
	var order []string
	subscription := client.SubscribeEvents()
	defer subscription.Close()
	client.onUpdate = func(*android.SessionStore) { order = append(order, "callback") }
	client.sessionUpdated()
	select {
	case value := <-subscription.Events():
		if _, ok := value.(event.AndroidSessionStoreUpdatedEvent); !ok {
			t.Fatalf("event = %#v", value)
		}
		order = append(order, "event")
	case <-time.After(time.Second):
		t.Fatal("session update event was not published")
	}
	// SharedFlow subscribers are asynchronous; delivery is guaranteed, but a
	// collector is not required to run before the subsequent onUpdate callback.
	if len(order) != 2 || order[0] != "callback" || order[1] != "event" {
		t.Fatalf("update notifications = %v", order)
	}
	if client.IsLoggedIn() {
		t.Fatal("new client is already logged in")
	}
}
