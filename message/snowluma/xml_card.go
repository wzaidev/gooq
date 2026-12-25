package snowluma

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

var xmlEntities = map[string]string{
	"amp": "&", "lt": "<", "gt": ">", "quot": "\"", "apos": "'",
}

// ReadXMLMsgAttributes reads only the first root <msg> start tag. It never
// borrows attributes from comments, processing instructions, values, or children.
// The boolean is false for ambiguous or malformed root declarations.
func ReadXMLMsgAttributes(content string) (map[string]string, bool) {
	cursor := 0
	if strings.HasPrefix(content, "\uFEFF") {
		cursor = len("\uFEFF")
	}
	for {
		cursor = skipXMLSpace(content, cursor)
		closing := ""
		prefixLength := 0
		if strings.HasPrefix(content[cursor:], "<!--") {
			closing, prefixLength = "-->", 4
		} else if strings.HasPrefix(content[cursor:], "<?") {
			closing, prefixLength = "?>", 2
		}
		if closing == "" {
			break
		}
		end := strings.Index(content[cursor+prefixLength:], closing)
		if end < 0 {
			return nil, false
		}
		cursor += prefixLength + end + len(closing)
	}
	if !strings.HasPrefix(content[cursor:], "<msg") {
		return nil, false
	}
	cursor += len("<msg")
	attributes := make(map[string]string)
	for {
		beforeSpace := cursor
		cursor = skipXMLSpace(content, cursor)
		if cursor >= len(content) {
			return nil, false
		}
		if content[cursor] == '>' || strings.HasPrefix(content[cursor:], "/>") {
			return attributes, true
		}
		if cursor == beforeSpace {
			return nil, false
		}
		name, next, ok := readXMLName(content, cursor)
		if !ok {
			return nil, false
		}
		if _, duplicate := attributes[name]; duplicate {
			return nil, false
		}
		cursor = skipXMLSpace(content, next)
		if cursor >= len(content) || content[cursor] != '=' {
			return nil, false
		}
		cursor = skipXMLSpace(content, cursor+1)
		if cursor >= len(content) || (content[cursor] != '\'' && content[cursor] != '"') {
			return nil, false
		}
		quote := content[cursor]
		cursor++
		valueStart := cursor
		for cursor < len(content) && content[cursor] != quote {
			if content[cursor] == '<' {
				return nil, false
			}
			cursor++
		}
		if cursor >= len(content) {
			return nil, false
		}
		value, ok := decodeXMLAttribute(content[valueStart:cursor])
		if !ok {
			return nil, false
		}
		attributes[name] = value
		cursor++
	}
}

func skipXMLSpace(content string, cursor int) int {
	for cursor < len(content) {
		switch content[cursor] {
		case ' ', '\t', '\r', '\n':
			cursor++
		default:
			return cursor
		}
	}
	return cursor
}

func readXMLName(content string, cursor int) (string, int, bool) {
	if cursor >= len(content) {
		return "", cursor, false
	}
	r, size := utf8.DecodeRuneInString(content[cursor:])
	if r == utf8.RuneError && size == 1 || !isXMLNameStart(r) {
		return "", cursor, false
	}
	next := cursor + size
	for next < len(content) {
		r, size = utf8.DecodeRuneInString(content[next:])
		if r == utf8.RuneError && size == 1 || !isXMLNameChar(r) {
			break
		}
		next += size
	}
	return content[cursor:next], next, true
}

func isXMLNameStart(r rune) bool {
	return r == ':' || r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' ||
		r >= 0xC0 && r <= 0xD6 || r >= 0xD8 && r <= 0xF6 || r >= 0xF8 && r <= 0x2FF ||
		r >= 0x370 && r <= 0x37D || r >= 0x37F && r <= 0x1FFF || r >= 0x200C && r <= 0x200D ||
		r >= 0x2070 && r <= 0x218F || r >= 0x2C00 && r <= 0x2FEF || r >= 0x3001 && r <= 0xD7FF ||
		r >= 0xF900 && r <= 0xFDCF || r >= 0xFDF0 && r <= 0xFFFD || r >= 0x10000 && r <= 0xEFFFF
}

func isXMLNameChar(r rune) bool {
	return isXMLNameStart(r) || r == '-' || r == '.' || r >= '0' && r <= '9' || r == 0xB7 ||
		r >= 0x300 && r <= 0x36F || r >= 0x203F && r <= 0x2040
}

func decodeXMLAttribute(value string) (string, bool) {
	var normalized strings.Builder
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\r':
			if i+1 < len(value) && value[i+1] == '\n' {
				i++
			}
			normalized.WriteByte(' ')
		case '\t', '\n':
			normalized.WriteByte(' ')
		default:
			normalized.WriteByte(value[i])
		}
	}
	value = normalized.String()
	var decoded strings.Builder
	valid := true
	for len(value) > 0 {
		ampersand := strings.IndexByte(value, '&')
		if ampersand < 0 {
			decoded.WriteString(value)
			break
		}
		decoded.WriteString(value[:ampersand])
		value = value[ampersand:]
		semicolon := strings.IndexByte(value, ';')
		entity := ""
		if semicolon > 1 {
			candidate := value[1:semicolon]
			if _, named := xmlEntities[candidate]; named || isNumericEntity(candidate) {
				entity = candidate
			}
		}
		if entity == "" {
			// A bare ampersand makes the complete declaration ambiguous. This also
			// rejects unknown entities and a missing semicolon, as the source does.
			valid = false
			value = value[1:]
			continue
		}
		if named, ok := xmlEntities[entity]; ok {
			decoded.WriteString(named)
		} else {
			base, digits := 10, entity[1:]
			if strings.HasPrefix(entity, "#x") {
				base, digits = 16, entity[2:]
			}
			code, err := strconv.ParseUint(digits, base, 32)
			if err != nil || !validXMLCodePoint(rune(code)) {
				valid = false
			} else {
				decoded.WriteRune(rune(code))
			}
		}
		value = value[len(entity)+2:]
	}
	return decoded.String(), valid
}

func isNumericEntity(entity string) bool {
	if len(entity) < 2 || entity[0] != '#' {
		return false
	}
	digits := entity[1:]
	if strings.HasPrefix(entity, "#x") {
		digits = entity[2:]
	}
	if digits == "" {
		return false
	}
	for _, r := range digits {
		if strings.HasPrefix(entity, "#x") {
			if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F') {
				return false
			}
		} else if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func validXMLCodePoint(code rune) bool {
	return code == 9 || code == 10 || code == 13 || code >= 0x20 && code <= 0xD7FF ||
		code >= 0xE000 && code <= 0xFFFD || code >= 0x10000 && code <= 0x10FFFF
}
