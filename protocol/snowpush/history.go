package snowpush

import (
	"context"
	"fmt"
	"sort"
	"time"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

const historyNotYetStored = 100000301

// Service owns transport-bound history and receipt operations. Sleep is
// injectable so bounded receipt retries can be tested without real timers.
type Service struct {
	Sender  PacketSender
	Deps    Dependencies
	Timeout time.Duration
	Sleep   func(context.Context, time.Duration) error
}

func NewService(sender PacketSender, deps Dependencies) *Service {
	return &Service{Sender: sender, Deps: deps, Timeout: 5 * time.Second}
}

func requirePacketResponse(result PacketResult, command string) ([]byte, error) {
	if !result.Success {
		message := result.ErrorMessage
		if message == "" {
			message = "unknown transport error"
		}
		return nil, fmt.Errorf("snowpush: %s transport failed: %s", command, message)
	}
	if !result.GotResponse || len(result.ResponseData) == 0 {
		return nil, fmt.Errorf("snowpush: %s response is empty", command)
	}
	return result.ResponseData, nil
}

func (s *Service) send(ctx context.Context, command string, request []byte) (PacketResult, error) {
	if s.Sender == nil {
		return PacketResult{}, fmt.Errorf("snowpush: %s sender is required", command)
	}
	timeout := s.Timeout
	if timeout == 0 {
		timeout = 5 * time.Second
	}
	result, err := s.Sender.SendPacket(ctx, command, request, timeout)
	if err != nil {
		return PacketResult{}, fmt.Errorf("snowpush: %s transport failed: %w", command, err)
	}
	return result, nil
}

// FetchGroupMessageRange fetches one inclusive sequence window, applies the
// same group decoder and message filter as live pushes, and sorts oldest first.
func (s *Service) FetchGroupMessageRange(ctx context.Context, groupUin, startSeq, endSeq int64) ([]*GroupMessage, error) {
	if groupUin <= 0 || endSeq <= 0 || startSeq > endSeq {
		return []*GroupMessage{}, nil
	}
	if startSeq < 0 || startSeq > 0xffffffff || endSeq > 0xffffffff || groupUin > 0xffffffff {
		return nil, fmt.Errorf("snowpush: SsoGetGroupMsg range is invalid")
	}
	request, err := encode(schemas.GetGroupMsgSsoGetGroupMsgSchema, wire.Message{
		"info": wire.Message{
			"groupUin":      uint32(groupUin),
			"startSequence": uint32(startSeq),
			"endSequence":   uint32(endSeq),
		},
		"direction": true,
	}, "SsoGetGroupMsg")
	if err != nil {
		return nil, err
	}
	result, err := s.send(ctx, SsoGetGroupMsgCmd, request)
	if err != nil {
		return nil, err
	}
	responseData, err := requirePacketResponse(result, "SsoGetGroupMsg")
	if err != nil {
		return nil, err
	}
	response, err := decode(schemas.GetGroupMsgSsoGetGroupMsgResponseSchema, responseData, "SsoGetGroupMsgResponse")
	if err != nil {
		return nil, err
	}
	body, _ := child(response, "body")
	messages := children(body, "messages")
	out := make([]*GroupMessage, 0, len(messages))
	for index, message := range messages {
		pushCtx, err := BuildContextFromMessage(message, s.Deps.SelfUin, s.Deps, true)
		if err != nil {
			return nil, err
		}
		if pushCtx == nil {
			return nil, fmt.Errorf("snowpush: SsoGetGroupMsg response message %d has no content head (group=%d range=%d-%d)", index, groupUin, startSeq, endSeq)
		}
		// QQ null/deleted roam records have neither sender nor timestamp. Do
		// not match localized placeholder text such as "[已删除]".
		if pushCtx.FromUin <= 0 && pushCtx.Head.Timestamp <= 0 {
			continue
		}
		events, err := DecodeGroupMessage(pushCtx)
		if err != nil {
			return nil, err
		}
		for _, raw := range events {
			event, ok := raw.(*GroupMessage)
			if !ok {
				return nil, fmt.Errorf("snowpush: SsoGetGroupMsg response message %d decoded as %s", index, raw.CommonFields().Kind)
			}
			if event.MsgSeq <= 0 {
				return nil, fmt.Errorf("snowpush: SsoGetGroupMsg response message %d has invalid sequence %d (group=%d range=%d-%d)", index, event.MsgSeq, groupUin, startSeq, endSeq)
			}
			if event.GroupId != groupUin {
				return nil, fmt.Errorf("snowpush: SsoGetGroupMsg response message %d belongs to group %d (expected=%d range=%d-%d)", index, event.GroupId, groupUin, startSeq, endSeq)
			}
			if !keepDecodedMessage(pushCtx, event.Elements) {
				continue
			}
			out = append(out, event)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].MsgSeq < out[j].MsgSeq })
	return out, nil
}

func (s *Service) decodeC2cMessages(messages []wire.Message, source string) ([]*FriendMessage, error) {
	out := make([]*FriendMessage, 0, len(messages))
	for index, message := range messages {
		pushCtx, err := BuildContextFromMessage(message, s.Deps.SelfUin, s.Deps, true)
		if err != nil {
			return nil, err
		}
		if pushCtx == nil {
			return nil, fmt.Errorf("snowpush: %s response contains a message without a content head", source)
		}
		// The shared filter also owns C2C control classification. Consult it
		// before body decoding so malformed control payloads are skipped rather
		// than surfaced as rich-body failures.
		if pushCtx.Deps.Filter != nil && classify(pushCtx, nil) == DropControl {
			continue
		}
		events, err := DecodeFriendMessage(pushCtx)
		if err != nil {
			return nil, err
		}
		for _, raw := range events {
			event, ok := raw.(*FriendMessage)
			if !ok {
				continue
			}
			if !keepDecodedMessage(pushCtx, event.Elements) {
				continue
			}
			if !event.SequenceAuthoritative || event.NtMsgSeq <= 0 {
				return nil, fmt.Errorf("snowpush: %s message %d is missing the canonical NT sequence (clientSeq=%d from=%d time=%d)", source, index, event.ClientSeq, event.SenderUin, event.Time)
			}
			out = append(out, event)
		}
	}
	return out, nil
}

// FetchC2cMessageRange fetches one inclusive canonical NT-sequence window.
func (s *Service) FetchC2cMessageRange(ctx context.Context, friendUid string, startSeq, endSeq int64) ([]*FriendMessage, error) {
	if friendUid == "" || endSeq <= 0 || startSeq > endSeq {
		return []*FriendMessage{}, nil
	}
	if startSeq < 0 || startSeq > 0xffffffff || endSeq > 0xffffffff {
		return nil, fmt.Errorf("snowpush: SsoGetC2cMsg range is invalid")
	}
	request, err := encode(schemas.GetC2cMsgSsoGetC2cMsgSchema, wire.Message{
		"friendUid":     friendUid,
		"startSequence": uint32(startSeq),
		"endSequence":   uint32(endSeq),
	}, "SsoGetC2cMsg")
	if err != nil {
		return nil, err
	}
	result, err := s.send(ctx, SsoGetC2cMsgCmd, request)
	if err != nil {
		return nil, err
	}
	responseData, err := requirePacketResponse(result, "SsoGetC2cMsg")
	if err != nil {
		return nil, err
	}
	response, err := decode(schemas.GetC2cMsgSsoGetC2cMsgResponseSchema, responseData, "SsoGetC2cMsgResponse")
	if err != nil {
		return nil, err
	}
	if responseUid := stringField(response, "friendUid"); responseUid != "" && responseUid != friendUid {
		return nil, fmt.Errorf("snowpush: SsoGetC2cMsg response friend uid mismatch: %s", responseUid)
	}
	out, err := s.decodeC2cMessages(children(response, "messages"), "SsoGetC2cMsg")
	if err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].NtMsgSeq < out[j].NtMsgSeq })
	return out, nil
}

type RoamCursor struct {
	Time   int64 `json:"time"`
	Random int64 `json:"random"`
}

type C2cRoamPage struct {
	Messages   []*FriendMessage `json:"messages"`
	Cursor     RoamCursor       `json:"cursor"`
	IsComplete bool             `json:"isComplete"`
}

// FetchC2cRoamMessagePage fetches one timestamp/random cursor page. The
// server-end result is distinguished from transport and business failures.
func (s *Service) FetchC2cRoamMessagePage(ctx context.Context, friendUid string, beforeTime int64, count int64, beforeRandom ...int64) (C2cRoamPage, error) {
	if friendUid == "" {
		return C2cRoamPage{}, fmt.Errorf("snowpush: SsoGetRoamMsg friend uid is required")
	}
	if beforeTime < 0 || beforeTime > 0xffffffff {
		return C2cRoamPage{}, fmt.Errorf("snowpush: SsoGetRoamMsg cursor time is invalid: %d", beforeTime)
	}
	random := int64(0)
	if len(beforeRandom) != 0 {
		random = beforeRandom[0]
	}
	if random < 0 || random > 0xffffffff {
		return C2cRoamPage{}, fmt.Errorf("snowpush: SsoGetRoamMsg cursor random is invalid: %d", random)
	}
	if count < 1 || count > 200 {
		return C2cRoamPage{}, fmt.Errorf("snowpush: SsoGetRoamMsg count is invalid: %d", count)
	}
	request, err := encode(schemas.GetC2cMsgSsoGetRoamMsgSchema, wire.Message{
		"friendUid": friendUid,
		"time":      uint32(beforeTime),
		"random":    uint32(random),
		"count":     uint32(count),
		"direction": true,
	}, "SsoGetRoamMsg")
	if err != nil {
		return C2cRoamPage{}, err
	}
	result, err := s.send(ctx, SsoGetRoamMsgCmd, request)
	if err != nil {
		return C2cRoamPage{}, err
	}
	responseData, err := requirePacketResponse(result, "SsoGetRoamMsg")
	if err != nil {
		return C2cRoamPage{}, err
	}
	response, err := decode(schemas.GetC2cMsgSsoGetRoamMsgResponseSchema, responseData, "SsoGetRoamMsgResponse")
	if err != nil {
		return C2cRoamPage{}, err
	}
	if int64Field(response, "result") == historyNotYetStored {
		return C2cRoamPage{Messages: []*FriendMessage{}, Cursor: RoamCursor{}, IsComplete: true}, nil
	}
	if code := int64Field(response, "result"); code != 0 {
		message := stringField(response, "errorMessage")
		if message != "" {
			return C2cRoamPage{}, fmt.Errorf("snowpush: SsoGetRoamMsg failed: result=%d %s", code, message)
		}
		return C2cRoamPage{}, fmt.Errorf("snowpush: SsoGetRoamMsg failed: result=%d", code)
	}
	if responseUid := stringField(response, "friendUid"); responseUid != "" && responseUid != friendUid {
		return C2cRoamPage{}, fmt.Errorf("snowpush: SsoGetRoamMsg response friend uid mismatch: %s", responseUid)
	}
	messages, err := s.decodeC2cMessages(children(response, "messages"), "SsoGetRoamMsg")
	if err != nil {
		return C2cRoamPage{}, err
	}
	sort.SliceStable(messages, func(i, j int) bool {
		if messages[i].NtMsgSeq != messages[j].NtMsgSeq {
			return messages[i].NtMsgSeq < messages[j].NtMsgSeq
		}
		return messages[i].Time < messages[j].Time
	})
	return C2cRoamPage{
		Messages:   messages,
		Cursor:     RoamCursor{Time: int64Field(response, "timestamp"), Random: int64Field(response, "random")},
		IsComplete: boolField(response, "isComplete"),
	}, nil
}
