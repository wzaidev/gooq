package systemservice

import (
	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

// FetchPSKey fetches p_skey values for the requested domains. The returned map
// preserves every domain/key entry supplied by the server.
var FetchPSKey = service.NewOIDBService(0x102a, 0, false, func(domains []string) ([]byte, error) {
	return wire.Marshal(acidifyschemas.OidbFetchPsKeyReqSchema, wire.Message{
		"domains": domains,
	})
}, func(payload []byte) (map[string]string, error) {
	response, err := wire.Unmarshal(acidifyschemas.OidbFetchPsKeyRespSchema, payload)
	if err != nil {
		return nil, err
	}
	keys := make(map[string]string)
	for _, entry := range childMessages(response, "psKeyEntries") {
		domain, _ := entry["key"].(string)
		key, _ := entry["value"].(string)
		keys[domain] = key
	}
	return keys, nil
})
