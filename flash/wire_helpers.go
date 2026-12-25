package flash

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

func child(parent wire.Message, name string) wire.Message {
	value, _ := parent[name].(wire.Message)
	return value
}

func children(parent wire.Message, name string) []wire.Message {
	value, _ := parent[name].([]wire.Message)
	return value
}

func uint32Value(message wire.Message, name string) uint32 {
	value, _ := message[name].(uint32)
	return value
}

func uint64Value(message wire.Message, name string) uint64 {
	value, _ := message[name].(uint64)
	return value
}

func stringValue(message wire.Message, name string) string {
	value, _ := message[name].(string)
	return value
}

func bytesValue(message wire.Message, name string) []byte {
	value, _ := message[name].([]byte)
	return value
}

func decode(operation string, schema *wire.Schema, payload []byte) (wire.Message, error) {
	message, err := wire.Unmarshal(schema, payload)
	if err != nil {
		return nil, fmt.Errorf("flash: decode %s response: %w", operation, err)
	}
	return message, nil
}

func encode(operation string, schema *wire.Schema, message wire.Message) ([]byte, error) {
	payload, err := wire.Marshal(schema, message)
	if err != nil {
		return nil, fmt.Errorf("flash: encode %s request: %w", operation, err)
	}
	return payload, nil
}

func parseAck(operation string, schema *wire.Schema) service.ParseFunc[service.NoOutput] {
	return func(payload []byte) (service.NoOutput, error) {
		_, err := decode(operation, schema, payload)
		return service.NoOutput{}, err
	}
}

func requireText(operation, name, value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("flash: %s: %s is empty", operation, name)
	}
	return nil
}

func requireFileSize(operation string, size uint64) error {
	if size == 0 || size > uint64(MaxFileSize) {
		return fmt.Errorf("flash: %s: file size %d is outside 1..%d", operation, size, MaxFileSize)
	}
	return nil
}

func requireHexDigest(operation, name, value string, size int) error {
	if len(value) != size*2 {
		return fmt.Errorf("flash: %s: %s must contain %d hexadecimal characters", operation, name, size*2)
	}
	if _, err := hex.DecodeString(value); err != nil {
		return fmt.Errorf("flash: %s: invalid %s: %w", operation, name, err)
	}
	return nil
}

func requirePrepareInput(input PrepareUploadInput) error {
	const operation = "prepare-upload"
	if err := requireText(operation, "fileset UUID", input.FilesetUUID); err != nil {
		return err
	}
	if err := requireText(operation, "file UUID", input.FileUUID); err != nil {
		return err
	}
	if err := requireText(operation, "file name", input.FileName); err != nil {
		return err
	}
	if err := requireFileSize(operation, uint64(input.FileSize)); err != nil {
		return err
	}
	if input.FileIndex == 0 {
		return errors.New("flash: prepare-upload: file index must be at least 1")
	}
	if err := requireHexDigest(operation, "SHA1", input.SHA1, 20); err != nil {
		return err
	}
	return validateThumbnail(input.Thumbnail)
}

func requireApplyInput(input ApplyUploadInput) error {
	const operation = "apply-upload"
	if err := requireText(operation, "fileset UUID", input.FilesetUUID); err != nil {
		return err
	}
	if err := requireText(operation, "file UUID", input.FileUUID); err != nil {
		return err
	}
	if err := requireText(operation, "file ID", input.FileID); err != nil {
		return err
	}
	if err := requireText(operation, "file name", input.FileName); err != nil {
		return err
	}
	if err := requireFileSize(operation, uint64(input.FileSize)); err != nil {
		return err
	}
	if input.FileIndex == 0 {
		return errors.New("flash: apply-upload: file index must be at least 1")
	}
	if err := requireHexDigest(operation, "MD5", input.MD5, 16); err != nil {
		return err
	}
	if err := requireHexDigest(operation, "SHA1", input.SHA1, 20); err != nil {
		return err
	}
	return validateThumbnail(input.Thumbnail)
}

func validateThumbnail(kind ThumbnailType) error {
	switch kind {
	case ThumbnailNone, ThumbnailPNG, ThumbnailJPG:
		return nil
	default:
		return fmt.Errorf("flash: unknown thumbnail type %d", kind)
	}
}

func cloneBytes(value []byte) []byte {
	return append([]byte(nil), value...)
}

func cloneStates(states [][]byte) [][]byte {
	cloned := make([][]byte, len(states))
	for i := range states {
		cloned[i] = cloneBytes(states[i])
	}
	return cloned
}
