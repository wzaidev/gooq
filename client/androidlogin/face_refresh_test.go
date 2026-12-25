package androidlogin

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/wzaidev/gooq/protocol/service"
	systemservice "github.com/wzaidev/gooq/protocol/service/system"
	"github.com/wzaidev/gooq/protocol/system"
)

type androidFaceSenderFunc func(context.Context, system.PacketRequest, ...time.Duration) (system.SsoResponse, error)

func (f androidFaceSenderFunc) SendPacket(ctx context.Context, request system.PacketRequest, timeout ...time.Duration) (system.SsoResponse, error) {
	return f(ctx, request, timeout...)
}

func newAndroidFaceRefreshTestBot(t *testing.T, sender service.PacketSender) *AndroidBot {
	t.Helper()
	bot := newAndroidOperationBot(newLoginHarness(t))
	bot.Dispatcher = service.NewDispatcher(sender, nil, service.WithAllowUnsignedCompatibility())
	bot.faceDetails = map[string]systemservice.BotFaceDetail{"old": {QDes: "old face"}}
	return bot
}

func requireOldAndroidFaceMap(t *testing.T, bot *AndroidBot) {
	t.Helper()
	want := map[string]systemservice.BotFaceDetail{"old": {QDes: "old face"}}
	if got := bot.FaceDetails(); !reflect.DeepEqual(got, want) {
		t.Fatalf("face map = %#v, want %#v", got, want)
	}
}

func TestAndroidRefreshFaceDetailsMapErrorPolicy(t *testing.T) {
	t.Run("public ordinary error is reported and swallowed", func(t *testing.T) {
		failure := errors.New("face service unavailable")
		bot := newAndroidFaceRefreshTestBot(t, androidFaceSenderFunc(func(context.Context, system.PacketRequest, ...time.Duration) (system.SsoResponse, error) {
			return system.SsoResponse{}, failure
		}))
		var reported []error
		bot.cacheErrorHandler = func(err error) { reported = append(reported, err) }
		if err := bot.RefreshFaceDetailsMap(context.Background()); err != nil {
			t.Fatalf("ordinary error escaped: %v", err)
		}
		if len(reported) != 1 || !errors.Is(reported[0], failure) {
			t.Fatalf("reported errors = %#v", reported)
		}
		requireOldAndroidFaceMap(t, bot)
	})

	t.Run("background ordinary error is reported once", func(t *testing.T) {
		failure := errors.New("background face service unavailable")
		bot := newAndroidFaceRefreshTestBot(t, androidFaceSenderFunc(func(context.Context, system.PacketRequest, ...time.Duration) (system.SsoResponse, error) {
			return system.SsoResponse{}, failure
		}))
		var reported []error
		bot.cacheErrorHandler = func(err error) { reported = append(reported, err) }
		bot.startFaceRefresh()
		bot.stopFaceRefresh()
		if len(reported) != 1 || !errors.Is(reported[0], failure) {
			t.Fatalf("reported errors = %#v", reported)
		}
		requireOldAndroidFaceMap(t, bot)
	})

	t.Run("cancellation is returned without reporting", func(t *testing.T) {
		bot := newAndroidFaceRefreshTestBot(t, androidFaceSenderFunc(func(ctx context.Context, _ system.PacketRequest, _ ...time.Duration) (system.SsoResponse, error) {
			return system.SsoResponse{}, ctx.Err()
		}))
		var reported []error
		bot.cacheErrorHandler = func(err error) { reported = append(reported, err) }
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := bot.RefreshFaceDetailsMap(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation error = %v", err)
		}
		if len(reported) != 0 {
			t.Fatalf("cancellation was reported: %#v", reported)
		}
		requireOldAndroidFaceMap(t, bot)
	})
}
