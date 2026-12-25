package systemservice

import (
	"encoding/hex"

	"github.com/wzaidev/gooq/common"
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

// FetchClientKey is Acidify's Lagrange client-key operation. The inner OIDB
// request body is genuinely empty. Client-type enforcement (ensureLagrange in
// Kotlin) must be performed by the eventual client integration.
var FetchClientKey = service.NewOIDBService(0x102a, 1, false, func(service.NoInput) ([]byte, error) {
	return []byte{}, nil
}, func(body []byte) (string, error) {
	response, err := wire.Unmarshal(acidifyschemas.OidbFetchClientKeyRespSchema, body)
	if err != nil {
		return "", err
	}
	clientKey, _ := response["clientKey"].(string)
	return clientKey, nil
})

var androidFetchClientKeyEncodeSchema = explicitDefaultsSchema(acidifyschemas.OidbAndroidFetchClientKeyReqSchema)

// AndroidFetchClientKey constructs Acidify's Kurome client-key operation using
// the app IDs and GUID held by the client. Client-type enforcement
// (ensureKurome in Kotlin) must be performed by the eventual client integration.
func AndroidFetchClientKey(appInfo common.AppInfo, guid []byte) *service.FuncService[service.NoInput, string] {
	guidHex := hex.EncodeToString(guid)
	return service.NewOIDBService(0x9a2, 12, true, func(service.NoInput) ([]byte, error) {
		// Unlike the other Acidify requests, this Kotlin serializer has
		// encodeDefaults=true, so empty field3 and zero field4 are on the wire.
		return wire.Marshal(androidFetchClientKeyEncodeSchema, wire.Message{
			"appId":    appInfo.AppID,
			"field3":   "",
			"field4":   int32(0),
			"guid":     guidHex,
			"subAppId": appInfo.SubAppID,
		})
	}, parseAndroidFetchClientKey)
}

func parseAndroidFetchClientKey(payload []byte) (string, error) {
	response, err := wire.Unmarshal(acidifyschemas.OidbAndroidFetchClientKeyRespSchema, payload)
	if err != nil {
		return "", err
	}
	clientKey, _ := response["clientKey"].([]byte)
	return hex.EncodeToString(clientKey), nil
}
