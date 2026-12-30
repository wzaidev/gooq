package message

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	RootForwardFileName     = "MultiMsg"
	forwardAppName          = "com.tencent.multimsg"
	maxLightAppPayloadBytes = 4 << 20
)

// EncodeNestedResID composes an outer resource ID and a PbMultiMsgItem
// fileName. QQ resource IDs use Base64 characters and therefore cannot contain
// the colon separator.
func EncodeNestedResID(outerResID, fileName string) string {
	return outerResID + ":" + fileName
}

// DecodeForwardResID splits at the first valid colon. Plain and malformed
// composite IDs default to the outer MultiMsg item, exactly as RecvLongMsg.
func DecodeForwardResID(resID string) (outerResID, targetFileName string) {
	separator := strings.IndexByte(resID, ':')
	if separator > 0 && separator < len(resID)-1 {
		return resID[:separator], resID[separator+1:]
	}
	return resID, RootForwardFileName
}

func resolveForwardResID(options ParseOptions, rawResID string, candidates ...string) string {
	if rawResID != "" {
		return rawResID
	}
	if options.ForwardOuterResID == "" {
		return rawResID
	}
	available := make(map[string]struct{}, len(options.ForwardAvailableFileNames))
	for _, name := range options.ForwardAvailableFileNames {
		available[name] = struct{}{}
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if _, ok := available[candidate]; ok {
			return EncodeNestedResID(options.ForwardOuterResID, candidate)
		}
	}
	return rawResID
}

type forwardOutgoingPayload struct {
	App    string             `json:"app"`
	Config map[string]any     `json:"config"`
	Meta   forwardPayloadMeta `json:"meta"`
	Desc   string             `json:"desc"`
	Extra  string             `json:"extra"`
	Prompt string             `json:"prompt"`
	Ver    string             `json:"ver"`
	View   string             `json:"view"`
}

type forwardPayloadMeta struct {
	Detail forwardPayloadDetail `json:"detail"`
}

type forwardPayloadDetail struct {
	News    []forwardNewsItem `json:"news"`
	ResID   string            `json:"resid"`
	Source  string            `json:"source"`
	Summary string            `json:"summary"`
	Uniseq  string            `json:"uniseq"`
}

type forwardNewsItem struct {
	Text string `json:"text"`
}

func marshalForwardPayload(segment OutgoingForward, resID, uuid string) (string, error) {
	news := make([]forwardNewsItem, len(segment.Preview))
	for i, text := range segment.Preview {
		news[i] = forwardNewsItem{Text: text}
	}
	extra, err := marshalJSONNoEscape(struct {
		Filename string `json:"filename"`
		Tsum     int    `json:"tsum"`
	}{Filename: uuid, Tsum: len(segment.Nodes)})
	if err != nil {
		return "", fmt.Errorf("message: encode forward extra: %w", err)
	}
	payload := forwardOutgoingPayload{
		App: forwardAppName,
		Config: map[string]any{
			"autosize": 1, "forward": 1, "round": 1, "type": "normal", "width": 300,
		},
		Meta: forwardPayloadMeta{Detail: forwardPayloadDetail{
			News: news, ResID: resID, Source: segment.Title, Summary: segment.Summary, Uniseq: uuid,
		}},
		Desc: "[聊天记录]", Extra: string(extra), Prompt: segment.Prompt, Ver: "0.0.0.5", View: "contact",
	}
	encoded, err := marshalJSONNoEscape(payload)
	if err != nil {
		return "", fmt.Errorf("message: encode forward JSON: %w", err)
	}
	return string(encoded), nil
}

func marshalJSONNoEscape(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'}), nil
}

func compressLightApp(payload string) ([]byte, error) {
	var buffer bytes.Buffer
	buffer.WriteByte(1)
	writer := zlib.NewWriter(&buffer)
	if _, err := io.WriteString(writer, payload); err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("message: compress light app: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("message: compress light app: %w", err)
	}
	return buffer.Bytes(), nil
}

func decompressLightApp(data []byte) (string, error) {
	if len(data) < 1 {
		return "", errors.New("message: compressed payload has no prefix byte")
	}
	reader, err := zlib.NewReader(bytes.NewReader(data[1:]))
	if err != nil {
		return "", fmt.Errorf("message: open zlib payload: %w", err)
	}
	limited := &io.LimitedReader{R: reader, N: int64(maxLightAppPayloadBytes) + 1}
	decompressed, readErr := io.ReadAll(limited)
	closeErr := reader.Close()
	if len(decompressed) > maxLightAppPayloadBytes {
		return "", fmt.Errorf("message: inflated light app payload exceeds %d bytes", maxLightAppPayloadBytes)
	}
	if readErr != nil {
		return "", fmt.Errorf("message: inflate zlib payload: %w", readErr)
	}
	if closeErr != nil {
		return "", fmt.Errorf("message: close zlib payload: %w", closeErr)
	}
	return string(decompressed), nil
}

func lightAppName(payload string) (string, bool, error) {
	decoder := json.NewDecoder(strings.NewReader(payload))
	decoder.UseNumber()
	var object map[string]any
	if err := decoder.Decode(&object); err != nil {
		return "", false, fmt.Errorf("message: decode light app JSON: %w", err)
	}
	if object == nil {
		return "", false, errors.New("message: light app JSON must be an object")
	}
	value, ok := object["app"]
	if !ok {
		return "", false, nil
	}
	return jsonPrimitiveContent(value), true, nil
}

func jsonPrimitiveContent(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case json.Number:
		return value.String()
	case bool:
		if value {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}

type forwardIncomingPayload struct {
	App   string              `json:"app"`
	Meta  forwardIncomingMeta `json:"meta"`
	Extra json.RawMessage     `json:"extra"`
}

type forwardIncomingMeta struct {
	Detail forwardPayloadDetail `json:"detail"`
}

func parseForwardJSON(payload string) (forwardIncomingPayload, error) {
	var parsed forwardIncomingPayload
	if err := json.Unmarshal([]byte(payload), &parsed); err != nil {
		return forwardIncomingPayload{}, fmt.Errorf("message: decode forward JSON: %w", err)
	}
	return parsed, nil
}

func extractExtraFileName(extra json.RawMessage) string {
	if len(extra) == 0 || bytes.Equal(bytes.TrimSpace(extra), []byte("null")) {
		return ""
	}
	var object map[string]any
	decoder := json.NewDecoder(bytes.NewReader(extra))
	decoder.UseNumber()
	if err := decoder.Decode(&object); err != nil || object == nil {
		var encoded string
		if err := json.Unmarshal(extra, &encoded); err != nil || strings.TrimSpace(encoded) == "" {
			return ""
		}
		decoder = json.NewDecoder(strings.NewReader(encoded))
		decoder.UseNumber()
		if err := decoder.Decode(&object); err != nil || object == nil {
			return ""
		}
	}
	return jsonPrimitiveContent(object["filename"])
}

type forwardXMLPayload struct {
	XMLName    xml.Name         `xml:"msg"`
	ServiceID  string           `xml:"serviceID,attr"`
	TemplateID string           `xml:"templateID,attr"`
	Action     string           `xml:"action,attr"`
	FileName   string           `xml:"m_fileName,attr"`
	ResID      string           `xml:"m_resid,attr"`
	TSum       string           `xml:"tSum,attr"`
	Items      []forwardXMLItem `xml:"item"`
}

type forwardXMLItem struct {
	Titles    []forwardXMLTitle   `xml:"title"`
	Summaries []forwardXMLSummary `xml:"summary"`
}

type forwardXMLTitle struct {
	Color string `xml:"color,attr"`
	Size  string `xml:"size,attr"`
	Text  string `xml:",chardata"`
}

type forwardXMLSummary struct {
	Color string `xml:"color,attr"`
	Text  string `xml:",chardata"`
}

func parseForwardXML(payload string) (forwardXMLPayload, error) {
	var parsed forwardXMLPayload
	if err := xml.Unmarshal([]byte(payload), &parsed); err != nil {
		return forwardXMLPayload{}, fmt.Errorf("message: decode forward XML: %w", err)
	}
	if len(parsed.Items) == 0 {
		return forwardXMLPayload{}, errors.New("message: forward XML has no item")
	}
	if len(parsed.Items[0].Titles) == 0 {
		return forwardXMLPayload{}, errors.New("message: forward XML item has no title")
	}
	if len(parsed.Items[0].Summaries) == 0 {
		return forwardXMLPayload{}, errors.New("message: forward XML item has no summary")
	}
	return parsed, nil
}
