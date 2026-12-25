package client

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/wzaidev/gooq/message"
	"github.com/wzaidev/gooq/protocol/service"
	messageservice "github.com/wzaidev/gooq/protocol/service/message"
	systemservice "github.com/wzaidev/gooq/protocol/service/system"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

type MessageSendOptions struct {
	ClientSequence *int64
	Random         *int32
	// Disposition is an optional output for the exact SSO request made by this
	// send. It is unrelated to ClientSequence/Random and remains zero when no
	// transport disposition was returned. Nil preserves the legacy Call path.
	Disposition *system.RequestDisposition
}

type MessageSendError struct {
	ResultCode   int32
	ErrorMessage string
}

func (e *MessageSendError) Error() string {
	return fmt.Sprintf("Message sending failed with code %d: %s", e.ResultCode, e.ErrorMessage)
}

func randomInt64() (int64, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0, err
	}
	return int64(binary.BigEndian.Uint64(b[:])), nil
}

func randomInt32() (int32, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0, err
	}
	return int32(binary.BigEndian.Uint32(b[:])), nil
}

func (c *PCClient) sendSequence(options MessageSendOptions) (int64, int32, error) {
	var sequence int64
	var random int32
	var err error
	if options.ClientSequence != nil {
		sequence = *options.ClientSequence
	} else {
		sequence, err = randomInt64()
	}
	if err != nil {
		return 0, 0, err
	}
	if options.Random != nil {
		random = *options.Random
	} else {
		random, err = randomInt32()
	}
	return sequence, random, err
}

func (c *PCClient) buildOptions(scene message.MessageScene, peerUin int64, peerUid string) message.BuildOptions {
	return message.BuildOptions{
		Scene: scene, PeerUIN: peerUin, PeerUID: peerUid, BotUID: c.Session.Clone().UID,
		UIDResolver: message.UIDResolverFunc(func(ctx context.Context, uin int64) (string, error) {
			return c.GetUidByUin(ctx, uin)
		}),
		ReplyResolver:   message.ReplyResolverFunc(c.resolveReply),
		FaceDetails:     c.FaceDetails(),
		MediaUploader:   c.mediaUploader(),
		ForwardUploader: message.ForwardUploaderFunc(c.uploadForward),
	}
}

func callMessageServiceWithDisposition[T, R any](ctx context.Context, dispatcher *service.Dispatcher, svc service.Service[T, R], payload T, options MessageSendOptions) (R, error) {
	if options.Disposition == nil {
		return service.Call(ctx, dispatcher, svc, payload)
	}
	result, disposition, err := service.CallWithDisposition(ctx, dispatcher, svc, payload)
	*options.Disposition = disposition
	return result, err
}

func (c *PCClient) SendFriendMessage(ctx context.Context, friendUin int64, segments []message.OutgoingSegment, options MessageSendOptions) (message.BotOutgoingMessageResult, error) {
	if options.Disposition != nil {
		*options.Disposition = system.RequestDisposition{}
	}
	friendUID, err := c.GetUidByUin(ctx, friendUin)
	if err != nil {
		return message.BotOutgoingMessageResult{}, err
	}
	sequence, random, err := c.sendSequence(options)
	if err != nil {
		return message.BotOutgoingMessageResult{}, err
	}
	elems, err := message.BuildElements(ctx, segments, c.buildOptions(message.MessageSceneFriend, friendUin, friendUID))
	if err != nil {
		return message.BotOutgoingMessageResult{}, err
	}
	request := messageservice.SendFriendMessageRequest{
		FriendUin: friendUin, FriendUid: friendUID, Elems: elems, ClientSequence: sequence, Random: random,
	}
	response, err := callMessageServiceWithDisposition(ctx, c.Dispatcher, messageservice.SendFriendMessage(request), request, options)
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

func (c *PCClient) SendGroupMessage(ctx context.Context, groupUin int64, segments []message.OutgoingSegment, options MessageSendOptions) (message.BotOutgoingMessageResult, error) {
	if options.Disposition != nil {
		*options.Disposition = system.RequestDisposition{}
	}
	sequence, random, err := c.sendSequence(options)
	if err != nil {
		return message.BotOutgoingMessageResult{}, err
	}
	elems, err := message.BuildElements(ctx, segments, c.buildOptions(message.MessageSceneGroup, groupUin, strconv.FormatInt(groupUin, 10)))
	if err != nil {
		return message.BotOutgoingMessageResult{}, err
	}
	request := messageservice.SendGroupMessageRequest{GroupUin: groupUin, Elems: elems, ClientSequence: sequence, Random: random}
	response, err := callMessageServiceWithDisposition(ctx, c.Dispatcher, messageservice.SendGroupMessage(request), request, options)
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

func rawPTTFileID(raw wire.Message) uint32 {
	messageBody, _ := raw["messageBody"].(wire.Message)
	richText, _ := messageBody["richText"].(wire.Message)
	elems, _ := richText["elems"].([]wire.Message)
	for _, elem := range elems {
		ptt, ok := elem["ptt"].(wire.Message)
		if !ok {
			continue
		}
		switch value := ptt["fileId"].(type) {
		case uint32:
			return value
		case uint64:
			return uint32(value)
		case int32:
			return uint32(value)
		}
	}
	return 0
}

// RequestVoiceTranscription transcribes a received voice record to text.
func (c *PCClient) RequestVoiceTranscription(ctx context.Context, incoming *message.BotIncomingMessage, record *message.IncomingRecord, msgID int64) (string, error) {
	if incoming == nil || record == nil {
		return "", errors.New("message: incoming message and voice record are required")
	}
	if len(record.FileHash) != 32 {
		return "", errors.New("message: missing recording metadata")
	}
	switch incoming.Scene {
	case message.MessageSceneGroup:
		text, _, err := service.CallWithDisposition(ctx, c.Dispatcher, messageservice.TranscribeGroupVoice(messageservice.TranscribeGroupVoiceRequest{
			MsgID: msgID, SenderUIN: incoming.SenderUIN, GroupUIN: incoming.PeerUIN,
			FileID: rawPTTFileID(incoming.RawMessage()), MD5: strings.ToLower(record.FileHash),
			Duration: record.Duration, Size: uint64(record.FileSize), Format: record.VoiceFormat, UUID: record.FileID,
		}), messageservice.TranscribeGroupVoiceRequest{})
		return text, err
	case message.MessageSceneFriend:
		self := c.Session.Clone().UIN
		receiver := self
		if incoming.SenderUIN == self {
			receiver = incoming.PeerUIN
		}
		text, _, err := service.CallWithDisposition(ctx, c.Dispatcher, messageservice.TranscribeFriendVoice(messageservice.TranscribeFriendVoiceRequest{
			MsgID: msgID, SenderUIN: incoming.SenderUIN, ReceiverUIN: receiver, UUID: record.FileID,
			Duration: record.Duration, Size: uint64(record.FileSize), Format: record.VoiceFormat, MD5: strings.ToLower(record.FileHash),
		}), messageservice.TranscribeFriendVoiceRequest{})
		return text, err
	default:
		return "", fmt.Errorf("message: unsupported voice transcription scene %v", incoming.Scene)
	}
}

func (c *PCClient) parseOptions() message.ParseOptions {
	return message.ParseOptions{SelfUIN: c.Session.Clone().UIN, FaceDetails: c.FaceDetails()}
}

func (c *PCClient) GetFriendHistoryMessages(ctx context.Context, friendUin int64, limit int, startSequence *int64) (message.BotHistoryMessages, error) {
	if limit < 1 || limit > 30 {
		return message.BotHistoryMessages{}, errors.New("limit 必须在 1 到 30 之间")
	}
	uid, err := c.GetUidByUin(ctx, friendUin)
	if err != nil {
		return message.BotHistoryMessages{}, err
	}
	end := startSequence
	if end == nil {
		latest, err := service.Call(ctx, c.Dispatcher, messageservice.GetFriendLatestSequence(uid), uid)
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
	rawMessages, err := service.Call(ctx, c.Dispatcher, messageservice.FetchFriendMessages(request), request)
	if err != nil {
		return message.BotHistoryMessages{}, err
	}
	messages := make([]message.BotIncomingMessage, 0, len(rawMessages))
	for _, raw := range rawMessages {
		parsed, err := message.ParseMessage(raw, c.parseOptions())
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

func (c *PCClient) GetGroupHistoryMessages(ctx context.Context, groupUin int64, limit int, startSequence *int64) (message.BotHistoryMessages, error) {
	if limit < 1 || limit > 30 {
		return message.BotHistoryMessages{}, errors.New("limit 必须在 1 到 30 之间")
	}
	end := startSequence
	if end == nil {
		extra, err := c.FetchGroupExtraInfo(ctx, groupUin)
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
	rawMessages, err := service.Call(ctx, c.Dispatcher, messageservice.FetchGroupMessages(request), request)
	if err != nil {
		return message.BotHistoryMessages{}, err
	}
	messages := make([]message.BotIncomingMessage, 0, len(rawMessages))
	for _, raw := range rawMessages {
		parsed, err := message.ParseMessage(raw, c.parseOptions())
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

func (c *PCClient) resolveReply(ctx context.Context, request message.ReplyRequest) (*message.BotIncomingMessage, error) {
	sequence := request.Sequence
	if request.Scene == message.MessageSceneFriend {
		history, err := c.GetFriendHistoryMessages(ctx, request.PeerUIN, 1, &sequence)
		if err != nil {
			return nil, err
		}
		if len(history.Messages) == 0 {
			return nil, nil
		}
		return &history.Messages[0], nil
	}
	history, err := c.GetGroupHistoryMessages(ctx, request.PeerUIN, 1, &sequence)
	if err != nil {
		return nil, err
	}
	if len(history.Messages) == 0 {
		return nil, nil
	}
	return &history.Messages[0], nil
}

func (c *PCClient) uploadForward(ctx context.Context, request message.ForwardUploadRequest) (string, error) {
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
		Scene: scene, PeerUin: request.PeerUIN, PeerUid: request.PeerUID, OS: c.AppInfo.OS,
		Messages: request.Messages, NestedForwardTrace: trace,
	}
	return service.Call(ctx, c.Dispatcher, messageservice.SendLongMessage(input), input)
}

func (c *PCClient) GetForwardedMessages(ctx context.Context, resID string) ([]message.BotForwardedMessage, error) {
	outerResID, targetFileName := messageservice.DecodeResID(resID)
	input := messageservice.RecvLongMessageRequest{ResId: outerResID, SelfUID: c.Session.Clone().UID, OS: c.AppInfo.OS}
	items, err := service.Call(ctx, c.Dispatcher, messageservice.RecvLongMessage(input), input)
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
	options := c.parseOptions()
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

func (c *PCClient) RecallFriendMessage(ctx context.Context, friendUin, sequence int64) error {
	uid, err := c.GetUidByUin(ctx, friendUin)
	if err != nil {
		return err
	}
	fetch := messageservice.FetchFriendMessagesRequest{PeerUid: uid, StartSequence: sequence, EndSequence: sequence}
	messages, err := service.Call(ctx, c.Dispatcher, messageservice.FetchFriendMessages(fetch), fetch)
	if err != nil {
		return err
	}
	if len(messages) == 0 {
		return errors.New("消息不存在")
	}
	head, ok := messages[0]["contentHead"].(wire.Message)
	if !ok {
		return errors.New("message: missing contentHead")
	}
	random, _ := head["random"].(int32)
	timestamp, _ := head["time"].(int64)
	privateSequence, _ := head["sequence"].(int64)
	request := messageservice.RecallFriendMessageRequest{
		TargetUid: uid, ClientSequence: privateSequence, MessageSequence: sequence, Random: random, Timestamp: timestamp,
	}
	return service.CallNoOutput(ctx, c.Dispatcher, messageservice.RecallFriendMessage(request), request)
}

func (c *PCClient) RecallGroupMessage(ctx context.Context, groupUin, sequence int64) error {
	request := messageservice.RecallGroupMessageRequest{GroupUin: groupUin, Sequence: sequence}
	return service.CallNoOutput(ctx, c.Dispatcher, messageservice.RecallGroupMessage(request), request)
}

func (c *PCClient) MarkFriendMessagesAsRead(ctx context.Context, friendUin, startSequence, startTime int64) error {
	uid, err := c.GetUidByUin(ctx, friendUin)
	if err != nil {
		return err
	}
	request := messageservice.ReportMessageReadRequest{TargetUid: &uid, StartSequence: startSequence, Time: startTime}
	return service.CallNoOutput(ctx, c.Dispatcher, messageservice.ReportMessageRead(request), request)
}

func (c *PCClient) MarkGroupMessagesAsRead(ctx context.Context, groupUin, startSequence int64) error {
	request := messageservice.ReportMessageReadRequest{GroupUin: &groupUin, StartSequence: startSequence}
	return service.CallNoOutput(ctx, c.Dispatcher, messageservice.ReportMessageRead(request), request)
}

// RefreshFaceDetailsMap replaces the face metadata on success. Ordinary
// failures are reported through OnCacheError and swallowed so the previous map
// remains usable; context cancellation and deadline errors are returned.
func (c *PCClient) RefreshFaceDetailsMap(ctx context.Context) error {
	details, err := service.CallNoInput(ctx, c.Dispatcher, systemservice.FetchFaceDetails)
	if err != nil {
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		c.reportFaceError(err)
		return nil
	}
	c.faceMu.Lock()
	c.faceDetails = make(map[string]systemservice.BotFaceDetail, len(details))
	for _, detail := range details {
		c.faceDetails[detail.QSid] = detail
	}
	c.faceMu.Unlock()
	return nil
}

func (c *PCClient) FaceDetails() map[string]systemservice.BotFaceDetail {
	c.faceMu.RLock()
	defer c.faceMu.RUnlock()
	result := make(map[string]systemservice.BotFaceDetail, len(c.faceDetails))
	for key, value := range c.faceDetails {
		result[key] = value
	}
	return result
}

func (c *PCClient) SetMediaUploader(uploader message.MediaUploader) {
	c.mediaMu.Lock()
	c.media = uploader
	c.mediaMu.Unlock()
}

func (c *PCClient) mediaUploader() message.MediaUploader {
	c.mediaMu.RLock()
	defer c.mediaMu.RUnlock()
	return c.media
}
