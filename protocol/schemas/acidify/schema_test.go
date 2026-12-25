package schemas

import (
	"bytes"
	"testing"

	"github.com/wzaidev/gooq/wire"
)

func TestGeneratedNestedFixedPackedAndMapSchemas(t *testing.T) {
	ip, ok := MessageMediaFetchHighwayInfoRespIpAddrSchema.Field("ip")
	if !ok || ip.Kind != wire.Fixed32 {
		t.Fatalf("@ProtoType(FIXED) was not preserved: %#v", ip)
	}
	serviceTypes, ok := MessageMediaFetchHighwayInfoReqBodySchema.Field("serviceTypes")
	if !ok || !serviceTypes.Packed || serviceTypes.Kind != wire.Int32 {
		t.Fatalf("@ProtoPacked was not preserved: %#v", serviceTypes)
	}
	nested, ok := MessageElemCustomFacePbReserve1Schema.Field("field21")
	if !ok || nested.MessageSchema() != MessageElemCustomFacePbReserve1PbReserve2Schema {
		t.Fatal("multiply nested class reference did not resolve")
	}
	if MessageExtraGroupGeneral0x2DCBodySchema == nil {
		t.Fatal("serializable class inside a non-serializable wrapper was not generated")
	}
	mapField, ok := SystemSsoInfoSyncReqNormalConfigSchema.Field("intCfg")
	if !ok || mapField.MessageSchema() != SystemSsoInfoSyncReqNormalConfigIntCfgEntrySchema {
		t.Fatal("map entry reference did not resolve")
	}
	key, _ := SystemSsoInfoSyncReqNormalConfigIntCfgEntrySchema.Field("key")
	value, _ := SystemSsoInfoSyncReqNormalConfigIntCfgEntrySchema.Field("value")
	if key.Number != 1 || value.Number != 2 || key.Kind != wire.Int32 || value.Kind != wire.Int32 {
		t.Fatalf("invalid map entry: key=%#v value=%#v", key, value)
	}
}

func TestGeneratedRecursiveSchemaRoundTrip(t *testing.T) {
	field, ok := MessageElemSourceMsgSchema.Field("elems")
	if !ok || field.MessageSchema() != MessageElemSchema {
		t.Fatal("cross-file recursive reference did not resolve")
	}
	encoded, err := wire.Marshal(MessageElemSourceMsgSchema, wire.Message{
		"elems": []wire.Message{{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []byte{0x2a, 0}; !bytes.Equal(encoded, want) {
		t.Fatalf("got %x, want %x", encoded, want)
	}
	decoded, err := wire.Unmarshal(MessageElemSourceMsgSchema, encoded)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(decoded["elems"].([]wire.Message)); got != 1 {
		t.Fatalf("decoded %d recursive elements, want 1", got)
	}
}
