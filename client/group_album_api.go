package client

import (
	"context"
	"errors"

	"github.com/wzaidev/gooq/protocol/service"
	qzoneservice "github.com/wzaidev/gooq/protocol/service/qzone"
)

func groupAlbumTrimCursor(cursor *string, requested string) *string {
	if cursor == nil || *cursor == requested {
		return nil
	}
	return cursor
}

// FetchGroupAlbumMainPage fetches the top-level album and media counters for
// groupUin through Acidify 2.0's QunAlbum GetMainPage QWeb service.
func (c *PCClient) FetchGroupAlbumMainPage(ctx context.Context, groupUin int64) (qzoneservice.GroupAlbumMainPage, error) {
	var zero qzoneservice.GroupAlbumMainPage
	if c == nil {
		return zero, errors.New("client: nil PC client")
	}
	return service.Call(ctx, c.Dispatcher, qzoneservice.FetchGroupAlbumMainPage,
		qzoneservice.FetchGroupAlbumMainPageParams{GroupUIN: groupUin})
}

// FetchGroupAlbums fetches a page of albums in groupUin. Pass the previous
// page's nextAttachInfo as attachInfo to load the next page.
func (c *PCClient) FetchGroupAlbums(ctx context.Context, groupUin int64, attachInfo string) (qzoneservice.GroupAlbumPage, error) {
	var zero qzoneservice.GroupAlbumPage
	if c == nil {
		return zero, errors.New("client: nil PC client")
	}
	page, err := service.Call(ctx, c.Dispatcher, qzoneservice.FetchGroupAlbumList,
		qzoneservice.FetchGroupAlbumListParams{GroupUIN: groupUin, AttachInfo: attachInfo})
	if err != nil {
		return zero, err
	}
	page.NextAttachInfo = groupAlbumTrimCursor(page.NextAttachInfo, attachInfo)
	return page, nil
}

// FetchGroupAlbumInfo fetches metadata for a single album. A nil result with a
// nil error means the server returned no albumInfo.
func (c *PCClient) FetchGroupAlbumInfo(ctx context.Context, groupUin int64, albumID string) (*qzoneservice.GroupAlbum, error) {
	if c == nil {
		return nil, errors.New("client: nil PC client")
	}
	return service.Call(ctx, c.Dispatcher, qzoneservice.FetchGroupAlbumInfo,
		qzoneservice.FetchGroupAlbumInfoParams{GroupUIN: groupUin, AlbumID: albumID})
}

// FetchGroupAlbumMediaList fetches a page of photos and videos inside albumID.
// Pass the previous page's nextAttachInfo (or prevAttachInfo) as attachInfo, or
// batchID / lloc to jump to an upload batch or photo.
func (c *PCClient) FetchGroupAlbumMediaList(
	ctx context.Context,
	groupUin int64,
	albumID string,
	attachInfo string,
	batchID int64,
	lloc string,
) (qzoneservice.GroupAlbumMediaPage, error) {
	var zero qzoneservice.GroupAlbumMediaPage
	if c == nil {
		return zero, errors.New("client: nil PC client")
	}
	page, err := service.Call(ctx, c.Dispatcher, qzoneservice.FetchGroupAlbumMediaList,
		qzoneservice.FetchGroupAlbumMediaListParams{
			GroupUIN: groupUin, AlbumID: albumID, BatchID: batchID, Lloc: lloc,
			AttachInfo: attachInfo, DownloadStatus: 0, NeedDownloadedMask: false,
		})
	if err != nil {
		return zero, err
	}
	page.PrevAttachInfo = groupAlbumTrimCursor(page.PrevAttachInfo, attachInfo)
	page.NextAttachInfo = groupAlbumTrimCursor(page.NextAttachInfo, attachInfo)
	return page, nil
}

// FetchAllGroupAlbums fetches a paginated cross-group album overview for the
// current account.
func (c *PCClient) FetchAllGroupAlbums(ctx context.Context, attachInfo string) (qzoneservice.AllGroupAlbumPage, error) {
	var zero qzoneservice.AllGroupAlbumPage
	if c == nil {
		return zero, errors.New("client: nil PC client")
	}
	page, err := service.Call(ctx, c.Dispatcher, qzoneservice.FetchAllGroupAlbumList,
		qzoneservice.FetchAllGroupAlbumListParams{AttachInfo: attachInfo})
	if err != nil {
		return zero, err
	}
	page.NextAttachInfo = groupAlbumTrimCursor(page.NextAttachInfo, attachInfo)
	return page, nil
}

// FetchGroupAlbumRights fetches the current account's permission set in
// groupUin.
func (c *PCClient) FetchGroupAlbumRights(ctx context.Context, groupUin int64) (qzoneservice.GroupAlbumRights, error) {
	var zero qzoneservice.GroupAlbumRights
	if c == nil {
		return zero, errors.New("client: nil PC client")
	}
	return service.Call(ctx, c.Dispatcher, qzoneservice.FetchGroupAlbumRights,
		qzoneservice.FetchGroupAlbumRightsParams{GroupUIN: groupUin})
}
