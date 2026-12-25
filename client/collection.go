package client

import (
	"context"
	"errors"
	"strconv"

	"github.com/wzaidev/gooq/web"
)

func (c *PCClient) collectionWebClient() (*web.Client, error) {
	if c == nil || c.Web == nil {
		return nil, errors.New("client: web client is not configured")
	}
	return c.Web, nil
}

func (c *PCClient) collectionUIN() (string, error) {
	uin, err := c.UIN()
	if err != nil {
		return "", err
	}
	return strconv.FormatInt(uin, 10), nil
}

// FetchCollectionItems fetches one page of QQ collection metadata through the
// Weiyun Collector protocol (Acidify 2.0 cmd 20000).
func (c *PCClient) FetchCollectionItems(ctx context.Context, options web.CollectionFetchOptions) (*web.CollectionPage, error) {
	client, err := c.collectionWebClient()
	if err != nil {
		return nil, err
	}
	uin, err := c.collectionUIN()
	if err != nil {
		return nil, err
	}
	return client.FetchCollectionItems(ctx, uin, options)
}

// FetchCollectionContents fetches text/audio/rich-media contents for cids
// (Acidify 2.0 cmd 20001).
func (c *PCClient) FetchCollectionContents(ctx context.Context, cids []string) ([]web.CollectionContent, error) {
	if len(cids) == 0 {
		return []web.CollectionContent{}, nil
	}
	client, err := c.collectionWebClient()
	if err != nil {
		return nil, err
	}
	uin, err := c.collectionUIN()
	if err != nil {
		return nil, err
	}
	return client.FetchCollectionContents(ctx, uin, cids)
}

// FetchCollectionFullItems fetches metadata and full content together
// (Acidify 2.0 cmd 20013).
func (c *PCClient) FetchCollectionFullItems(ctx context.Context, cids []string) ([]web.CollectionFullItem, error) {
	if len(cids) == 0 {
		return []web.CollectionFullItem{}, nil
	}
	client, err := c.collectionWebClient()
	if err != nil {
		return nil, err
	}
	uin, err := c.collectionUIN()
	if err != nil {
		return nil, err
	}
	return client.FetchCollectionFullItems(ctx, uin, cids)
}

// FetchCollectionCustomGroups fetches the account's custom collection groups
// (Acidify 2.0 cmd 20021).
func (c *PCClient) FetchCollectionCustomGroups(ctx context.Context, modifyGroupIDTime, modifyGroupTime int32) (*web.CollectionCustomGroupList, error) {
	client, err := c.collectionWebClient()
	if err != nil {
		return nil, err
	}
	uin, err := c.collectionUIN()
	if err != nil {
		return nil, err
	}
	return client.FetchCollectionCustomGroups(ctx, uin, modifyGroupIDTime, modifyGroupTime)
}

// FetchCollectionGroupMappings fetches one page of cid -> customGroupId
// mappings (Acidify 2.0 cmd 20026).
func (c *PCClient) FetchCollectionGroupMappings(ctx context.Context, startTime int32, count int) (*web.CollectionGroupMappingPage, error) {
	client, err := c.collectionWebClient()
	if err != nil {
		return nil, err
	}
	uin, err := c.collectionUIN()
	if err != nil {
		return nil, err
	}
	return client.FetchCollectionGroupMappings(ctx, uin, startTime, count)
}

// FetchCollectionUserInfo fetches the account's collection storage quota
// (Acidify 2.0 cmd 20020).
func (c *PCClient) FetchCollectionUserInfo(ctx context.Context) (*web.CollectionUserInfo, error) {
	client, err := c.collectionWebClient()
	if err != nil {
		return nil, err
	}
	uin, err := c.collectionUIN()
	if err != nil {
		return nil, err
	}
	return client.FetchCollectionUserInfo(ctx, uin)
}

// ApplyCollectionFileDownload applies for a direct download URL and Cookie
// header for a file or video stored in a collection item (Acidify 2.0 cmd
// 20014).
func (c *PCClient) ApplyCollectionFileDownload(ctx context.Context, cid string, fileInfo web.CollectionFileInfo, needThumb bool, thumbSize int) (*web.CollectionFileDownloadInfo, error) {
	client, err := c.collectionWebClient()
	if err != nil {
		return nil, err
	}
	uin, err := c.collectionUIN()
	if err != nil {
		return nil, err
	}
	return client.ApplyCollectionFileDownload(ctx, uin, cid, fileInfo, needThumb, thumbSize)
}

// CreateCollectionTextItem creates a text/note collection item (Acidify 2.0
// cmd 20009).
func (c *PCClient) CreateCollectionTextItem(ctx context.Context, text string, options web.CollectionTextCreateOptions) (*web.CollectionCreateResult, error) {
	client, err := c.collectionWebClient()
	if err != nil {
		return nil, err
	}
	uin, err := c.collectionUIN()
	if err != nil {
		return nil, err
	}
	uid, err := c.UID()
	if err != nil {
		return nil, err
	}
	return client.CreateCollectionTextItem(ctx, uin, uid, text, options)
}

// CreateCollectionMediaItem is Acidify 2.0's reserved media upload entry point.
// The upload pipeline is not implemented yet, so this currently returns
// web.ErrCollectionMediaUploadUnsupported.
func (c *PCClient) CreateCollectionMediaItem(ctx context.Context, media web.CollectionMediaAttachment, customGroupID int32) (*web.CollectionCreateResult, error) {
	client, err := c.collectionWebClient()
	if err != nil {
		return nil, err
	}
	return client.CreateCollectionMediaItem(ctx, media, customGroupID)
}

// EditCollectionItem modifies an existing collection item's metadata, summary
// and content (Acidify 2.0 cmd 20012).
func (c *PCClient) EditCollectionItem(ctx context.Context, item web.CollectionItem, content web.CollectionContent, mediaUploads []web.CollectionMediaAttachment) (*web.CollectionEditResult, error) {
	client, err := c.collectionWebClient()
	if err != nil {
		return nil, err
	}
	uin, err := c.collectionUIN()
	if err != nil {
		return nil, err
	}
	return client.EditCollectionItem(ctx, uin, item, content, mediaUploads)
}

// DeleteCollectionItems deletes one or more collection items by cid (Acidify
// 2.0 cmd 20002).
func (c *PCClient) DeleteCollectionItems(ctx context.Context, cids []string) (*web.CollectionDeleteResult, error) {
	if len(cids) == 0 {
		return &web.CollectionDeleteResult{Results: []int32{}}, nil
	}
	client, err := c.collectionWebClient()
	if err != nil {
		return nil, err
	}
	uin, err := c.collectionUIN()
	if err != nil {
		return nil, err
	}
	return client.DeleteCollectionItems(ctx, uin, cids)
}
