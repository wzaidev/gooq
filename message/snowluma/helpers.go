package snowluma

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/wzaidev/gooq/wire"
)

const (
	MaxRichCardOutputBytes        = 4 * 1024 * 1024
	MaxRichCardMessageOutputBytes = 8 * 1024 * 1024
)

var (
	md5Pattern  = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)
	sha1Pattern = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)
)

func child(m wire.Message, name string) wire.Message {
	if m == nil {
		return nil
	}
	switch value := m[name].(type) {
	case wire.Message:
		return value
	case map[string]any:
		return wire.Message(value)
	default:
		return nil
	}
}

func present(m wire.Message, name string) bool {
	if m == nil {
		return false
	}
	value, ok := m[name]
	return ok && value != nil
}

func children(m wire.Message, name string) []wire.Message {
	if m == nil {
		return nil
	}
	switch values := m[name].(type) {
	case []wire.Message:
		return values
	case []map[string]any:
		result := make([]wire.Message, len(values))
		for i := range values {
			result[i] = wire.Message(values[i])
		}
		return result
	case []any:
		result := make([]wire.Message, 0, len(values))
		for _, value := range values {
			switch entry := value.(type) {
			case wire.Message:
				result = append(result, entry)
			case map[string]any:
				result = append(result, wire.Message(entry))
			}
		}
		return result
	default:
		return nil
	}
}

func stringField(m wire.Message, name string) string {
	value, _ := m[name].(string)
	return value
}

func bytesField(m wire.Message, name string) []byte {
	value, _ := m[name].([]byte)
	return value
}

func boolField(m wire.Message, name string) bool {
	value, _ := m[name].(bool)
	return value
}

func int32Field(m wire.Message, name string) int32 {
	value, ok := m[name]
	if !ok {
		return 0
	}
	number, _, valid := wire.Numeric(value)
	if !valid {
		return 0
	}
	return int32(number)
}

func uint32Field(m wire.Message, name string) uint32 {
	value, ok := m[name]
	if !ok {
		return 0
	}
	number, _, valid := wire.Numeric(value)
	if !valid {
		return 0
	}
	return uint32(number)
}

func uint64Field(m wire.Message, name string) uint64 {
	value, ok := m[name]
	if !ok {
		return 0
	}
	number, _, valid := wire.Numeric(value)
	if !valid {
		return 0
	}
	return number
}

func uint32Values(m wire.Message, name string) []uint32 {
	if m == nil {
		return nil
	}
	value := reflect.ValueOf(m[name])
	if !value.IsValid() || (value.Kind() != reflect.Slice && value.Kind() != reflect.Array) {
		return nil
	}
	result := make([]uint32, 0, value.Len())
	for i := 0; i < value.Len(); i++ {
		number, _, ok := wire.Numeric(value.Index(i).Interface())
		if ok {
			result = append(result, uint32(number))
		}
	}
	return result
}

func byteSlices(m wire.Message, name string) [][]byte {
	if m == nil {
		return nil
	}
	switch values := m[name].(type) {
	case [][]byte:
		return values
	case []any:
		result := make([][]byte, 0, len(values))
		for _, value := range values {
			if b, ok := value.([]byte); ok {
				result = append(result, b)
			}
		}
		return result
	default:
		return nil
	}
}

func stringValues(m wire.Message, name string) []string {
	if m == nil {
		return nil
	}
	switch values := m[name].(type) {
	case []string:
		return append([]string(nil), values...)
	case []any:
		result := make([]string, 0, len(values))
		for _, value := range values {
			if text, ok := value.(string); ok {
				result = append(result, text)
			}
		}
		return result
	default:
		return nil
	}
}

func upperHex(data []byte) string {
	return strings.ToUpper(hex.EncodeToString(data))
}

func lowerHex(data []byte) string {
	return hex.EncodeToString(data)
}

func trimJavaScriptWhitespace(value string) string {
	return strings.TrimFunc(value, func(r rune) bool {
		return r == '\uFEFF' || r == '\n' || r == '\r' || r == '\u2028' || r == '\u2029' || unicode.Is(unicode.Zs, r) ||
			r == '\t' || r == '\v' || r == '\f'
	})
}

func makeImageURL(original string) string {
	if original == "" {
		return ""
	}
	lower := strings.ToLower(original)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return original
	}
	if !strings.HasPrefix(original, "/") {
		return ""
	}
	if strings.Contains(original, "rkey") || strings.Contains(original, "fileid") {
		return "https://multimedia.nt.qq.com.cn" + original
	}
	return "http://gchat.qpic.cn" + original
}

func imageURLFromMD5(md5Hex string) string {
	if !md5Pattern.MatchString(md5Hex) {
		return ""
	}
	return "http://gchat.qpic.cn/gchatpic_new/0/0-0-" + strings.ToUpper(md5Hex) + "/0"
}

func ntImageURLFromFileID(fileID string, isGroup bool) string {
	if fileID == "" {
		return ""
	}
	appID := "1406"
	if isGroup {
		appID = "1407"
	}
	return "https://multimedia.nt.qq.com.cn/download?appid=" + appID + "&fileid=" + encodeURIComponent(fileID)
}

func encodeURIComponent(value string) string {
	const hexadecimal = "0123456789ABCDEF"
	var encoded strings.Builder
	for i := 0; i < len(value); i++ {
		b := value[i]
		if b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' ||
			b == '-' || b == '_' || b == '.' || b == '!' || b == '~' || b == '*' || b == '\'' || b == '(' || b == ')' {
			encoded.WriteByte(b)
		} else {
			encoded.WriteByte('%')
			encoded.WriteByte(hexadecimal[b>>4])
			encoded.WriteByte(hexadecimal[b&15])
		}
	}
	return encoded.String()
}

func ntImageURLFromMsgInfo(body wire.Message, isGroup bool) string {
	picture := child(body, "picture")
	if stringField(picture, "urlPath") != "" {
		domain := "multimedia.nt.qq.com.cn"
		if value, ok := picture["domain"]; ok {
			// Nullish coalescing in the source uses the default only when absent.
			// An explicitly empty domain therefore remains empty.
			if text, ok := value.(string); ok {
				domain = text
			}
		}
		return "https://" + domain + stringField(picture, "urlPath") + stringField(child(picture, "ext"), "originalParameter")
	}
	return ntImageURLFromFileID(stringField(child(body, "index"), "fileUuid"), isGroup)
}

type decompressedData struct {
	text        string
	outputBytes int
	reason      string
}

func decompressData(data []byte, maxOutputBytes int) decompressedData {
	if len(data) == 0 {
		return decompressedData{reason: "empty_payload"}
	}
	if maxOutputBytes <= 0 {
		panic(fmt.Sprintf("invalid decompression output limit: %d", maxOutputBytes))
	}
	if (data[0] == 0 || data[0] == 1) && len(data) == 1 {
		return decompressedData{reason: "marker_without_payload"}
	}
	if data[0] == 1 {
		reader, err := zlib.NewReader(bytes.NewReader(data[1:]))
		if err != nil {
			return decompressedData{reason: inflateReason(err)}
		}
		limited := &io.LimitedReader{R: reader, N: int64(maxOutputBytes) + 1}
		output, readErr := io.ReadAll(limited)
		closeErr := reader.Close()
		if len(output) > maxOutputBytes {
			return decompressedData{reason: "output_limit_exceeded"}
		}
		if readErr != nil {
			return decompressedData{reason: inflateReason(readErr)}
		}
		if closeErr != nil {
			return decompressedData{reason: inflateReason(closeErr)}
		}
		if len(output) == 0 {
			return decompressedData{reason: "empty_output"}
		}
		return decompressedData{text: strings.ToValidUTF8(string(output), "\uFFFD"), outputBytes: len(output)}
	}
	payload := data
	if data[0] == 0 {
		payload = data[1:]
	}
	if len(payload) > maxOutputBytes {
		return decompressedData{reason: "output_limit_exceeded"}
	}
	return decompressedData{text: strings.ToValidUTF8(string(payload), "\uFFFD"), outputBytes: len(payload)}
}

func inflateReason(err error) string {
	var corrupt flate.CorruptInputError
	switch {
	case errors.Is(err, zlib.ErrHeader), errors.As(err, &corrupt):
		return "inflate_failed:Z_DATA_ERROR"
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return "inflate_failed:Z_BUF_ERROR"
	default:
		return "inflate_failed"
	}
}

func isUsableImageURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return false
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	return len(parsed.EscapedPath()) > 1
}

func sortedPresentFields(m wire.Message) []string {
	fields := make([]string, 0, len(m))
	for name, value := range m {
		if name != wire.UnknownKey && value != nil {
			fields = append(fields, name)
		}
	}
	sort.Strings(fields)
	return fields
}

func unknownEncodedBytes(field wire.UnknownField) int {
	switch field.Wire {
	case 0:
		value, _ := field.Value.(uint64)
		return len(binary.AppendUvarint(nil, value))
	case 1:
		return 8
	case 2:
		value, _ := field.Value.([]byte)
		return len(binary.AppendUvarint(nil, uint64(len(value)))) + len(value)
	case 5:
		return 4
	default:
		return 0
	}
}
