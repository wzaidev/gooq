package ext

import (
	"context"
	"regexp"
	"sync/atomic"
	"time"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

const (
	FlashFileIDTTL uint32 = 1209600
	FlashThumbPNG         = "png"
	FlashThumbJPG         = "jpg"
)

// FlashUploaderInfo identifies the account shown as the creator of a fileset.
type FlashUploaderInfo struct {
	UIN      string
	Nickname string
	UID      string
}

type ApplyFilesetParams struct {
	FileName string
	OrigName string
	FileSize uint64
	TypeCode uint32
	Uploader FlashUploaderInfo
}

type CommitFileEntry struct {
	FileUUID   string
	FileName   string
	OrigName   string
	FileSize   uint64
	FormatCode uint32
	FileIndex  uint32
}

type CommitFileParams struct {
	FilesetUUID string
	Entries     []CommitFileEntry
}

// FlashFilesetParams is shared by operations whose only input is a fileset UUID.
type FlashFilesetParams struct {
	FilesetUUID string
}

type CompleteFilesetParams = FlashFilesetParams
type DeleteFlashFileParams = FlashFilesetParams
type GetFilesetDetailParams = FlashFilesetParams

type SetFilesetStatusParams struct {
	FilesetUUID string
	// Nil selects SnowLuma's completed status 6. A pointer to zero selects an
	// explicitly requested zero rather than applying the default (the schema's
	// ordinary scalar omission rules still apply on the wire).
	Status *uint32
}

type RenameFlashFileParams struct {
	FilesetUUID string
	NewName     string
}

type ListFilesetsParams struct {
	Field1 *uint32
	Field3 *uint32
}

type GetDownloadUrlParams struct {
	FilesetUUID string
	// FileIndex is retained for parity with SnowLuma's public parameters. The
	// 0x93d4 request itself always asks for every file; selection is a caller
	// operation on the returned metadata.
	FileIndex *uint32
}

type FlashFileMeta struct {
	FileIndex   uint32
	FileID      string
	FilesetUUID string
	FileUUID    string
	FileName    string
	FileSize    uint64
}

type PrepareUploadParams struct {
	FilesetUUID string
	FileUUID    string
	FileName    string
	FileSize    uint32
	SHA1        string
	FileIndex   uint32
	FormatCode  uint32
	// Nil is the main file. Non-nil "png" and "jpg" select the corresponding
	// thumbnail field variants; as in TypeScript, any other non-nil value takes
	// the non-JPG thumbnail branch.
	ThumbType *string
	Width     uint32
	Height    uint32
	// Sequence is a deterministic override for captures and tests. Nil uses the
	// service's SnowLuma-compatible counter, whose first value is 200.
	Sequence *uint32
}

type ApplyUploadParams struct {
	FilesetUUID string
	FileUUID    string
	FileID      string
	FileName    string
	FileSize    uint32
	MD5         string
	SHA1        string
	FileIndex   uint32
	FormatCode  uint32
	ThumbType   *string
	Width       uint32
	Height      uint32
	// Sequence and Timestamp are optional deterministic overrides. Their normal
	// values come from the apply counter (initially 100) and current Unix time.
	Sequence  *uint32
	Timestamp *uint32
}

type SendFlashMsgParams struct {
	TargetUID string
	// GroupID has pointer presence because SnowLuma tests groupId !== undefined.
	// Thus a present zero still selects the group target, and group takes
	// precedence when both target forms are supplied.
	GroupID     *uint32
	FilesetUUID string
}

type GetFlashDownloadParams struct {
	FilesetUUID string
	FileUUID    string
	FileID      string
	FileName    string
	// Sequence is optional; nil uses the download counter initially at 300.
	Sequence *uint32
}

func newFlashSequence(initial uint32) *atomic.Uint32 {
	sequence := &atomic.Uint32{}
	sequence.Store(initial)
	return sequence
}

var (
	flashPrepareSequence  = newFlashSequence(200)
	flashApplySequence    = newFlashSequence(100)
	flashDownloadSequence = newFlashSequence(300)
)

func nextFlashSequence(counter *atomic.Uint32, override *uint32) uint32 {
	if override != nil {
		return *override
	}
	return counter.Add(1) - 1
}

func flashThumbKind(thumbType *string) (isThumb, isJPG bool, fileKind uint32) {
	isThumb = thumbType != nil
	isJPG = isThumb && *thumbType == FlashThumbJPG
	fileKind = 22
	if isThumb {
		fileKind = 23
		if isJPG {
			fileKind = 24
		}
	}
	return isThumb, isJPG, fileKind
}

func flashUploadHead(sequence, subcommand, fileKind uint32) wire.Message {
	return wire.Message{
		"sub": wire.Message{"seq": sequence, "sub": subcommand},
		"config": wire.Message{
			"field101": uint32(2), "field102": uint32(4),
			"field103": fileKind, "field200": uint32(5),
		},
		"field3": wire.Message{"field1": uint32(1)},
	}
}

func flashUploadFileInfo(fileSize uint32, md5, sha1, fileName string, thumbType *string, width, height uint32) wire.Message {
	_, isJPG, _ := flashThumbKind(thumbType)
	field1, field9 := uint32(0), uint32(1)
	if isJPG {
		field1, field9 = 1, 0
	}
	return wire.Message{
		"fileSize": fileSize, "md5": md5, "sha1": sha1, "fileName": fileName,
		"field5": wire.Message{
			"field1": field1, "field2": uint32(0), "field3": uint32(0), "field4": uint32(0),
		},
		"field6": width, "field7": height, "field8": uint32(0), "field9": field9,
	}
}

func flashUploadFilesetWrap(filesetUUID, fileUUID string, fileIndex, formatCode uint32, thumbType *string, apply bool) wire.Message {
	isThumb, isJPG, _ := flashThumbKind(thumbType)
	field5, field6, field7 := uint32(0), uint32(0), formatCode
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
		"filesetUuid": filesetUUID, "uploadKey": filesetUUID, "fileUuid": fileUUID,
		"field4": fileIndex, "field5": field5, "field6": field6, "field7": field7,
		"field8": wire.Message{}, "field9": uint32(1),
		"field10": uint32(0), "field11": uint32(0), "field12": uint32(0),
		"field13": uint32(0), "field14": uint32(0),
	}
}

// ApplyFileset returns the decoded 0x93cf response body unchanged, including
// filesetUuid, uploadKey, uploadUrl, expire and ttl when supplied by QQ.
var ApplyFileset = rawBodyService(0x93cf, 1,
	proton.OidbActionsFlashTransferFlashApplyFilesetReqSchema,
	proton.OidbActionsFlashTransferFlashApplyFilesetRespSchema,
	func(_ context.Context, _ *Context, p ApplyFilesetParams) (wire.Message, error) {
		return wire.Message{
			"field1": uint32(1),
			"fileInfo": wire.Message{
				"fileName": p.FileName, "origName": p.OrigName,
				"fileType": uint32(1), "fileSize": p.FileSize,
				"uploader": wire.Message{
					"uin": p.Uploader.UIN, "nickname": p.Uploader.Nickname,
					"uid": p.Uploader.UID, "field4": wire.Message{},
				},
				"field16": uint32(1), "field20": uint32(0), "field21": uint32(0),
			},
			"typeCode": p.TypeCode, "field12": uint32(1),
		}, nil
	})

// CommitFile returns the decoded acknowledgement fields unchanged.
var CommitFile = rawBodyService(0x93d0, 1,
	proton.OidbActionsFlashTransferFlashCommitFileReqSchema,
	proton.OidbActionsFlashTransferFlashCommitFileRespSchema,
	func(_ context.Context, _ *Context, p CommitFileParams) (wire.Message, error) {
		entries := make([]wire.Message, 0, len(p.Entries))
		for _, entry := range p.Entries {
			entries = append(entries, wire.Message{
				"filesetUuid": p.FilesetUUID, "fileUuid": entry.FileUUID,
				"field3": uint32(0), "field4": wire.Message{}, "field5": uint32(1),
				"field6": entry.FileIndex, "formatCode": entry.FormatCode,
				"fileName": entry.FileName, "origName": entry.OrigName,
				"field10": uint32(0), "fileSize": entry.FileSize,
				"field12": uint32(0), "field24": wire.Message{},
			})
		}
		return wire.Message{
			"field1": uint32(1), "filesetUuid": p.FilesetUUID, "uploadKey": p.FilesetUUID,
			"commitInfo": entries, "field5": uint32(1), "field6": uint32(1),
		}, nil
	})

var CompleteFileset = NewExtensionService(NewOidbCallSpec(0x93db, 1,
	proton.OidbActionsFlashTransferFlashCompleteFilesetReqSchema,
	proton.OidbActionsFlashTransferFlashCompleteFilesetRespSchema,
	func(_ context.Context, _ *Context, p CompleteFilesetParams) (wire.Message, error) {
		return wire.Message{"filesetUuid": p.FilesetUUID, "field2": ""}, nil
	}, IgnoreBody[*Context]))

var SetFilesetStatus = NewExtensionService(NewOidbCallSpec(0x93d1, 1,
	proton.OidbActionsFlashTransferFlashSetStatusReqSchema,
	proton.OidbActionsFlashTransferFlashSetStatusRespSchema,
	func(_ context.Context, _ *Context, p SetFilesetStatusParams) (wire.Message, error) {
		status := uint32(6)
		if p.Status != nil {
			status = *p.Status
		}
		return wire.Message{"filesetUuid": p.FilesetUUID, "status": status}, nil
	}, IgnoreBody[*Context]))

var DeleteFlashFile = NewExtensionService(NewOidbCallSpec(0x9407, 1,
	proton.OidbActionsFlashTransferFlashDeleteFileReqSchema,
	proton.OidbActionsFlashTransferFlashDeleteFileRespSchema,
	func(_ context.Context, _ *Context, p DeleteFlashFileParams) (wire.Message, error) {
		return wire.Message{"filesetUuid": p.FilesetUUID, "field2": "", "field3": uint32(7)}, nil
	}, IgnoreBody[*Context]))

var RenameFlashFile = func() *ExtensionService[*Context, RenameFlashFileParams, NoOutput] {
	service := NewExtensionService(NewOidbCallSpec(0x9427, 0,
		proton.OidbActionsFlashTransferFlashRenameFileReqSchema,
		proton.OidbActionsFlashTransferFlashRenameFileRespSchema,
		func(_ context.Context, _ *Context, p RenameFlashFileParams) (wire.Message, error) {
			return wire.Message{
				"filesetUuid": p.FilesetUUID,
				"name":        wire.Message{"newName": p.NewName, "displayName": p.NewName},
				"flag":        wire.Message{"field1": uint32(0)},
			}, nil
		}, IgnoreBody[*Context]))
	service.Spec.UINForm = true
	return service
}()

func flashFilesetEntries(body wire.Message) ([]wire.Message, error) {
	// Messages returns an allocated empty slice when the repeated field is absent,
	// matching SnowLuma's body.entries ?? [] result.
	return Messages(body, "entries"), nil
}

var ListFilesets = NewExtensionService(NewOidbCallSpec(0x93d2, 1,
	proton.OidbActionsFlashTransferFlashListFilesetsReqSchema,
	proton.OidbActionsFlashTransferFlashListFilesetsRespSchema,
	func(_ context.Context, _ *Context, p ListFilesetsParams) (wire.Message, error) {
		field1, field3 := uint32(3), uint32(10)
		if p.Field1 != nil {
			field1 = *p.Field1
		}
		if p.Field3 != nil {
			field3 = *p.Field3
		}
		return wire.Message{"field1": field1, "field2": "", "field3": field3}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) ([]wire.Message, error) {
		return flashFilesetEntries(body)
	}))

var GetFilesetDetail = NewExtensionService(NewOidbCallSpec(0x93d3, 1,
	proton.OidbActionsFlashTransferFlashGetDetailReqSchema,
	proton.OidbActionsFlashTransferFlashGetDetailRespSchema,
	func(_ context.Context, _ *Context, p GetFilesetDetailParams) (wire.Message, error) {
		return wire.Message{"filesetUuid": p.FilesetUUID, "field2": uint32(7)}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) ([]wire.Message, error) {
		return flashFilesetEntries(body)
	}))

var GetDownloadUrl = NewExtensionService(NewOidbCallSpec(0x93d4, 1,
	proton.OidbActionsFlashTransferFlashGetDownloadUrlReqSchema,
	proton.OidbActionsFlashTransferFlashGetDownloadUrlRespSchema,
	func(_ context.Context, _ *Context, p GetDownloadUrlParams) (wire.Message, error) {
		return wire.Message{
			"filesetUuid": p.FilesetUUID,
			"inner": wire.Message{
				"field1": "", "field2": uint32(1), "field3": uint32(18), "field4": "",
				"field5": wire.Message{"field1": uint32(0)},
				"field6": wire.Message{"field1": uint32(0), "field2": uint32(0)},
			},
			"field3": uint32(7), "field4": uint32(1),
		}, nil
	},
	func(_ context.Context, _ *Context, body wire.Message) ([]FlashFileMeta, error) {
		infos := Messages(Message(body, "entry"), "fileInfo")
		result := make([]FlashFileMeta, 0, len(infos))
		for index, info := range infos {
			fileIndex := uint32(index + 1)
			if Has(info, "field6") {
				fileIndex = Uint32(info, "field6")
			}
			result = append(result, FlashFileMeta{
				FileIndex: fileIndex, FileID: String(Message(info, "mainFile"), "fileId"),
				FilesetUUID: String(info, "filesetUuid"), FileUUID: String(info, "fileUuid"),
				FileName: String(info, "fileName"), FileSize: Uint64(info, "fileSize"),
			})
		}
		return result, nil
	}))

var PrepareUpload = func() *ExtensionService[*Context, PrepareUploadParams, *string] {
	service := NewExtensionService(NewOidbCallSpec(0x12a9, 100,
		proton.OidbActionsFlashTransferFlashPrepareUploadReqSchema,
		proton.OidbActionsFlashTransferFlashPrepareUploadRespSchema,
		func(_ context.Context, _ *Context, p PrepareUploadParams) (wire.Message, error) {
			_, _, fileKind := flashThumbKind(p.ThumbType)
			return wire.Message{
				"head": flashUploadHead(nextFlashSequence(flashPrepareSequence, p.Sequence), 100, fileKind),
				"payload": wire.Message{
					"wrapper": wire.Message{
						"fileInfo": flashUploadFileInfo(p.FileSize, "", p.SHA1, p.FileName, p.ThumbType, p.Width, p.Height),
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
					"filesetWrap": flashUploadFilesetWrap(p.FilesetUUID, p.FileUUID, p.FileIndex, p.FormatCode, p.ThumbType, false),
				},
			}, nil
		},
		func(_ context.Context, _ *Context, body wire.Message) (*string, error) {
			wrapped := Message(body, "rkeyWrap")
			if wrapped == nil || !Has(wrapped, "rkey") {
				// Seconds-pass responses omit the key. ApplyUpload is still required;
				// only the HTTP slice pass is skipped by the caller.
				return nil, nil
			}
			rkey := String(wrapped, "rkey")
			return &rkey, nil
		}))
	service.Spec.UINForm = true
	return service
}()

var ApplyUpload = func() *ExtensionService[*Context, ApplyUploadParams, NoOutput] {
	service := NewExtensionService(NewOidbCallSpec(0x12a9, 103,
		proton.OidbActionsFlashTransferFlashApplyUploadReqSchema,
		proton.OidbActionsFlashTransferFlashApplyUploadRespSchema,
		func(_ context.Context, _ *Context, p ApplyUploadParams) (wire.Message, error) {
			_, _, fileKind := flashThumbKind(p.ThumbType)
			timestamp := uint32(time.Now().Unix())
			if p.Timestamp != nil {
				timestamp = *p.Timestamp
			}
			return wire.Message{
				"head": flashUploadHead(nextFlashSequence(flashApplySequence, p.Sequence), 103, fileKind),
				"payload": wire.Message{
					"wrapper": wire.Message{
						"fileInfo": flashUploadFileInfo(p.FileSize, p.MD5, p.SHA1, p.FileName, p.ThumbType, p.Width, p.Height),
						"fileId":   p.FileID, "field3": uint32(1), "field4": timestamp,
						"field5": FlashFileIDTTL, "field6": uint32(0),
					},
					"flag2": wire.Message{"field1": uint32(2)},
					"field3": wire.Message{
						"field1": uint32(0), "field2": uint32(0), "field3": uint32(0), "field4": wire.Message{},
					},
					"filesetWrap": flashUploadFilesetWrap(p.FilesetUUID, p.FileUUID, p.FileIndex, p.FormatCode, p.ThumbType, true),
				},
			}, nil
		}, IgnoreBody[*Context]))
	service.Spec.UINForm = true
	return service
}()

var SendFlashMsg = NewExtensionService(NewOidbCallSpec(0x93d7, 1,
	proton.OidbActionsFlashTransferFlashSendReqSchema,
	proton.OidbActionsFlashTransferFlashSendRespSchema,
	func(_ context.Context, _ *Context, p SendFlashMsgParams) (wire.Message, error) {
		target := wire.Message{
			"field1": uint32(1), "targetUid": wire.Message{"targetUid": p.TargetUID},
		}
		if p.GroupID != nil {
			target = wire.Message{
				"field1": uint32(2), "targetGroup": wire.Message{"groupId": *p.GroupID},
			}
		}
		return wire.Message{"target": target, "filesetUuid": p.FilesetUUID}, nil
	}, IgnoreBody[*Context]))

var (
	flashDownloadHostPattern = regexp.MustCompile(`multimedia\.qfile\.qq\.com`)
	flashDownloadPathPattern = regexp.MustCompile(`/download\?appid=14901[\x20-\x7e]*`)
	flashDownloadRkeyPattern = regexp.MustCompile(`rkey=[A-Za-z0-9_-]+`)
)

var GetFlashDownload = func() *ExtensionService[*Context, GetFlashDownloadParams, *string] {
	service := NewExtensionService(NewOidbCallSpec(0x12a9, 200,
		proton.OidbActionsFlashTransferFlashGetDownloadReqSchema,
		proton.OidbActionsFlashTransferFlashGetDownloadRespSchema,
		func(_ context.Context, _ *Context, p GetFlashDownloadParams) (wire.Message, error) {
			return wire.Message{
				"head": flashUploadHead(nextFlashSequence(flashDownloadSequence, p.Sequence), 200, 22),
				"payload": wire.Message{
					"wrapper": wire.Message{
						"fileInfo": wire.Message{
							"field1": uint32(0), "field4": p.FileName,
							"field5": wire.Message{"field1": uint32(0), "field2": uint32(0), "field3": uint32(0), "field4": uint32(0)},
							"field6": uint32(0), "field7": uint32(0), "field8": uint32(0), "field9": uint32(0),
						},
						"fileId": p.FileID, "field3": uint32(0), "field4": uint32(0),
						"field5": uint32(0), "field6": uint32(0),
					},
					"field2": wire.Message{
						"field2": wire.Message{
							"field1": uint32(4294967294), "field3": uint32(4294967295), "field5": uint32(111),
							"field6": wire.Message{"field1": uint32(3403722988)},
						},
						"field4": wire.Message{"field1": uint32(0)},
						"filesetWrap": wire.Message{
							"filesetUuid": p.FilesetUUID, "fileUuid": p.FileUUID,
							"field3": uint32(26), "field4": p.FileUUID,
						},
					},
					"field3": uint32(0),
				},
			}, nil
		},
		func(_ context.Context, _ *Context, body wire.Message) (*string, error) {
			raw := Bytes(body, "body")
			if len(raw) == 0 {
				return nil, nil
			}
			// Converting the bytes directly to a Go string preserves the ASCII
			// delimiters used by SnowLuma's latin1 regular-expression extraction.
			text := string(raw)
			host := flashDownloadHostPattern.FindString(text)
			path := flashDownloadPathPattern.FindString(text)
			if host == "" || path == "" {
				return nil, nil
			}
			result := "https://" + host + path
			if rkey := flashDownloadRkeyPattern.FindString(text); rkey != "" {
				result += "&" + rkey
			}
			return &result, nil
		}))
	service.Spec.UINForm = true
	return service
}()

func init() {
	for _, registration := range []struct {
		name    string
		service Registrable
	}{
		{"apply-fileset", ApplyFileset},
		{"commit-file", CommitFile},
		{"complete-fileset", CompleteFileset},
		{"set-status", SetFilesetStatus},
		{"delete-file", DeleteFlashFile},
		{"rename-file", RenameFlashFile},
		{"list-filesets", ListFilesets},
		{"get-fileset-detail", GetFilesetDetail},
		{"get-download-url", GetDownloadUrl},
		{"prepare-upload", PrepareUpload},
		{"apply-upload", ApplyUpload},
		{"send-flash", SendFlashMsg},
		{"get-flash-download", GetFlashDownload},
	} {
		DefaultRegistry.MustRegister("flash-transfer", registration.name, registration.service)
	}
}
