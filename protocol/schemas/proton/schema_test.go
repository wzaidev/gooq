package schemas

import (
	"bytes"
	"testing"

	"github.com/wzaidev/gooq/wire"
)

func TestGenericSchemaAndEmptyNestedPresence(t *testing.T) {
	request := ActionSendMessageRequestSchema(ActionSendRichTextSchema)
	bodyField, ok := request.Field("messageBody")
	if !ok {
		t.Fatal("generic request has no messageBody field")
	}
	richTextField, ok := bodyField.MessageSchema().Field("richText")
	if !ok || richTextField.MessageSchema() != ActionSendRichTextSchema {
		t.Fatal("generic argument was not propagated to SendMessageBody")
	}
	encoded, err := wire.Marshal(request, wire.Message{
		"messageBody": wire.Message{"richText": wire.Message{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []byte{0x1a, 2, 0x0a, 0}; !bytes.Equal(encoded, want) {
		t.Fatalf("got %x, want %x", encoded, want)
	}
}

func TestSameNamedMessagesRemainModuleScoped(t *testing.T) {
	if HighwayNTV2CommonHeadSchema == nil || OidbActionsMediaNTV2CommonHeadSchema == nil {
		t.Fatal("same-named module messages were not generated")
	}
	if HighwayNTV2CommonHeadSchema == OidbActionsMediaNTV2CommonHeadSchema {
		t.Fatal("same-named module messages were merged")
	}
}
