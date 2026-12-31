package androidlogin

import (
	"testing"

	"github.com/wzaidev/gooq/event"
	"github.com/wzaidev/gooq/message"
)

func TestAndroidClientRecordsIncomingMessageMetaStore(t *testing.T) {
	store := message.NewMetaStore(message.MetaStoreOptions{})
	h := newLoginHarness(t, Options{MessageMetaStore: store})
	defer h.client.eventFlow.Close()
	h.client.emitEvent(event.MessageReceiveEvent{Message: &message.BotIncomingMessage{
		Scene: message.MessageSceneFriend, PeerUIN: 20002, PeerUID: "u_friend",
		Sequence: 9, ClientSequence: 11, Random: 7, Timestamp: 1_800_000_000,
	}})
	msgID, ok := store.ResolveMsgIDBySeq(message.MetaChatFriend, "u_friend", 9)
	if !ok || msgID != "1_u_friend_9" {
		t.Fatalf("resolved msgId = %q, %v", msgID, ok)
	}
}
