package service

import (
	"fmt"
	"strconv"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

// OIDBCommand returns Acidify's standard SSO command for an OIDB operation.
// The command is lower-case hexadecimal and the subcommand remains decimal.
func OIDBCommand(command, subcommand int32) string {
	return "OidbSvcTrpcTcp.0x" + strconv.FormatInt(int64(command), 16) + "_" + strconv.FormatInt(int64(subcommand), 10)
}

// OIDBEnvelope is the generated Acidify Oidb schema in typed form.
type OIDBEnvelope struct {
	Command  int32
	Service  int32
	Result   int32
	Body     []byte
	Message  string
	Reserved bool
}

// EncodeOIDBEnvelope serializes an OIDB request envelope using the generated
// Acidify schema.
func EncodeOIDBEnvelope(command, subcommand int32, body []byte, reserved bool) ([]byte, error) {
	encoded, err := wire.Marshal(acidifyschemas.OidbOidbSchema, wire.Message{
		"command":  command,
		"service":  subcommand,
		"body":     body,
		"reserved": reserved,
	})
	if err != nil {
		return nil, fmt.Errorf("oidb: encode envelope: %w", err)
	}
	return encoded, nil
}

// DecodeOIDBEnvelope decodes an OIDB response without interpreting Result.
func DecodeOIDBEnvelope(payload []byte) (OIDBEnvelope, error) {
	message, err := wire.Unmarshal(acidifyschemas.OidbOidbSchema, payload)
	if err != nil {
		return OIDBEnvelope{}, fmt.Errorf("oidb: decode envelope: %w", err)
	}
	envelope := OIDBEnvelope{}
	envelope.Command, _ = message["command"].(int32)
	envelope.Service, _ = message["service"].(int32)
	envelope.Result, _ = message["result"].(int32)
	envelope.Body, _ = message["body"].([]byte)
	envelope.Message, _ = message["message"].(string)
	envelope.Reserved, _ = message["reserved"].(bool)
	return envelope, nil
}

// ParseOIDBResponse validates the response envelope and returns its inner body.
// command and subcommand identify the request in any resulting OidbException.
func ParseOIDBResponse(command, subcommand int32, payload []byte) ([]byte, error) {
	envelope, err := DecodeOIDBEnvelope(payload)
	if err != nil {
		return nil, err
	}
	if envelope.Result != 0 {
		return nil, &OidbException{
			OidbCommand:  command,
			OidbService:  subcommand,
			OidbResult:   envelope.Result,
			OidbErrorMsg: envelope.Message,
		}
	}
	return envelope.Body, nil
}

// NewOIDBService wraps typed inner-body functions in Acidify's OIDB envelope.
// The inner parser runs only after the envelope result has been validated.
func NewOIDBService[T, R any](command, subcommand int32, reserved bool, build BuildFunc[T], parse ParseFunc[R]) *FuncService[T, R] {
	return NewService(OIDBCommand(command, subcommand), func(payload T) ([]byte, error) {
		if build == nil {
			return nil, fmt.Errorf("oidb: nil body build function")
		}
		body, err := build(payload)
		if err != nil {
			return nil, err
		}
		return EncodeOIDBEnvelope(command, subcommand, body, reserved)
	}, func(payload []byte) (R, error) {
		body, err := ParseOIDBResponse(command, subcommand, payload)
		if err != nil {
			var zero R
			return zero, err
		}
		if parse == nil {
			var zero R
			return zero, fmt.Errorf("oidb: nil body parse function")
		}
		return parse(body)
	})
}

// NewNoOutputOIDBService ignores only the inner OIDB body. The envelope is
// always decoded and a non-zero result still returns OidbException.
func NewNoOutputOIDBService[T any](command, subcommand int32, reserved bool, build BuildFunc[T]) *FuncService[T, NoOutput] {
	return NewOIDBService(command, subcommand, reserved, build, func([]byte) (NoOutput, error) {
		return NoOutput{}, nil
	})
}
