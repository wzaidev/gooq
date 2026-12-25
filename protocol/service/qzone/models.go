// Package qzone implements Acidify 2.0's typed QZone QWeb services, including
// the read-only Group Album ("QunAlbum.trpc.qzone.*") API.
package qzone

// GroupAlbumMediaType is the media kind in a group album (StMedia.type).
type GroupAlbumMediaType int32

const (
	GroupAlbumMediaTypeImage   GroupAlbumMediaType = 0
	GroupAlbumMediaTypeVideo   GroupAlbumMediaType = 1
	GroupAlbumMediaTypeUnknown GroupAlbumMediaType = -1
)

func GroupAlbumMediaTypeFromRawValue(value int32) GroupAlbumMediaType {
	switch value {
	case 0:
		return GroupAlbumMediaTypeImage
	case 1:
		return GroupAlbumMediaTypeVideo
	default:
		return GroupAlbumMediaTypeUnknown
	}
}

// GroupAlbumPhotoSpec is an image/video URL resolution spec (PhotoSpec).
type GroupAlbumPhotoSpec int32

const (
	GroupAlbumPhotoSpecOrigin   GroupAlbumPhotoSpec = 0
	GroupAlbumPhotoSpecBig      GroupAlbumPhotoSpec = 1
	GroupAlbumPhotoSpecMedium   GroupAlbumPhotoSpec = 2
	GroupAlbumPhotoSpecSmall    GroupAlbumPhotoSpec = 3
	GroupAlbumPhotoSpecThumb    GroupAlbumPhotoSpec = 4
	GroupAlbumPhotoSpecCurrent  GroupAlbumPhotoSpec = 5
	GroupAlbumPhotoSpecDownload GroupAlbumPhotoSpec = 6
	GroupAlbumPhotoSpecUnknown  GroupAlbumPhotoSpec = -1
)

func GroupAlbumPhotoSpecFromRawValue(value int32) GroupAlbumPhotoSpec {
	switch value {
	case 0:
		return GroupAlbumPhotoSpecOrigin
	case 1:
		return GroupAlbumPhotoSpecBig
	case 2:
		return GroupAlbumPhotoSpecMedium
	case 3:
		return GroupAlbumPhotoSpecSmall
	case 4:
		return GroupAlbumPhotoSpecThumb
	case 5:
		return GroupAlbumPhotoSpecCurrent
	case 6:
		return GroupAlbumPhotoSpecDownload
	default:
		return GroupAlbumPhotoSpecUnknown
	}
}

// GroupAlbumRight is a permission flag for group album operations.
type GroupAlbumRight int32

const (
	GroupAlbumRightNone        GroupAlbumRight = 0
	GroupAlbumRightAddAlbum    GroupAlbumRight = 1
	GroupAlbumRightModifyAlbum GroupAlbumRight = 2
	GroupAlbumRightUploadMedia GroupAlbumRight = 3
	GroupAlbumRightDeleteMedia GroupAlbumRight = 4
	GroupAlbumRightTopAlbum    GroupAlbumRight = 5
	GroupAlbumRightDeleteAlbum GroupAlbumRight = 6
	GroupAlbumRightUnknown     GroupAlbumRight = -1
)

func GroupAlbumRightFromRawValue(value int32) GroupAlbumRight {
	switch value {
	case 0:
		return GroupAlbumRightNone
	case 1:
		return GroupAlbumRightAddAlbum
	case 2:
		return GroupAlbumRightModifyAlbum
	case 3:
		return GroupAlbumRightUploadMedia
	case 4:
		return GroupAlbumRightDeleteMedia
	case 5:
		return GroupAlbumRightTopAlbum
	case 6:
		return GroupAlbumRightDeleteAlbum
	default:
		return GroupAlbumRightUnknown
	}
}

// GroupAlbumRights is the current user's permission set in a group album.
type GroupAlbumRights struct {
	Rights       []GroupAlbumRight `json:"rights"`
	NormalUpload bool              `json:"normalUpload"`
}

// GroupAlbumUser is a user identity attached to an album, batch, or media item.
type GroupAlbumUser struct {
	UIN      int64  `json:"uin"`
	UID      string `json:"uid"`
	Nickname string `json:"nickname"`
	Portrait string `json:"portrait"`
}

// GroupAlbumPicUrl is a sized media URL tagged with its resolution spec.
type GroupAlbumPicUrl struct {
	Spec   GroupAlbumPhotoSpec `json:"spec"`
	URL    string              `json:"url"`
	Width  int32               `json:"width"`
	Height int32               `json:"height"`
}

// GroupAlbumLbs is location metadata attached to a batch or media item.
type GroupAlbumLbs struct {
	Location  string `json:"location"`
	Address   string `json:"address"`
	Latitude  int64  `json:"latitude"`
	Longitude int64  `json:"longitude"`
}

// GroupAlbumLikeInfo is the like summary attached to a media item.
type GroupAlbumLikeInfo struct {
	Key   string `json:"key"`
	Count int32  `json:"count"`
	Liked bool   `json:"liked"`
}

// GroupAlbumImage is the image payload of a media item.
type GroupAlbumImage struct {
	Name       string             `json:"name"`
	Sloc       string             `json:"sloc"`
	Lloc       string             `json:"lloc"`
	URLs       []GroupAlbumPicUrl `json:"urls"`
	DefaultURL *GroupAlbumPicUrl  `json:"defaultUrl"`
	IsGif      bool               `json:"isGif"`
	HasRaw     bool               `json:"hasRaw"`
}

// GroupAlbumVideo is the video payload of a media item.
type GroupAlbumVideo struct {
	ID       string             `json:"id"`
	URL      string             `json:"url"`
	Cover    *GroupAlbumImage   `json:"cover"`
	Width    int32              `json:"width"`
	Height   int32              `json:"height"`
	Duration int64              `json:"duration"`
	URLs     []GroupAlbumPicUrl `json:"urls"`
}

// GroupAlbumMedia is one photo or video item in a group album.
type GroupAlbumMedia struct {
	Type         GroupAlbumMediaType `json:"type"`
	Image        *GroupAlbumImage    `json:"image"`
	Video        *GroupAlbumVideo    `json:"video"`
	Desc         string              `json:"desc"`
	Lbs          *GroupAlbumLbs      `json:"lbs"`
	Uploader     string              `json:"uploader"`
	UploadUser   *GroupAlbumUser     `json:"uploadUser"`
	BatchID      int64               `json:"batchId"`
	UploadTime   int64               `json:"uploadTime"`
	UploadOrder  int32               `json:"uploadOrder"`
	ShootTime    int64               `json:"shootTime"`
	Like         *GroupAlbumLikeInfo `json:"like"`
	CommentCount int32               `json:"commentCount"`
	IsLivePhoto  bool                `json:"isLivePhoto"`
	ClientKey    string              `json:"clientKey"`
	FileSize     int64               `json:"fileSize"`
}

// GroupAlbum is metadata of a group album.
type GroupAlbum struct {
	AlbumID        string           `json:"albumId"`
	Owner          string           `json:"owner"`
	Name           string           `json:"name"`
	Desc           string           `json:"desc"`
	CreateTime     int64            `json:"createTime"`
	ModifyTime     int64            `json:"modifyTime"`
	LastUploadTime int64            `json:"lastUploadTime"`
	UploadNumber   int64            `json:"uploadNumber"`
	Cover          *GroupAlbumMedia `json:"cover"`
	Creator        *GroupAlbumUser  `json:"creator"`
	TopFlag        int64            `json:"topFlag"`
	AllowShare     bool             `json:"allowShare"`
	SortType       int32            `json:"sortType"`
}

// GroupAlbumMainPage contains top-level counters from GetMainPage.
type GroupAlbumMainPage struct {
	AlbumCount int32 `json:"albumCount"`
	MediaCount int32 `json:"mediaCount"`
}

// GroupAlbumPage is a paginated album list for one group.
type GroupAlbumPage struct {
	Albums         []GroupAlbum      `json:"albums"`
	NextAttachInfo *string           `json:"nextAttachInfo"`
	Rights         *GroupAlbumRights `json:"rights"`
}

// GroupAlbumBatch groups media items uploaded in one upload batch.
type GroupAlbumBatch struct {
	BatchID            int64             `json:"batchId"`
	Desc               string            `json:"desc"`
	ShowTime           string            `json:"showTime"`
	User               *GroupAlbumUser   `json:"user"`
	Lbs                *GroupAlbumLbs    `json:"lbs"`
	Medias             []GroupAlbumMedia `json:"medias"`
	OriginUploadNumber int64             `json:"originUploadNumber"`
	UploadNumber       int64             `json:"uploadNumber"`
	SubTitle           string            `json:"subTitle"`
	DayTime            int64             `json:"dayTime"`
}

// GroupAlbumMediaPage is a paginated media response with bidirectional cursors.
type GroupAlbumMediaPage struct {
	Album          *GroupAlbum       `json:"album"`
	Batches        []GroupAlbumBatch `json:"batches"`
	Medias         []GroupAlbumMedia `json:"medias"`
	PrevAttachInfo *string           `json:"prevAttachInfo"`
	NextAttachInfo *string           `json:"nextAttachInfo"`
	MediaIndex     int32             `json:"mediaIndex"`
	Rights         *GroupAlbumRights `json:"rights"`
	TotalCount     int32             `json:"totalCount"`
}

// GroupAlbumSummary is one group's entry in the cross-group album overview.
type GroupAlbumSummary struct {
	GroupUIN         int64             `json:"groupUin"`
	GroupName        string            `json:"groupName"`
	GroupIconURL     string            `json:"groupIconUrl"`
	AlbumCount       int32             `json:"albumCount"`
	MediaCount       int32             `json:"mediaCount"`
	LatestPromptText string            `json:"latestPromptText"`
	LatestPromptUIN  int64             `json:"latestPromptUin"`
	RecentMedias     []GroupAlbumMedia `json:"recentMedias"`
	UnreadCount      int32             `json:"unreadCount"`
	IsTopped         bool              `json:"isTopped"`
}

// AllGroupAlbumPage is a paginated cross-group album overview list.
type AllGroupAlbumPage struct {
	Groups         []GroupAlbumSummary `json:"groups"`
	NextAttachInfo *string             `json:"nextAttachInfo"`
}
