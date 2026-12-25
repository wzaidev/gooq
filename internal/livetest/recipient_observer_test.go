package livetest

import (
	"context"
	"errors"
	"testing"

	"github.com/wzaidev/gooq/message"
)

type fakeRecipientHistoryClient struct {
	uin           int64
	uinErr        error
	uinCalls      int
	history       message.BotHistoryMessages
	historyErr    error
	historyCalls  int
	friendUIN     int64
	limit         int
	startSequence *int64
}

func (c *fakeRecipientHistoryClient) UIN() (int64, error) {
	c.uinCalls++
	return c.uin, c.uinErr
}

func (c *fakeRecipientHistoryClient) GetFriendHistoryMessages(_ context.Context, friendUIN int64, limit int, start *int64) (message.BotHistoryMessages, error) {
	c.historyCalls++
	c.friendUIN = friendUIN
	c.limit = limit
	c.startSequence = start
	return c.history, c.historyErr
}

func recipientProbeQuery() RecipientQuery {
	clientSequence := int64(77)
	random := int32(0) // Zero is valid when presence is represented explicitly.
	return RecipientQuery{
		SenderUIN: 10001, RecipientUIN: 10002, Sequence: 77, SendTime: 1234,
		ClientSequence: &clientSequence, Random: &random,
	}
}

func recipientProbeMessage(query RecipientQuery) message.BotIncomingMessage {
	return message.BotIncomingMessage{
		Scene: message.MessageSceneFriend, PeerUIN: query.SenderUIN, SenderUIN: query.SenderUIN,
		Sequence: *query.ClientSequence, Random: *query.Random, Timestamp: query.SendTime,
	}
}

func TestHistoryRecipientObserverExactProbeMatch(t *testing.T) {
	query := recipientProbeQuery()
	historyClient := &fakeRecipientHistoryClient{
		uin: query.RecipientUIN,
		history: message.BotHistoryMessages{Messages: []message.BotIncomingMessage{
			{Scene: message.MessageSceneFriend, PeerUIN: 40004, SenderUIN: 40004, Sequence: 1},
			recipientProbeMessage(query),
		}},
	}
	observer := &HistoryRecipientObserver{Client: historyClient}
	observed, err := observer.ObserveRecipient(context.Background(), query)
	if err != nil || !observed {
		t.Fatalf("exact recipient history probe = %v, %v", observed, err)
	}
	if historyClient.uinCalls != 1 || historyClient.historyCalls != 1 ||
		historyClient.friendUIN != query.SenderUIN || historyClient.limit != 30 || historyClient.startSequence != nil {
		t.Fatalf("unexpected bounded history query: %+v", historyClient)
	}
}

func TestHistoryRecipientObserverRejectsNearMatchesAndSenderEcho(t *testing.T) {
	query := recipientProbeQuery()
	tests := []struct {
		name   string
		mutate func(*message.BotIncomingMessage)
	}{
		{name: "scene", mutate: func(m *message.BotIncomingMessage) { m.Scene = message.MessageSceneGroup }},
		{name: "sender", mutate: func(m *message.BotIncomingMessage) { m.SenderUIN++ }},
		{name: "sender echo", mutate: func(m *message.BotIncomingMessage) { m.PeerUIN = query.RecipientUIN }},
		{name: "client sequence", mutate: func(m *message.BotIncomingMessage) { m.Sequence++ }},
		{name: "random", mutate: func(m *message.BotIncomingMessage) { m.Random++ }},
		{name: "send time", mutate: func(m *message.BotIncomingMessage) { m.Timestamp++ }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			incoming := recipientProbeMessage(query)
			test.mutate(&incoming)
			historyClient := &fakeRecipientHistoryClient{
				uin: query.RecipientUIN, history: message.BotHistoryMessages{Messages: []message.BotIncomingMessage{incoming}},
			}
			observer := &HistoryRecipientObserver{Client: historyClient}
			observed, err := observer.ObserveRecipient(context.Background(), query)
			if err != nil || observed {
				t.Fatalf("near match produced recipient evidence: observed=%v err=%v", observed, err)
			}
		})
	}
}

func TestHistoryRecipientObserverRejectsAmbiguousMatch(t *testing.T) {
	query := recipientProbeQuery()
	incoming := recipientProbeMessage(query)
	historyClient := &fakeRecipientHistoryClient{
		uin:     query.RecipientUIN,
		history: message.BotHistoryMessages{Messages: []message.BotIncomingMessage{incoming, incoming}},
	}
	observer := &HistoryRecipientObserver{Client: historyClient}
	observed, err := observer.ObserveRecipient(context.Background(), query)
	if observed || !errors.Is(err, ErrRecipientProbeAmbiguous) {
		t.Fatalf("duplicate probe match = %v, %v", observed, err)
	}
}

func TestHistoryRecipientObserverFailsClosedBeforeHistory(t *testing.T) {
	t.Run("missing metadata", func(t *testing.T) {
		query := recipientProbeQuery()
		query.ClientSequence = nil
		historyClient := &fakeRecipientHistoryClient{uin: query.RecipientUIN}
		observer := &HistoryRecipientObserver{Client: historyClient}
		observed, err := observer.ObserveRecipient(context.Background(), query)
		if observed || !errors.Is(err, ErrRecipientProbeUnavailable) || historyClient.uinCalls != 0 || historyClient.historyCalls != 0 {
			t.Fatalf("missing metadata was not rejected before I/O: observed=%v err=%v client=%+v", observed, err, historyClient)
		}
	})
	t.Run("wrong recipient session", func(t *testing.T) {
		query := recipientProbeQuery()
		historyClient := &fakeRecipientHistoryClient{uin: query.RecipientUIN + 1}
		observer := &HistoryRecipientObserver{Client: historyClient}
		observed, err := observer.ObserveRecipient(context.Background(), query)
		if observed || !errors.Is(err, ErrRecipientObserverIdentity) || historyClient.historyCalls != 0 {
			t.Fatalf("wrong recipient session was used: observed=%v err=%v calls=%d", observed, err, historyClient.historyCalls)
		}
	})
	t.Run("nil client", func(t *testing.T) {
		observer := &HistoryRecipientObserver{}
		observed, err := observer.ObserveRecipient(context.Background(), recipientProbeQuery())
		if observed || !errors.Is(err, ErrRecipientProbeUnavailable) {
			t.Fatalf("nil client = %v, %v", observed, err)
		}
	})
}

func TestHistoryRecipientObserverPropagatesRealLookupErrors(t *testing.T) {
	query := recipientProbeQuery()
	uinErr := errors.New("recipient identity unavailable")
	historyClient := &fakeRecipientHistoryClient{uinErr: uinErr}
	observer := &HistoryRecipientObserver{Client: historyClient}
	if observed, err := observer.ObserveRecipient(context.Background(), query); observed || !errors.Is(err, uinErr) || historyClient.historyCalls != 0 {
		t.Fatalf("identity error = %v, %v", observed, err)
	}

	historyErr := errors.New("recipient history unavailable")
	historyClient = &fakeRecipientHistoryClient{uin: query.RecipientUIN, historyErr: historyErr}
	observer = &HistoryRecipientObserver{Client: historyClient}
	if observed, err := observer.ObserveRecipient(context.Background(), query); observed || !errors.Is(err, historyErr) {
		t.Fatalf("history error = %v, %v", observed, err)
	}
}
