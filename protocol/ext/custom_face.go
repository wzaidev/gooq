package ext

import (
	"context"
	"fmt"
	"strconv"
	"time"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

const (
	FaceroamService = "Faceroam.OpReq"
	ClientVersion   = "10.0.26200"
	listQQVersion   = "9.9.28-46928"
)

func makeFaceroamInner(withQQVersion bool) wire.Message {
	inner := wire.Message{"field1": uint32(1), "osVersion": ClientVersion}
	if withQQVersion {
		inner["qqVersion"] = listQQVersion
	}
	return inner
}

type FetchCustomFaceListParams struct{ UIN string }

func BuildFetchCustomFaceList(p FetchCustomFaceListParams) ([]byte, error) {
	uin, err := strconv.ParseUint(p.UIN, 10, 64)
	if err != nil {
		return nil, err
	}
	return wire.Marshal(proton.OidbActionsBaseFaceroamOpReqSchema, wire.Message{
		"inner": makeFaceroamInner(true), "uin": uin, "field3": uint32(1), "field6": uint32(1),
	})
}

func InvokeFetchCustomFaceList(ctx context.Context, deps *Context, p FetchCustomFaceListParams, timeout ...time.Duration) ([]string, error) {
	body, err := BuildFetchCustomFaceList(p)
	if err != nil {
		return nil, err
	}
	result, err := deps.SendRawPacket(ctx, FaceroamService, body, timeout...)
	if err != nil {
		return nil, err
	}
	if !result.Success || !result.GotResponse || result.ResponseData == nil {
		if result.ErrorMessage != "" {
			return nil, fmt.Errorf("%s", result.ErrorMessage)
		}
		return nil, fmt.Errorf("fetch custom face failed")
	}
	response, err := wire.Unmarshal(proton.OidbActionsBaseFaceroamOpRespSchema, result.ResponseData)
	if err != nil {
		return nil, err
	}
	if Uint32(response, "retCode") != 0 {
		message := String(response, "message")
		if message == "" {
			message = "unknown"
		}
		return nil, fmt.Errorf("fetch custom face error: %s", message)
	}
	ids := Strings(Message(response, "item"), "faceIds")
	if ids == nil {
		ids = []string{}
	}
	return ids, nil
}

type DeleteCustomFaceParams struct {
	UIN     string
	EmojiID string
}

func BuildDeleteCustomFace(p DeleteCustomFaceParams) ([]byte, error) {
	uin, err := strconv.ParseUint(p.UIN, 10, 64)
	if err != nil {
		return nil, err
	}
	return wire.Marshal(proton.OidbActionsBaseFaceroamOpReqSchema, wire.Message{
		"inner": makeFaceroamInner(false), "uin": uin, "field3": uint32(2),
		"body": wire.Message{"emojiId": p.EmojiID},
	})
}

func InvokeDeleteCustomFace(ctx context.Context, deps *Context, p DeleteCustomFaceParams, timeout ...time.Duration) error {
	body, err := BuildDeleteCustomFace(p)
	if err != nil {
		return err
	}
	result, err := deps.SendRawPacket(ctx, FaceroamService, body, timeout...)
	if err != nil {
		return err
	}
	if !result.GotResponse {
		if result.ErrorMessage != "" {
			return fmt.Errorf("%s", result.ErrorMessage)
		}
		return fmt.Errorf("Faceroam.OpReq delete: no response")
	}
	if !result.Success {
		if result.ErrorMessage != "" {
			return fmt.Errorf("%s", result.ErrorMessage)
		}
		return fmt.Errorf("Faceroam.OpReq delete: send failed")
	}
	return nil
}

type CustomFaceEmojiItem struct {
	EmojiID string
	MD5     string
}

type FetchCustomFaceDetailParams struct{ Emojis []CustomFaceEmojiItem }
type CustomFaceDetail struct {
	EmojiID string
	Desc    string
}

func customFaceMessages(items []CustomFaceEmojiItem) []wire.Message {
	result := make([]wire.Message, 0, len(items))
	for _, item := range items {
		result = append(result, wire.Message{"emojiId": item.EmojiID, "md5": item.MD5})
	}
	return result
}

var FetchCustomFaceDetail = func() *ExtensionService[*Context, FetchCustomFaceDetailParams, []CustomFaceDetail] {
	service := NewExtensionService(NewOidbCallSpec(0x902e, 1,
		proton.OidbActionsBaseCustomFaceMoveBodySchema, proton.OidbActionsBaseCustomFaceModifyRespSchema,
		func(_ context.Context, _ *Context, p FetchCustomFaceDetailParams) (wire.Message, error) {
			return wire.Message{"field1": uint32(1), "osVersion": ClientVersion, "opType": uint32(2), "emojis": customFaceMessages(p.Emojis)}, nil
		},
		func(_ context.Context, _ *Context, body wire.Message) ([]CustomFaceDetail, error) {
			if code := Uint32(body, "retCode"); code != 0 {
				message := String(body, "errMsg")
				if message == "" {
					message = strconv.FormatUint(uint64(code), 10)
				}
				return nil, fmt.Errorf("fetch custom face detail error: %s", message)
			}
			seen := map[string]bool{}
			details := []CustomFaceDetail{}
			for i, entry := range Messages(body, "entries") {
				id := String(Message(entry, "emoji"), "emojiId")
				if id == "" {
					return nil, fmt.Errorf("fetch custom face detail response entry %d has no emoji id", i)
				}
				if seen[id] {
					return nil, fmt.Errorf("fetch custom face detail response has duplicate emoji id: %s", id)
				}
				seen[id] = true
				desc := String(entry, "desc")
				if desc == "" {
					desc = String(entry, "legacyDesc")
				}
				details = append(details, CustomFaceDetail{EmojiID: id, Desc: desc})
			}
			return details, nil
		}))
	service.Spec.UINForm = true
	return service
}()

type ModifyCustomFaceParams struct {
	EmojiID string
	MD5     string
	Desc    string
}

var ModifyCustomFace = NewExtensionService(NewOidbCallSpec(0x902e, 1,
	proton.OidbActionsBaseCustomFaceModifyBodySchema, proton.OidbActionsBaseCustomFaceModifyRespSchema,
	func(_ context.Context, _ *Context, p ModifyCustomFaceParams) (wire.Message, error) {
		return wire.Message{
			"field1": uint32(1), "osVersion": ClientVersion, "opType": uint32(3),
			"entry":   wire.Message{"emoji": wire.Message{"emojiId": p.EmojiID, "md5": p.MD5}, "desc": p.Desc},
			"field12": uint32(1),
		}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (NoOutput, error) {
		return NoOutput{}, customFaceRetCode(body, "modify custom face")
	}))

type MoveCustomFaceParams struct{ Emojis []CustomFaceEmojiItem }

var MoveCustomFace = func() *ExtensionService[*Context, MoveCustomFaceParams, NoOutput] {
	service := NewExtensionService(NewOidbCallSpec(0x902e, 1,
		proton.OidbActionsBaseCustomFaceMoveBodySchema, proton.OidbActionsBaseCustomFaceModifyRespSchema,
		func(_ context.Context, _ *Context, p MoveCustomFaceParams) (wire.Message, error) {
			return wire.Message{"field1": uint32(1), "osVersion": ClientVersion, "opType": uint32(2), "emojis": customFaceMessages(p.Emojis)}, nil
		},
		func(_ context.Context, _ *Context, body wire.Message) (NoOutput, error) {
			return NoOutput{}, customFaceRetCode(body, "move custom face")
		}))
	service.Spec.UINForm = true
	return service
}()

type OrderCustomFaceParams struct {
	EmojiID  string
	Position uint32
}

var OrderCustomFace = func() *ExtensionService[*Context, OrderCustomFaceParams, NoOutput] {
	service := NewExtensionService(NewOidbCallSpec(0x902f, 1,
		proton.OidbActionsBaseCustomFaceOrderBodySchema, proton.OidbActionsBaseCustomFaceModifyRespSchema,
		func(_ context.Context, _ *Context, p OrderCustomFaceParams) (wire.Message, error) {
			return wire.Message{
				"env":     wire.Message{"field1": uint32(1024), "osVersion": ClientVersion, "buildVersion": "9.9.26"},
				"emojiId": p.EmojiID, "position": p.Position,
			}, nil
		},
		func(_ context.Context, _ *Context, body wire.Message) (NoOutput, error) {
			return NoOutput{}, customFaceRetCode(body, "order custom face")
		}))
	service.Spec.UINForm = true
	return service
}()

func customFaceRetCode(body wire.Message, operation string) error {
	if code := Uint32(body, "retCode"); code != 0 {
		message := String(body, "errMsg")
		if message == "" {
			message = strconv.FormatUint(uint64(code), 10)
		}
		return fmt.Errorf("%s error: %s", operation, message)
	}
	return nil
}
