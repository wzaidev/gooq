package ext

import (
	"context"
	"errors"

	"github.com/wzaidev/gooq/common/media"
	"github.com/wzaidev/gooq/flash"
)

// UploadFlashTransferSlices exposes acidify-go/flash's real streaming HTTP
// slice uploader alongside the extension services. It is the one-shot form for
// callers that have already applied the upload. For SnowLuma's normal
// prepare/apply/slice order, scan with flash.ScanSource first, use those hashes
// in ApplyUpload, and then call UploadFlashTransferSlicesHashed.
//
// Call either form only with the rkey returned by PrepareUpload; a nil rkey is
// a seconds-pass and must skip HTTP while still performing ApplyUpload. Every
// HTTP response is decoded by flash.Client and its business status must be
// "success". HTTP 2xx alone is never treated as a completed upload.
func UploadFlashTransferSlices(
	ctx context.Context,
	client *flash.Client,
	rkey string,
	appID uint32,
	source media.MediaSource,
) (flash.Hashes, error) {
	if client == nil {
		return flash.Hashes{}, errors.New("ext: nil FlashTransfer HTTP client")
	}
	return client.Upload(ctx, rkey, appID, source)
}

// UploadFlashTransferSlicesHashed is the second-pass variant for callers that
// already scanned the source before PrepareUpload. It reuses those cumulative
// SHA1 states and still verifies every source slice before sending it.
func UploadFlashTransferSlicesHashed(
	ctx context.Context,
	client *flash.Client,
	rkey string,
	appID uint32,
	source media.MediaSource,
	hashes flash.Hashes,
) error {
	if client == nil {
		return errors.New("ext: nil FlashTransfer HTTP client")
	}
	return client.UploadHashed(ctx, rkey, appID, source, hashes)
}
