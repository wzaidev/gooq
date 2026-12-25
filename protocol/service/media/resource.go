package media

import (
	"encoding/base64"
	"fmt"
	"strings"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

// Acidify rich-media application IDs used in FileId resource identifiers.
const (
	AppIDPrivateRecord int32 = 1402
	AppIDGroupRecord   int32 = 1403
	AppIDPrivateImage  int32 = 1406
	AppIDGroupImage    int32 = 1407
	AppIDPrivateVideo  int32 = 1413
	AppIDGroupVideo    int32 = 1415
)

// UnsupportedResourceTypeError reports a FileId appId for which Acidify has no
// RichMediaDownload variant.
type UnsupportedResourceTypeError struct {
	AppID int32
}

func (e *UnsupportedResourceTypeError) Error() string {
	return fmt.Sprintf("media: unsupported resource type %d", e.AppID)
}

// DecodeResourceIndex applies MessageOps.getDownloadUrl's URL-safe base64
// normalization and FileId extraction. FileUUID remains the original encoded
// resource ID; AppID is returned separately because Acidify does not copy it
// into the request IndexNode.
func DecodeResourceIndex(resourceID string) (IndexNode, int32, error) {
	normalized := strings.NewReplacer("-", "+", "_", "/").Replace(resourceID)
	if remainder := len(normalized) % 4; remainder != 0 {
		normalized += strings.Repeat("=", 4-remainder)
	}
	decoded, err := base64.StdEncoding.DecodeString(normalized)
	if err != nil {
		return IndexNode{}, 0, fmt.Errorf("media: decode resource ID base64: %w", err)
	}
	fileID, err := wire.Unmarshal(acidifyschemas.MessageMediaFileIdSchema, decoded)
	if err != nil {
		return IndexNode{}, 0, fmt.Errorf("media: decode resource FileId: %w", err)
	}
	appID := int32Value(fileID, "appId")
	node := IndexNode{
		FileUUID: resourceID,
		StoreID:  int32Value(fileID, "storeId"),
		TTL:      int32Value(fileID, "ttl"),
	}
	return node, appID, nil
}

// DownloadServiceForAppID selects the same six variants as MessageOps.
func DownloadServiceForAppID(appID int32) (*service.FuncService[DownloadRequest, string], error) {
	switch appID {
	case AppIDPrivateRecord:
		return RichMediaDownload.PrivateRecord, nil
	case AppIDGroupRecord:
		return RichMediaDownload.GroupRecord, nil
	case AppIDPrivateImage:
		return RichMediaDownload.PrivateImage, nil
	case AppIDGroupImage:
		return RichMediaDownload.GroupImage, nil
	case AppIDPrivateVideo:
		return RichMediaDownload.PrivateVideo, nil
	case AppIDGroupVideo:
		return RichMediaDownload.GroupVideo, nil
	default:
		return nil, &UnsupportedResourceTypeError{AppID: appID}
	}
}

// ResolvedDownload is the pure resolution step of MessageOps.getDownloadUrl.
// DirectURL is set for an existing HTTP(S) URL. Otherwise Service and Request
// describe the OIDB call that obtains the URL.
type ResolvedDownload struct {
	DirectURL string
	Service   *service.FuncService[DownloadRequest, string]
	Request   DownloadRequest
}

// ResolveDownload resolves a direct URL or a rich-media resource ID without
// performing network I/O.
func ResolveDownload(resourceID, selfUID string) (ResolvedDownload, error) {
	if strings.HasPrefix(resourceID, "http://") || strings.HasPrefix(resourceID, "https://") {
		return ResolvedDownload{DirectURL: resourceID}, nil
	}
	node, appID, err := DecodeResourceIndex(resourceID)
	if err != nil {
		return ResolvedDownload{}, err
	}
	selected, err := DownloadServiceForAppID(appID)
	if err != nil {
		return ResolvedDownload{}, err
	}
	return ResolvedDownload{
		Service: selected,
		Request: DownloadRequest{SelfUID: selfUID, Node: node},
	}, nil
}
