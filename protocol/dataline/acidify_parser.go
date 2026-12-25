package dataline

import (
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"github.com/wzaidev/gooq/message"
	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

const (
	datalineMsgType        int32 = 529
	datalineC2CCmd         int32 = 7
	datalineSubCmdFTN      int32 = 1
	datalineSubCmdNFC      int32 = 2
	datalineSubCmdControl  int32 = 3
	datalineSubCmdGeneric  int32 = 4
	datalineSubCmdFTNThumb int32 = 9
	datalineSubCmdNFCThumb int32 = 10
	datalineGenericText    int32 = 1
	datalineGenericWifi3   int32 = 3
	datalineGenericWifi5   int32 = 5
	datalineFaceEscapeByte byte  = 0x14
)

// ParseOptions supplies parser-local identity and face metadata for Dataline
// message decoding. Nil FaceDetails disable face summary lookup; a nil Context
// disables instanceId fallback and multi-packet text reassembly.
type ParseOptions struct {
	SelfDevice  DatalineDeviceType
	FaceDetails map[string]message.BotFaceDetail
	Context     *DatalineContext
}

func datalineInt32(message wire.Message, name string) int32 {
	return int32(uint32Field(message, name))
}

// IsDatalineMessage reports whether raw CommonMessage is a 0x211_0x7 Dataline
// message (contentHead.type == 529 and c2CCommand == 7).
func IsDatalineMessage(raw wire.Message) bool {
	contentHead, ok := childMessage(raw, "contentHead")
	if !ok {
		return false
	}
	return datalineInt32(contentHead, "type") == datalineMsgType &&
		datalineInt32(contentHead, "c2CCommand") == datalineC2CCmd
}

func decodeDatalineUTF8(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	return strings.ToValidUTF8(string(data), "\uFFFD")
}

// ParseDatalineMessage decodes a 0x211_0x7 cross-device Dataline message from a
// CommonMessage wire map. Non-dataline routes, empty bodies, malformed Dataline
// payloads, missing headers, and unsupported/control subcommands return nil,nil
// matching Acidify 2.0 DatalineParser.parse.
func ParseDatalineMessage(raw wire.Message, options ParseOptions) (*DatalineMessage, error) {
	if !IsDatalineMessage(raw) {
		return nil, nil
	}
	messageBody, _ := childMessage(raw, "messageBody")
	msgContent := bytesField(messageBody, "msgContent")
	if len(msgContent) == 0 {
		return nil, nil
	}
	body, err := wire.Unmarshal(schemas.MessageExtraDatalineMsgBodySchema, msgContent)
	if err != nil {
		return nil, nil
	}
	rawHeader, ok := childMessage(body, "msgHeader")
	if !ok {
		return nil, nil
	}
	srcTerminalType := datalineInt32(rawHeader, "srcTerType")
	dstTerminalType := datalineInt32(rawHeader, "dstTerType")
	srcAppID := datalineInt32(rawHeader, "srcAppId")
	dstAppID := datalineInt32(rawHeader, "dstAppId")
	srcInstID := datalineInt32(rawHeader, "srcInstId")
	dstInstID := datalineInt32(rawHeader, "dstInstId")
	srcDevice := resolveDatalineDevice(srcTerminalType, srcAppID, srcInstID, options)
	dstDevice := resolveDatalineDevice(dstTerminalType, dstAppID, dstInstID, options)
	header := DatalineHeader{
		SrcAppID: srcAppID, SrcInstID: srcInstID, DstAppID: dstAppID, DstInstID: dstInstID,
		SrcTerminalType: srcTerminalType, DstTerminalType: dstTerminalType,
		SrcDevice: srcDevice, DstDevice: dstDevice,
	}
	isSelfSend := srcDevice != DatalineDeviceTypeUnknown && srcDevice == options.SelfDevice
	peerDevice := srcDevice
	if isSelfSend {
		peerDevice = dstDevice
	}
	peerUID := peerDevice.VirtualUID()
	contentHead, _ := childMessage(raw, "contentHead")
	base := &DatalineMessage{
		PeerDevice: peerDevice, PeerUID: peerUID, IsSelfSend: isSelfSend,
		SubCmd: datalineInt32(body, "subCmd"), Header: header,
		Sequence:       int64(uint64Field(contentHead, "clientSequence")),
		ClientSequence: int64(uint64Field(contentHead, "sequence")),
		Timestamp:      int64(uint64Field(contentHead, "time")),
		Random:         datalineInt32(contentHead, "random"),
		MessageUID:     int64(uint64Field(contentHead, "msgUid")),
		Segments:       []message.IncomingSegment{},
		FtnFiles:       []DatalineFtnFile{},
		NfcFiles:       []DatalineNfcFile{},
	}
	switch base.SubCmd {
	case datalineSubCmdGeneric:
		return decodeDatalineGeneric(body, base, options)
	case datalineSubCmdFTN:
		return decodeDatalineFTN(body, base, false)
	case datalineSubCmdFTNThumb:
		return decodeDatalineFTN(body, base, true)
	case datalineSubCmdNFC:
		return decodeDatalineNFC(body, base, false)
	case datalineSubCmdNFCThumb:
		return decodeDatalineNFC(body, base, true)
	case datalineSubCmdControl:
		return nil, nil
	default:
		return nil, nil
	}
}

func resolveDatalineDevice(terminalType, appID, instID int32, options ParseOptions) DatalineDeviceType {
	if device := DatalineDeviceTypeFromTerminalType(terminalType); device != DatalineDeviceTypeUnknown {
		return device
	}
	if options.Context != nil {
		if clientType, ok := options.Context.GetClientTypeByInstID(instID); ok {
			if device := DatalineDeviceTypeFromClientType(clientType); device != DatalineDeviceTypeUnknown {
				return device
			}
		}
	}
	return DatalineDeviceTypeFromAppID(appID)
}

func decodeDatalineGeneric(body wire.Message, base *DatalineMessage, options ParseOptions) (*DatalineMessage, error) {
	generic, ok := childMessage(body, "genericSubCmd")
	if !ok {
		return nil, nil
	}
	textMsg, ok := childMessage(generic, "textMsg")
	if !ok {
		return nil, nil
	}
	chunks := make([][]byte, 0)
	for _, item := range childMessages(textMsg, "items") {
		chunks = append(chunks, bytesField(item, "text"))
	}
	rawBytes := concatDatalineBytes(chunks)
	sessionID := int64(uint64Field(generic, "sessionId"))
	genericType := datalineInt32(generic, "type")
	switch genericType {
	case datalineGenericText:
		assembled := rawBytes
		if size := datalineInt32(generic, "size"); size > 1 && sessionID != 0 {
			if options.Context == nil {
				return nil, nil
			}
			assembled = options.Context.AccumulateTextFragment(
				sessionID, size, datalineInt32(generic, "index"), rawBytes,
			)
			if assembled == nil {
				return nil, nil
			}
		}
		segments := DecodeTextAndFaces(assembled, options.FaceDetails)
		if len(segments) == 0 {
			return nil, nil
		}
		base.SessionID = sessionID
		base.Segments = segments
		return base, nil
	case datalineGenericWifi3, datalineGenericWifi5:
		text := decodeDatalineUTF8(rawBytes)
		if text == "" {
			return nil, nil
		}
		base.SessionID = sessionID
		base.Segments = []message.IncomingSegment{&message.IncomingText{Text: text}}
		return base, nil
	default:
		return nil, nil
	}
}

func mapDatalineActionInfo(raw wire.Message, present bool) *DatalineActionInfo {
	if !present {
		return nil
	}
	serviceName := stringField(raw, "serviceName")
	buf := bytesField(raw, "buf")
	if serviceName == "" && len(buf) == 0 {
		return nil
	}
	return &DatalineActionInfo{ServiceName: serviceName, PayloadHex: hex.EncodeToString(buf)}
}

func decodeDatalineFTN(body wire.Message, base *DatalineMessage, isThumb bool) (*DatalineMessage, error) {
	notifies := childMessages(body, "ftnNotifies")
	if len(notifies) == 0 {
		return nil, nil
	}
	files := make([]DatalineFtnFile, 0, len(notifies))
	for _, item := range notifies {
		actionInfo, actionPresent := childMessage(item, "actionInfo")
		files = append(files, DatalineFtnFile{
			SessionID: int64(uint64Field(item, "sessionId")), FileName: stringField(item, "fileName"),
			FileID: stringField(item, "fileIndex"), FileSize: int64(uint64Field(item, "fileLen")),
			FileMD5: hex.EncodeToString(bytesField(item, "fileMd5")),
			FileKey: hex.EncodeToString(bytesField(item, "fileKey")),
			IsThumb: isThumb, GroupID: datalineInt32(item, "groupId"),
			GroupSize: datalineInt32(item, "groupSize"), GroupIndex: datalineInt32(item, "groupCurIndex"),
			BatchID: datalineInt32(item, "batchId"), GroupFlag: datalineInt32(item, "groupFlag"),
			ActionInfo: mapDatalineActionInfo(actionInfo, actionPresent),
		})
	}
	segments := make([]message.IncomingSegment, 0, len(files))
	if !isThumb {
		for _, file := range files {
			var hash *string
			if file.FileMD5 != "" {
				value := file.FileMD5
				hash = &value
			}
			segments = append(segments, &message.IncomingFile{
				FileID: file.FileID, FileName: file.FileName, FileSize: file.FileSize, FileHash: hash,
			})
		}
	}
	base.SessionID = files[0].SessionID
	base.Segments = segments
	base.FtnFiles = files
	base.IsThumb = isThumb
	return base, nil
}

func fixed32IPToString(value uint32) string {
	return fmt.Sprintf("%d.%d.%d.%d", byte(value), byte(value>>8), byte(value>>16), byte(value>>24))
}

func decodeDatalineNFC(body wire.Message, base *DatalineMessage, isThumb bool) (*DatalineMessage, error) {
	notifies := childMessages(body, "nfcNotifies")
	if len(notifies) == 0 {
		return nil, nil
	}
	files := make([]DatalineNfcFile, 0, len(notifies))
	for _, item := range notifies {
		actionInfo, actionPresent := childMessage(item, "actionInfo")
		ip := ""
		if fixedIP := uint32Field(item, "fixed32Ip"); fixedIP != 0 {
			ip = fixed32IPToString(fixedIP)
		}
		files = append(files, DatalineNfcFile{
			SessionID: int64(uint64Field(item, "sessionId")), FileName: stringField(item, "fileName"),
			FileSize: int64(uint64Field(item, "fileLen")),
			FileMD5:  hex.EncodeToString(bytesField(item, "fileMd5")),
			IP:       ip, Port: datalineInt32(item, "port"),
			URLNotify: hex.EncodeToString(bytesField(item, "urlNotify")),
			TokenKey:  hex.EncodeToString(bytesField(item, "tokenKey")),
			IsThumb:   isThumb, GroupID: datalineInt32(item, "groupId"),
			GroupSize: datalineInt32(item, "groupSize"), GroupIndex: datalineInt32(item, "groupCurIndex"),
			ActionInfo: mapDatalineActionInfo(actionInfo, actionPresent),
		})
	}
	base.SessionID = files[0].SessionID
	base.NfcFiles = files
	base.IsThumb = isThumb
	return base, nil
}

// DecodeTextAndFaces splits raw UTF-8 Dataline text bytes on 0x14
// <faceId:uint8> escapes into IncomingText and IncomingFace segments, matching
// NTQQ DecodeTextMsg. Face summaries use the raw qDes value without brackets.
func DecodeTextAndFaces(data []byte, faceDetails map[string]message.BotFaceDetail) []message.IncomingSegment {
	segments := make([]message.IncomingSegment, 0)
	if len(data) == 0 {
		return segments
	}
	textStart := 0
	for index := 0; index < len(data); {
		if data[index] == datalineFaceEscapeByte && index+1 < len(data) {
			if index > textStart {
				segments = append(segments, &message.IncomingText{Text: decodeDatalineUTF8(data[textStart:index])})
			}
			faceID := int32(data[index+1])
			summary := ""
			if faceDetails != nil {
				if detail, ok := faceDetails[strconv.FormatInt(int64(faceID), 10)]; ok {
					summary = detail.QDes
				}
			}
			segments = append(segments, &message.IncomingFace{FaceID: faceID, Summary: summary, IsLarge: false})
			index += 2
			textStart = index
			continue
		}
		index++
	}
	if textStart < len(data) {
		segments = append(segments, &message.IncomingText{Text: decodeDatalineUTF8(data[textStart:])})
	}
	return segments
}
