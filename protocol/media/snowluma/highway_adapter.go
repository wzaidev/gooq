package snowluma

import (
	"context"
	"errors"

	"github.com/wzaidev/gooq/highway"
)

// HighwayAdapter connects Pipeline to the real ACK-strict Highway transport.
// The MediaBody reader is owned and closed by the uploader after every read and
// request has drained, including cancellation paths.
type HighwayAdapter struct {
	Uploader *highway.Uploader
}

func (a HighwayAdapter) UploadHighway(ctx context.Context, request StrictHighwayRequest) error {
	if a.Uploader == nil {
		return errors.New("snowluma media: nil Highway uploader")
	}
	body, err := request.Body.Open()
	if err != nil {
		return err
	}
	upload := highway.UploadRequest{
		CommandID: request.CommandID, Source: body, DataSize: request.Body.Size,
		MD5: request.MD5, ExtendInfo: request.ExtendInfo, CloseSource: true,
	}
	if request.Concurrency > 0 {
		return a.Uploader.UploadParallel(ctx, upload, request.Concurrency)
	}
	return a.Uploader.Upload(ctx, upload)
}
