package main

import (
	"fmt"
	"strings"
	"unicode"
)

var primitive = map[string]string{
	"int_32": "Int32", "uint_32": "Uint32", "int_64": "Int64", "uint_64": "Uint64",
	"sint_32": "Sint32", "sint_64": "Sint64", "bool": "Bool", "bytes": "Bytes",
	"string": "String", "float": "Float", "double": "Double", "fixed_32": "Fixed32",
	"fixed_64": "Fixed64", "sfixed_32": "Sfixed32", "sfixed_64": "Sfixed64",
	"Int": "Int32", "UInt": "Uint32", "Long": "Int64", "ULong": "Uint64",
	"Boolean": "Bool", "ByteArray": "Bytes", "String": "String", "Float": "Float",
	"Double": "Double",
}

// stripComments removes // and block comments while preserving strings and
// newlines. Keeping byte positions makes delimiter and line diagnostics useful.
func stripComments(src string, backticks bool) (string, error) {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	b := []byte(src)
	for i := 0; i < len(b); {
		if b[i] == '"' || b[i] == '\'' || (backticks && b[i] == '`') {
			q := b[i]
			triple := q == '"' && i+2 < len(b) && b[i+1] == '"' && b[i+2] == '"'
			if triple {
				i += 3
			} else {
				i++
			}
			closed := false
			for i < len(b) {
				if triple {
					if i+2 < len(b) && b[i] == '"' && b[i+1] == '"' && b[i+2] == '"' {
						i += 3
						closed = true
						break
					}
					i++
					continue
				}
				if b[i] == '\\' {
					i += 2
					continue
				}
				if b[i] == q {
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				return "", fmt.Errorf("unterminated string literal")
			}
			continue
		}
		if i+1 < len(b) && b[i] == '/' && b[i+1] == '/' {
			for i < len(b) && b[i] != '\n' {
				b[i] = ' '
				i++
			}
			continue
		}
		if i+1 < len(b) && b[i] == '/' && b[i+1] == '*' {
			b[i], b[i+1] = ' ', ' '
			i += 2
			closed := false
			for i+1 < len(b) {
				if b[i] == '*' && b[i+1] == '/' {
					b[i], b[i+1] = ' ', ' '
					i += 2
					closed = true
					break
				}
				if b[i] != '\n' {
					b[i] = ' '
				}
				i++
			}
			if !closed {
				return "", fmt.Errorf("unterminated block comment")
			}
			continue
		}
		i++
	}
	return string(b), nil
}

func stripKotlin(src string) (string, error) {
	return stripComments(src, false)
}

func matching(s string, start int, open, close byte) (int, error) {
	if start < 0 || start >= len(s) || s[start] != open {
		return -1, fmt.Errorf("expected %c at byte %d", open, start)
	}
	depth := 0
	for i := start; i < len(s); i++ {
		if s[i] == '"' || s[i] == '\'' || s[i] == '`' {
			q := s[i]
			closed := false
			for i++; i < len(s); i++ {
				if s[i] == '\\' {
					i++
					continue
				}
				if s[i] == q {
					closed = true
					break
				}
			}
			if !closed {
				return -1, fmt.Errorf("unterminated string at byte %d", start)
			}
			continue
		}
		switch s[i] {
		case open:
			depth++
		case close:
			depth--
			if depth == 0 {
				return i, nil
			}
			if depth < 0 {
				return -1, fmt.Errorf("unexpected %c at byte %d", close, i)
			}
		}
	}
	return -1, fmt.Errorf("unmatched %c at byte %d", open, start)
}

// splitArgs splits only at top-level commas. Defaults and generic arguments can
// contain nested calls, collections, strings, or further generic types.
func splitArgs(s string) []string {
	var out []string
	start := 0
	angle, paren, bracket, brace := 0, 0, 0, 0
	for i := 0; i < len(s); i++ {
		if s[i] == '"' || s[i] == '\'' || s[i] == '`' {
			q := s[i]
			for i++; i < len(s); i++ {
				if s[i] == '\\' {
					i++
					continue
				}
				if s[i] == q {
					break
				}
			}
			continue
		}
		switch s[i] {
		case '<':
			angle++
		case '>':
			angle--
		case '(':
			paren++
		case ')':
			paren--
		case '[':
			bracket++
		case ']':
			bracket--
		case '{':
			brace++
		case '}':
			brace--
		case ',':
			if angle == 0 && paren == 0 && bracket == 0 && brace == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	return append(out, s[start:])
}

func generic(s string) (string, string, bool) {
	s = strings.TrimSpace(s)
	i := strings.Index(s, "<")
	if i < 1 || !strings.HasSuffix(s, ">") {
		return "", "", false
	}
	depth := 0
	for _, r := range s[i+1 : len(s)-1] {
		switch r {
		case '<':
			depth++
		case '>':
			depth--
			if depth < 0 {
				return "", "", false
			}
		}
	}
	if depth != 0 {
		return "", "", false
	}
	return strings.TrimSpace(s[:i]), s[i+1 : len(s)-1], true
}

func stripDefault(s string) string {
	angle, paren, bracket, brace := 0, 0, 0, 0
	for i := 0; i < len(s); i++ {
		if s[i] == '"' || s[i] == '\'' || s[i] == '`' {
			q := s[i]
			for i++; i < len(s); i++ {
				if s[i] == '\\' {
					i++
					continue
				}
				if s[i] == q {
					break
				}
			}
			continue
		}
		switch s[i] {
		case '<':
			angle++
		case '>':
			angle--
		case '(':
			paren++
		case ')':
			paren--
		case '[':
			bracket++
		case ']':
			bracket--
		case '{':
			brace++
		case '}':
			brace--
		case '=':
			if angle == 0 && paren == 0 && bracket == 0 && brace == 0 {
				return strings.TrimSpace(s[:i])
			}
		}
	}
	return strings.TrimSpace(s)
}

func goName(s string) string {
	var b strings.Builder
	upper := true
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			upper = true
			continue
		}
		if upper {
			r = unicode.ToUpper(r)
			upper = false
		}
		b.WriteRune(r)
	}
	return b.String()
}

func lowerFirst(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	r[0] = unicode.ToLower(r[0])
	return string(r)
}
