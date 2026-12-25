package androidlogin

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
	"strconv"

	"github.com/wzaidev/gooq/message"
	"github.com/wzaidev/gooq/protocol/service"
	messageservice "github.com/wzaidev/gooq/protocol/service/message"
	"github.com/wzaidev/gooq/wire"
)

// MessageSendOptions allows callers to supply the client sequence and random
// metadata used for IM correlation. Nil fields are generated independently.
type MessageSendOptions struct {
	ClientSequence *int64
	Random         *int32
}

type MessageSendError struct {
	ResultCode   int32
	ErrorMessage string
}

func (e *MessageSendError) Error() string {
	return fmt.Sprintf("Message sending failed with code %d: %s", e.ResultCode, e.ErrorMessage)
}

func randomMessageInt64() (int64, error) {
	var data [8]byte
	if _, err := rand.Read(data[:]); err != nil {
		return 0, err
	}
	return int64(binary.BigEndian.Uint64(data[:])), nil
}

func randomMessageInt32() (int32, error) {
	var data [4]byte
	if _, err := rand.Read(data[:]); err != nil {
		return 0, err
	}
	return int32(binary.BigEndian.Uint32(data[:])), nil
}

func (b *AndroidBot) sendSequence(options MessageSendOptions) (int64, int32, error) {
	var sequence int64
	var random int32
	var err error
	if options.ClientSequence != nil {
		sequence = *options.ClientSequence
	} else {
		sequence, err = randomMessageInt64()
	}
	if err != nil {
		return 0, 0, err
	}
	if options.Random != nil {
		random = *options.Random
	} else {
		random, err = randomMessageInt32()
	}
	return sequence, random, err
}

func (b *AndroidBot) buildOptions(scene message.MessageScene, peerUin int64, peerUid string) message.BuildOptions {
	_, selfUID := b.sessionIdentity()
	return message.BuildOptions{
		Scene: scene, PeerUIN: peerUin, PeerUID: peerUid, BotUID: selfUID,
		UIDResolver: message.UIDResolverFunc(func(ctx context.Context, uin int64) (string, error) {
			return b.GetUidByUin(ctx, uin)
		}),
		ReplyResolver:   message.ReplyResolverFunc(b.resolveReply),
		FaceDetails:     b.FaceDetails(),
		MediaUploader:   b.MediaUploader(),
		ForwardUploader: message.ForwardUploaderFunc(b.uploadForward),
	}
}

func (b *AndroidBot) SendFriendMessage(ctx context.Context, friendUin int64, segments []message.OutgoingSegment, options MessageSendOptions) (message.BotOutgoingMessageResult, error) {
	friendUID, err := b.GetUidByUin(ctx, friendUin)
	if err != nil {
		return message.BotOutgoingMessageResult{}, err
	}
	sequence, random, err := b.sendSequence(options)
	if err != nil {
		return message.BotOutgoingMessageResult{}, err
	}
	elems, err := message.BuildElements(ctx, segments, b.buildOptions(message.MessageSceneFriend, friendUin, friendUID))
	if err != nil {
		return message.BotOutgoingMessageResult{}, err
	}
	request := messageservice.SendFriendMessageRequest{
		FriendUin: friendUin, FriendUid: friendUID, Elems: elems, ClientSequence: sequence, Random: random,
	}
	response, err := service.Call(ctx, b.Dispatcher, messageservice.SendFriendMessage(request), request)
	if err != nil {
		return message.BotOutgoingMessageResult{}, err
	}
	if response.Result != 0 {
		return message.BotOutgoingMessageResult{}, &MessageSendError{ResultCode: response.Result, ErrorMessage: response.ErrMsg}
	}
	return message.BotOutgoingMessageResult{
		Sequence: response.Sequence, SendTime: response.SendTime, ClientSequence: &sequence, Random: &random,
	}, nil
}

func (b *AndroidBot) SendGroupMessage(ctx context.Context, groupUin int64, segments []message.OutgoingSegment, options MessageSendOptions) (message.BotOutgoingMessageResult, error) {
	sequence, random, err := b.sendSequence(options)
	if err != nil {
		return message.BotOutgoingMessageResult{}, err
	}
	elems, err := message.BuildElements(ctx, segments, b.buildOptions(message.MessageSceneGroup, groupUin, strconv.FormatInt(groupUin, 10)))
	if err != nil {
		return message.BotOutgoingMessageResult{}, err
	}
	request := messageservice.SendGroupMessageRequest{GroupUin: groupUin, Elems: elems, ClientSequence: sequence, Random: random}
	response, err := service.Call(ctx, b.Dispatcher, messageservice.SendGroupMessage(request), request)
	if err != nil {
		return message.BotOutgoingMessageResult{}, err
	}
	if response.Result != 0 {
		return message.BotOutgoingMessageResult{}, &MessageSendError{ResultCode: response.Result, ErrorMessage: response.ErrMsg}
	}
	return message.BotOutgoingMessageResult{
		Sequence: response.Sequence, SendTime: response.SendTime, ClientSequence: &sequence, Random: &random,
	}, nil
}

func (b *AndroidBot) parseOptions() message.ParseOptions {
	selfUIN, _ := b.sessionIdentity()
	return message.ParseOptions{SelfUIN: selfUIN, FaceDetails: b.FaceDetails()}
}

func (b *AndroidBot) GetFriendHistoryMessages(ctx context.Context, friendUin int64, limit int, startSequence *int64) (message.BotHistoryMessages, error) {
	if limit < 1 || limit > 30 {
		return message.BotHistoryMessages{}, errors.New("limit 必须在 1 到 30 之间")
	}
	uid, err := b.GetUidByUin(ctx, friendUin)
	if err != nil {
		return message.BotHistoryMessages{}, err
	}
	end := startSequence
	if end == nil {
		latest, err := service.Call(ctx, b.Dispatcher, messageservice.GetFriendLatestSequence(uid), uid)
		if err != nil {
			return message.BotHistoryMessages{}, err
		}
		end = &latest
	}
	start := *end - int64(limit) + 1
	if start < 1 {
		start = 1
	}
	request := messageservice.FetchFriendMessagesRequest{PeerUid: uid, StartSequence: start, EndSequence: *end}
	rawMessages, err := service.Call(ctx, b.Dispatcher, messageservice.FetchFriendMessages(request), request)
	if err != nil {
		return message.BotHistoryMessages{}, err
	}
	messages := make([]message.BotIncomingMessage, 0, len(rawMessages))
	for _, raw := range rawMessages {
		parsed, err := message.ParseMessage(raw, b.parseOptions())
		if err != nil {
			return message.BotHistoryMessages{}, err
		}
		if parsed != nil {
			messages = append(messages, *parsed)
		}
	}
	result := message.BotHistoryMessages{Messages: messages}
	if start > 1 {
		next := start - 1
		result.NextStartSequence = &next
	}
	return result, nil
}

func (b *AndroidBot) GetGroupHistoryMessages(ctx context.Context, groupUin int64, limit int, startSequence *int64) (message.BotHistoryMessages, error) {
	if limit < 1 || limit > 30 {
		return message.BotHistoryMessages{}, errors.New("limit 必须在 1 到 30 之间")
	}
	end := startSequence
	if end == nil {
		extra, err := b.FetchGroupExtraInfo(ctx, groupUin)
		if err != nil {
			return message.BotHistoryMessages{}, err
		}
		end = &extra.LatestMessageSeq
	}
	start := *end - int64(limit) + 1
	if start < 1 {
		start = 1
	}
	request := messageservice.FetchGroupMessagesRequest{GroupUin: groupUin, StartSequence: start, EndSequence: *end}
	rawMessages, err := service.Call(ctx, b.Dispatcher, messageservice.FetchGroupMessages(request), request)
	if err != nil {
		return message.BotHistoryMessages{}, err
	}
	messages := make([]message.BotIncomingMessage, 0, len(rawMessages))
	for _, raw := range rawMessages {
		parsed, err := message.ParseMessage(raw, b.parseOptions())
		if err != nil {
			return message.BotHistoryMessages{}, err
		}
		if parsed != nil {
			messages = append(messages, *parsed)
		}
	}
	result := message.BotHistoryMessages{Messages: messages}
	if start > 1 {
		next := start - 1
		result.NextStartSequence = &next
	}
	return result, nil
}

func (b *AndroidBot) resolveReply(ctx context.Context, request message.ReplyRequest) (*message.BotIncomingMessage, error) {
	sequence := request.Sequence
	if request.Scene == message.MessageSceneFriend {
		history, err := b.GetFriendHistoryMessages(ctx, request.PeerUIN, 1, &sequence)
		if err != nil {
			return nil, err
		}
		if len(history.Messages) == 0 {
			return nil, nil
		}
		return &history.Messages[0], nil
	}
	history, err := b.GetGroupHistoryMessages(ctx, request.PeerUIN, 1, &sequence)
	if err != nil {
		return nil, err
	}
	if len(history.Messages) == 0 {
		return nil, nil
	}
	return &history.Messages[0], nil
}

func (b *AndroidBot) uploadForward(ctx context.Context, request message.ForwardUploadRequest) (string, error) {
	scene := messageservice.MessageSceneGroup
	if request.Scene == message.MessageSceneFriend {
		scene = messageservice.MessageSceneFriend
	}
	keys := make([]string, 0, len(request.NestedForwardTrace))
	for key := range request.NestedForwardTrace {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	trace := make([]messageservice.ForwardTrace, 0, len(keys))
	for _, key := range keys {
		trace = append(trace, messageservice.ForwardTrace{FileName: key, Messages: request.NestedForwardTrace[key]})
	}
	input := messageservice.SendLongMessageRequest{
		Scene: scene, PeerUin: request.PeerUIN, PeerUid: request.PeerUID, OS: b.AppInfo.OS,
		Messages: request.Messages, NestedForwardTrace: trace,
	}
	return service.Call(ctx, b.Dispatcher, messageservice.SendLongMessage(input), input)
}

func (b *AndroidBot) GetForwardedMessages(ctx context.Context, resID string) ([]message.BotForwardedMessage, error) {
	outerResID, targetFileName := messageservice.DecodeResID(resID)
	_, selfUID := b.sessionIdentity()
	input := messageservice.RecvLongMessageRequest{ResId: outerResID, SelfUID: selfUID, OS: b.AppInfo.OS}
	items, err := service.Call(ctx, b.Dispatcher, messageservice.RecvLongMessage(input), input)
	if err != nil {
		return nil, err
	}
	rawMessages := items[targetFileName]
	if len(rawMessages) == 0 {
		return []message.BotForwardedMessage{}, nil
	}
	available := make([]string, 0, len(items))
	for name := range items {
		available = append(available, name)
	}
	sort.Strings(available)
	options := b.parseOptions()
	options.ForwardOuterResID = outerResID
	options.ForwardAvailableFileNames = available
	result := make([]message.BotForwardedMessage, 0, len(rawMessages))
	for _, raw := range rawMessages {
		parsed, err := message.ParseForwardedMessage(raw, options)
		if err != nil {
			return nil, err
		}
		if parsed != nil {
			result = append(result, *parsed)
		}
	}
	return result, nil
}

func (b *AndroidBot) RecallFriendMessage(ctx context.Context, friendUin, sequence int64) error {
	uid, err := b.GetUidByUin(ctx, friendUin)
	if err != nil {
		return err
	}
	fetch := messageservice.FetchFriendMessagesRequest{PeerUid: uid, StartSequence: sequence, EndSequence: sequence}
	messages, err := service.Call(ctx, b.Dispatcher, messageservice.FetchFriendMessages(fetch), fetch)
	if err != nil {
		return err
	}
	if len(messages) == 0 {
		return errors.New("消息不存在")
	}
	head, ok := messages[0]["contentHead"].(wire.Message)
	if !ok {
		return errors.New("androidlogin: message is missing contentHead")
	}
	random, _ := head["random"].(int32)
	timestamp, _ := head["time"].(int64)
	privateSequence, _ := head["sequence"].(int64)
	request := messageservice.RecallFriendMessageRequest{
		TargetUid: uid, ClientSequence: privateSequence, MessageSequence: sequence, Random: random, Timestamp: timestamp,
	}
	return service.CallNoOutput(ctx, b.Dispatcher, messageservice.RecallFriendMessage(request), request)
}

func (b *AndroidBot) RecallGroupMessage(ctx context.Context, groupUin, sequence int64) error {
	request := messageservice.RecallGroupMessageRequest{GroupUin: groupUin, Sequence: sequence}
	return service.CallNoOutput(ctx, b.Dispatcher, messageservice.RecallGroupMessage(request), request)
}

func (b *AndroidBot) MarkFriendMessagesAsRead(ctx context.Context, friendUin, startSequence, startTime int64) error {
	uid, err := b.GetUidByUin(ctx, friendUin)
	if err != nil {
		return err
	}
	request := messageservice.ReportMessageReadRequest{TargetUid: &uid, StartSequence: startSequence, Time: startTime}
	return service.CallNoOutput(ctx, b.Dispatcher, messageservice.ReportMessageRead(request), request)
}

func (b *AndroidBot) MarkGroupMessagesAsRead(ctx context.Context, groupUin, startSequence int64) error {
	request := messageservice.ReportMessageReadRequest{GroupUin: &groupUin, StartSequence: startSequence}
	return service.CallNoOutput(ctx, b.Dispatcher, messageservice.ReportMessageRead(request), request)
}
