package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// ParseQzoneJSON extracts a JSON object from raw JSON or Qzone's JSONP/HTML
// callback wrappers. It never evaluates JavaScript.
func ParseQzoneJSON(text string) (JSONObject, error) {
	trimmed := strings.TrimSpace(text)
	start, end := strings.Index(trimmed, "{"), strings.LastIndex(trimmed, "}")
	if start >= 0 && end > start {
		if value, err := decodeJSON([]byte(trimmed[start : end+1])); err == nil {
			if result, ok := object(value); ok {
				return result, nil
			}
		}
	}
	// Preserve the legacy back({...}) fallbacks for malformed wrappers whose
	// outer text contains unrelated braces.
	if start = strings.Index(trimmed, "back({"); start >= 0 {
		if end = strings.LastIndex(trimmed, "})"); end > start {
			if value, err := decodeJSON([]byte(trimmed[start+5 : end+1])); err == nil {
				if result, ok := object(value); ok {
					return result, nil
				}
			}
		}
	}
	back := strings.LastIndex(trimmed, "back(")
	if back >= 0 {
		if callEnd := strings.Index(trimmed[back:], ");"); callEnd >= 0 {
			inner := strings.TrimSpace(trimmed[back+5 : back+callEnd])
			braceStart, braceEnd := strings.Index(inner, "{"), strings.LastIndex(inner, "}")
			if braceStart >= 0 && braceEnd >= braceStart {
				if value, err := decodeJSON([]byte(inner[braceStart : braceEnd+1])); err == nil {
					if result, ok := object(value); ok {
						return result, nil
					}
				}
			}
		}
	}
	return nil, errors.New("invalid response from qzone api")
}

type jsLiteralParser struct {
	src string
	pos int
}

func (p *jsLiteralParser) whitespace() {
	for p.pos < len(p.src) {
		switch p.src[p.pos] {
		case ' ', '\t', '\n', '\r', '\f', '\v':
			p.pos++
		default:
			return
		}
	}
}

func (p *jsLiteralParser) hex(count int) (uint16, error) {
	if p.pos+count > len(p.src) {
		return 0, errors.New("short hexadecimal escape")
	}
	value, err := strconv.ParseUint(p.src[p.pos:p.pos+count], 16, 16)
	if err != nil {
		return 0, err
	}
	p.pos += count
	return uint16(value), nil
}

func (p *jsLiteralParser) parseString() (string, error) {
	if p.pos >= len(p.src) || (p.src[p.pos] != '\'' && p.src[p.pos] != '"') {
		return "", errors.New("expected string")
	}
	quote := p.src[p.pos]
	p.pos++
	var out strings.Builder
	for p.pos < len(p.src) {
		ch := p.src[p.pos]
		if ch == quote {
			p.pos++
			return out.String(), nil
		}
		if ch != '\\' {
			r, size := utf8.DecodeRuneInString(p.src[p.pos:])
			out.WriteRune(r)
			p.pos += size
			continue
		}
		p.pos++
		if p.pos >= len(p.src) {
			return "", errors.New("unterminated escape in qzone feeds payload")
		}
		escape := p.src[p.pos]
		p.pos++
		switch escape {
		case 'x':
			value, err := p.hex(2)
			if err != nil {
				return "", err
			}
			out.WriteRune(rune(value))
		case 'u':
			value, err := p.hex(4)
			if err != nil {
				return "", err
			}
			if value >= 0xd800 && value <= 0xdbff && p.pos+6 <= len(p.src) && p.src[p.pos:p.pos+2] == `\u` {
				p.pos += 2
				low, lowErr := p.hex(4)
				if lowErr == nil && low >= 0xdc00 && low <= 0xdfff {
					out.WriteRune(utf16.DecodeRune(rune(value), rune(low)))
				} else {
					out.WriteRune(utf8.RuneError)
					if lowErr != nil {
						return "", lowErr
					}
				}
			} else if value >= 0xd800 && value <= 0xdfff {
				out.WriteRune(utf8.RuneError)
			} else {
				out.WriteRune(rune(value))
			}
		case 'n':
			out.WriteByte('\n')
		case 't':
			out.WriteByte('\t')
		case 'r':
			out.WriteByte('\r')
		case 'b':
			out.WriteByte('\b')
		case 'f':
			out.WriteByte('\f')
		case 'v':
			out.WriteByte('\v')
		case '0':
			out.WriteByte(0)
		case '\n':
			// JavaScript line continuation contributes no character.
		case '\r':
			if p.pos < len(p.src) && p.src[p.pos] == '\n' {
				p.pos++
			}
		default:
			out.WriteByte(escape)
		}
	}
	return "", errors.New("unterminated string in qzone feeds payload")
}

func (p *jsLiteralParser) parseKey() (string, error) {
	p.whitespace()
	if p.pos < len(p.src) && (p.src[p.pos] == '\'' || p.src[p.pos] == '"') {
		return p.parseString()
	}
	start := p.pos
	for p.pos < len(p.src) {
		ch := p.src[p.pos]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '$' {
			p.pos++
		} else {
			break
		}
	}
	if start == p.pos {
		return "", errors.New("expected object key in qzone feeds payload")
	}
	return p.src[start:p.pos], nil
}

func (p *jsLiteralParser) parseObject() (JSONObject, error) {
	p.pos++
	result := JSONObject{}
	p.whitespace()
	if p.pos < len(p.src) && p.src[p.pos] == '}' {
		p.pos++
		return result, nil
	}
	for {
		key, err := p.parseKey()
		if err != nil {
			return nil, err
		}
		p.whitespace()
		if p.pos >= len(p.src) || p.src[p.pos] != ':' {
			return nil, errors.New("expected ':' in qzone feeds payload")
		}
		p.pos++
		value, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		if key != "__proto__" {
			result[key] = value
		}
		p.whitespace()
		if p.pos >= len(p.src) {
			return nil, errors.New("unterminated object in qzone feeds payload")
		}
		if p.src[p.pos] == '}' {
			p.pos++
			return result, nil
		}
		if p.src[p.pos] != ',' {
			return nil, errors.New("expected ',' or '}' in qzone feeds payload")
		}
		p.pos++
		p.whitespace()
		if p.pos < len(p.src) && p.src[p.pos] == '}' {
			p.pos++
			return result, nil
		}
	}
}

func (p *jsLiteralParser) parseArray() ([]any, error) {
	p.pos++
	result := []any{}
	p.whitespace()
	if p.pos < len(p.src) && p.src[p.pos] == ']' {
		p.pos++
		return result, nil
	}
	for {
		value, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		result = append(result, value)
		p.whitespace()
		if p.pos >= len(p.src) {
			return nil, errors.New("unterminated array in qzone feeds payload")
		}
		if p.src[p.pos] == ']' {
			p.pos++
			return result, nil
		}
		if p.src[p.pos] != ',' {
			return nil, errors.New("expected ',' or ']' in qzone feeds payload")
		}
		p.pos++
		p.whitespace()
		if p.pos < len(p.src) && p.src[p.pos] == ']' {
			p.pos++
			return result, nil
		}
	}
}

func (p *jsLiteralParser) parseValue() (any, error) {
	p.whitespace()
	if p.pos >= len(p.src) {
		return nil, errors.New("unexpected end of qzone feeds payload")
	}
	switch p.src[p.pos] {
	case '{':
		return p.parseObject()
	case '[':
		return p.parseArray()
	case '\'', '"':
		return p.parseString()
	}
	start := p.pos
	for p.pos < len(p.src) {
		ch := p.src[p.pos]
		if ch == ',' || ch == '}' || ch == ']' || ch == ':' || ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '\f' || ch == '\v' {
			break
		}
		p.pos++
	}
	token := p.src[start:p.pos]
	switch token {
	case "true":
		return true, nil
	case "false":
		return false, nil
	case "null", "undefined":
		return nil, nil
	}
	if token != "" {
		if _, err := strconv.ParseFloat(token, 64); err == nil {
			// Preserve integer text exactly; normalize other JavaScript numeric
			// forms to a valid JSON number for later validation/marshaling.
			if jsIntegerPattern.MatchString(token) {
				return json.Number(token), nil
			}
			number, _ := strconv.ParseFloat(token, 64)
			return json.Number(strconv.FormatFloat(number, 'g', -1, 64)), nil
		}
	}
	return nil, fmt.Errorf("unexpected token in qzone feeds payload: %.20s", token)
}

var jsIntegerPattern = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)

// ParseQzoneCallback parses Qzone's JavaScript object-literal callback as inert
// data. Identifiers, calls, member access and other executable forms fail.
func ParseQzoneCallback(text string) (JSONObject, error) {
	start := strings.Index(text, "{")
	if start < 0 {
		return nil, errors.New("invalid feeds response from qzone api")
	}
	parser := jsLiteralParser{src: text[start:]}
	value, err := parser.parseValue()
	if err != nil {
		return nil, err
	}
	result, ok := value.(JSONObject)
	if !ok || result == nil {
		return nil, errors.New("invalid feeds response from qzone api")
	}
	return result, nil
}
