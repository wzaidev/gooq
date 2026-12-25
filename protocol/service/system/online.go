// Package systemservice contains the system-level Acidify service definitions.
package systemservice

import (
	"context"

	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

var Alive = newAliveService()
var Heartbeat = newHeartbeatService()

func newAliveService() *service.FuncService[service.NoInput, service.NoOutput] {
	svc := service.NewNoOutputService(system.CommandAlive, func(service.NoInput) ([]byte, error) {
		return system.BuildAlive(), nil
	})
	svc.Meta.RequestType = system.RequestSimple
	svc.Meta.EncryptType = system.EncryptNone
	return svc
}

func newHeartbeatService() *service.FuncService[service.NoInput, service.NoOutput] {
	return service.NewNoOutputService(system.CommandHeartbeat, func(service.NoInput) ([]byte, error) {
		return system.BuildHeartbeat()
	})
}

func BotOnline(profile system.PCProfile) *service.FuncService[service.NoInput, service.NoOutput] {
	return service.NewService(system.CommandBotOnline, func(service.NoInput) ([]byte, error) {
		return system.BuildBotOnline(profile)
	}, func(body []byte) (service.NoOutput, error) {
		return service.NoOutput{}, system.RequireRegisterSuccess(body)
	})
}

// CallBotOnline also validates Acidify's exact register-success response.
func CallBotOnline(ctx context.Context, dispatcher *service.Dispatcher, profile system.PCProfile) error {
	return service.CallNoOutput(ctx, dispatcher, BotOnline(profile), service.NoInput{})
}

func BotOffline(device wire.Message) *service.FuncService[service.NoInput, string] {
	return BotOfflineWithTrigger(device, true)
}

// BotOfflineWithTrigger builds UnRegister with Acidify 2.0's user/manual
// trigger semantics. Passive KickNT cleanup passes userTrigger=false
// (triggerType=1).
func BotOfflineWithTrigger(device wire.Message, userTrigger bool) *service.FuncService[service.NoInput, string] {
	return service.NewNoInputService(system.CommandBotOffline, func() ([]byte, error) {
		return system.BuildBotOfflineWithTrigger(device, userTrigger)
	}, func(body []byte) (string, error) {
		return system.ParseRegisterInfoResponse(body)
	})
}

func AndroidInfoSync(profile system.AndroidProfile) *service.FuncService[service.NoInput, service.NoOutput] {
	return service.NewService(system.CommandAndroidInfoSync, func(service.NoInput) ([]byte, error) {
		requestRandom, err := system.NewRequestRandom()
		if err != nil {
			return nil, err
		}
		return system.BuildAndroidInfoSync(profile, requestRandom)
	}, func(body []byte) (service.NoOutput, error) {
		return service.NoOutput{}, system.RequireAndroidInfoSyncSuccess(body)
	})
}

func CallAndroidInfoSync(ctx context.Context, dispatcher *service.Dispatcher, profile system.AndroidProfile) error {
	return service.CallNoOutput(ctx, dispatcher, AndroidInfoSync(profile), service.NoInput{})
}

// HeartbeatCallbacks adapts the typed services to the transport scheduler.
// Callers can set Interval, FullEvery and OnOffline on the returned value.
func HeartbeatCallbacks(dispatcher *service.Dispatcher) system.HeartbeatConfig {
	return system.HeartbeatConfig{
		Alive: func(ctx context.Context) error {
			return service.CallNoOutput(ctx, dispatcher, Alive, service.NoInput{})
		},
		Full: func(ctx context.Context) error {
			return service.CallNoOutput(ctx, dispatcher, Heartbeat, service.NoInput{})
		},
	}
}
