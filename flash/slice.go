package flash

import (
	"bytes"
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/wzaidev/gooq/common/media"
	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

const maxSliceResponseSize = 1024 * 1024

var errResponseTooLarge = errors.New("flash: response too large")

type uploadProgress struct {
	filesetUUID string
	fileUUID    string
	fileName    string
	fileIndex   uint32
}

// Upload performs Acidify's complete two-pass upload: hash and snapshot the
// source in pass one, reopen it in pass two, and upload validated 1 MiB slices.
func (c *Client) Upload(ctx context.Context, uKey string, appID uint32, source media.MediaSource) (Hashes, error) {
	hashes, err := ScanSource(ctx, source)
	if err != nil {
		return Hashes{}, err
	}
	if hashes.Size == 0 {
		return Hashes{}, errors.New("flash: cannot upload an empty source")
	}
	if err = c.UploadHashed(ctx, uKey, appID, source, hashes); err != nil {
		return Hashes{}, err
	}
	return hashes, nil
}

// UploadHashed performs pass two using a Hashes value returned by ScanSource
// for the same source. Every chunk digest is checked before network I/O, so a
// same-size mutation between passes is rejected rather than uploaded. The
// opened stream is owned and closed exactly once; as in ScanSource, its Close
// must unblock Read for cancellation to interrupt an in-flight read.
func (c *Client) UploadHashed(ctx context.Context, uKey string, appID uint32, source media.MediaSource, hashes Hashes) error {
	return c.uploadHashed(ctx, uKey, appID, source, hashes, uploadProgress{})
}

func (c *Client) uploadHashed(ctx context.Context, uKey string, appID uint32, source media.MediaSource, hashes Hashes, progress uploadProgress) (err error) {
	if ctx == nil {
		return errors.New("flash: nil upload context")
	}
	if source == nil {
		return errors.New("flash: nil upload source")
	}
	if uKey == "" {
		return errors.New("flash: sliceupload key is empty")
	}
	if appID == 0 {
		return errors.New("flash: sliceupload application ID is zero")
	}
	if hashes.Size <= 0 || hashes.Size > MaxFileSize || source.Size() != hashes.Size {
		return fmt.Errorf("flash: invalid or changed source size: hashed=%d current=%d", hashes.Size, source.Size())
	}
	if hashes.SliceCount != int((hashes.Size+ChunkSize-1)/ChunkSize) ||
		len(hashes.SHA1States) != hashes.SliceCount || len(hashes.chunkSHA1) != hashes.SliceCount {
		return errors.New("flash: hash state does not match source slice count; use ScanSource")
	}
	for index, state := range hashes.SHA1States {
		if len(state) != sha1.Size || len(hashes.chunkSHA1[index]) != sha1.Size {
			return fmt.Errorf("flash: invalid SHA1 state at slice %d", index)
		}
	}
	if err = ctx.Err(); err != nil {
		return fmt.Errorf("flash: upload: %w", err)
	}
	reader, err := source.Open(ctx)
	if err != nil {
		return fmt.Errorf("flash: open source for upload: %w", err)
	}
	if reader == nil {
		return errors.New("flash: source returned a nil reader for upload")
	}
	owned := &ownedFlashReader{ReadCloser: reader}
	defer func() {
		if closeErr := owned.close(); err == nil && closeErr != nil {
			err = fmt.Errorf("flash: close source after upload: %w", closeErr)
		}
	}()
	stopWatching := watchFlashReader(ctx, owned)
	defer stopWatching()

	buffer := make([]byte, ChunkSize)
	for index := 0; index < hashes.SliceCount; index++ {
		if err = ctx.Err(); err != nil {
			return fmt.Errorf("flash: upload: %w", err)
		}
		start := int64(index) * ChunkSize
		length := int64(ChunkSize)
		if remaining := hashes.Size - start; remaining < length {
			length = remaining
		}
		chunk := buffer[:int(length)]
		if _, err = io.ReadFull(&contextReader{ctx: ctx, reader: reader}, chunk); err != nil {
			return fmt.Errorf("flash: read upload slice %d at offset %d: %w", index, start, err)
		}
		chunkDigest := sha1.Sum(chunk)
		if !bytes.Equal(chunkDigest[:], hashes.chunkSHA1[index]) {
			return fmt.Errorf("%w at slice %d", ErrSourceChanged, index)
		}
		if err = c.postSlice(ctx, uKey, appID, uint32(start), uint32(start+length-1), chunkDigest[:], hashes.SHA1States, chunk); err != nil {
			return err
		}
		if c != nil && c.OnProgress != nil {
			c.OnProgress(Progress{
				FilesetUUID: progress.filesetUUID, FileUUID: progress.fileUUID, FileName: progress.fileName,
				FileIndex: progress.fileIndex, Uploaded: start + length, Total: hashes.Size,
			})
		}
	}
	return nil
}

func (c *Client) postSlice(ctx context.Context, uKey string, appID, start, end uint32, chunkSHA1 []byte, states [][]byte, chunk []byte) error {
	payload, err := encode("sliceupload", schemas.OidbActionsFlashTransferFlashSliceUploadBodySchema, wire.Message{
		"field1": uint32(0), "appid": appID, "field3": uint32(2),
		"payload": wire.Message{
			"field1": wire.Message{}, "rkey": uKey, "start": start, "end": end,
			"sha1": cloneBytes(chunkSHA1), "sha1StateV": wire.Message{"state": cloneStates(states)}, "chunk": cloneBytes(chunk),
		},
	})
	if err != nil {
		return err
	}
	responseBody, err := c.doSliceRequest(ctx, payload)
	if err != nil {
		return fmt.Errorf("flash: sliceupload range %d-%d: %w", start, end, err)
	}
	response, err := decode("sliceupload", schemas.OidbActionsFlashTransferFlashSliceUploadRespSchema, responseBody)
	if err != nil {
		return fmt.Errorf("flash: sliceupload range %d-%d: %w", start, end, err)
	}
	status := stringValue(response, "status")
	if status != "success" {
		if status == "" {
			status = "no status in response"
		}
		return fmt.Errorf("flash: sliceupload range %d-%d failed: %s", start, end, status)
	}
	return nil
}

func (c *Client) doSliceRequest(ctx context.Context, payload []byte) (body []byte, err error) {
	timeout := DefaultSliceTimeout
	if c != nil && c.SliceTimeout != 0 {
		timeout = c.SliceTimeout
	}
	if timeout < 0 {
		return nil, errors.New("flash: negative sliceupload timeout")
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	requestURL := DefaultSliceUploadURL
	if c != nil && c.SliceUploadURL != "" {
		requestURL = c.SliceUploadURL
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, requestURL, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("flash: create sliceupload request: %w", err)
	}
	request.ContentLength = int64(len(payload))
	request.Header.Set("Accept", "*/*")
	request.Header.Set("Expect", "100-continue")
	request.Header.Set("Connection", "Keep-Alive")
	request.Header.Set("Accept-Encoding", "gzip")
	// Suppress net/http's default User-Agent so the wire request carries only
	// Acidify's four explicit headers in addition to HTTP framing headers.
	request.Header.Set("User-Agent", "")
	client := http.DefaultClient
	if c != nil && c.HTTPClient != nil {
		client = c.HTTPClient
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	if response == nil || response.Body == nil {
		return nil, errors.New("flash: sliceupload returned an empty HTTP response")
	}
	defer func() {
		if closeErr := response.Body.Close(); err == nil && closeErr != nil {
			body = nil
			err = fmt.Errorf("flash: close sliceupload response: %w", closeErr)
		}
	}()
	body, err = readBounded(response.Body, maxSliceResponseSize)
	if err != nil {
		return nil, fmt.Errorf("flash: read sliceupload response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("flash: sliceupload HTTP %s: %.300s", response.Status, body)
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	return body, nil
}

func readBounded(reader io.Reader, maximum int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(reader, maximum+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > maximum {
		return nil, fmt.Errorf("%w: limit is %d bytes", errResponseTooLarge, maximum)
	}
	return body, nil
}
