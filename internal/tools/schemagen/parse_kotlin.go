package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const ktProtoRoot = "org.ntqqrev.acidify.internal.proto."

var (
	ktPackage     = regexp.MustCompile(`(?m)^[\t ]*package[\t ]+([A-Za-z_][\w.]*)`)
	ktImport      = regexp.MustCompile(`(?m)^[\t ]*import[\t ]+org\.ntqqrev\.acidify\.internal\.proto\.([A-Za-z0-9_.*]+)(?:[\t ]+as[\t ]+([A-Za-z_]\w*))?[\t ]*$`)
	ktClass       = regexp.MustCompile(`(?m)(@Serializable\s+)?(?:(?:internal|private|public|protected|data|sealed|abstract|value|open|inner)\s+)*class\s+([A-Za-z_]\w*)`)
	ktProtoNumber = regexp.MustCompile(`@ProtoNumber\s*\(`)
	ktField       = regexp.MustCompile(`(?s)^@ProtoNumber\((0x[0-9A-Fa-f]+|\d+)\)\s*(.*?)\b(?:val|var)\s+([A-Za-z_]\w*)\s*:\s*(.+)$`)
	ktProperty    = regexp.MustCompile(`\b(?:val|var)\s+[A-Za-z_]\w*\s*:`)
	ktPacked      = regexp.MustCompile(`@ProtoPacked\b`)
	ktProtoType   = regexp.MustCompile(`@ProtoType\(ProtoIntegerType\.(DEFAULT|SIGNED|FIXED)\)`)
)

type ktContext struct {
	pkg       string
	imports   map[string]string
	wildcards []string
}

func parseKT(src, source string) ([]message, error) {
	clean, err := stripKotlin(src)
	if err != nil {
		return nil, err
	}
	ctx := ktContext{imports: map[string]string{}}
	if match := ktPackage.FindStringSubmatch(clean); match != nil {
		ctx.pkg = strings.TrimPrefix(match[1], ktProtoRoot)
	}
	for _, match := range ktImport.FindAllStringSubmatch(clean, -1) {
		path := match[1]
		if strings.HasSuffix(path, ".*") {
			ctx.wildcards = append(ctx.wildcards, strings.TrimSuffix(path, ".*"))
			continue
		}
		dot := strings.LastIndex(path, ".")
		if dot < 0 {
			return nil, fmt.Errorf("unsupported protobuf import %q", path)
		}
		alias := path[dot+1:]
		if match[2] != "" {
			alias = match[2]
		}
		ctx.imports[alias] = path
	}
	out, err := scanKotlinClasses(clean, source, ctx, nil)
	if err != nil {
		return nil, err
	}
	fieldCount := 0
	for _, m := range out {
		fieldCount += len(m.Fields)
	}
	if count := len(ktProtoNumber.FindAllStringIndex(clean, -1)); count != fieldCount {
		return nil, fmt.Errorf("parsed %d of %d @ProtoNumber fields", fieldCount, count)
	}
	return out, nil
}

// scanKotlinClasses scans only classes at the current lexical level. Nested
// classes are scanned recursively exactly once, including @Serializable classes
// inside non-serializable wrapper classes.
func scanKotlinClasses(src, source string, ctx ktContext, parentScope []string) ([]message, error) {
	var out []message
	offset := 0
	for offset < len(src) {
		loc := ktClass.FindStringSubmatchIndex(src[offset:])
		if loc == nil {
			break
		}
		for i := range loc {
			if loc[i] >= 0 {
				loc[i] += offset
			}
		}
		name := src[loc[4]:loc[5]]
		scope := append(append([]string(nil), parentScope...), name)
		pos := loc[1]
		for pos < len(src) && (src[pos] == ' ' || src[pos] == '\n' || src[pos] == '\t' || src[pos] == '\r') {
			pos++
		}
		constructor := ""
		if pos < len(src) && src[pos] == '(' {
			end, err := matching(src, pos, '(', ')')
			if err != nil {
				return nil, fmt.Errorf("%s: %w", strings.Join(scope, "."), err)
			}
			constructor = src[pos+1 : end]
			pos = end + 1
			for pos < len(src) && (src[pos] == ' ' || src[pos] == '\n' || src[pos] == '\t' || src[pos] == '\r') {
				pos++
			}
		}
		body := ""
		if pos < len(src) && src[pos] == '{' {
			end, err := matching(src, pos, '{', '}')
			if err != nil {
				return nil, fmt.Errorf("%s: %w", strings.Join(scope, "."), err)
			}
			body = src[pos+1 : end]
			pos = end + 1
		}
		if loc[2] >= 0 {
			m := message{
				Name: strings.Join(scope, "_"), Source: source, Language: "kt", Package: ctx.pkg,
				Scope: scope, Imports: ctx.imports, Wildcards: ctx.wildcards,
			}
			if err := ktFields(&m, constructor); err != nil {
				return nil, fmt.Errorf("%s: %w", m.Name, err)
			}
			out = append(out, m)
		}
		if body != "" {
			nested, err := scanKotlinClasses(body, source, ctx, scope)
			if err != nil {
				return nil, err
			}
			out = append(out, nested...)
		}
		offset = pos
	}
	return out, nil
}

func ktFields(m *message, text string) error {
	for _, raw := range splitArgs(text) {
		part := strings.TrimSpace(raw)
		if part == "" {
			continue
		}
		if !strings.Contains(part, "@ProtoNumber") {
			if ktProperty.MatchString(part) {
				return fmt.Errorf("constructor property without @ProtoNumber: %q", part)
			}
			continue
		}
		match := ktField.FindStringSubmatch(part)
		if match == nil {
			return fmt.Errorf("unsupported constructor field %q", part)
		}
		n64, err := strconv.ParseInt(match[1], 0, 32)
		if err != nil {
			return fmt.Errorf("invalid field number: %w", err)
		}
		annotations := match[2]
		packed := len(ktPacked.FindAllStringIndex(annotations, -1)) != 0
		integerType := ""
		typeMatches := ktProtoType.FindAllStringSubmatch(annotations, -1)
		if len(typeMatches) > 1 {
			return fmt.Errorf("multiple @ProtoType annotations on %s", match[3])
		}
		if len(typeMatches) == 1 && typeMatches[0][1] != "DEFAULT" {
			integerType = typeMatches[0][1]
		}
		annotations = ktPacked.ReplaceAllString(annotations, "")
		annotations = ktProtoType.ReplaceAllString(annotations, "")
		if strings.TrimSpace(annotations) != "" {
			return fmt.Errorf("unsupported annotations on %s: %s", match[3], strings.TrimSpace(annotations))
		}

		typ := stripDefault(match[4])
		nullable := strings.HasSuffix(typ, "?")
		typ = strings.TrimSpace(strings.TrimSuffix(typ, "?"))
		marker := "pb"
		if nullable {
			marker = "pb_optional"
		}
		f := field{
			Name: match[3], Number: int(n64), Type: typ, Marker: marker,
			Nullable: nullable, Packed: packed, IntegerType: integerType,
		}
		if base, inner, ok := generic(typ); ok && base == "List" {
			f.Type = strings.TrimSpace(inner)
			f.Marker = "pb_repeated"
			if strings.HasSuffix(f.Type, "?") {
				return fmt.Errorf("nullable list elements are unsupported on %s", f.Name)
			}
		} else if ok && base == "Map" {
			types := splitArgs(inner)
			if len(types) != 2 {
				return fmt.Errorf("bad map types %s", typ)
			}
			f.MapKey = strings.TrimSpace(types[0])
			f.MapValue = strings.TrimSpace(types[1])
			f.Marker = "pb_repeated"
		}
		m.Fields = append(m.Fields, f)
	}
	return nil
}
