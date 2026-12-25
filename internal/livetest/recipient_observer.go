package livetest

import (
	"context"
	"errors"

	"github.com/wzaidev/gooq/client"
	"github.com/wzaidev/gooq/message"
)

var (
	ErrRecipientProbeUnavailable = errors.New("livetest: exact recipient probe metadata is unavailable")
	ErrRecipientObserverIdentity = errors.New("livetest: recipient observer identity does not match the designated recipient")
	ErrRecipientProbeAmbiguous   = errors.New("livetest: recipient probe matched multiple history records")
)

// RecipientHistoryClient is the real recipient-side history surface. It does
// not create or authorize a session; callers must supply their separately
// authorized, online recipient client.
type RecipientHistoryClient interface {
	UIN() (int64, error)
	GetFriendHistoryMessages(context.Context, int64, int, *int64) (message.BotHistoryMessages, error)
}

var _ RecipientHistoryClient = (*client.PCClient)(nil)

// HistoryRecipientObserver correlates one accepted send with at most one record
// in the recipient's latest friend-history page. A miss is only "not observed",
// never proof of non-delivery. The observer deliberately has no constructor
// side effects and is not installed by default.
type HistoryRecipientObserver struct {
	Client RecipientHistoryClient
}

var _ RecipientObserver = (*HistoryRecipientObserver)(nil)

func (o *HistoryRecipientObserver) ObserveRecipient(ctx context.Context, query RecipientQuery) (bool, error) {
	if o == nil || o.Client == nil {
		return false, ErrRecipientProbeUnavailable
	}
	if query.SenderUIN <= 0 || query.RecipientUIN <= 0 || query.SenderUIN == query.RecipientUIN ||
		query.ClientSequence == nil || query.Random == nil {
		return false, ErrRecipientProbeUnavailable
	}
	recipientUIN, err := o.Client.UIN()
	if err != nil {
		return false, err
	}
	if recipientUIN != query.RecipientUIN {
		return false, ErrRecipientObserverIdentity
	}

	// Keep the lookup bounded. GetFriendHistoryMessages obtains the latest real
	// sequence when startSequence is nil; no sequence or MsgInfo is synthesized.
	history, err := o.Client.GetFriendHistoryMessages(ctx, query.SenderUIN, 30, nil)
	if err != nil {
		return false, err
	}
	matches := 0
	for i := range history.Messages {
		if matchesRecipientProbe(query, &history.Messages[i]) {
			matches++
		}
	}
	if matches > 1 {
		return false, ErrRecipientProbeAmbiguous
	}
	return matches == 1, nil
}

func matchesRecipientProbe(query RecipientQuery, incoming *message.BotIncomingMessage) bool {
	if incoming == nil || query.ClientSequence == nil || query.Random == nil {
		return false
	}
	// Acidify's friend-message model exposes contentHead.clientSequence as
	// Sequence (its ClientSequence field is the distinct contentHead.sequence).
	// On the recipient session PeerUIN is the sender; a sender-side self echo has
	// PeerUIN equal to the recipient and therefore cannot satisfy this match.
	return incoming.Scene == message.MessageSceneFriend &&
		incoming.SenderUIN == query.SenderUIN &&
		incoming.PeerUIN == query.SenderUIN &&
		incoming.Sequence == *query.ClientSequence &&
		incoming.Random == *query.Random &&
		incoming.Timestamp == query.SendTime
}
