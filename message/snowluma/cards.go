package snowluma

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

var multiMsgFileNamePattern = regexp.MustCompile(`(?i)^MultiMsg_[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type decodedCard struct {
	element     Element
	reason      string
	inputBytes  int
	budgetBytes int
}

func invalidCard(inputBytes int, reason string, budgetBytes int) *decodedCard {
	return &decodedCard{reason: reason, inputBytes: inputBytes, budgetBytes: budgetBytes}
}

func decodeCardData(data []byte, remainingOutputBytes int) (*decodedCard, string, bool) {
	if remainingOutputBytes <= 0 {
		return invalidCard(len(data), "message_output_budget_exceeded", 0), "", false
	}
	limit := min(MaxRichCardOutputBytes, remainingOutputBytes)
	decoded := decompressData(data, limit)
	if decoded.reason == "output_limit_exceeded" && limit < MaxRichCardOutputBytes {
		return invalidCard(len(data), "message_output_budget_exceeded", limit), "", false
	}
	if decoded.reason != "" {
		budget := 0
		if decoded.reason == "output_limit_exceeded" {
			budget = limit
		}
		return invalidCard(len(data), decoded.reason, budget), "", false
	}
	return &decodedCard{inputBytes: len(data), budgetBytes: decoded.outputBytes}, decoded.text, true
}

func isXMLCardContent(content string) bool {
	trimmed := trimJavaScriptWhitespace(content)
	return strings.HasPrefix(trimmed, "<") && strings.HasSuffix(trimmed, ">")
}

func (d *decoder) decodeRichMsgCard(elem wire.Message, remaining int) *decodedCard {
	rich := child(elem, "richMsg")
	data := bytesField(rich, "template1")
	if len(data) == 0 {
		return nil
	}
	card, content, ok := decodeCardData(data, remaining)
	if !ok {
		return card
	}
	serviceID := int32Field(rich, "serviceId")
	if serviceID != 1 && !isXMLCardContent(content) {
		return invalidCard(len(data), "invalid_xml", card.budgetBytes)
	}
	var attributes map[string]string
	if serviceID == 0 || serviceID == 35 {
		attributes, _ = ReadXMLMsgAttributes(content)
	}
	if serviceID == 35 || serviceID == 0 && attributes["serviceID"] == "35" {
		resID := attributes["m_resid"]
		fileName := attributes["m_fileName"]
		forwardID := resID
		if forwardID == "" && attributes["action"] == "viewMultiMsg" && multiMsgFileNamePattern.MatchString(fileName) {
			forwardID = fileName
		}
		if forwardID != "" {
			card.element = &ForwardElement{ResID: forwardID, ForwardUUID: fileName}
		} else {
			card.element = &XMLElement{Text: content, SubType: serviceID}
		}
		return card
	}
	if serviceID == 1 {
		parsed, err := parseJSON(content)
		if err != nil {
			return invalidCard(len(data), "invalid_json", card.budgetBytes)
		}
		if _, ok := parsed.(orderedObject); !ok {
			return invalidCard(len(data), "invalid_json_object", card.budgetBytes)
		}
		card.element = &JSONElement{Text: content}
		return card
	}
	card.element = &XMLElement{Text: content, SubType: serviceID}
	return card
}

func (d *decoder) decodeLightAppCard(elem wire.Message, remaining int) *decodedCard {
	data := bytesField(child(elem, "lightApp"), "data")
	if len(data) == 0 {
		return nil
	}
	card, content, ok := decodeCardData(data, remaining)
	if !ok {
		return card
	}
	parsed, err := parseJSON(content)
	if err != nil {
		return invalidCard(len(data), "invalid_json", card.budgetBytes)
	}
	object, ok := parsed.(orderedObject)
	if !ok {
		return invalidCard(len(data), "invalid_json_object", card.budgetBytes)
	}
	if app, _ := object.get("app").(string); app == "com.tencent.multimsg" {
		meta, _ := object.get("meta").(orderedObject)
		detail, _ := meta.get("detail").(orderedObject)
		resID, _ := detail.get("resid").(string)
		uniseq, _ := detail.get("uniseq").(string)
		if resID != "" {
			card.element = &ForwardElement{ResID: resID, ForwardUUID: uniseq}
			return card
		}
	}
	card.element = &JSONElement{Text: content}
	return card
}

type decodedCards struct {
	rich, light *decodedCard
}

func (d *decoder) decodeCardsOnce(elems []wire.Message) map[int]decodedCards {
	result := make(map[int]decodedCards)
	remaining := MaxRichCardMessageOutputBytes
	for index, elem := range elems {
		var cards decodedCards
		cards.rich = d.decodeRichMsgCard(elem, remaining)
		if cards.rich != nil {
			remaining = max(0, remaining-cards.rich.budgetBytes)
		}
		cards.light = d.decodeLightAppCard(elem, remaining)
		if cards.light != nil {
			remaining = max(0, remaining-cards.light.budgetBytes)
		}
		if cards.rich == nil && cards.light == nil {
			continue
		}
		result[index] = cards
		for _, entry := range []struct {
			source string
			card   *decodedCard
		}{{"rich", cards.rich}, {"light", cards.light}} {
			if entry.card != nil && entry.card.reason != "" {
				d.report(Diagnostic{
					Message: fmt.Sprintf("wire %s card ignored inputBytes=%d reason=%s", entry.source, entry.card.inputBytes, entry.card.reason),
					Reason:  entry.card.reason, Path: entry.source, Source: entry.source,
					InputBytes: entry.card.inputBytes, BudgetBytes: entry.card.budgetBytes,
				})
			}
		}
	}
	return result
}

// orderedObject preserves JSON insertion order for the recursive FlashTransfer
// lookup, whose source semantics inspect Object.values in declaration order.
type orderedObject struct {
	keys   []string
	values map[string]any
}

func (o orderedObject) get(key string) any {
	if o.values == nil {
		return nil
	}
	return o.values[key]
}

func parseJSON(text string) (any, error) {
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	value, err := parseJSONValue(decoder)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("trailing JSON value")
		}
		return nil, err
	}
	return value, nil
}

func parseJSONValue(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	delim, isDelim := token.(json.Delim)
	if !isDelim {
		return token, nil
	}
	switch delim {
	case '{':
		object := orderedObject{values: make(map[string]any)}
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, fmt.Errorf("JSON object key is not a string")
			}
			value, err := parseJSONValue(decoder)
			if err != nil {
				return nil, err
			}
			if _, exists := object.values[key]; !exists {
				object.keys = append(object.keys, key)
			}
			// JSON.parse keeps the last value without moving the original key.
			object.values[key] = value
		}
		if _, err := decoder.Token(); err != nil {
			return nil, err
		}
		return object, nil
	case '[':
		values := []any{}
		for decoder.More() {
			value, err := parseJSONValue(decoder)
			if err != nil {
				return nil, err
			}
			values = append(values, value)
		}
		if _, err := decoder.Token(); err != nil {
			return nil, err
		}
		return values, nil
	default:
		return nil, fmt.Errorf("unexpected JSON delimiter %q", delim)
	}
}

func deepFindValue(object any, keys []string, depth int) (any, bool) {
	if depth > 8 || object == nil {
		return nil, false
	}
	switch value := object.(type) {
	case orderedObject:
		for _, key := range keys {
			candidate, exists := value.values[key]
			if exists && candidate != nil && candidate != "" {
				return candidate, true
			}
		}
		for _, key := range value.keys {
			if found, ok := deepFindValue(value.values[key], keys, depth+1); ok {
				return found, true
			}
		}
	case []any:
		for _, entry := range value {
			if found, ok := deepFindValue(entry, keys, depth+1); ok {
				return found, true
			}
		}
	}
	return nil, false
}

func walkJSONStrings(value any, depth int, visit func(string)) {
	if depth > 8 || value == nil {
		return
	}
	switch entry := value.(type) {
	case string:
		visit(entry)
	case orderedObject:
		for _, key := range entry.keys {
			walkJSONStrings(entry.values[key], depth+1, visit)
		}
	case []any:
		for _, child := range entry {
			walkJSONStrings(child, depth+1, visit)
		}
	}
}

func decodeURIComponent(text string) string {
	decoded, err := url.PathUnescape(text)
	if err != nil || !utf8.ValidString(decoded) {
		return text
	}
	return decoded
}

func parseQueryValue(text, key string) string {
	pattern := regexp.MustCompile(`[?&]` + regexp.QuoteMeta(key) + `=([^&\s"']+)`)
	match := pattern.FindStringSubmatch(text)
	if match == nil {
		return ""
	}
	return trimJavaScriptWhitespace(decodeURIComponent(match[1]))
}

type flashCard struct {
	filesetID string
	fileName  string
	sceneType int64
	sceneSet  bool
}

func collectSchemeFields(object any) (string, int64, bool) {
	schemes := []string{}
	walkJSONStrings(object, 0, func(value string) {
		if strings.Contains(value, "fileset_id=") || strings.Contains(value, "open_fileset") {
			schemes = append(schemes, value)
		}
	})
	for _, scheme := range schemes {
		filesetID := parseQueryValue(scheme, "fileset_id")
		if filesetID == "" {
			continue
		}
		rawScene := parseQueryValue(scheme, "scene_type")
		scene, ok := safeNonnegativeInteger(rawScene)
		return filesetID, scene, rawScene != "" && ok
	}
	return "", 0, false
}

func safeNonnegativeInteger(raw string) (int64, bool) {
	raw = trimJavaScriptWhitespace(raw)
	if raw == "" {
		// Number(whitespace) is zero. Query callers separately require a nonempty
		// original value before using the result.
		return 0, true
	}
	var number float64
	var err error
	if len(raw) > 2 && raw[0] == '0' && (raw[1] == 'x' || raw[1] == 'X' || raw[1] == 'b' || raw[1] == 'B' || raw[1] == 'o' || raw[1] == 'O') {
		base := 16
		if raw[1] == 'b' || raw[1] == 'B' {
			base = 2
		} else if raw[1] == 'o' || raw[1] == 'O' {
			base = 8
		}
		var integer uint64
		integer, err = strconv.ParseUint(raw[2:], base, 64)
		number = float64(integer)
	} else {
		number, err = strconv.ParseFloat(raw, 64)
	}
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) || number < 0 || number > 1<<53-1 || math.Trunc(number) != number {
		return 0, false
	}
	return int64(number), true
}

func safeNonnegativeJSONNumber(value any) (int64, bool) {
	switch entry := value.(type) {
	case bool:
		if entry {
			return 1, true
		}
		return 0, true
	case orderedObject:
		return 0, false
	default:
		return safeNonnegativeInteger(jsString(value))
	}
}

func jsString(value any) string {
	switch entry := value.(type) {
	case nil:
		return "undefined"
	case string:
		return entry
	case bool:
		if entry {
			return "true"
		}
		return "false"
	case json.Number:
		number, err := strconv.ParseFloat(entry.String(), 64)
		if err == nil {
			return strconv.FormatFloat(number, 'g', -1, 64)
		}
		return entry.String()
	case orderedObject:
		return "[object Object]"
	case []any:
		parts := make([]string, len(entry))
		for i, child := range entry {
			if child != nil {
				parts[i] = jsString(child)
			}
		}
		return strings.Join(parts, ",")
	default:
		return fmt.Sprint(entry)
	}
}

var jsonQueryPattern = regexp.MustCompile(`[?&]json=([^)\s]+)`)

func parseFlashTransferCard(content string) *flashCard {
	var object any
	decodedJSON := ""
	if match := jsonQueryPattern.FindStringSubmatch(content); match != nil {
		decodedJSON = decodeURIComponent(match[1])
		if parsed, err := parseJSON(decodedJSON); err == nil {
			object = parsed
		}
	}
	fromKeys := ""
	if object != nil {
		if value, ok := deepFindValue(object, []string{"fileSetId", "filesetId", "fileset_id", "file_set_id"}, 0); ok {
			fromKeys = trimJavaScriptWhitespace(jsString(value))
		}
	}
	fromSchemeID, fromSchemeScene, fromSchemeSceneSet := "", int64(0), false
	if object != nil {
		fromSchemeID, fromSchemeScene, fromSchemeSceneSet = collectSchemeFields(object)
	}
	fromRawID := parseQueryValue(decodedJSON, "fileset_id")
	filesetID := fromKeys
	if filesetID == "" {
		filesetID = fromSchemeID
	}
	if filesetID == "" {
		filesetID = fromRawID
	}
	if filesetID == "" && object != nil {
		busID, found := deepFindValue(object, []string{"busId"}, 0)
		if (!found || busID != "FlashTransfer") && !strings.Contains(content, "flash_transfer") {
			return nil
		}
	}
	card := &flashCard{filesetID: filesetID}
	if object != nil {
		if title, ok := deepFindValue(object, []string{"title", "fileName", "name"}, 0); ok {
			card.fileName = jsString(title)
		}
		if rawScene, ok := deepFindValue(object, []string{"sceneType", "scene_type"}, 0); ok {
			if scene, valid := safeNonnegativeJSONNumber(rawScene); valid {
				card.sceneType, card.sceneSet = scene, true
			}
		}
	}
	if !card.sceneSet && fromSchemeSceneSet {
		card.sceneType, card.sceneSet = fromSchemeScene, true
	}
	rawSceneText := parseQueryValue(decodedJSON, "scene_type")
	if !card.sceneSet && rawSceneText != "" {
		if scene, valid := safeNonnegativeInteger(rawSceneText); valid {
			card.sceneType, card.sceneSet = scene, true
		}
	}
	return card
}

func isFlashTransferMarkdown(markdown wire.Message, content string) bool {
	return int32Field(markdown, "extType") == 1 && stringField(child(markdown, "extInfo"), "filesetId") != "" ||
		strings.Contains(content, "FlashTransfer") || strings.Contains(content, "flash_transfer")
}

var flashSummaryPrefix = regexp.MustCompile(`^\[QQ闪传\]\s*`)

func decodeFlashTransfer(markdown wire.Message) Element {
	var ext wire.Message
	if uint32Field(markdown, "extType") == 1 {
		ext = child(markdown, "extInfo")
	}
	card := parseFlashTransferCard(stringField(markdown, "content"))
	filesetID := stringField(ext, "filesetId")
	if filesetID == "" && card != nil {
		filesetID = card.filesetID
	}
	filesetID = trimJavaScriptWhitespace(filesetID)
	if filesetID == "" {
		return nil
	}
	fileName := trimJavaScriptWhitespace(stringField(ext, "name"))
	if fileName == "" && card != nil {
		fileName = trimJavaScriptWhitespace(card.fileName)
	}
	if fileName == "" {
		fileName = trimJavaScriptWhitespace(flashSummaryPrefix.ReplaceAllString(stringField(markdown, "summary"), ""))
	}
	var scene int64
	if card != nil {
		scene = card.sceneType
	}
	return &FlashFileElement{
		FilesetID: filesetID, FileName: fileName, SceneType: scene,
		ThumbURL: trimJavaScriptWhitespace(stringField(child(child(ext, "thumbnail"), "download"), "downloadUrl")),
	}
}

func (d *decoder) decodeMarkdownCommonElement(data []byte, businessType uint32) Element {
	markdown := d.decodeProtobufPayload("commonElem.markdown", data, schemas.ActionMarkdownDataSchema)
	content := stringField(markdown, "content")
	if markdown != nil && businessType == 3 && isFlashTransferMarkdown(markdown, content) {
		return decodeFlashTransfer(markdown)
	}
	if content == "" {
		return nil
	}
	return &MarkdownElement{Text: content}
}

func (d *decoder) decodeMarkdownElementsOnce(elems []wire.Message) map[int]Element {
	result := make(map[int]Element)
	for index, elem := range elems {
		common := child(elem, "commonElem")
		businessType := uint32Field(common, "businessType")
		if int32Field(common, "serviceType") != 45 || businessType != 1 && businessType != 3 && businessType != 4 || len(bytesField(common, "pbElem")) == 0 {
			continue
		}
		// A present map entry with a nil Element records an attempted, failed decode.
		result[index] = d.decodeMarkdownCommonElement(bytesField(common, "pbElem"), businessType)
	}
	return result
}

func (d *decoder) decodeInlineKeyboardCommonElement(data []byte) Element {
	extra := d.decodeProtobufPayload("commonElem.inlineKeyboard", data, schemas.ElementInlineKeyboardExtraSchema)
	keyboard := child(extra, "keyboard")
	if keyboard == nil {
		return nil
	}
	result := &InlineKeyboardElement{
		BotAppID: strconv.FormatUint(uint64Field(keyboard, "botAppid"), 10), Rows: []InlineKeyboardRow{},
	}
	for _, row := range children(keyboard, "rows") {
		decodedRow := InlineKeyboardRow{Buttons: []InlineKeyboardButton{}}
		for _, button := range children(row, "buttons") {
			render := child(button, "renderData")
			action := child(button, "action")
			permission := child(action, "permission")
			decodedRow.Buttons = append(decodedRow.Buttons, InlineKeyboardButton{
				ID: stringField(button, "id"), Label: stringField(render, "label"), VisitedLabel: stringField(render, "visitedLabel"),
				Style: uint32Field(render, "style"), Type: uint32Field(action, "type"), ClickLimit: uint32Field(action, "clickLimit"),
				UnsupportedTips: stringField(action, "unsupportedTips"), Data: stringField(action, "data"),
				AtBotShowChannelList: boolField(action, "atBotShowChannelList"), PermissionType: uint32Field(permission, "type"),
				SpecifyRoleIDs: nonNilStrings(stringValues(permission, "specifyRoleIds")),
				SpecifyUserIDs: nonNilStrings(stringValues(permission, "specifyUserIds")),
				IsReply:        boolField(action, "reply"), Enter: boolField(action, "enter"), Anchor: uint32Field(action, "anchor"),
			})
		}
		result.Rows = append(result.Rows, decodedRow)
	}
	return result
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func (d *decoder) decodeInlineKeyboardsOnce(elems []wire.Message) map[int]Element {
	result := make(map[int]Element)
	for index, elem := range elems {
		common := child(elem, "commonElem")
		serviceType := int32Field(common, "serviceType")
		if serviceType != 46 && serviceType != 50 && serviceType != 51 || uint32Field(common, "businessType") != 1 || len(bytesField(common, "pbElem")) == 0 {
			continue
		}
		result[index] = d.decodeInlineKeyboardCommonElement(bytesField(common, "pbElem"))
	}
	return result
}
