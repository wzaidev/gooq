package login

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/tlv"
	"github.com/wzaidev/gooq/wire"
)

func ntLoginPlatform(appInfo common.AppInfo) int32 {
	switch strings.ToLower(appInfo.OS) {
	case "windows":
		return 4
	case "mac", "macos":
		return 5
	case "linux":
		return 7
	default:
		return 0
	}
}

func ntLoginQUA(appInfo common.AppInfo) (string, error) {
	var platform string
	switch strings.ToLower(appInfo.OS) {
	case "windows":
		platform = "WIN"
	case "mac", "macos":
		platform = "MAC"
	case "linux":
		platform = "LNX"
	default:
		return "", fmt.Errorf("Unsupported NTLogin platform: %s", appInfo.OS)
	}
	return "V1_" + platform + "_NQ_" + strings.ReplaceAll(appInfo.CurrentVersion, "-", "_") + "_GW_B", nil
}

func ntLoginParams(appInfo common.AppInfo, session *common.SessionStore) (tlv.NTLoginParams, error) {
	qua, err := ntLoginQUA(appInfo)
	if err != nil {
		return tlv.NTLoginParams{}, err
	}
	cookie := ""
	if session.UnusualCookies != nil {
		cookie = *session.UnusualCookies
	}
	return tlv.NTLoginParams{
		UIN: session.UIN, DeviceType: appInfo.OS, DeviceName: session.DeviceName,
		Platform: ntLoginPlatform(appInfo), GUID: session.GUID, Version: appInfo.Kernel,
		AppID: appInfo.AppID, AppName: appInfo.PackageName, QUA: qua, Cookie: cookie,
		SessionTicket: session.KeySig, SessionKey: session.ExchangeKey,
	}, nil
}

type ntBodyParser func(wire.Message) (NTLoginResult, error)

func newNTLoginService(
	appInfo common.AppInfo,
	session *common.SessionStore,
	command string,
	buildBody func([]byte) ([]byte, error),
	parseBody ntBodyParser,
) *service.FuncService[service.NoInput, NTLoginResult] {
	svc := service.NewNoInputService(command, func() ([]byte, error) {
		if session == nil {
			return nil, errors.New("login: nil session store")
		}
		snapshot := session.Clone()
		params, err := ntLoginParams(appInfo, snapshot)
		if err != nil {
			return nil, err
		}
		body, err := buildBody(snapshot.EncryptedA1)
		if err != nil {
			return nil, err
		}
		return tlv.BuildNTLogin(params, body)
	}, func(payload []byte) (NTLoginResult, error) {
		if session == nil {
			return NTLoginResult{}, errors.New("login: nil session store")
		}
		parsed, err := tlv.ParseNTLogin(payload, session.Clone().ExchangeKey)
		if err != nil {
			return NTLoginResult{}, err
		}
		// Acidify updates the cookie before interpreting the operation result,
		// including failures and malformed operation bodies.
		if parsed.Cookie != "" {
			cookie := parsed.Cookie
			session.UnusualCookies = &cookie
		}
		return parseBody(parsed.Common)
	})
	svc.Meta = loginMetadata
	return svc
}

func NewEasyLoginService(appInfo common.AppInfo, session *common.SessionStore) *service.FuncService[service.NoInput, NTLoginResult] {
	return newNTLoginService(appInfo, session, CommandEasyLogin, tlv.BuildNTEasyLoginBody, tlv.ParseNTEasyLogin)
}

func NewUnusualEasyLoginService(appInfo common.AppInfo, session *common.SessionStore) *service.FuncService[service.NoInput, NTLoginResult] {
	return newNTLoginService(appInfo, session, CommandUnusualEasyLogin, tlv.BuildNTUnusualEasyLoginBody, tlv.ParseNTUnusualEasyLogin)
}

func EasyLogin(ctx context.Context, dispatcher *service.Dispatcher, appInfo common.AppInfo, session *common.SessionStore) (NTLoginResult, error) {
	return service.CallNoInput(ctx, dispatcher, NewEasyLoginService(appInfo, session))
}

func UnusualEasyLogin(ctx context.Context, dispatcher *service.Dispatcher, appInfo common.AppInfo, session *common.SessionStore) (NTLoginResult, error) {
	return service.CallNoInput(ctx, dispatcher, NewUnusualEasyLoginService(appInfo, session))
}
