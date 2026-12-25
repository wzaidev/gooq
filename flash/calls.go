package flash

import (
	"context"
	"time"

	"github.com/wzaidev/gooq/protocol/service"
)

func CallApplyFileset(ctx context.Context, dispatcher *service.Dispatcher, input ApplyFilesetInput, timeout ...time.Duration) (ApplyFilesetResult, error) {
	return service.Call(ctx, dispatcher, ApplyFileset, input, timeout...)
}

func CallCommitFile(ctx context.Context, dispatcher *service.Dispatcher, input CommitFileInput, timeout ...time.Duration) (CommitFileResult, error) {
	return service.Call(ctx, dispatcher, CommitFile, input, timeout...)
}

func CallCompleteFileset(ctx context.Context, dispatcher *service.Dispatcher, input FilesetInput, timeout ...time.Duration) error {
	return service.CallNoOutput(ctx, dispatcher, CompleteFileset, input, timeout...)
}

func CallSetFilesetStatus(ctx context.Context, dispatcher *service.Dispatcher, input SetStatusInput, timeout ...time.Duration) error {
	return service.CallNoOutput(ctx, dispatcher, SetFilesetStatus, input, timeout...)
}

func CallDeleteFile(ctx context.Context, dispatcher *service.Dispatcher, input FilesetInput, timeout ...time.Duration) error {
	return service.CallNoOutput(ctx, dispatcher, DeleteFile, input, timeout...)
}

func CallRenameFile(ctx context.Context, dispatcher *service.Dispatcher, input RenameFileInput, timeout ...time.Duration) error {
	return service.CallNoOutput(ctx, dispatcher, RenameFile, input, timeout...)
}

func CallListFilesets(ctx context.Context, dispatcher *service.Dispatcher, input ListFilesetsInput, timeout ...time.Duration) ([]FilesetEntry, error) {
	return service.Call(ctx, dispatcher, ListFilesets, input, timeout...)
}

func CallGetFilesetDetail(ctx context.Context, dispatcher *service.Dispatcher, input FilesetInput, timeout ...time.Duration) ([]FilesetEntry, error) {
	return service.Call(ctx, dispatcher, GetFilesetDetail, input, timeout...)
}

func CallPrepareUpload(ctx context.Context, dispatcher *service.Dispatcher, input PrepareUploadInput, timeout ...time.Duration) (*string, error) {
	return service.Call(ctx, dispatcher, PrepareUpload, input, timeout...)
}

func CallApplyUpload(ctx context.Context, dispatcher *service.Dispatcher, input ApplyUploadInput, timeout ...time.Duration) error {
	return service.CallNoOutput(ctx, dispatcher, ApplyUpload, input, timeout...)
}

func CallSendFlash(ctx context.Context, dispatcher *service.Dispatcher, input SendInput, timeout ...time.Duration) error {
	return service.CallNoOutput(ctx, dispatcher, SendFlash, input, timeout...)
}

func CallGetDownloadURL(ctx context.Context, dispatcher *service.Dispatcher, input FilesetInput, timeout ...time.Duration) ([]FileMeta, error) {
	return service.Call(ctx, dispatcher, GetDownloadURL, input, timeout...)
}

func CallGetDownload(ctx context.Context, dispatcher *service.Dispatcher, input GetDownloadInput, timeout ...time.Duration) (string, error) {
	return service.Call(ctx, dispatcher, GetDownload, input, timeout...)
}

func (c *Client) dispatcher() *service.Dispatcher {
	if c == nil {
		return nil
	}
	return c.Dispatcher
}

func (c *Client) requestTimeout() []time.Duration {
	if c == nil || c.OIDBTimeout == 0 {
		return nil
	}
	return []time.Duration{c.OIDBTimeout}
}

func (c *Client) List(ctx context.Context, input ListFilesetsInput) ([]FilesetEntry, error) {
	return CallListFilesets(ctx, c.dispatcher(), input, c.requestTimeout()...)
}

func (c *Client) Detail(ctx context.Context, filesetUUID string) ([]FilesetEntry, error) {
	return CallGetFilesetDetail(ctx, c.dispatcher(), FilesetInput{FilesetUUID: filesetUUID}, c.requestTimeout()...)
}

func (c *Client) Delete(ctx context.Context, filesetUUID string) error {
	return CallDeleteFile(ctx, c.dispatcher(), FilesetInput{FilesetUUID: filesetUUID}, c.requestTimeout()...)
}

func (c *Client) Rename(ctx context.Context, filesetUUID, newName string) error {
	return CallRenameFile(ctx, c.dispatcher(), RenameFileInput{FilesetUUID: filesetUUID, NewName: newName}, c.requestTimeout()...)
}

func (c *Client) SetStatus(ctx context.Context, input SetStatusInput) error {
	return CallSetFilesetStatus(ctx, c.dispatcher(), input, c.requestTimeout()...)
}

func (c *Client) Send(ctx context.Context, input SendInput) error {
	return CallSendFlash(ctx, c.dispatcher(), input, c.requestTimeout()...)
}

func (c *Client) Prepare(ctx context.Context, input PrepareUploadInput) (*string, error) {
	if input.Sequence == 0 && c != nil {
		input.Sequence = c.nextPrepareSequence()
	}
	return CallPrepareUpload(ctx, c.dispatcher(), input, c.requestTimeout()...)
}

func (c *Client) Apply(ctx context.Context, input ApplyUploadInput) error {
	if input.Sequence == 0 && c != nil {
		input.Sequence = c.nextApplySequence()
	}
	return CallApplyUpload(ctx, c.dispatcher(), input, c.requestTimeout()...)
}

func (c *Client) DownloadMetadata(ctx context.Context, filesetUUID string) ([]FileMeta, error) {
	return CallGetDownloadURL(ctx, c.dispatcher(), FilesetInput{FilesetUUID: filesetUUID}, c.requestTimeout()...)
}

func (c *Client) MainDownloadURL(ctx context.Context, input GetDownloadInput) (string, error) {
	if input.Sequence == 0 && c != nil {
		input.Sequence = c.nextDownloadSequence()
	}
	return CallGetDownload(ctx, c.dispatcher(), input, c.requestTimeout()...)
}

// ShareLink returns the server-provided qfile.qq.com share URL. An empty string
// means that detail lookup succeeded but the server has not supplied one.
func (c *Client) ShareLink(ctx context.Context, filesetUUID string) (string, error) {
	entries, err := c.Detail(ctx, filesetUUID)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.ShareURL != "" {
			return entry.ShareURL, nil
		}
	}
	return "", nil
}
