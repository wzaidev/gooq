package ext

import (
	"context"
	"strconv"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

type GetPskeyParams struct {
	DomainList []string
}

type GetPskeyResult struct {
	DomainPskeyMap map[string]string
}

var GetPskey = NewExtensionService(NewOidbCallSpec(0x102a, 0,
	proton.OidbActionsBaseOidbGetPskeyReqSchema,
	proton.OidbActionsBaseOidbGetPskeyRespSchema,
	func(_ context.Context, _ *Context, p GetPskeyParams) (wire.Message, error) {
		return wire.Message{"domainList": p.DomainList}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (GetPskeyResult, error) {
		result := GetPskeyResult{DomainPskeyMap: make(map[string]string)}
		for _, item := range Messages(body, "pskeyItems") {
			domain, pskey := String(item, "domain"), String(item, "pskey")
			if domain != "" && pskey != "" {
				// Map assignment deliberately keeps the last duplicate, as does
				// JavaScript's Map.set in the SnowLuma service.
				result.DomainPskeyMap[domain] = pskey
			}
		}
		return result, nil
	}))

type ClientKeyInfo struct {
	ClientKey  string
	KeyIndex   string
	ExpireTime string
}

var ForceFetchClientKey = NewExtensionService(NewOidbCallSpec(0x102a, 1,
	proton.OidbActionsBaseOidbClientKeyReqSchema,
	proton.OidbActionsBaseOidbClientKeyRespSchema,
	func(_ context.Context, _ *Context, _ NoInput) (wire.Message, error) {
		return wire.Message{}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (ClientKeyInfo, error) {
		keyIndex := Uint32(body, "keyIndex")
		if keyIndex == 0 {
			keyIndex = 19
		}
		expireTime := Uint32(body, "expireTime")
		if expireTime == 0 {
			expireTime = 1800
		}
		return ClientKeyInfo{
			ClientKey:  String(body, "clientKey"),
			KeyIndex:   strconv.FormatUint(uint64(keyIndex), 10),
			ExpireTime: strconv.FormatUint(uint64(expireTime), 10),
		}, nil
	}))

func init() {
	DefaultRegistry.MustRegister("web", "get-pskey", GetPskey)
	DefaultRegistry.MustRegister("web", "force-fetch-client-key", ForceFetchClientKey)
}
