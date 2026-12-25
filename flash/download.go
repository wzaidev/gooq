package flash

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

var defaultDownloadRetryDelays = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 4 * time.Second}

// GetFlashFileURL resolves only the main-file URL for fileIndex (1-based).
func (c *Client) GetFlashFileURL(ctx context.Context, filesetUUID string, fileIndex uint32) (string, error) {
	info, err := c.ResolveDownload(ctx, filesetUUID, fileIndex)
	if err != nil {
		return "", err
	}
	return info.URL, nil
}

// DownloadFileset is the SnowLuma-named URL/metadata resolution operation. It
// does not fetch the file body; use Download for that.
func (c *Client) DownloadFileset(ctx context.Context, filesetUUID string, fileIndex uint32) (DownloadInfo, error) {
	return c.ResolveDownload(ctx, filesetUUID, fileIndex)
}

// ResolveDownload polls 0x93d4 only while the selected main-file ID is absent,
// then invokes 0x12a9 sub-200 exactly once. Thumbnail URLs returned in other
// fields are deliberately never substituted for the main-file URL.
func (c *Client) ResolveDownload(ctx context.Context, filesetUUID string, fileIndex uint32) (DownloadInfo, error) {
	if c == nil {
		return DownloadInfo{}, errors.New("flash: nil client")
	}
	if ctx == nil {
		return DownloadInfo{}, errors.New("flash: nil download context")
	}
	if err := requireText("download", "fileset UUID", filesetUUID); err != nil {
		return DownloadInfo{}, err
	}
	if fileIndex == 0 {
		return DownloadInfo{}, errors.New("flash: download file index must be at least 1")
	}
	delays := c.DownloadRetryDelays
	if delays == nil {
		delays = defaultDownloadRetryDelays
	}
	for _, delay := range delays {
		if delay < 0 {
			return DownloadInfo{}, errors.New("flash: negative download retry delay")
		}
	}
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return DownloadInfo{}, fmt.Errorf("flash: resolve download: %w", err)
		}
		metas, err := c.DownloadMetadata(ctx, filesetUUID)
		if err != nil {
			return DownloadInfo{}, fmt.Errorf("flash: get download metadata: %w", err)
		}
		var selected *FileMeta
		for index := range metas {
			if metas[index].FileIndex == fileIndex {
				selected = &metas[index]
				break
			}
		}
		if selected != nil && selected.FileID != "" {
			if selected.FilesetUUID != filesetUUID {
				return DownloadInfo{}, fmt.Errorf("flash: download metadata returned fileset %q, requested %q", selected.FilesetUUID, filesetUUID)
			}
			mainURL, err := c.MainDownloadURL(ctx, GetDownloadInput{
				FilesetUUID: selected.FilesetUUID, FileUUID: selected.FileUUID,
				FileID: selected.FileID, FileName: selected.FileName,
			})
			if err != nil {
				return DownloadInfo{}, fmt.Errorf("flash: get main download URL: %w", err)
			}
			if mainURL == "" {
				return DownloadInfo{}, ErrNoDownloadURL
			}
			return DownloadInfo{
				URL: mainURL, FileName: selected.FileName, FileSize: selected.FileSize,
				FileIndex: selected.FileIndex, FilesetUUID: selected.FilesetUUID,
				FileUUID: selected.FileUUID, FileID: selected.FileID,
			}, nil
		}
		if attempt >= len(delays) {
			return DownloadInfo{}, ErrNoDownloadURL
		}
		if err := sleepContext(ctx, delays[attempt]); err != nil {
			return DownloadInfo{}, fmt.Errorf("flash: resolve download: %w", err)
		}
	}
}

func sleepContext(ctx context.Context, delay time.Duration) error {
	if delay == 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Download resolves fileIndex and writes exactly FileSize bytes to destination.
// A short, oversized, non-2xx, cancelled or writer-failed response is an error;
// it is never reported as a successful download.
func (c *Client) Download(ctx context.Context, filesetUUID string, fileIndex uint32, destination io.Writer) (result DownloadResult, err error) {
	if destination == nil {
		return DownloadResult{}, errors.New("flash: nil download destination")
	}
	info, err := c.ResolveDownload(ctx, filesetUUID, fileIndex)
	if err != nil {
		return DownloadResult{}, err
	}
	result.DownloadInfo = info
	if info.FileSize == 0 || info.FileSize > uint64(MaxFileSize) {
		return DownloadResult{}, fmt.Errorf("flash: invalid main-file download size %d", info.FileSize)
	}
	timeout := DefaultDownloadTimeout
	if c.DownloadTimeout != 0 {
		timeout = c.DownloadTimeout
	}
	if timeout < 0 {
		return DownloadResult{}, errors.New("flash: negative download timeout")
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, info.URL, nil)
	if err != nil {
		return DownloadResult{}, fmt.Errorf("flash: create main-file download request: %w", err)
	}
	client := http.DefaultClient
	if c.HTTPClient != nil {
		client = c.HTTPClient
	}
	response, err := client.Do(request)
	if err != nil {
		return DownloadResult{}, fmt.Errorf("flash: main-file download: %w", err)
	}
	if response == nil || response.Body == nil {
		return DownloadResult{}, errors.New("flash: main-file download returned an empty HTTP response")
	}
	defer func() {
		if closeErr := response.Body.Close(); err == nil && closeErr != nil {
			err = fmt.Errorf("flash: close main-file download: %w", closeErr)
		}
	}()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		body, readErr := readBounded(response.Body, 64*1024)
		if readErr != nil {
			return DownloadResult{}, fmt.Errorf("flash: main-file download HTTP %s: %w", response.Status, readErr)
		}
		return DownloadResult{}, fmt.Errorf("flash: main-file download HTTP %s: %.300s", response.Status, body)
	}
	expected := int64(info.FileSize)
	if response.ContentLength >= 0 && response.ContentLength != expected {
		return DownloadResult{}, fmt.Errorf("flash: main-file download length %d does not match metadata %d", response.ContentLength, expected)
	}
	written, copyErr := io.Copy(destination, io.LimitReader(&contextReader{ctx: ctx, reader: response.Body}, expected+1))
	result.BytesWritten = written
	if copyErr != nil {
		return DownloadResult{}, fmt.Errorf("flash: write main-file download: %w", copyErr)
	}
	if written != expected {
		return DownloadResult{}, fmt.Errorf("flash: main-file download wrote %d bytes, expected %d", written, expected)
	}
	if err = ctx.Err(); err != nil {
		return DownloadResult{}, fmt.Errorf("flash: main-file download: %w", err)
	}
	return result, nil
}
