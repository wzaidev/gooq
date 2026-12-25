package flash

import (
	"encoding/base64"
	"errors"
	"fmt"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

var (
	PrepareUpload = NewPrepareUploadService()
	ApplyUpload   = NewApplyUploadService()
)

func applyHead(sequence, subcommand, fileKind uint32) wire.Message {
	return wire.Message{
		"sub": wire.Message{"seq": sequence, "sub": subcommand},
		"config": wire.Message{
			"field101": uint32(2), "field102": uint32(4), "field103": fileKind, "field200": uint32(5),
		},
		"field3": wire.Message{"field1": uint32(1)},
	}
}

func fileInfo5(kind ThumbnailType) wire.Message {
	field1 := uint32(0)
	if kind == ThumbnailJPG {
		field1 = 1
	}
	return wire.Message{"field1": field1, "field2": uint32(0), "field3": uint32(0), "field4": uint32(0)}
}

func uploadFileInfo(fileSize uint32, md5, sha1, name string, kind ThumbnailType, width, height uint32) wire.Message {
	field9 := uint32(1)
	if kind == ThumbnailJPG {
		field9 = 0
	}
	return wire.Message{
		"fileSize": fileSize, "md5": md5, "sha1": sha1, "fileName": name,
		"field5": fileInfo5(kind), "field6": width, "field7": height,
		"field8": uint32(0), "field9": field9,
	}
}

func uploadFilesetWrap(input PrepareUploadInput, apply bool) wire.Message {
	isThumb := input.Thumbnail != ThumbnailNone
	isJPG := input.Thumbnail == ThumbnailJPG
	field5, field6 := uint32(0), uint32(0)
	field7 := input.FormatCode
	if apply {
		if isThumb && !isJPG {
			field5 = 1
		}
		if isThumb && isJPG {
			field6 = 1
		}
	} else if isThumb {
		field6 = 1
	}
	if isThumb {
		field7 = 26
		if isJPG {
			field7 = 2
		}
	}
	return wire.Message{
		"filesetUuid": input.FilesetUUID, "uploadKey": input.FilesetUUID, "fileUuid": input.FileUUID,
		"field4": input.FileIndex, "field5": field5, "field6": field6, "field7": field7,
		"field8": wire.Message{}, "field9": uint32(1), "field10": uint32(0), "field11": uint32(0),
		"field12": uint32(0), "field13": uint32(0), "field14": uint32(0),
	}
}

func NewPrepareUploadService() *service.FuncService[PrepareUploadInput, *string] {
	return service.NewOIDBService(0x12a9, 100, true, func(input PrepareUploadInput) ([]byte, error) {
		if err := requirePrepareInput(input); err != nil {
			return nil, err
		}
		fileKind := uint32(22)
		if input.Thumbnail == ThumbnailPNG {
			fileKind = 23
		} else if input.Thumbnail == ThumbnailJPG {
			fileKind = 24
		}
		return encode("prepare-upload", schemas.OidbActionsFlashTransferFlashPrepareUploadReqSchema, wire.Message{
			"head": applyHead(input.Sequence, 100, fileKind),
			"payload": wire.Message{
				"wrapper": wire.Message{
					"fileInfo": uploadFileInfo(input.FileSize, "", input.SHA1, input.FileName, input.Thumbnail, input.Width, input.Height),
					"field2":   uint32(0),
				},
				"field2": uint32(1), "field3": uint32(0), "field4": uint32(0), "field5": uint32(0),
				"field6": wire.Message{
					"field1":  wire.Message{"field1": uint32(0), "field2": wire.Message{}},
					"field2":  wire.Message{"field3": wire.Message{}},
					"field3":  wire.Message{"field11": wire.Message{}, "field12": wire.Message{}},
					"field10": uint32(0),
				},
				"field7": uint32(0), "field8": uint32(0),
				"filesetWrap": uploadFilesetWrap(input, false),
			},
		})
	}, func(payload []byte) (*string, error) {
		response, err := decode("prepare-upload", schemas.OidbActionsFlashTransferFlashPrepareUploadRespSchema, payload)
		if err != nil {
			return nil, err
		}
		wrapped, present := response["rkeyWrap"]
		if !present {
			for _, unknown := range wire.Unknown(response) {
				if unknown.Number == 2 {
					return nil, errors.New("flash: prepare-upload response has an invalid rkey wrapper")
				}
			}
			// No rkey wrapper is the server's seconds-pass response. Apply-upload
			// is still required; only the HTTP slice pass is skipped.
			return nil, nil
		}
		wrapper, ok := wrapped.(wire.Message)
		if !ok {
			return nil, errors.New("flash: prepare-upload response has an invalid rkey wrapper")
		}
		value, present := wrapper["rkey"]
		if !present {
			return nil, nil
		}
		rkey, ok := value.(string)
		if !ok {
			return nil, errors.New("flash: prepare-upload response has an invalid rkey")
		}
		return &rkey, nil
	})
}

func NewApplyUploadService() *service.FuncService[ApplyUploadInput, service.NoOutput] {
	return service.NewOIDBService(0x12a9, 103, true, func(input ApplyUploadInput) ([]byte, error) {
		if err := requireApplyInput(input); err != nil {
			return nil, err
		}
		fileKind := uint32(22)
		if input.Thumbnail == ThumbnailPNG {
			fileKind = 23
		} else if input.Thumbnail == ThumbnailJPG {
			fileKind = 24
		}
		prepareShape := PrepareUploadInput{
			FilesetUUID: input.FilesetUUID, FileUUID: input.FileUUID, FileIndex: input.FileIndex,
			FormatCode: input.FormatCode, Thumbnail: input.Thumbnail,
		}
		return encode("apply-upload", schemas.OidbActionsFlashTransferFlashApplyUploadReqSchema, wire.Message{
			"head": applyHead(input.Sequence, 103, fileKind),
			"payload": wire.Message{
				"wrapper": wire.Message{
					"fileInfo": uploadFileInfo(input.FileSize, input.MD5, input.SHA1, input.FileName, input.Thumbnail, input.Width, input.Height),
					"fileId":   input.FileID, "field3": uint32(1), "field4": input.Timestamp,
					"field5": FileIDTTL, "field6": uint32(0),
				},
				"flag2": wire.Message{"field1": uint32(2)},
				"field3": wire.Message{
					"field1": uint32(0), "field2": uint32(0), "field3": uint32(0), "field4": wire.Message{},
				},
				"filesetWrap": uploadFilesetWrap(prepareShape, true),
			},
		})
	}, parseAck("apply-upload", schemas.OidbActionsFlashTransferFlashApplyUploadRespSchema))
}

// BuildFileID constructs the client-generated, base64url-encoded protobuf used
// by apply-upload. Main files use MainAppID; PNG/JPG thumbnails use their own
// application IDs. sessionID and field15 must be exactly 16 and 3 bytes.
func BuildFileID(sha1Digest []byte, fileSize, appID uint32, timestampMicros uint64, sessionID, field15 []byte) (string, error) {
	if len(sha1Digest) != 20 {
		return "", fmt.Errorf("flash: file ID SHA1 must contain 20 bytes, got %d", len(sha1Digest))
	}
	if fileSize == 0 {
		return "", errors.New("flash: file ID size is zero")
	}
	if appID == 0 {
		return "", errors.New("flash: file ID application ID is zero")
	}
	if len(sessionID) != 16 {
		return "", fmt.Errorf("flash: file ID session ID must contain 16 bytes, got %d", len(sessionID))
	}
	if len(field15) != 3 {
		return "", fmt.Errorf("flash: file ID field15 must contain 3 bytes, got %d", len(field15))
	}
	payload, err := encode("file-id", schemas.OidbActionsFlashTransferFlashFileIdSchema, wire.Message{
		"sha1": cloneBytes(sha1Digest), "fileSize": fileSize, "appid": appID,
		"timestamp": timestampMicros, "env": "prod", "ttl": FileIDTTL,
		"sessionId": cloneBytes(sessionID), "field15": cloneBytes(field15), "region": "gz",
	})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(payload), nil
}
