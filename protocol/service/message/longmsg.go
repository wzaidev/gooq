package message

import (
	"errors"
	"strings"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

const (
	CommandSendLongMessage = "trpc.group.long_msg_interface.MsgService.SsoSendLongMsg"
	CommandRecvLongMessage = "trpc.group.long_msg_interface.MsgService.SsoRecvLongMsg"
	RootForwardFileName    = "MultiMsg"
)

type MessageScene uint8

const (
	MessageSceneFriend MessageScene = iota
	MessageSceneGroup
	MessageSceneTemp
)

type ForwardTrace struct {
	FileName string
	Messages []wire.Message
}

type SendLongMessageRequest struct {
	Scene              MessageScene
	PeerUin            int64
	PeerUid            string
	OS                 string
	Messages           []wire.Message
	NestedForwardTrace []ForwardTrace
}

func longMessagePlatform(os string) int32 {
	switch os {
	case "Windows":
		return 3
	case "Linux":
		return 6
	case "Mac":
		return 7
	case "AndroidPhone", "AndroidPad":
		return 9
	default:
		return 0
	}
}

func SendLongMessage(request SendLongMessageRequest) *service.FuncService[SendLongMessageRequest, string] {
	return service.NewService(CommandSendLongMessage, func(SendLongMessageRequest) ([]byte, error) {
		items := make([]wire.Message, 0, 1+len(request.NestedForwardTrace))
		items = append(items, wire.Message{
			"fileName": RootForwardFileName, "buffer": wire.Message{"msg": request.Messages},
		})
		for _, nested := range request.NestedForwardTrace {
			items = append(items, wire.Message{
				"fileName": nested.FileName, "buffer": wire.Message{"msg": nested.Messages},
			})
		}
		content, err := wire.Marshal(acidifyschemas.MessageActionPbMultiMsgTransmitSchema, wire.Message{"items": items})
		if err != nil {
			return nil, err
		}
		compressed, err := gzipCompress(content)
		if err != nil {
			return nil, err
		}
		msgType := int32(3)
		groupUin := int64(0)
		if request.Scene == MessageSceneFriend {
			msgType = 1
		}
		if request.Scene == MessageSceneGroup {
			groupUin = request.PeerUin
		}
		return wire.Marshal(acidifyschemas.MessageActionLongMsgInterfaceReqSchema, wire.Message{
			"sendReq": wire.Message{
				"msgType": msgType, "peerInfo": wire.Message{"peerUid": request.PeerUid},
				"groupUin": groupUin, "payload": compressed,
			},
			"attr": wire.Message{
				"subCmd": int32(4), "clientType": int32(1), "platform": longMessagePlatform(request.OS), "proxyType": int32(0),
			},
		})
	}, func(payload []byte) (string, error) {
		message, err := wire.Unmarshal(acidifyschemas.MessageActionLongMsgInterfaceRespSchema, payload)
		if err != nil {
			return "", err
		}
		send, ok := message["sendResp"].(wire.Message)
		if !ok {
			return "", errors.New("message: no sendResp in LongMsgInterfaceResp")
		}
		resID, _ := send["resId"].(string)
		return resID, nil
	})
}

type RecvLongMessageRequest struct {
	ResId   string
	IsGroup bool
	SelfUID string
	OS      string
}

func recvLongMessageClientType(os string) int32 {
	switch os {
	case "Windows", "Linux", "Mac":
		return 1
	case "AndroidPhone":
		return 2
	case "AndroidPad":
		return 5
	default:
		return 0
	}
}

func RecvLongMessage(request RecvLongMessageRequest) *service.FuncService[RecvLongMessageRequest, map[string][]wire.Message] {
	return service.NewService(CommandRecvLongMessage, func(RecvLongMessageRequest) ([]byte, error) {
		msgType := int32(3)
		if request.IsGroup {
			msgType = 1
		}
		return wire.Marshal(acidifyschemas.MessageActionLongMsgInterfaceReqSchema, wire.Message{
			"recvReq": wire.Message{
				"peerInfo": wire.Message{"peerUid": request.SelfUID}, "resId": request.ResId, "msgType": msgType,
			},
			"attr": wire.Message{
				"subCmd": int32(2), "clientType": recvLongMessageClientType(request.OS),
				"platform": longMessagePlatform(request.OS), "proxyType": int32(0),
			},
		})
	}, func(payload []byte) (map[string][]wire.Message, error) {
		message, err := wire.Unmarshal(acidifyschemas.MessageActionLongMsgInterfaceRespSchema, payload)
		if err != nil {
			return nil, err
		}
		receive, ok := message["recvResp"].(wire.Message)
		if !ok {
			return nil, errors.New("message: no recvResp in LongMsgInterfaceResp")
		}
		compressed, ok := receive["payload"].([]byte)
		if !ok {
			return nil, errors.New("message: no payload in LongMsgInterfaceResp")
		}
		decompressed, err := gzipUncompress(compressed)
		if err != nil {
			return nil, err
		}
		content, err := wire.Unmarshal(acidifyschemas.MessageActionPbMultiMsgTransmitSchema, decompressed)
		if err != nil {
			return nil, err
		}
		result := map[string][]wire.Message{}
		items, _ := content["items"].([]wire.Message)
		for _, item := range items {
			buffer, ok := item["buffer"].(wire.Message)
			if !ok {
				continue
			}
			fileName, _ := item["fileName"].(string)
			if fileName != "" {
				result[fileName] = messageList(buffer, "msg")
			}
		}
		if _, exists := result[RootForwardFileName]; !exists {
			if fallback := messageList(content, "messages"); len(fallback) != 0 {
				result[RootForwardFileName] = fallback
			}
		}
		return result, nil
	})
}

func EncodeNestedResID(outerResID, fileName string) string {
	return outerResID + ":" + fileName
}

func DecodeResID(resID string) (outerResID, targetFileName string) {
	separator := strings.IndexByte(resID, ':')
	if separator > 0 && separator < len(resID)-1 {
		return resID[:separator], resID[separator+1:]
	}
	return resID, RootForwardFileName
}
