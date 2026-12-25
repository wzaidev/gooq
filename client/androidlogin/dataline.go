package androidlogin

import (
	"context"
	"errors"

	datalinemodel "github.com/wzaidev/gooq/protocol/dataline"
	fileservice "github.com/wzaidev/gooq/protocol/service/file"
)

// DatalineContext returns the per-session Dataline state used by MsgPush
// parsing. Callers may update online devices or clear cached fragments here.
func (c *Client) DatalineContext() *datalinemodel.DatalineContext {
	if c == nil {
		return nil
	}
	return c.datalineContext
}

func datalineOwnerType(ownerType []int32) (int32, error) {
	if len(ownerType) > 1 {
		return 0, errors.New("androidlogin: multiple Dataline owner types")
	}
	if len(ownerType) == 0 {
		return 2, nil
	}
	return ownerType[0], nil
}

// GetDatalineFileDownloadInfo resolves full download endpoint metadata for a
// Dataline FTN file (0x211_0x7, sub_cmd = 1/9) through cmd 0x346. ownerType
// defaults to 2; pass 1 for sender-owned fallback.
func (c *Client) GetDatalineFileDownloadInfo(ctx context.Context, fileID string, ownerType ...int32) (datalinemodel.DatalineFileDownloadInfo, error) {
	var zero datalinemodel.DatalineFileDownloadInfo
	owner, err := datalineOwnerType(ownerType)
	if err != nil {
		return zero, err
	}
	uin, err := c.UIN()
	if err != nil {
		return zero, err
	}
	return fileservice.CallGetDatalineFileDownloadInfo(ctx, c.Dispatcher, fileservice.GetDatalineFileDownloadInfoInput{
		Uin: uin, FileUuid: fileID, OwnerType: owner,
	})
}

// GetDatalineFileDownloadURL resolves a direct download URL for a Dataline FTN
// file. ownerType defaults to 2.
func (c *Client) GetDatalineFileDownloadURL(ctx context.Context, fileID string, ownerType ...int32) (string, error) {
	info, err := c.GetDatalineFileDownloadInfo(ctx, fileID, ownerType...)
	if err != nil {
		return "", err
	}
	return info.URL, nil
}
