package ext

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"time"
	"unicode/utf8"

	"errors"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

type ClickInlineKeyboardButtonParams struct {
	GroupID      uint64
	BotAppid     uint64
	ButtonID     string
	CallbackData string
	MsgSeq       uint64
}

type InlineButtonClickResult struct {
	Result     uint64
	ErrMsg     string
	Status     uint32
	PromptText string
	PromptType uint32
	PromptIcon uint32
}

var ClickInlineKeyboardButton = NewExtensionService(NewOidbCallSpec(0x112e, 1,
	proton.OidbActionsBaseOidb0x112eReqSchema, proton.OidbActionsBaseOidb0x112eRespSchema,
	func(_ context.Context, _ *Context, p ClickInlineKeyboardButtonParams) (wire.Message, error) {
		return wire.Message{
			"botAppid": p.BotAppid, "msgSeq": p.MsgSeq, "buttonId": p.ButtonID,
			"callbackData": p.CallbackData, "unknown7": uint32(0), "groupId": p.GroupID, "unknown9": uint32(1),
		}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (InlineButtonClickResult, error) {
		return InlineButtonClickResult{Result: Uint64(body, "result"), ErrMsg: String(body, "errMsg"), PromptText: String(body, "promptText")}, nil
	}))

type ImageOcrParams struct{ ImageURL string }
type OcrCoordinate struct {
	X int32
	Y int32
}
type OcrText struct {
	Text        string
	Confidence  uint32
	Coordinates []OcrCoordinate
}
type OcrResult struct {
	Texts    []OcrText
	Language string
}

var ImageOcr = NewExtensionService(NewOidbCallSpec(0xe07, 0,
	proton.OidbActionsOcrImageOcrReqSchema, proton.OidbActionsOcrImageOcrRespSchema,
	func(_ context.Context, _ *Context, p ImageOcrParams) (wire.Message, error) {
		return wire.Message{
			"version": uint32(1), "client": uint32(0), "entrance": uint32(1),
			"ocrReqBody": wire.Message{
				"imageUrl": p.ImageURL, "originMd5": "", "afterCompressMd5": "",
				"afterCompressFileSize": "", "afterCompressWeight": "", "afterCompressHeight": "", "isCut": false,
			},
		}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (OcrResult, error) {
		if err := EnsureRetCodeZero("image ocr", Int64(body, "retCode"), String(body, "errMsg"), String(body, "wording")); err != nil {
			return OcrResult{}, err
		}
		response := Message(body, "ocrRspBody")
		result := OcrResult{Texts: []OcrText{}, Language: String(response, "language")}
		for _, detection := range Messages(response, "textDetections") {
			text := OcrText{Text: String(detection, "detectedText"), Confidence: Uint32(detection, "confidence"), Coordinates: []OcrCoordinate{}}
			for _, coordinate := range Messages(Message(detection, "polygon"), "coordinates") {
				text.Coordinates = append(text.Coordinates, OcrCoordinate{X: int32(Int64(coordinate, "x")), Y: int32(Int64(coordinate, "y"))})
			}
			result.Texts = append(result.Texts, text)
		}
		return result, nil
	}))

type RequestDbKeyParams struct {
	DBSalt      string
	SessionData []byte
}
type RequestDbKeyResult struct {
	Success   bool
	DBKey     string
	ErrorCode *int64
	ErrorMsg  string
}

var RequestDbKey = func() *RawExtensionService[*Context, RequestDbKeyParams, string, RequestDbKeyResult] {
	service := NewRawExtensionService[*Context, RequestDbKeyParams, string, RequestDbKeyResult](NewOidbCallSpec(0xcde, 2,
		proton.OidbActionsBaseOidb0xcdeReqSchema, proton.OidbActionsBaseOidb0xcdeRespSchema,
		func(_ context.Context, _ *Context, p RequestDbKeyParams) (wire.Message, error) {
			body := wire.Message{"info": wire.Message{"db_salt": p.DBSalt}}
			if p.SessionData != nil {
				body["sessionData"] = p.SessionData
			}
			return body, nil
		},
		func(_ context.Context, _ *Context, body wire.Message) (string, error) {
			key := String(Message(body, "info"), "dbKey")
			if key == "" {
				return "", fmt.Errorf("Oidb 0xcde_2 payload empty (Missing dbKey)")
			}
			return key, nil
		}))
	service.InvokeFunc = func(ctx context.Context, deps *Context, p RequestDbKeyParams, timeout ...time.Duration) (RequestDbKeyResult, error) {
		key, err := InvokeOidb(ctx, deps, service.Spec, p, timeout...)
		if err == nil {
			return RequestDbKeyResult{Success: true, DBKey: key}, nil
		}
		code := int64(-1)
		var oidbErr *OidbError
		if errors.As(err, &oidbErr) {
			code = oidbErr.Code
		}
		message := err.Error()
		if code == 1006 {
			message = "数据库不匹配！检查数据库是否属于当前帐号"
		} else if oidbErr != nil && oidbErr.ServerMsg != "" {
			message = oidbErr.ServerMsg
		}
		return RequestDbKeyResult{Success: false, ErrorCode: &code, ErrorMsg: message}, nil
	}
	return service
}()

type SendGroupSignParams struct{ GroupID uint64 }

var SendGroupSign = func() *ExtensionService[*Context, SendGroupSignParams, NoOutput] {
	service := NewExtensionService(NewOidbCallSpec(0xeb7, 1,
		proton.OidbActionsBaseOidb0xeb7ReqSchema, proton.OidbActionsBaseOidb0xeb7RespSchema,
		func(_ context.Context, deps *Context, p SendGroupSignParams) (wire.Message, error) {
			uin, err := deps.SelfUIN()
			if err != nil {
				return nil, err
			}
			return wire.Message{"signInInfo": wire.Message{
				"uin": strconv.FormatUint(uin, 10), "groupId": strconv.FormatUint(p.GroupID, 10), "version": "9.0.90",
			}}, nil
		}, IgnoreBody[*Context]))
	service.Spec.WireName = func(_, _ int32) string { return "OidbSvcTrpcTcp.0xEB7_1" }
	return service
}()

type TranslateEnToZhParams struct{ Words []string }

var TranslateEnToZh = NewExtensionService(NewOidbCallSpec(0x990, 2,
	proton.OidbActionsBaseOidb0x990ReqSchema, proton.OidbActionsBaseOidb0x990RespSchema,
	func(_ context.Context, _ *Context, p TranslateEnToZhParams) (wire.Message, error) {
		return wire.Message{
			"translateReq": wire.Message{"srcLang": "en", "dstLang": "zh", "words": p.Words},
			"tag10":        uint32(1), "tag12": uint32(1),
		}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) ([]string, error) {
		response := Message(body, "translateResp")
		if response == nil {
			return nil, fmt.Errorf("translate response empty")
		}
		words := Strings(response, "dstWords")
		if words == nil {
			words = []string{}
		}
		return words, nil
	}))

type StrangerStatus struct {
	Status    uint32
	ExtStatus uint32
}

func UnpackStatusWord(raw uint64) StrangerStatus {
	if raw <= 10 {
		return StrangerStatus{Status: uint32(raw * 10)}
	}
	return StrangerStatus{Status: 10, ExtStatus: uint32((raw & 0xff00) + ((raw >> 16) & 0xff))}
}

type GetStrangerStatusParams struct{ UIN uint32 }

var GetStrangerStatus = func() *ExtensionService[*Context, GetStrangerStatusParams, *StrangerStatus] {
	service := NewExtensionService(NewOidbCallSpec(0xfe1, 2,
		proton.OidbActionsBaseOidbStrangerStatusReqSchema, proton.OidbActionsBaseOidbStrangerStatusRespSchema,
		func(_ context.Context, _ *Context, p GetStrangerStatusParams) (wire.Message, error) {
			return wire.Message{"uin": p.UIN, "key": []wire.Message{{"key": uint32(27372)}}}, nil
		},
		func(_ context.Context, _ *Context, body wire.Message) (*StrangerStatus, error) {
			for _, entry := range Messages(Message(Message(body, "data"), "properties"), "entries") {
				if Uint32(entry, "key") == 27372 && Has(entry, "value") {
					status := UnpackStatusWord(Uint64(entry, "value"))
					return &status, nil
				}
			}
			return nil, nil
		}))
	service.Spec.UINForm = true
	return service
}()

type FetchAiVoiceListParams struct {
	GroupID  uint32
	ChatType uint32
}
type AiVoiceItem struct {
	VoiceID          string
	VoiceDisplayName string
	VoiceExampleURL  string
	// Raw is the original decoded voice object, including upstream fields that
	// are not yet represented by the typed convenience fields above.
	Raw wire.Message
}
type AiVoiceCategory struct {
	Category string
	Voices   []AiVoiceItem
	// Raw is the original decoded category object. Re-marshaling it with the
	// generated category schema preserves unknown category and voice fields.
	Raw wire.Message
}

var FetchAiVoiceList = NewExtensionService(NewOidbCallSpec(0x929d, 0,
	proton.OidbActionsMediaOidbAiVoiceListReqSchema, proton.OidbActionsMediaOidbAiVoiceListRespSchema,
	func(_ context.Context, _ *Context, p FetchAiVoiceListParams) (wire.Message, error) {
		return wire.Message{"groupUin": p.GroupID, "chatType": p.ChatType}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) ([]AiVoiceCategory, error) {
		categories := []AiVoiceCategory{}
		for _, category := range Messages(body, "content") {
			item := AiVoiceCategory{Category: String(category, "category"), Voices: []AiVoiceItem{}, Raw: category}
			for _, voice := range Messages(category, "voices") {
				item.Voices = append(item.Voices, AiVoiceItem{
					VoiceID: String(voice, "voiceId"), VoiceDisplayName: String(voice, "voiceDisplayName"), VoiceExampleURL: String(voice, "voiceExampleUrl"), Raw: voice,
				})
			}
			categories = append(categories, item)
		}
		return categories, nil
	}))

type FetchAiVoiceParams struct {
	GroupID   uint32
	VoiceID   string
	Text      string
	ChatType  uint32
	SessionID uint32
}

var FetchAiVoice = NewExtensionService(NewOidbCallSpec(0x929b, 0,
	proton.OidbActionsMediaOidbAiVoiceReqSchema, proton.OidbActionsMediaOidbAiVoiceRespSchema,
	func(_ context.Context, _ *Context, p FetchAiVoiceParams) (wire.Message, error) {
		return wire.Message{
			"groupUin": p.GroupID, "voiceId": p.VoiceID, "text": p.Text,
			"chatType": p.ChatType, "session": wire.Message{"sessionId": p.SessionID},
		}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) (wire.Message, error) {
		bodies := Messages(Message(body, "msgInfo"), "msgInfoBody")
		if len(bodies) == 0 {
			return nil, nil
		}
		return Message(bodies[0], "index"), nil
	}))

type GroupTodoAction string

const (
	GroupTodoSet      GroupTodoAction = "set"
	GroupTodoComplete GroupTodoAction = "complete"
	GroupTodoCancel   GroupTodoAction = "cancel"
)

type GroupTodoParams struct {
	GroupID uint32
	MsgSeq  uint64
	Action  GroupTodoAction
}

var GroupTodo = func() *ExtensionService[*Context, GroupTodoParams, NoOutput] {
	service := ackService(0xf90, 0, proton.OidbActionsBaseOidbGroupTodoSchema,
		func(_ context.Context, _ *Context, p GroupTodoParams) (wire.Message, error) {
			return wire.Message{"groupUin": p.GroupID, "msgSeq": p.MsgSeq}, nil
		})
	service.Spec.ResolveSubCommand = func(p GroupTodoParams, _ *Context) int32 {
		switch p.Action {
		case GroupTodoSet:
			return 1
		case GroupTodoComplete:
			return 2
		case GroupTodoCancel:
			return 3
		default:
			return 0
		}
	}
	original := service.Spec.Serialize
	service.Spec.Serialize = func(ctx context.Context, deps *Context, p GroupTodoParams) (wire.Message, error) {
		if p.Action != GroupTodoSet && p.Action != GroupTodoComplete && p.Action != GroupTodoCancel {
			return nil, fmt.Errorf("unknown group todo action %q", p.Action)
		}
		return original(ctx, deps, p)
	}
	return service
}()

type GetGroupTodoListParams struct{ GroupID uint64 }
type GroupTodoListItem struct {
	SourceID  string
	Sequence  uint64
	Random    int64
	Text      string
	CreatedAt uint64
	UpdatedAt uint64
}

type messageIdentity struct {
	sequence uint64
	random   int64
}

var todoSourcePattern = regexp.MustCompile(`^([1-9]\d*)_(-?\d+)$`)

func parseTodoSource(raw []byte) (string, messageIdentity, error) {
	if len(raw) == 0 || !utf8.Valid(raw) {
		return "", messageIdentity{}, fmt.Errorf("invalid group todo message identity")
	}
	source := string(raw)
	match := todoSourcePattern.FindStringSubmatch(source)
	if match == nil {
		return "", messageIdentity{}, fmt.Errorf("invalid group todo message identity")
	}
	sequence, err1 := strconv.ParseUint(match[1], 10, 64)
	random, err2 := strconv.ParseInt(match[2], 10, 64)
	if err1 != nil || err2 != nil || sequence == 0 || sequence > maxSafeInteger || random > int64(maxSafeInteger) || random < -int64(maxSafeInteger) {
		return "", messageIdentity{}, fmt.Errorf("invalid group todo message identity")
	}
	return source, messageIdentity{sequence: sequence, random: random}, nil
}

func parseTodoJump(raw []byte) (*messageIdentity, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if !utf8.Valid(raw) {
		return nil, fmt.Errorf("invalid group todo jump identity")
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, fmt.Errorf("invalid group todo jump identity")
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("invalid group todo jump identity")
	}
	seq, seqOK := object["seq"].(float64)
	random, randomOK := object["random"].(float64)
	if !seqOK || !randomOK || seq <= 0 || seq > float64(maxSafeInteger) || random < -float64(maxSafeInteger) || random > float64(maxSafeInteger) || math.Trunc(seq) != seq || math.Trunc(random) != random {
		return nil, fmt.Errorf("invalid group todo jump identity")
	}
	return &messageIdentity{sequence: uint64(seq), random: int64(random)}, nil
}

func todoTimestamp(body wire.Message, key, description string) (uint64, error) {
	if !Has(body, key) {
		return 0, nil
	}
	value := Uint64(body, key)
	if value > maxSafeInteger {
		return 0, fmt.Errorf("invalid group todo %s", description)
	}
	return value, nil
}

var GetGroupTodoList = NewExtensionService(NewOidbCallSpec(0x9474, 0,
	proton.OidbActionsBaseOidbQueryGroupTopBannersReqSchema, proton.OidbActionsBaseOidbQueryGroupTopBannersRespSchema,
	func(_ context.Context, _ *Context, p GetGroupTodoListParams) (wire.Message, error) {
		if p.GroupID == 0 || p.GroupID > maxSafeInteger {
			return nil, fmt.Errorf("invalid group id")
		}
		return wire.Message{"groupId": p.GroupID, "bannerFlag": uint32(1)}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) ([]GroupTodoListItem, error) {
		items := []GroupTodoListItem{}
		for _, banner := range Messages(body, "banners") {
			if Bool(banner, "isDisappear") {
				continue
			}
			sourceID, source, err := parseTodoSource(Bytes(banner, "msgId"))
			if err != nil {
				return nil, err
			}
			common := Message(banner, "commonBanner")
			jump, err := parseTodoJump(Bytes(Message(common, "jumpInfo"), "jumpParam"))
			if err != nil {
				return nil, err
			}
			if jump != nil && *jump != source {
				return nil, fmt.Errorf("group todo message identity mismatch")
			}
			text := ""
			ui := Message(common, "ui")
			if Has(ui, "text") {
				text = String(ui, "text")
			} else {
				text = String(Message(banner, "todoBanner"), "text")
			}
			created, err := todoTimestamp(common, "createTime", "create time")
			if err != nil {
				return nil, err
			}
			updated, err := todoTimestamp(common, "updateTime", "update time")
			if err != nil {
				return nil, err
			}
			items = append(items, GroupTodoListItem{SourceID: sourceID, Sequence: source.sequence, Random: source.random, Text: text, CreatedAt: created, UpdatedAt: updated})
		}
		return items, nil
	}))
