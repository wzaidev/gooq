package snowpush

import (
	"context"
	"encoding/binary"
	"fmt"
	"regexp"
	"time"
	"unicode/utf8"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

var (
	realUinPattern = regexp.MustCompile(`^[0-9]{5,10}$`)
	peerUidPattern = regexp.MustCompile(`^u_[A-Za-z0-9_-]+$`)
)

type ClientMessageReceipt struct {
	PeerUid        string `json:"peerUid"`
	ClientSequence int64  `json:"clientSequence"`
	Sequence       int64  `json:"sequence"`
	Timestamp      int64  `json:"timestamp"`
}

func DecodeClientMessageReceipt(pkt Packet, selfUin string) (ClientMessageReceipt, error) {
	if pkt.Source != "client-message" || pkt.ServiceCmd != ClientMessageReceiptCmd || !realUinPattern.MatchString(selfUin) || pkt.Uin != selfUin {
		return ClientMessageReceipt{}, fmt.Errorf("snowpush: Client message receipt has an invalid source or account")
	}
	if pkt.RetCode != 0 {
		return ClientMessageReceipt{}, fmt.Errorf("snowpush: Client message receipt is unavailable (status=%d)", pkt.RetCode)
	}
	body := pkt.Body
	if len(body) < 12 || len(body) > 8+128+65536 {
		return ClientMessageReceipt{}, fmt.Errorf("snowpush: Client message receipt has an invalid length")
	}
	peerLength := int(body[1])
	ackOffset := 8 + peerLength
	if body[0] != 1 || binary.LittleEndian.Uint16(body[2:4]) != 0 || peerLength < 3 || peerLength > 128 || ackOffset >= len(body) || len(body)-ackOffset > 65536 {
		return ClientMessageReceipt{}, fmt.Errorf("snowpush: Client message receipt has an invalid envelope")
	}
	peerBytes := body[8:ackOffset]
	peerUid := string(peerBytes)
	clientSequence := binary.LittleEndian.Uint32(body[4:8])
	if !utf8.Valid(peerBytes) || !peerUidPattern.MatchString(peerUid) || clientSequence == 0 {
		return ClientMessageReceipt{}, fmt.Errorf("snowpush: Client message receipt has an invalid message identity")
	}
	ack, err := decode(schemas.ActionSendMessageResponseSchema, body[ackOffset:], "SendMessageResponse")
	if err != nil {
		return ClientMessageReceipt{}, err
	}
	serverResult, _ := child(ack, "serverResult")
	if int32Field(ack, "result") != 0 || int32Field(ack, "reviewResult") != 0 || int32Field(serverResult, "code") != 0 {
		return ClientMessageReceipt{}, fmt.Errorf("snowpush: Client message was not accepted")
	}
	sequence := int64Field(ack, "privateSequence")
	timestamp := int64Field(ack, "timestamp1")
	if sequence == 0 || timestamp == 0 || int64Field(ack, "groupSequence") != 0 {
		return ClientMessageReceipt{}, fmt.Errorf("snowpush: Client message receipt has no valid private message confirmation")
	}
	return ClientMessageReceipt{
		PeerUid:        peerUid,
		ClientSequence: int64(clientSequence),
		Sequence:       sequence,
		Timestamp:      timestamp,
	}, nil
}

var historyRetryDelays = []time.Duration{100 * time.Millisecond, 250 * time.Millisecond, 500 * time.Millisecond, time.Second, 2 * time.Second}

func sleepContext(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// FetchClientMessage retrieves exactly the confirmed conversation, canonical
// sequence, client sequence and timestamp. Only the explicit not-yet-stored
// response for the same empty conversation is retried, with identical bytes.
func (s *Service) FetchClientMessage(ctx context.Context, receipt ClientMessageReceipt) (*FriendMessage, error) {
	request, err := encode(schemas.GetC2cMsgSsoGetC2cMsgSchema, wire.Message{
		"friendUid":     receipt.PeerUid,
		"startSequence": uint32(receipt.Sequence),
		"endSequence":   uint32(receipt.Sequence),
	}, "Client message lookup")
	if err != nil {
		return nil, err
	}
	var response wire.Message
	for attempt := 0; ; attempt++ {
		// Each transport call gets its own byte slice, matching Buffer.from in
		// SnowLuma and preventing a sender mutation from changing later retries.
		result, err := s.send(ctx, SsoGetC2cMsgCmd, append([]byte(nil), request...))
		if err != nil {
			return nil, err
		}
		responseData, err := requirePacketResponse(result, "Client message lookup")
		if err != nil {
			return nil, err
		}
		response, err = decode(schemas.GetC2cMsgSsoGetC2cMsgResponseSchema, responseData, "Client message lookup response")
		if err != nil {
			return nil, err
		}
		responseUid := stringField(response, "friendUid")
		if responseUid != "" && responseUid != receipt.PeerUid {
			return nil, fmt.Errorf("snowpush: Client message lookup returned another conversation")
		}
		if int64Field(response, "result") == historyNotYetStored && responseUid == receipt.PeerUid && len(children(response, "messages")) == 0 {
			if attempt >= len(historyRetryDelays) {
				return nil, fmt.Errorf("snowpush: Client message history is still unavailable after %d attempts (code=%d)", attempt+1, historyNotYetStored)
			}
			sleep := s.Sleep
			if sleep == nil {
				sleep = sleepContext
			}
			if err := sleep(ctx, historyRetryDelays[attempt]); err != nil {
				return nil, fmt.Errorf("snowpush: Client message lookup retry: %w", err)
			}
			continue
		}
		if code := int64Field(response, "result"); code != 0 {
			return nil, fmt.Errorf("snowpush: Client message lookup failed (code=%d)", code)
		}
		break
	}
	messages := children(response, "messages")
	if len(messages) != 1 {
		return nil, fmt.Errorf("snowpush: Client message lookup expected one message, received %d", len(messages))
	}
	message := messages[0]
	head, hasHead := child(message, "contentHead")
	route, hasRoute := child(message, "responseHead")
	_, hasGroup := child(route, "grp")
	if !hasHead || !hasRoute || int64Field(route, "fromUin") != s.Deps.SelfUin || stringField(route, "toUid") != receipt.PeerUid || int64Field(route, "toUin") == 0 || hasGroup || int64Field(head, "ntMsgSeq") != receipt.Sequence || int64Field(head, "sequence") != receipt.ClientSequence || int64Field(head, "timestamp") != receipt.Timestamp {
		return nil, fmt.Errorf("snowpush: Client message lookup did not match the confirmed message")
	}
	msgType := int64Field(head, "msgType")
	switch msgType {
	case PkgForwardFakePrivateMessage, PkgPrivateMessage, PkgPrivateRecordMessage, PkgPrivateFileMessage:
	default:
		return nil, fmt.Errorf("snowpush: Client message lookup returned an unsupported message type")
	}
	pushCtx, err := BuildContextFromMessage(message, s.Deps.SelfUin, s.Deps, true)
	if err != nil {
		return nil, err
	}
	if pushCtx == nil {
		return nil, fmt.Errorf("snowpush: Client message lookup has no message context")
	}
	events, err := DecodeFriendMessage(pushCtx)
	if err != nil {
		return nil, err
	}
	if len(events) != 1 {
		return nil, fmt.Errorf("snowpush: Client message lookup has no supported message content")
	}
	event, ok := events[0].(*FriendMessage)
	if !ok || classify(pushCtx, event.Elements) != Keep {
		return nil, fmt.Errorf("snowpush: Client message lookup has no supported message content")
	}
	// Without an injected blank/filter implementation, an empty decoder output
	// cannot prove supported content. Real applications should inject the shared
	// filter, which may deliberately return Keep for a valid zero-element type.
	if s.Deps.Filter == nil && len(event.Elements) == 0 {
		return nil, fmt.Errorf("snowpush: Client message lookup has no supported message content")
	}
	return event, nil
}
