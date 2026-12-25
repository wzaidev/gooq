package main

import (
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
)

var (
	tsHead       = regexp.MustCompile(`(?m)^[\t ]*export[\t ]+interface[\t ]+([A-Za-z_$][\w$]*)(?:[\t ]*<([^>{]*)>)?[\t ]*\{`)
	tsAnyHead    = regexp.MustCompile(`\bexport\s+interface\b`)
	tsMarker     = regexp.MustCompile(`\bpb(?:_optional|_repeated)?\s*<`)
	tsIdentifier = regexp.MustCompile(`^[A-Za-z_$][\w$]*$`)
	tsImport     = regexp.MustCompile(`(?s)\bimport\s+type\s*\{([^}]*)\}\s*from\s*['"]([^'"]+)['"]`)
)

func parseTS(src, source string) ([]message, error) {
	clean, err := stripComments(src, true)
	if err != nil {
		return nil, err
	}
	module := strings.TrimSuffix(source, ".ts")
	imports := map[string]string{}
	for _, match := range tsImport.FindAllStringSubmatch(clean, -1) {
		specifier := match[2]
		if !strings.HasPrefix(specifier, ".") {
			continue
		}
		importedModule := path.Clean(path.Join(path.Dir(source), strings.TrimSuffix(specifier, ".ts")))
		for _, raw := range splitArgs(match[1]) {
			if strings.TrimSpace(raw) == "" {
				continue
			}
			parts := regexp.MustCompile(`\s+as\s+`).Split(strings.TrimSpace(raw), 2)
			exported := strings.TrimSpace(parts[0])
			if !tsIdentifier.MatchString(exported) {
				return nil, fmt.Errorf("unsupported import declaration %q", strings.TrimSpace(raw))
			}
			alias := exported
			if len(parts) == 2 {
				alias = strings.TrimSpace(parts[1])
				if !tsIdentifier.MatchString(alias) {
					return nil, fmt.Errorf("unsupported import alias %q", alias)
				}
			}
			imports[alias] = importedModule + "\x00" + exported
		}
	}
	var out []message
	offset := 0
	for offset < len(clean) {
		loc := tsHead.FindStringSubmatchIndex(clean[offset:])
		if loc == nil {
			break
		}
		for i := range loc {
			if loc[i] >= 0 {
				loc[i] += offset
			}
		}
		m := message{
			Name: clean[loc[2]:loc[3]], Source: source, Language: "ts", Package: module, Imports: imports,
		}
		if loc[4] >= 0 {
			params, err := parseTypeParams(clean[loc[4]:loc[5]])
			if err != nil {
				return nil, fmt.Errorf("%s: %w", m.Name, err)
			}
			m.TypeParams = params
		}
		open := loc[1] - 1
		end, err := matching(clean, open, '{', '}')
		if err != nil {
			return nil, fmt.Errorf("%s: %w", m.Name, err)
		}
		body := clean[open+1 : end]
		bodyLine := strings.Count(clean[:open], "\n")
		for i, raw := range strings.Split(body, "\n") {
			line := strings.TrimSpace(raw)
			if line == "" {
				continue
			}
			colon := strings.Index(line, ":")
			if colon < 0 {
				return nil, fmt.Errorf("line %d: unsupported interface member %q", bodyLine+i+1, line)
			}
			name := strings.TrimSpace(line[:colon])
			name = strings.TrimSuffix(name, "?")
			name = strings.Trim(strings.TrimSpace(name), "\"'")
			if name == "" {
				return nil, fmt.Errorf("line %d: empty field name", bodyLine+i+1)
			}
			expr := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line[colon+1:]), ";"))
			marker, args, ok := generic(expr)
			if !ok || (marker != "pb" && marker != "pb_optional" && marker != "pb_repeated") {
				return nil, fmt.Errorf("line %d: unsupported field %s: %s", bodyLine+i+1, name, expr)
			}
			parts := splitArgs(args)
			if len(parts) != 2 {
				return nil, fmt.Errorf("line %d: malformed protobuf arguments %s", bodyLine+i+1, args)
			}
			n64, err := strconv.ParseInt(strings.TrimSpace(parts[0]), 0, 32)
			if err != nil {
				return nil, fmt.Errorf("line %d: invalid field number: %w", bodyLine+i+1, err)
			}
			m.Fields = append(m.Fields, field{
				Name: name, Number: int(n64), Type: strings.TrimSpace(parts[1]), Marker: marker,
			})
		}
		out = append(out, m)
		offset = end + 1
	}
	if count := len(tsAnyHead.FindAllStringIndex(clean, -1)); count != len(out) {
		return nil, fmt.Errorf("parsed %d of %d exported interfaces; an interface header is unsupported", len(out), count)
	}
	fieldCount := 0
	for _, m := range out {
		fieldCount += len(m.Fields)
	}
	if count := len(tsMarker.FindAllStringIndex(clean, -1)); count != fieldCount {
		return nil, fmt.Errorf("parsed %d of %d protobuf field markers", fieldCount, count)
	}
	return out, nil
}

func parseTypeParams(src string) ([]typeParam, error) {
	var out []typeParam
	for _, raw := range splitArgs(src) {
		parts := strings.SplitN(raw, "=", 2)
		name := strings.TrimSpace(parts[0])
		if !tsIdentifier.MatchString(name) {
			return nil, fmt.Errorf("unsupported type parameter %q", strings.TrimSpace(raw))
		}
		param := typeParam{Name: name}
		if len(parts) == 2 {
			param.Default = strings.TrimSpace(parts[1])
			if param.Default == "" {
				return nil, fmt.Errorf("empty default for type parameter %s", name)
			}
		}
		out = append(out, param)
	}
	return out, nil
}
