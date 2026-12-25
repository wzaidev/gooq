package ext

import (
	"context"
	"reflect"
	"testing"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func TestGroupCategoryTagRealServices(t *testing.T) {
	t.Run("fetch tags", func(t *testing.T) {
		sender := successfulSender()
		contractRespond(t, sender, proton.OidbActionsGroupCategoryTagOidbGetGroupCategoryTagsRespSchema, wire.Message{
			"tags": []wire.Message{{"id": uint32(7), "name": "games", "type": uint32(2)}},
		})
		got := invokeContract(t, GetGroupCategoryTags, NewContext(sender), GetGroupCategoryTagsParams{GroupClass: 100})
		want := GroupCategoryTagsResult{Tags: []GroupCategoryTag{{ID: 7, Name: "games", Type: 2}}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("tags = %#v, want %#v", got, want)
		}
		checkContractCall(t, sender, proton.OidbActionsGroupCategoryTagOidbGetGroupCategoryTagsSchema, "OidbSvcTrpcTcp.0x967c_0", 0x967c, 0, false, wire.Message{"groupClass": uint32(100)})
	})

	for _, test := range []struct {
		name    string
		command int32
		invoke  func(*Context) error
		schema  *wire.Schema
	}{
		{"add", 0x967d, func(deps *Context) error {
			_, err := AddGroupCategoryTag.Invoke(context.Background(), deps, ChangeGroupCategoryTagParams{GroupClass: 100, Name: "games"})
			return err
		}, proton.OidbActionsGroupCategoryTagOidbChangeGroupCategoryTagSchema},
		{"delete", 0x967e, func(deps *Context) error {
			_, err := DeleteGroupCategoryTag.Invoke(context.Background(), deps, ChangeGroupCategoryTagParams{GroupClass: 100, Name: "games"})
			return err
		}, proton.OidbActionsGroupCategoryTagOidbChangeGroupCategoryTagSchema},
	} {
		t.Run(test.name, func(t *testing.T) {
			sender := successfulSender()
			if err := test.invoke(NewContext(sender)); err != nil {
				t.Fatal(err)
			}
			checkContractCall(t, sender, test.schema, OidbWireName(test.command, 0), test.command, 0, false, wire.Message{"groupClass": uint32(100), "name": "games"})
		})
	}

	t.Run("invalid changes do not send", func(t *testing.T) {
		for _, params := range []ChangeGroupCategoryTagParams{{GroupClass: 100}, {GroupClass: 0x100000000, Name: "games"}} {
			sender := successfulSender()
			_, err := AddGroupCategoryTag.Invoke(context.Background(), NewContext(sender), params)
			checkContractError(t, err, "")
			if len(sender.calls) != 0 {
				t.Fatal("invalid category tag change sent a packet")
			}
		}
	})
}
