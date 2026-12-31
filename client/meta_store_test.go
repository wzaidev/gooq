package client

import (
	"context"
	"testing"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/event"
	"github.com/wzaidev/gooq/message"
)

func TestPCClientRecordsIncomingMessageMetaStore(t *testing.T) {
	store := message.NewMetaStore(message.MetaStoreOptions{})
	client, err := NewPC(context.Background(), common.AppInfoLinux, nil, nil, PCOptions{MessageMetaStore: store})
	if err != nil {
		t.Fatal(err)
	}
	defer client.eventFlow.Close()
	client.emitEvent(event.MessageReceiveEvent{Message: &message.BotIncomingMessage{
		Scene: message.MessageSceneGroup, PeerUIN: 10001, PeerUID: "10001",
		Sequence: 55, ClientSequence: 7, Random: 9, Timestamp: 1_800_000_000,
	}})
	msgID, ok := store.ResolveMsgIDBySeq(message.MetaChatGroup, "10001", 55)
	if !ok || msgID != "2_10001_55" {
		t.Fatalf("resolved msgId = %q, %v", msgID, ok)
	}
}
