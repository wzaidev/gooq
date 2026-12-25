package snowelements

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Element is the canonical JSON-shaped message-element representation. The
// manifest, rather than a Go struct's default values, defines field presence.
type Element = map[string]any

// ElementType is a member of the closed SnowLuma element vocabulary.
type ElementType string

const (
	ElementText           ElementType = "text"
	ElementAt             ElementType = "at"
	ElementFace           ElementType = "face"
	ElementReply          ElementType = "reply"
	ElementJSON           ElementType = "json"
	ElementXML            ElementType = "xml"
	ElementForward        ElementType = "forward"
	ElementImage          ElementType = "image"
	ElementRecord         ElementType = "record"
	ElementVideo          ElementType = "video"
	ElementMarketFace     ElementType = "mface"
	ElementFile           ElementType = "file"
	ElementPoke           ElementType = "poke"
	ElementMarkdown       ElementType = "markdown"
	ElementInlineKeyboard ElementType = "inline_keyboard"
	ElementFlashFile      ElementType = "flash_file"
)

// ElementDirection identifies one side of the four-way element contract.
type Direction string

const (
	DirectionDecode  Direction = "D" // QQ wire -> MessageElement
	DirectionSegment Direction = "S" // MessageElement -> OneBot segment
	DirectionParse   Direction = "P" // OneBot segment -> MessageElement
	DirectionWire    Direction = "W" // MessageElement -> QQ wire

	D = DirectionDecode
	S = DirectionSegment
	P = DirectionParse
	W = DirectionWire
)

var ElementDirections = [...]Direction{D, S, P, W}

// DirectionSupport records whether a direction is implemented or intentionally
// impossible. SupportNo is an explicit known gap, not permission to drop input.
type DirectionSupport string

const (
	SupportYes        DirectionSupport = "yes"
	SupportNo         DirectionSupport = "no"
	SupportByDesignNo DirectionSupport = "by-design-no"
)

// ElementSpec is the executable closed-field contract for one element type.
type ElementSpec struct {
	Directions     map[Direction]DirectionSupport
	Fields         []string
	RequiredFields []string
	Note           string
}

func directions(d, s, p, w DirectionSupport) map[Direction]DirectionSupport {
	return map[Direction]DirectionSupport{D: d, S: s, P: p, W: w}
}

func yesDirections() map[Direction]DirectionSupport {
	return directions(SupportYes, SupportYes, SupportYes, SupportYes)
}

// ElementManifest ports SnowLuma's single authoritative D/S/P/W table. Treat it
// as read-only. ReconcileDirection verifies concrete dispatchers against it.
var ElementManifest = map[ElementType]ElementSpec{
	ElementText: {
		Directions: yesDirections(), Fields: []string{"text"}, RequiredFields: []string{"text"},
	},
	ElementAt: {
		Directions: yesDirections(), Fields: []string{"targetUin", "uid", "text"}, RequiredFields: []string{"targetUin"},
	},
	ElementFace: {
		Directions: yesDirections(), Fields: []string{"faceId", "large", "resultId"}, RequiredFields: []string{"faceId"},
	},
	ElementReply: {
		Directions: yesDirections(),
		Fields:     []string{"replySeq", "replyMessageId", "replySenderUin", "replyTime", "replyRandom", "replyElements"},
		RequiredFields: []string{
			"replySeq",
		},
	},
	ElementJSON: {
		Directions: yesDirections(), Fields: []string{"text"}, RequiredFields: []string{"text"},
	},
	ElementXML: {
		Directions: yesDirections(), Fields: []string{"text", "subType"}, RequiredFields: []string{"text"},
	},
	ElementForward: {
		Directions: yesDirections(),
		Fields: []string{
			"resId", "forwardSource", "forwardSummary", "forwardPrompt", "forwardNews", "forwardTSum", "forwardUuid",
		},
		RequiredFields: []string{"resId"},
	},
	ElementImage: {
		Directions: yesDirections(),
		Fields: []string{
			"imageUrl", "fileId", "fileName", "fileSize", "url", "subType", "summary", "width", "height",
			"flash", "md5Hex", "sha1Hex", "picFormat", "noByteFallback",
		},
		RequiredFields: []string{},
		Note:           "media: W uploads through an injected media uploader",
	},
	ElementRecord: {
		Directions: yesDirections(),
		Fields: []string{
			"fileName", "fileId", "fileSize", "fileHash", "url", "duration", "md5Hex", "sha1Hex", "voiceFormat",
			"noByteFallback", "mediaNode",
		},
		RequiredFields: []string{},
		Note:           "media",
	},
	ElementVideo: {
		Directions: yesDirections(),
		Fields: []string{
			"fileName", "fileId", "fileSize", "fileHash", "url", "thumbUrl", "duration", "width", "height",
			"md5Hex", "sha1Hex", "videoFormat", "noByteFallback", "mediaNode",
		},
		RequiredFields: []string{},
		Note:           "media",
	},
	ElementMarketFace: {
		Directions: yesDirections(), Fields: []string{"emojiId", "emojiPackageId", "emojiKey", "text"}, RequiredFields: []string{"emojiId"},
		Note: "market face is reported as an image segment with emoji markers and parsed back as mface",
	},
	ElementFile: {
		Directions:     yesDirections(),
		Fields:         []string{"fileId", "fileName", "fileSize", "fileHash", "url", "md5Hex", "sha1Hex"},
		RequiredFields: []string{},
		Note:           "live sends use a dedicated file pipeline; W emits transElem(24) only for group forward-fake storage",
	},
	ElementPoke: {
		Directions: yesDirections(), Fields: []string{"subType"}, RequiredFields: []string{"subType"},
		Note: "W is a standalone direct-private window shake, not send_poke",
	},
	ElementMarkdown: {
		Directions: yesDirections(), Fields: []string{"text"}, RequiredFields: []string{"text"},
	},
	ElementInlineKeyboard: {
		Directions:     directions(SupportYes, SupportYes, SupportNo, SupportNo),
		Fields:         []string{"botAppid", "rows"},
		RequiredFields: []string{"botAppid", "rows"},
		Note:           "receive/report only; ordinary outbound messages cannot send bot keyboards",
	},
	ElementFlashFile: {
		Directions:     directions(SupportYes, SupportYes, SupportByDesignNo, SupportByDesignNo),
		Fields:         []string{"filesetId", "sceneType", "fileName", "thumbUrl"},
		RequiredFields: []string{"filesetId"},
		Note:           "use send_flash_msg instead of P/W",
	},
}

// MessageElementValidationCode is stable for OneBot BAD_REQUEST mapping.
type MessageElementValidationCode string

const (
	ValidationUnknownType     MessageElementValidationCode = "UNKNOWN_TYPE"
	ValidationUnsendableType  MessageElementValidationCode = "UNSENDABLE_TYPE"
	ValidationMissingField    MessageElementValidationCode = "MISSING_FIELD"
	ValidationUnexpectedField MessageElementValidationCode = "UNEXPECTED_FIELD"
	ValidationInvalidField    MessageElementValidationCode = "INVALID_FIELD"
)

// MessageElementValidationError describes invalid input without collapsing all
// failures into an untyped string. ElementType and Field are empty when not
// applicable.
type MessageElementValidationError struct {
	Code        MessageElementValidationCode
	Message     string
	ElementType string
	Field       string
}

func (e *MessageElementValidationError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

// ValidationError is a shorter alias for MessageElementValidationError.
type ValidationError = MessageElementValidationError

func validationError(code MessageElementValidationCode, message string, elementType ElementType, field string) *MessageElementValidationError {
	return &MessageElementValidationError{Code: code, Message: message, ElementType: string(elementType), Field: field}
}

// TypesForDirection returns the sorted closed set declared SupportYes.
func TypesForDirection(direction Direction) []ElementType {
	result := make([]ElementType, 0, len(ElementManifest))
	for elementType, spec := range ElementManifest {
		if spec.Directions[direction] == SupportYes {
			result = append(result, elementType)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}

// ReconcileDirection compares a concrete dispatcher's complete type set with
// the manifest. Both omissions and accidental extra handlers are failures.
func ReconcileDirection(direction Direction, handled []ElementType) error {
	if direction != D && direction != S && direction != P && direction != W {
		return fmt.Errorf("snowelements: unknown element direction %q", direction)
	}
	expected := TypesForDirection(direction)
	actual := append([]ElementType(nil), handled...)
	sort.Slice(actual, func(i, j int) bool { return actual[i] < actual[j] })
	seen := make(map[ElementType]struct{}, len(actual))
	for _, elementType := range actual {
		if _, exists := seen[elementType]; exists {
			return fmt.Errorf("snowelements: direction %s has duplicate handler %q", direction, elementType)
		}
		seen[elementType] = struct{}{}
	}
	var missing, unexpected []ElementType
	expectedSet := make(map[ElementType]struct{}, len(expected))
	for _, elementType := range expected {
		expectedSet[elementType] = struct{}{}
		if _, ok := seen[elementType]; !ok {
			missing = append(missing, elementType)
		}
	}
	for _, elementType := range actual {
		if _, ok := expectedSet[elementType]; !ok {
			unexpected = append(unexpected, elementType)
		}
	}
	if len(missing) != 0 || len(unexpected) != 0 {
		return fmt.Errorf("snowelements: direction %s dispatch mismatch: missing=%v unexpected=%v", direction, missing, unexpected)
	}
	return nil
}

// ReconcileManifest reconciles all four D/S/P/W dispatchers atomically.
func ReconcileManifest(handled map[Direction][]ElementType) error {
	var errs []error
	for _, direction := range ElementDirections {
		if err := ReconcileDirection(direction, handled[direction]); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

var inputSugarSegments = map[string]struct{}{
	"node": {}, "share": {}, "music": {}, "location": {}, "contact": {},
	"rps": {}, "dice": {}, "shake": {}, "anonymous": {},
}

// InputSugarSegments returns parser-only OneBot words excluded from the real
// element manifest. They must be normalized or rejected before this package.
func InputSugarSegments() []string {
	result := make([]string, 0, len(inputSugarSegments))
	for value := range inputSugarSegments {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

var (
	stringFields = fieldSet(
		"text", "uid", "imageUrl", "fileId", "fileName", "fileHash", "url", "thumbUrl", "summary",
		"emojiId", "emojiKey", "resId", "filesetId", "forwardSource", "forwardSummary", "forwardPrompt",
		"forwardUuid", "md5Hex", "sha1Hex", "botAppid", "resultId",
	)
	numberFields = fieldSet(
		"faceId", "targetUin", "fileSize", "replySeq", "replyMessageId", "replySenderUin", "replyTime",
		"replyRandom", "subType", "duration", "width", "height", "emojiPackageId", "sceneType", "forwardTSum",
		"picFormat", "videoFormat", "voiceFormat",
	)
	booleanFields  = fieldSet("flash", "noByteFallback", "large")
	md5Pattern     = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)
	sha1Pattern    = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)
	decimalPattern = regexp.MustCompile(`^[0-9]+$`)
)

func fieldSet(fields ...string) map[string]struct{} {
	result := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		result[field] = struct{}{}
	}
	return result
}

func optionalDirection(direction []Direction) (Direction, error) {
	if len(direction) > 1 {
		return "", fmt.Errorf("snowelements: at most one validation direction is allowed")
	}
	if len(direction) == 0 {
		return "", nil
	}
	if direction[0] != D && direction[0] != S && direction[0] != P && direction[0] != W {
		return "", fmt.Errorf("snowelements: unknown element direction %q", direction[0])
	}
	return direction[0], nil
}

// ValidateMessageElement normalizes a map or JSON-tagged struct and validates it
// against the closed manifest. Nested reply elements are recursively validated
// without inheriting P/W, exactly as quoted receive-side content requires.
func ValidateMessageElement(value any, direction ...Direction) (Element, error) {
	dir, err := optionalDirection(direction)
	if err != nil {
		return nil, err
	}
	return validateMessageElement(value, dir)
}

// AssertValidMessageElement is the error-only form of ValidateMessageElement.
func AssertValidMessageElement(value any, direction ...Direction) error {
	_, err := ValidateMessageElement(value, direction...)
	return err
}

// AssertValidMessageElements validates an entire slice in order.
func AssertValidMessageElements[T any](values []T, direction ...Direction) error {
	for _, value := range values {
		if err := AssertValidMessageElement(value, direction...); err != nil {
			return err
		}
	}
	return nil
}

func validateMessageElement(value any, direction Direction) (Element, error) {
	element, ok := normalizeObject(value)
	if !ok {
		return nil, validationError(ValidationInvalidField, "message element must be an object", "", "")
	}
	rawType, exists := element["type"]
	typeText, typeIsString := rawType.(string)
	if !exists || !typeIsString {
		return nil, validationError(ValidationUnknownType, fmt.Sprintf("unknown message element type: %v", rawType), ElementType(fmt.Sprint(rawType)), "")
	}
	elementType := ElementType(typeText)
	spec, known := ElementManifest[elementType]
	if !known {
		return nil, validationError(ValidationUnknownType, "unknown message element type: "+typeText, elementType, "")
	}
	if direction != "" && spec.Directions[direction] != SupportYes {
		hint := "direction " + string(direction) + " is not supported"
		if elementType == ElementFlashFile {
			hint = "use the send_flash_msg Action instead"
		}
		return nil, validationError(
			ValidationUnsendableType,
			fmt.Sprintf("message element %q cannot be sent; %s", elementType, hint), elementType, "",
		)
	}
	allowed := make(map[string]struct{}, len(spec.Fields)+1)
	allowed["type"] = struct{}{}
	for _, field := range spec.Fields {
		allowed[field] = struct{}{}
	}
	keys := make([]string, 0, len(element))
	for key := range element {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if _, ok := allowed[key]; !ok {
			return nil, validationError(
				ValidationUnexpectedField,
				fmt.Sprintf("message element %q does not allow field %q", elementType, key), elementType, key,
			)
		}
	}
	for _, field := range spec.RequiredFields {
		value, present := element[field]
		if !present || value == nil {
			return nil, validationError(
				ValidationMissingField,
				fmt.Sprintf("message element %q requires field %q", elementType, field), elementType, field,
			)
		}
	}
	for _, field := range spec.Fields {
		value, present := element[field]
		if !present {
			continue
		}
		if err := validateFieldValue(elementType, field, value); err != nil {
			return nil, err
		}
	}
	if err := validateSemantics(element, elementType, direction); err != nil {
		return nil, err
	}
	return element, nil
}

func validateFieldValue(elementType ElementType, field string, value any) error {
	if _, ok := stringFields[field]; ok {
		if _, ok := value.(string); !ok {
			return invalidFieldType(elementType, field, "a string")
		}
		return nil
	}
	if _, ok := numberFields[field]; ok {
		if _, ok := safeInteger(value); !ok {
			return invalidFieldType(elementType, field, "a safe integer")
		}
		return nil
	}
	if _, ok := booleanFields[field]; ok {
		if _, ok := value.(bool); !ok {
			return invalidFieldType(elementType, field, "a boolean")
		}
		return nil
	}
	switch field {
	case "replyElements":
		values, ok := sliceValues(value)
		if !ok {
			return invalidFieldType(elementType, field, "an array")
		}
		for _, quoted := range values {
			if _, err := validateMessageElement(quoted, ""); err != nil {
				return err
			}
		}
		return nil
	case "forwardNews":
		values, ok := sliceValues(value)
		if !ok {
			return invalidForwardNews(elementType)
		}
		for _, item := range values {
			object, ok := normalizeObject(item)
			if !ok || len(object) != 1 {
				return invalidForwardNews(elementType)
			}
			text, present := object["text"]
			if !present {
				return invalidForwardNews(elementType)
			}
			if _, ok := text.(string); !ok {
				return invalidForwardNews(elementType)
			}
		}
		return nil
	case "rows":
		if !validKeyboardRows(value) {
			return validationError(
				ValidationInvalidField,
				`message element "inline_keyboard" field "rows" must contain normalized button rows`,
				elementType, field,
			)
		}
		return nil
	case "mediaNode":
		if !isObject(value) {
			return invalidFieldType(elementType, field, "an object")
		}
		return nil
	default:
		return fmt.Errorf("snowelements: element manifest field has no runtime validator: %s.%s", elementType, field)
	}
}

func invalidFieldType(elementType ElementType, field, expected string) error {
	return validationError(
		ValidationInvalidField,
		fmt.Sprintf("message element %q field %q must be %s", elementType, field, expected), elementType, field,
	)
}

func invalidForwardNews(elementType ElementType) error {
	return validationError(
		ValidationInvalidField,
		`message element "forward" field "forwardNews" must contain only { text: string } entries`,
		elementType, "forwardNews",
	)
}

func validKeyboardRows(value any) bool {
	rows, ok := sliceValues(value)
	if !ok {
		return false
	}
	stringFields := []string{"id", "label", "visitedLabel", "unsupportedTips", "data"}
	numberFields := []string{"style", "type", "clickLimit", "permissionType", "anchor"}
	booleanFields := []string{"atBotShowChannelList", "isReply", "enter"}
	arrayFields := []string{"specifyRoleIds", "specifyUserIds"}
	allowed := fieldSet(append(append(append(append([]string{}, stringFields...), numberFields...), booleanFields...), arrayFields...)...)
	for _, rawRow := range rows {
		row, ok := normalizeObject(rawRow)
		if !ok || len(row) != 1 {
			return false
		}
		rawButtons, present := row["buttons"]
		if !present {
			return false
		}
		buttons, ok := sliceValues(rawButtons)
		if !ok {
			return false
		}
		for _, rawButton := range buttons {
			button, ok := normalizeObject(rawButton)
			if !ok {
				return false
			}
			for key := range button {
				if _, ok := allowed[key]; !ok {
					return false
				}
			}
			for _, key := range stringFields {
				if _, ok := button[key].(string); !ok {
					return false
				}
			}
			for _, key := range numberFields {
				n, ok := safeInteger(button[key])
				if !ok || n < 0 {
					return false
				}
			}
			for _, key := range booleanFields {
				if _, ok := button[key].(bool); !ok {
					return false
				}
			}
			for _, key := range arrayFields {
				entries, ok := sliceValues(button[key])
				if !ok {
					return false
				}
				for _, entry := range entries {
					if _, ok := entry.(string); !ok {
						return false
					}
				}
			}
		}
	}
	return true
}

func validateSemantics(element Element, elementType ElementType, direction Direction) error {
	nonNegativeFields := []string{
		"targetUin", "faceId", "fileSize", "replySeq", "replySenderUin", "replyTime", "subType", "duration",
		"width", "height", "emojiPackageId", "sceneType", "forwardTSum", "picFormat", "videoFormat", "voiceFormat",
	}
	for _, field := range nonNegativeFields {
		if value, present := element[field]; present {
			n, _ := safeInteger(value)
			if n < 0 {
				return validationError(
					ValidationInvalidField,
					fmt.Sprintf("message element %q field %q must be non-negative", elementType, field), elementType, field,
				)
			}
		}
	}
	if value, present := element["md5Hex"]; present && !md5Pattern.MatchString(value.(string)) {
		return validationError(
			ValidationInvalidField,
			fmt.Sprintf("message element %q field \"md5Hex\" must be exactly 32 hexadecimal characters", elementType),
			elementType, "md5Hex",
		)
	}
	if value, present := element["sha1Hex"]; present && !sha1Pattern.MatchString(value.(string)) {
		return validationError(
			ValidationInvalidField,
			fmt.Sprintf("message element %q field \"sha1Hex\" must be exactly 40 hexadecimal characters", elementType),
			elementType, "sha1Hex",
		)
	}
	requireNonEmpty := func(field string) error {
		value, _ := element[field].(string)
		if value == "" {
			return validationError(
				ValidationInvalidField,
				fmt.Sprintf("message element %q field %q must not be empty", elementType, field), elementType, field,
			)
		}
		return nil
	}
	switch elementType {
	case ElementText, ElementXML, ElementMarkdown:
		return requireNonEmpty("text")
	case ElementInlineKeyboard:
		if err := requireNonEmpty("botAppid"); err != nil {
			return err
		}
		if !decimalPattern.MatchString(element["botAppid"].(string)) {
			return validationError(
				ValidationInvalidField,
				`message element "inline_keyboard" field "botAppid" must be an unsigned decimal integer`,
				elementType, "botAppid",
			)
		}
		return nil
	case ElementJSON:
		if err := requireNonEmpty("text"); err != nil {
			return err
		}
		if direction != P && direction != W {
			return nil
		}
		if !jsonObject(element["text"].(string)) {
			return validationError(
				ValidationInvalidField,
				`message element "json" field "text" must contain a JSON object`, elementType, "text",
			)
		}
		return nil
	case ElementAt:
		return nil // required/type/non-negative checks above are complete
	case ElementFace:
		if resultID, present := element["resultId"]; present && (direction == P || direction == W) {
			if strings.TrimSpace(resultID.(string)) == "" {
				return validationError(ValidationInvalidField, "face.resultId must not be empty", elementType, "resultId")
			}
			if large, ok := element["large"].(bool); ok && !large {
				return validationError(
					ValidationInvalidField, "face.resultId requires an animated face; large cannot be false", elementType, "resultId",
				)
			}
		}
		return nil
	case ElementReply:
		if n, _ := safeInteger(element["replySeq"]); n <= 0 {
			return validationError(
				ValidationInvalidField,
				`message element "reply" field "replySeq" must be a positive integer`, elementType, "replySeq",
			)
		}
		return nil
	case ElementMarketFace:
		if !md5Pattern.MatchString(element["emojiId"].(string)) {
			return validationError(
				ValidationInvalidField,
				`message element "mface" field "emojiId" must be exactly 32 hexadecimal characters`, elementType, "emojiId",
			)
		}
		return nil
	case ElementForward:
		return requireNonEmpty("resId")
	case ElementImage:
		return validateMediaSource(element, elementType, direction, true)
	case ElementRecord, ElementVideo:
		return validateMediaSource(element, elementType, direction, false)
	case ElementFile:
		if (direction == P || direction == W) && strings.TrimSpace(stringValue(element["url"])) == "" && strings.TrimSpace(stringValue(element["fileId"])) == "" {
			return validationError(
				ValidationMissingField, `message element "file" requires file_id or file/url`, elementType, "fileId",
			)
		}
		return nil
	case ElementPoke, ElementFlashFile:
		return nil
	default:
		return fmt.Errorf("snowelements: element manifest type has no semantic validator: %s", elementType)
	}
}

func validateMediaSource(element Element, elementType ElementType, direction Direction, image bool) error {
	if direction != P && direction != W {
		return nil
	}
	noByteFallback, _ := element["noByteFallback"].(bool)
	md5 := strings.TrimSpace(stringValue(element["md5Hex"]))
	sha1 := strings.TrimSpace(stringValue(element["sha1Hex"]))
	if noByteFallback && (md5 == "" || sha1 == "") {
		return validationError(
			ValidationMissingField,
			fmt.Sprintf("message element %q with noByteFallback requires md5Hex + sha1Hex", elementType), elementType, "md5Hex",
		)
	}
	hasSource := strings.TrimSpace(stringValue(element["url"])) != "" || strings.TrimSpace(stringValue(element["fileId"])) != ""
	if image {
		hasSource = hasSource || strings.TrimSpace(stringValue(element["imageUrl"])) != ""
	}
	hasFingerprint := noByteFallback && md5 != "" && sha1 != ""
	if !hasSource && !hasFingerprint {
		return validationError(
			ValidationMissingField,
			fmt.Sprintf("message element %q requires a file/url source or a complete fast-upload fingerprint", elementType),
			elementType, "url",
		)
	}
	return nil
}

func jsonObject(text string) bool {
	if !json.Valid([]byte(text)) {
		return false
	}
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return false
	}
	if _, ok := value.(map[string]any); !ok {
		return false
	}
	var extra any
	return decoder.Decode(&extra) != nil
}

func normalizeObject(value any) (map[string]any, bool) {
	if value == nil {
		return nil, false
	}
	if object, ok := value.(map[string]any); ok {
		return object, true
	}
	rv := reflect.ValueOf(value)
	if rv.Kind() == reflect.Pointer && rv.IsNil() {
		return nil, false
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, false
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	var object map[string]any
	if err := decoder.Decode(&object); err != nil || object == nil {
		return nil, false
	}
	return object, true
}

func isObject(value any) bool {
	if value == nil {
		return false
	}
	if _, ok := normalizeObject(value); ok {
		return true
	}
	return false
}

func sliceValues(value any) ([]any, bool) {
	if value == nil {
		return nil, false
	}
	if values, ok := value.([]any); ok {
		return values, true
	}
	rv := reflect.ValueOf(value)
	if rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return nil, false
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, false
	}
	if rv.Type().Elem().Kind() == reflect.Uint8 {
		return nil, false
	}
	values := make([]any, rv.Len())
	for i := range values {
		values[i] = rv.Index(i).Interface()
	}
	return values, true
}

func safeInteger(value any) (int64, bool) {
	const maxSafeInteger = int64(1<<53 - 1)
	var n int64
	switch value := value.(type) {
	case int:
		n = int64(value)
	case int8:
		n = int64(value)
	case int16:
		n = int64(value)
	case int32:
		n = int64(value)
	case int64:
		n = value
	case uint:
		if uint64(value) > uint64(maxSafeInteger) {
			return 0, false
		}
		n = int64(value)
	case uint8:
		n = int64(value)
	case uint16:
		n = int64(value)
	case uint32:
		n = int64(value)
	case uint64:
		if value > uint64(maxSafeInteger) {
			return 0, false
		}
		n = int64(value)
	case float32:
		return safeFloatInteger(float64(value))
	case float64:
		return safeFloatInteger(value)
	case json.Number:
		parsed, err := strconv.ParseFloat(string(value), 64)
		if err != nil {
			return 0, false
		}
		return safeFloatInteger(parsed)
	default:
		return 0, false
	}
	if n < -maxSafeInteger || n > maxSafeInteger {
		return 0, false
	}
	return n, true
}

func safeFloatInteger(value float64) (int64, bool) {
	const maxSafeInteger = float64(1<<53 - 1)
	if math.IsNaN(value) || math.IsInf(value, 0) || math.Trunc(value) != value || value < -maxSafeInteger || value > maxSafeInteger {
		return 0, false
	}
	return int64(value), true
}

func stringValue(value any) string {
	text, _ := value.(string)
	return text
}

func integerValue(element Element, field string) (int64, bool) {
	value, present := element[field]
	if !present {
		return 0, false
	}
	return safeInteger(value)
}

// ForwardNews is a convenience input type; validation still rejects extra JSON
// fields when values arrive as generic maps or other structs.
type ForwardNews struct {
	Text string `json:"text"`
}

// InlineKeyboardButton is the fully normalized receive-side button shape. All
// fields are required by runtime validation; omitempty is deliberately absent.
type InlineKeyboardButton struct {
	ID                   string   `json:"id"`
	Label                string   `json:"label"`
	VisitedLabel         string   `json:"visitedLabel"`
	Style                int64    `json:"style"`
	Type                 int64    `json:"type"`
	ClickLimit           int64    `json:"clickLimit"`
	UnsupportedTips      string   `json:"unsupportedTips"`
	Data                 string   `json:"data"`
	AtBotShowChannelList bool     `json:"atBotShowChannelList"`
	PermissionType       int64    `json:"permissionType"`
	SpecifyRoleIDs       []string `json:"specifyRoleIds"`
	SpecifyUserIDs       []string `json:"specifyUserIds"`
	IsReply              bool     `json:"isReply"`
	Enter                bool     `json:"enter"`
	Anchor               int64    `json:"anchor"`
}

type InlineKeyboardRow struct {
	Buttons []InlineKeyboardButton `json:"buttons"`
}
