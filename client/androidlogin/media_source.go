package androidlogin

import (
	"context"
	"errors"
	"io"

	commonmedia "github.com/wzaidev/gooq/common/media"
	"github.com/wzaidev/gooq/message"
)

// androidFlashMediaSource adapts the message builder's reusable source to the
// context-aware common/media interface required by flash.Client. FlashTransfer
// adds cancellation checks around reads; source ownership remains with the
// original caller and the adapter never disposes it implicitly.
type androidFlashMediaSource struct{ source message.MediaSource }

func newAndroidFlashMediaSource(source message.MediaSource) commonmedia.MediaSource {
	return &androidFlashMediaSource{source: source}
}

func (s *androidFlashMediaSource) Size() int64 {
	if s == nil || s.source == nil {
		return 0
	}
	return s.source.Size()
}

func (s *androidFlashMediaSource) Open(ctx context.Context) (io.ReadCloser, error) {
	if s == nil || s.source == nil {
		return nil, errors.New("androidlogin: nil FlashTransfer media source")
	}
	if ctx == nil {
		return nil, errors.New("androidlogin: nil FlashTransfer source context")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.source.Open()
}

func (s *androidFlashMediaSource) Dispose() error {
	if s == nil || s.source == nil {
		return nil
	}
	return s.source.Dispose()
}
