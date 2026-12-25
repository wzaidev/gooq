package client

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

type clientFaceSenderFunc func(context.Context, system.PacketRequest, ...time.Duration) (system.SsoResponse, error)

func (f clientFaceSenderFunc) SendPacket(ctx context.Context, request system.PacketRequest, timeout ...time.Duration) (system.SsoResponse, error) {
	return f(ctx, request, timeout...)
}

func newFaceRefreshTestClient(t *testing.T, sender service.PacketSender) *PCClient {
	t.Helper()
	client := newContactTestClient(t, &contactSender{})
	client.Dispatcher = service.NewDispatcher(sender, nil, service.WithAllowUnsignedCompatibility())
	client.faceDetails = map[string]systemservice.BotFaceDetail{"old": {QDes: "old face"}}
	return client
}

func requireOldPCFaceMap(t *testing.T, client *PCClient) {
	t.Helper()
	want := map[string]systemservice.BotFaceDetail{"old": {QDes: "old face"}}
	if got := client.FaceDetails(); !reflect.DeepEqual(got, want) {
		t.Fatalf("face map = %#v, want %#v", got, want)
	}
}

func TestPCRefreshFaceDetailsMapErrorPolicy(t *testing.T) {
	t.Run("public ordinary error is reported and swallowed", func(t *testing.T) {
		failure := errors.New("face service unavailable")
		client := newFaceRefreshTestClient(t, clientFaceSenderFunc(func(context.Context, system.PacketRequest, ...time.Duration) (system.SsoResponse, error) {
			return system.SsoResponse{}, failure
		}))
		var reported []error
		client.cacheErrorHandler = func(err error) { reported = append(reported, err) }
		if err := client.RefreshFaceDetailsMap(context.Background()); err != nil {
			t.Fatalf("ordinary error escaped: %v", err)
		}
		if len(reported) != 1 || !errors.Is(reported[0], failure) {
			t.Fatalf("reported errors = %#v", reported)
		}
		requireOldPCFaceMap(t, client)
	})

	t.Run("background ordinary error is reported once", func(t *testing.T) {
		failure := errors.New("background face service unavailable")
		client := newFaceRefreshTestClient(t, clientFaceSenderFunc(func(context.Context, system.PacketRequest, ...time.Duration) (system.SsoResponse, error) {
			return system.SsoResponse{}, failure
		}))
		var reported []error
		client.cacheErrorHandler = func(err error) { reported = append(reported, err) }
		client.startFaceRefresh()
		client.stopFaceRefresh()
		if len(reported) != 1 || !errors.Is(reported[0], failure) {
			t.Fatalf("reported errors = %#v", reported)
		}
		requireOldPCFaceMap(t, client)
	})

	t.Run("cancellation is returned without reporting", func(t *testing.T) {
		client := newFaceRefreshTestClient(t, clientFaceSenderFunc(func(ctx context.Context, _ system.PacketRequest, _ ...time.Duration) (system.SsoResponse, error) {
			return system.SsoResponse{}, ctx.Err()
		}))
		var reported []error
		client.cacheErrorHandler = func(err error) { reported = append(reported, err) }
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := client.RefreshFaceDetailsMap(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation error = %v", err)
		}
		if len(reported) != 0 {
			t.Fatalf("cancellation was reported: %#v", reported)
		}
		requireOldPCFaceMap(t, client)
	})
}
