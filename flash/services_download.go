package flash

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

var (
	GetDownloadURL = NewGetDownloadURLService()
	GetDownload    = NewGetDownloadService()

	downloadHostPattern = regexp.MustCompile(`multimedia\.qfile\.qq\.com`)
	downloadPathPattern = regexp.MustCompile(`/download\?appid=14901[\x20-\x7e]*`)
	downloadRkeyPattern = regexp.MustCompile(`rkey=([A-Za-z0-9_-]+)`)
)

func NewGetDownloadURLService() *service.FuncService[FilesetInput, []FileMeta] {
	return service.NewOIDBService(0x93d4, 1, false, func(input FilesetInput) ([]byte, error) {
		if err := requireText("get-download-url", "fileset UUID", input.FilesetUUID); err != nil {
			return nil, err
		}
		return encode("get-download-url", schemas.OidbActionsFlashTransferFlashGetDownloadUrlReqSchema, wire.Message{
			"filesetUuid": input.FilesetUUID,
			"inner": wire.Message{
				"field1": "", "field2": uint32(1), "field3": uint32(18), "field4": "",
				"field5": wire.Message{"field1": uint32(0)},
				"field6": wire.Message{"field1": uint32(0), "field2": uint32(0)},
			},
			"field3": uint32(7), "field4": uint32(1),
		})
	}, func(payload []byte) ([]FileMeta, error) {
		response, err := decode("get-download-url", schemas.OidbActionsFlashTransferFlashGetDownloadUrlRespSchema, payload)
		if err != nil {
			return nil, err
		}
		infos := children(child(response, "entry"), "fileInfo")
		result := make([]FileMeta, 0, len(infos))
		for index, info := range infos {
			fileIndex := uint32Value(info, "field6")
			if fileIndex == 0 {
				fileIndex = uint32(index + 1)
			}
			result = append(result, FileMeta{
				FileIndex: fileIndex, FileID: stringValue(child(info, "mainFile"), "fileId"),
				FilesetUUID: stringValue(info, "filesetUuid"), FileUUID: stringValue(info, "fileUuid"),
				FileName: stringValue(info, "fileName"), FileSize: uint64Value(info, "fileSize"),
			})
		}
		return result, nil
	})
}

func NewGetDownloadService() *service.FuncService[GetDownloadInput, string] {
	return service.NewOIDBService(0x12a9, 200, true, func(input GetDownloadInput) ([]byte, error) {
		const operation = "get-download"
		if err := requireText(operation, "fileset UUID", input.FilesetUUID); err != nil {
			return nil, err
		}
		if err := requireText(operation, "file UUID", input.FileUUID); err != nil {
			return nil, err
		}
		if err := requireText(operation, "file ID", input.FileID); err != nil {
			return nil, err
		}
		if err := requireText(operation, "file name", input.FileName); err != nil {
			return nil, err
		}
		return encode(operation, schemas.OidbActionsFlashTransferFlashGetDownloadReqSchema, wire.Message{
			"head": applyHead(input.Sequence, 200, 22),
			"payload": wire.Message{
				"wrapper": wire.Message{
					"fileInfo": wire.Message{
						"field1": uint32(0), "field4": input.FileName, "field5": fileInfo5(ThumbnailNone),
						"field6": uint32(0), "field7": uint32(0), "field8": uint32(0), "field9": uint32(0),
					},
					"fileId": input.FileID, "field3": uint32(0), "field4": uint32(0),
					"field5": uint32(0), "field6": uint32(0),
				},
				"field2": wire.Message{
					"field2": wire.Message{
						"field1": uint32(4294967294), "field3": uint32(4294967295), "field5": uint32(111),
						"field6": wire.Message{"field1": uint32(3403722988)},
					},
					"field4": wire.Message{"field1": uint32(0)},
					"filesetWrap": wire.Message{
						"filesetUuid": input.FilesetUUID, "fileUuid": input.FileUUID,
						"field3": uint32(26), "field4": input.FileUUID,
					},
				},
				"field3": uint32(0),
			},
		})
	}, func(payload []byte) (string, error) {
		response, err := decode("get-download", schemas.OidbActionsFlashTransferFlashGetDownloadRespSchema, payload)
		if err != nil {
			return "", err
		}
		raw := bytesValue(response, "body")
		if len(raw) == 0 {
			return "", nil
		}
		// The sub-200 body is an opaque nested byte buffer. Its printable host,
		// path and rkey are extracted exactly as in the pure SnowLuma service.
		text := string(raw)
		host := downloadHostPattern.FindString(text)
		path := downloadPathPattern.FindString(text)
		if host == "" || path == "" {
			return "", fmt.Errorf("flash: get-download response does not contain a main-file host and path")
		}
		result := "https://" + host + path
		parsed, err := url.Parse(result)
		if err != nil || parsed.Hostname() != "multimedia.qfile.qq.com" || parsed.User != nil {
			return "", errors.New("flash: get-download response contains an invalid main-file URL")
		}
		if parsed.Query().Get("appid") != "14901" {
			return "", errors.New("flash: get-download response has the wrong application ID")
		}
		if parsed.Query().Get("rkey") == "" {
			if match := downloadRkeyPattern.FindStringSubmatch(text); len(match) == 2 {
				result += "&rkey=" + match[1]
			}
		}
		if !strings.HasPrefix(result, "https://multimedia.qfile.qq.com/download?appid=14901") {
			return "", errors.New("flash: get-download response URL failed validation")
		}
		return result, nil
	})
}
