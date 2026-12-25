package androidlogin

import (
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

func TestParseThirdPartyUIDUsesKotlinNestedDefaults(t *testing.T) {
	for _, payload := range [][]byte{
		nil,
		mustMarshalThirdPartyPart(t, wire.Message{"commonInfo": wire.Message{}}),
		mustMarshalThirdPartyPart(t, wire.Message{"commonInfo": wire.Message{"rspNT": wire.Message{}}}),
	} {
		uid, err := parseThirdPartyUID(payload)
		if err != nil || uid != "" {
			t.Fatalf("parseThirdPartyUID(%x) = %q, %v; want empty default UID", payload, uid, err)
		}
	}
	uid, err := parseThirdPartyUID(mustMarshalThirdPartyPart(t, wire.Message{
		"commonInfo": wire.Message{"rspNT": wire.Message{"uid": "real-uid"}},
	}))
	if err != nil || uid != "real-uid" {
		t.Fatalf("UID = %q, %v", uid, err)
	}
}

func mustMarshalThirdPartyPart(t *testing.T, value wire.Message) []byte {
	t.Helper()
	payload, err := wire.Marshal(acidifyschemas.SystemAndroidThirdPartyLoginResponseSchema, value)
	if err != nil {
		t.Fatal(err)
	}
	return payload
}
