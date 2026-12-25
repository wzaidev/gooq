package snowelements

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/wzaidev/gooq/wire"
)

func xmlPreviewText(value string) string {
	var normalized strings.Builder
	normalized.Grow(len(value))
	for len(value) != 0 {
		r, size := utf8.DecodeRuneInString(value)
		if r == utf8.RuneError && size == 1 {
			normalized.WriteRune(utf8.RuneError)
			value = value[1:]
			continue
		}
		value = value[size:]
		switch {
		case r >= 0 && r <= 8, r == 0x0b, r == 0x0c, r >= 0x0e && r <= 0x1f, r == 0xfffe, r == 0xffff:
			normalized.WriteRune(utf8.RuneError)
		default:
			normalized.WriteRune(r)
		}
	}
	return normalized.String()
}

func escapeXML(value string) string {
	return strings.NewReplacer(
		"&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;",
		"\t", "&#x9;", "\n", "&#xA;", "\r", "&#xD;",
	).Replace(value)
}

func escapeForwardPreview(value, field string, send *SendContext) string {
	normalized := xmlPreviewText(value)
	if normalized != value && send != nil && send.OnPreviewNormalized != nil {
		send.OnPreviewNormalized(field)
	}
	return escapeXML(normalized)
}

func newUUID(send *SendContext) (string, error) {
	if send != nil && send.NewUUID != nil {
		value, err := send.NewUUID()
		if err != nil {
			return "", fmt.Errorf("snowelements: generate forward UUID: %w", err)
		}
		return value, nil
	}
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", fmt.Errorf("snowelements: generate forward UUID: %w", err)
	}
	value[6] = value[6]&0x0f | 0x40
	value[8] = value[8]&0x3f | 0x80
	encoded := hex.EncodeToString(value[:])
	return encoded[0:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:32], nil
}

func forwardPreviewValues(element Element) (source, summary, prompt string, news []ForwardNews, total int64) {
	source = stringValue(element["forwardSource"])
	if source == "" {
		source = "聊天记录"
	}
	summary = stringValue(element["forwardSummary"])
	if summary == "" {
		summary = "查看转发消息"
	}
	prompt = stringValue(element["forwardPrompt"])
	if prompt == "" {
		prompt = "[聊天记录]"
	}
	news = make([]ForwardNews, 0)
	if rawNews, present := element["forwardNews"]; present {
		items, _ := sliceValues(rawNews)
		news = make([]ForwardNews, 0, len(items))
		for _, raw := range items {
			item, _ := normalizeObject(raw)
			news = append(news, ForwardNews{Text: stringValue(item["text"])})
		}
	}
	total, _ = integerValue(element, "forwardTSum")
	if total <= 0 {
		total = int64(len(news))
		if total < 1 {
			total = 1
		}
	}
	return source, summary, prompt, news, total
}

// BuildForwardElement builds the flat RichMsg XML or nested LightApp preview.
// An optional SendContext supplies deterministic UUID and normalization hooks.
func BuildForwardElement(value any, contexts ...*SendContext) (wire.Message, error) {
	if len(contexts) > 1 {
		return nil, fmt.Errorf("snowelements: BuildForwardElement accepts at most one SendContext")
	}
	element, err := ValidateMessageElement(value, W)
	if err != nil {
		return nil, err
	}
	var send *SendContext
	if len(contexts) == 1 {
		send = contexts[0]
	}
	return makeForwardElement(element, send)
}

func makeForwardElement(element Element, send *SendContext) (wire.Message, error) {
	resID := strings.TrimSpace(stringValue(element["resId"]))
	if resID == "" {
		return nil, validationError(ValidationInvalidField, "forward resId is required", ElementForward, "resId")
	}
	forwardUUID := stringValue(element["forwardUuid"])
	uniseq := strings.TrimSpace(forwardUUID)
	if uniseq == "" {
		var err error
		uniseq, err = newUUID(send)
		if err != nil {
			return nil, err
		}
	}
	source, summary, prompt, news, total := forwardPreviewValues(element)
	if forwardUUID == "" {
		if xmlPreviewText(resID) != resID {
			return nil, validationError(
				ValidationInvalidField, "forward resId contains invalid characters", ElementForward, "resId",
			)
		}
		escapedSource := escapeForwardPreview(source, "source", send)
		var titles strings.Builder
		for i, item := range news {
			titles.WriteString(`<title color="#777777" size="26">`)
			titles.WriteString(escapeForwardPreview(item.Text, fmt.Sprintf("news[%d]", i), send))
			titles.WriteString(`</title>`)
		}
		var xml strings.Builder
		xml.WriteString(`<?xml version='1.0' encoding='UTF-8' standalone='yes'?> `)
		xml.WriteString(`<msg serviceID="35" templateID="1" action="viewMultiMsg" brief="`)
		xml.WriteString(escapeForwardPreview(prompt, "prompt", send))
		xml.WriteString(`" m_fileName="`)
		xml.WriteString(escapeXML(uniseq))
		xml.WriteString(`" m_resid="`)
		xml.WriteString(escapeXML(resID))
		xml.WriteString(`" tSum="`)
		xml.WriteString(strconv.FormatInt(total, 10))
		xml.WriteString(`" flag="3"><item layout="1"> `)
		xml.WriteString(`<title color="#000000" size="34">`)
		xml.WriteString(escapedSource)
		xml.WriteString(`</title>`)
		xml.WriteString(titles.String())
		xml.WriteString(` <hr></hr> <summary color="#808080">`)
		xml.WriteString(escapeForwardPreview(summary, "summary", send))
		xml.WriteString(`</summary></item> <source name="`)
		xml.WriteString(escapedSource)
		xml.WriteString(`"></source> </msg>`)
		payload, err := deflatedPayload(xml.String())
		if err != nil {
			return nil, err
		}
		return wire.Message{"richMsg": wire.Message{"template1": payload, "serviceId": int32(35)}}, nil
	}

	extra, err := jsonWithoutHTMLEscape(struct {
		Filename string `json:"filename"`
		TSum     int64  `json:"tsum"`
	}{Filename: uniseq, TSum: total})
	if err != nil {
		return nil, err
	}
	lightApp := forwardLightApp{
		App: "com.tencent.multimsg",
		Config: forwardLightAppConfig{
			Autosize: 1, Forward: 1, Round: 1, Type: "normal", Width: 300,
		},
		Desc:  prompt,
		Extra: extra,
		Meta: forwardLightAppMeta{Detail: forwardLightAppDetail{
			News: news, ResID: resID, Source: source, Summary: summary, Uniseq: uniseq,
		}},
		Prompt: prompt,
		Ver:    "0.0.0.5",
		View:   "contact",
	}
	encoded, err := jsonWithoutHTMLEscape(lightApp)
	if err != nil {
		return nil, err
	}
	payload, err := deflatedPayload(encoded)
	if err != nil {
		return nil, err
	}
	return wire.Message{"lightApp": wire.Message{"data": payload}}, nil
}

func buildForward(_ context.Context, element Element, send *SendContext, _ *buildState) ([]wire.Message, error) {
	return single(makeForwardElement(element, send))
}

type forwardLightAppConfig struct {
	Autosize int64  `json:"autosize"`
	Forward  int64  `json:"forward"`
	Round    int64  `json:"round"`
	Type     string `json:"type"`
	Width    int64  `json:"width"`
}

type forwardLightAppDetail struct {
	News    []ForwardNews `json:"news"`
	ResID   string        `json:"resid"`
	Source  string        `json:"source"`
	Summary string        `json:"summary"`
	Uniseq  string        `json:"uniseq"`
}

type forwardLightAppMeta struct {
	Detail forwardLightAppDetail `json:"detail"`
}

type forwardLightApp struct {
	App    string                `json:"app"`
	Config forwardLightAppConfig `json:"config"`
	Desc   string                `json:"desc"`
	Extra  string                `json:"extra"`
	Meta   forwardLightAppMeta   `json:"meta"`
	Prompt string                `json:"prompt"`
	Ver    string                `json:"ver"`
	View   string                `json:"view"`
}

func jsonWithoutHTMLEscape(value any) (string, error) {
	var output bytes.Buffer
	encoder := json.NewEncoder(&output)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return "", fmt.Errorf("snowelements: encode forward preview JSON: %w", err)
	}
	return strings.TrimSuffix(output.String(), "\n"), nil
}
