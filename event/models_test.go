package event

import (
	"strings"
	"testing"
)

func TestPublicEventModelsAndQRCodeString(t *testing.T) {
	events := []Event{
		QRCodeGeneratedEvent{}, QRCodeStateQueryEvent{}, SessionStoreUpdatedEvent{}, AndroidSessionStoreUpdatedEvent{},
		MessageReceiveEvent{}, DatalineMessageReceivedEvent{}, VoiceTranscribedEvent{}, MessageRecallEvent{}, PinChangedEvent{},
		FriendRequestEvent{}, FriendNudgeEvent{}, FriendFileUploadEvent{}, FriendDoNotDisturbChangeEvent{},
		GroupJoinRequestEvent{}, GroupInvitedJoinRequestEvent{}, GroupInvitationEvent{}, GroupAdminChangeEvent{},
		GroupMemberIncreaseEvent{}, GroupMemberDecreaseEvent{}, GroupDisbandEvent{}, GroupMuteEvent{}, GroupWholeMuteEvent{},
		GroupNudgeEvent{}, GroupEssenceMessageChangeEvent{}, GroupSpecialTitleGrantEvent{}, GroupMessageReactionEvent{},
		GroupNameChangeEvent{}, GroupMsgMaskChangeEvent{}, GroupFileUploadEvent{}, BotOfflineEvent{},
	}
	if len(events) != 30 {
		t.Fatalf("public event count = %d", len(events))
	}
	text := QRCodeGeneratedEvent{URL: "https://qr.test", PNG: []byte("secret-png")}.String()
	if !strings.Contains(text, "https://qr.test") || strings.Contains(text, "secret-png") {
		t.Fatalf("QRCodeGeneratedEvent.String() = %q", text)
	}
}
