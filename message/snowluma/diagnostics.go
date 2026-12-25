package snowluma

import (
	"errors"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"

	"github.com/wzaidev/gooq/wire"
)

// Diagnostic describes an ignored or malformed wire feature. Message retains
// SnowLuma's useful diagnostic wording; structured fields allow programmatic
// filtering without parsing that text.
type Diagnostic struct {
	Message      string
	Reason       string
	Path         string
	Source       string
	Fields       []string
	ServiceType  int32
	BusinessType uint32
	InputBytes   int
	BudgetBytes  int
	UnknownTag   int
	WireType     int
	Count        int
	Bytes        int
}

// DiagnosticSink receives diagnostics as decoding continues. A slow or failing
// sibling payload therefore cannot hide diagnostics emitted before it.
type DiagnosticSink func(Diagnostic)

// Option configures rich-body decoding.
type Option func(*decodeConfig)

type decodeConfig struct {
	sink DiagnosticSink
}

// WithDiagnosticSink additionally streams diagnostics to sink. Result always
// retains the complete diagnostics slice as well.
func WithDiagnosticSink(sink DiagnosticSink) Option {
	return func(config *decodeConfig) { config.sink = sink }
}

// Result contains all successfully decoded elements and non-fatal diagnostics.
type Result struct {
	Elements    []Element
	Diagnostics []Diagnostic
}

type decoder struct {
	config decodeConfig
	result Result
}

func newDecoder(options []Option) *decoder {
	config := decodeConfig{}
	for _, option := range options {
		if option != nil {
			option(&config)
		}
	}
	return &decoder{config: config, result: Result{Elements: []Element{}, Diagnostics: []Diagnostic{}}}
}

func (d *decoder) report(diagnostic Diagnostic) {
	d.result.Diagnostics = append(d.result.Diagnostics, diagnostic)
	if d.config.sink != nil {
		d.config.sink(diagnostic)
	}
}

func (d *decoder) reportMessage(message, reason, path string) {
	d.report(Diagnostic{Message: message, Reason: reason, Path: path})
}

func classifyProtobufDecodeError(err error) string {
	switch {
	case errors.Is(err, wire.ErrTruncated), errors.Is(err, io.ErrUnexpectedEOF):
		return "protobuf_truncated"
	case errors.Is(err, wire.ErrOverflow):
		return "protobuf_varint_overflow"
	}
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "truncated"):
		return "protobuf_truncated"
	case strings.Contains(message, "overflow"):
		return "protobuf_varint_overflow"
	case strings.Contains(message, "bounds"), strings.Contains(message, "invalid progress"):
		return "protobuf_bounds"
	case strings.Contains(message, "wire type"):
		return "protobuf_invalid_wire_type"
	case strings.Contains(message, "field number"):
		return "protobuf_invalid_field_number"
	case strings.Contains(message, "group"):
		return "protobuf_invalid_group"
	default:
		return "protobuf_decode_failed"
	}
}

func (d *decoder) decodeProtobufPayload(source string, data []byte, schema *wire.Schema) wire.Message {
	decoded, err := wire.Unmarshal(schema, data)
	if err != nil {
		reason := classifyProtobufDecodeError(err)
		d.report(Diagnostic{
			Message: fmt.Sprintf("wire protobuf payload ignored source=%s bytes=%d reason=%s", source, len(data), reason),
			Reason:  reason, Path: source, Source: source, InputBytes: len(data),
		})
		return nil
	}
	d.logUnknownWireMetadata(decoded, source, 0)
	return decoded
}

type unknownAggregate struct {
	tag, wireType, count, bytes int
}

func (d *decoder) logUnknownWireFields(message wire.Message, path string) {
	unknown := wire.Unknown(message)
	if len(unknown) == 0 {
		return
	}
	aggregates := make([]unknownAggregate, 0)
	indices := make(map[[2]int]int)
	for _, field := range unknown {
		key := [2]int{field.Number, field.Wire}
		index, ok := indices[key]
		if !ok {
			index = len(aggregates)
			indices[key] = index
			aggregates = append(aggregates, unknownAggregate{tag: field.Number, wireType: field.Wire})
		}
		aggregates[index].count++
		aggregates[index].bytes += unknownEncodedBytes(field)
	}
	for _, field := range aggregates {
		d.report(Diagnostic{
			Message: fmt.Sprintf("wire element ignored unknownTag=%d wireType=%d count=%d bytes=%d reason=no schema decoder path=%s", field.tag, field.wireType, field.count, field.bytes, path),
			Reason:  "no schema decoder", Path: path, UnknownTag: field.tag, WireType: field.wireType,
			Count: field.count, Bytes: field.bytes,
		})
	}
}

func (d *decoder) logUnknownWireMetadata(value any, path string, depth int) {
	if depth > 16 || value == nil {
		return
	}
	switch entry := value.(type) {
	case []byte, string, bool:
		return
	case wire.Message:
		d.logUnknownWireFields(entry, path)
		keys := make([]string, 0, len(entry))
		for key := range entry {
			if key != wire.UnknownKey {
				keys = append(keys, key)
			}
		}
		sort.Strings(keys)
		for _, key := range keys {
			d.logUnknownWireMetadata(entry[key], path+"."+key, depth+1)
		}
		return
	case map[string]any:
		d.logUnknownWireMetadata(wire.Message(entry), path, depth)
		return
	}
	rv := reflect.ValueOf(value)
	if !rv.IsValid() {
		return
	}
	switch rv.Kind() {
	case reflect.Slice, reflect.Array:
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			return
		}
		for i := 0; i < rv.Len(); i++ {
			d.logUnknownWireMetadata(rv.Index(i).Interface(), fmt.Sprintf("%s[%d]", path, i), depth+1)
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return
	}
}
