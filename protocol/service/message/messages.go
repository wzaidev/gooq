// Package message implements Acidify message-related SSO and OIDB services.
package message

import (
	"errors"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

const (
	CommandSendMessage         = "MessageSvc.PbSendMsg"
	CommandFetchFriendMessages = "trpc.msg.register_proxy.RegisterProxy.SsoGetC2cMsg"
	CommandFetchGroupMessages  = "trpc.msg.register_proxy.RegisterProxy.SsoGetGroupMsg"
	CommandGetFriendLatestSeq  = "trpc.msg.msg_svc.MsgService.SsoGetPeerSeq"
	CommandRecallFriendMessage = "trpc.msg.msg_svc.MsgService.SsoC2CRecallMsg"
	CommandRecallGroupMessage  = "trpc.msg.msg_svc.MsgService.SsoGroupRecallMsg"
	CommandReportMessageRead   = "trpc.msg.msg_svc.MsgService.SsoReadedReport"
)

type SendFriendMessageRequest struct {
	FriendUin      int64
	FriendUid      string
	Elems          []wire.Message
	ClientSequence int64
	Random         int32
}

type SendGroupMessageRequest struct {
	GroupUin       int64
	Elems          []wire.Message
	ClientSequence int64
	Random         int32
}

type SendMessageResponse struct {
	Result   int32
	ErrMsg   string
	SendTime int64
	Sequence int64
}

func sendMessageRequest(routing wire.Message, elems []wire.Message, clientSequence int64, random int32) ([]byte, error) {
	return wire.Marshal(acidifyschemas.MessageActionPbSendMsgReqSchema, wire.Message{
		"routingHead": routing,
		"contentHead": wire.Message{"pkgNum": int32(1)},
		"messageBody": wire.Message{
			"richText": wire.Message{"elems": elems}, "msgContent": []byte{}, "msgEncryptContent": []byte{},
		},
		"clientSequence": clientSequence,
		"random":         random,
	})
}

func SendFriendMessage(request SendFriendMessageRequest) *service.FuncService[SendFriendMessageRequest, SendMessageResponse] {
	return service.NewService(CommandSendMessage, func(SendFriendMessageRequest) ([]byte, error) {
		return sendMessageRequest(wire.Message{
			"c2c": wire.Message{"peerUin": request.FriendUin, "peerUid": request.FriendUid},
		}, request.Elems, request.ClientSequence, request.Random)
	}, parseFriendSendResponse)
}

func SendGroupMessage(request SendGroupMessageRequest) *service.FuncService[SendGroupMessageRequest, SendMessageResponse] {
	return service.NewService(CommandSendMessage, func(SendGroupMessageRequest) ([]byte, error) {
		return sendMessageRequest(wire.Message{
			"group": wire.Message{"groupUin": request.GroupUin},
		}, request.Elems, request.ClientSequence, request.Random)
	}, parseGroupSendResponse)
}

func decodeSendResponse(payload []byte) (wire.Message, error) {
	return wire.Unmarshal(acidifyschemas.MessageActionPbSendMsgRespSchema, payload)
}

func parseFriendSendResponse(payload []byte) (SendMessageResponse, error) {
	message, err := decodeSendResponse(payload)
	if err != nil {
		return SendMessageResponse{}, err
	}
	response := SendMessageResponse{}
	response.Result, _ = message["result"].(int32)
	response.ErrMsg, _ = message["errMsg"].(string)
	response.SendTime, _ = message["sendTime"].(int64)
	response.Sequence, _ = message["clientSequence"].(int64)
	return response, nil
}

func parseGroupSendResponse(payload []byte) (SendMessageResponse, error) {
	message, err := decodeSendResponse(payload)
	if err != nil {
		return SendMessageResponse{}, err
	}
	response := SendMessageResponse{}
	response.Result, _ = message["result"].(int32)
	response.ErrMsg, _ = message["errMsg"].(string)
	response.SendTime, _ = message["sendTime"].(int64)
	response.Sequence, _ = message["sequence"].(int64)
	return response, nil
}

type SendFriendNudgeRequest struct {
	FriendUin int64
	SelfUin   int64
	IsSelf    bool
}

func SendFriendNudge(request SendFriendNudgeRequest) *service.FuncService[SendFriendNudgeRequest, service.NoOutput] {
	return service.NewNoOutputOIDBService(0xed3, 1, false, func(SendFriendNudgeRequest) ([]byte, error) {
		target := request.FriendUin
		if request.IsSelf {
			target = request.SelfUin
		}
		return wire.Marshal(acidifyschemas.OidbPokeReqSchema, wire.Message{
			"targetUin": target, "groupUin": int64(0), "friendUin": request.FriendUin, "ext": int32(0),
		})
	})
}

type FetchFriendMessagesRequest struct {
	PeerUid       string
	StartSequence int64
	EndSequence   int64
}

func FetchFriendMessages(request FetchFriendMessagesRequest) *service.FuncService[FetchFriendMessagesRequest, []wire.Message] {
	return service.NewService(CommandFetchFriendMessages, func(FetchFriendMessagesRequest) ([]byte, error) {
		return wire.Marshal(acidifyschemas.MessageActionSsoGetC2cMsgReqSchema, wire.Message{
			"peerUid": request.PeerUid, "startSequence": request.StartSequence, "endSequence": request.EndSequence,
		})
	}, func(payload []byte) ([]wire.Message, error) {
		message, err := wire.Unmarshal(acidifyschemas.MessageActionSsoGetC2cMsgRespSchema, payload)
		if err != nil {
			return nil, err
		}
		retCode, _ := message["retcode"].(int32)
		errorMessage, _ := message["errorMsg"].(string)
		if err := service.CheckRetCode(CommandFetchFriendMessages, retCode, errorMessage); err != nil {
			return nil, err
		}
		return messageList(message, "messages"), nil
	})
}

type FetchGroupMessagesRequest struct {
	GroupUin      int64
	StartSequence int64
	EndSequence   int64
	// Filter defaults to 1 when nil. A pointer to zero explicitly requests 0.
	Filter *int32
}

func FetchGroupMessages(request FetchGroupMessagesRequest) *service.FuncService[FetchGroupMessagesRequest, []wire.Message] {
	return service.NewService(CommandFetchGroupMessages, func(FetchGroupMessagesRequest) ([]byte, error) {
		filter := int32(1)
		if request.Filter != nil {
			filter = *request.Filter
		}
		return wire.Marshal(acidifyschemas.MessageActionSsoGetGroupMsgReqSchema, wire.Message{
			"groupInfo": wire.Message{
				"groupUin": request.GroupUin, "startSequence": request.StartSequence, "endSequence": request.EndSequence,
			},
			"filter": filter,
		})
	}, func(payload []byte) ([]wire.Message, error) {
		message, err := wire.Unmarshal(acidifyschemas.MessageActionSsoGetGroupMsgRespSchema, payload)
		if err != nil {
			return nil, err
		}
		retCode, _ := message["retcode"].(int32)
		errorMessage, _ := message["errorMsg"].(string)
		if err := service.CheckRetCode(CommandFetchGroupMessages, retCode, errorMessage); err != nil {
			return nil, err
		}
		body, _ := message["body"].(wire.Message)
		return messageList(body, "messages"), nil
	})
}

func messageList(message wire.Message, name string) []wire.Message {
	messages, _ := message[name].([]wire.Message)
	if messages == nil {
		return []wire.Message{}
	}
	return messages
}

func GetFriendLatestSequence(peerUID string) *service.FuncService[string, int64] {
	return service.NewService(CommandGetFriendLatestSeq, func(string) ([]byte, error) {
		return wire.Marshal(acidifyschemas.MessageActionSsoGetPeerSeqReqSchema, wire.Message{"peerUid": peerUID})
	}, func(payload []byte) (int64, error) {
		message, err := wire.Unmarshal(acidifyschemas.MessageActionSsoGetPeerSeqRespSchema, payload)
		if err != nil {
			return 0, err
		}
		seq1, _ := message["seq1"].(int64)
		seq2, _ := message["seq2"].(int64)
		if seq2 > seq1 {
			return seq2, nil
		}
		return seq1, nil
	})
}

type RecallFriendMessageRequest struct {
	TargetUid       string
	ClientSequence  int64
	MessageSequence int64
	Random          int32
	Timestamp       int64
}

func RecallFriendMessage(request RecallFriendMessageRequest) *service.FuncService[RecallFriendMessageRequest, service.NoOutput] {
	return service.NewNoOutputService(CommandRecallFriendMessage, func(RecallFriendMessageRequest) ([]byte, error) {
		messageID := int64(uint64(0x01000000)<<32 | uint64(int64(request.Random)))
		return wire.Marshal(acidifyschemas.MessageActionC2CRecallMsgSchema, wire.Message{
			"type": int32(1), "targetUid": request.TargetUid,
			"info": wire.Message{
				"clientSequence": request.ClientSequence, "random": request.Random, "messageId": messageID,
				"timestamp": request.Timestamp, "field5": int32(0), "messageSequence": request.MessageSequence,
			},
			"settings": wire.Message{"field1": false, "field2": false}, "field6": false,
		})
	})
}

type RecallGroupMessageRequest struct {
	GroupUin int64
	Sequence int64
}

func RecallGroupMessage(request RecallGroupMessageRequest) *service.FuncService[RecallGroupMessageRequest, service.NoOutput] {
	return service.NewNoOutputService(CommandRecallGroupMessage, func(RecallGroupMessageRequest) ([]byte, error) {
		return wire.Marshal(acidifyschemas.MessageActionGroupRecallMsgSchema, wire.Message{
			"type": int32(1), "groupUin": request.GroupUin,
			"info":   wire.Message{"sequence": request.Sequence, "field3": int32(0)},
			"field4": wire.Message{"field1": int32(0)},
		})
	})
}

type ReportMessageReadRequest struct {
	GroupUin      *int64
	TargetUid     *string
	StartSequence int64
	Time          int64
}

func ReportMessageRead(request ReportMessageReadRequest) *service.FuncService[ReportMessageReadRequest, service.NoOutput] {
	return service.NewNoOutputService(CommandReportMessageRead, func(ReportMessageReadRequest) ([]byte, error) {
		if request.TargetUid != nil {
			return wire.Marshal(acidifyschemas.MessageActionSsoReadedReportReqSchema, wire.Message{
				"c2c": wire.Message{
					"targetUid": *request.TargetUid, "time": request.Time, "startSequence": request.StartSequence,
				},
			})
		}
		if request.GroupUin == nil {
			return nil, errors.New("message: groupUin is required when targetUid is absent")
		}
		return wire.Marshal(acidifyschemas.MessageActionSsoReadedReportReqSchema, wire.Message{
			"group": wire.Message{"groupUin": *request.GroupUin, "startSequence": request.StartSequence},
		})
	})
}
