package qzone

import (
	"strconv"
	"strings"

	"github.com/wzaidev/gooq/wire"
)

func qzoneInt32(message wire.Message, key string) int32 {
	number, _, ok := wire.Numeric(message[key])
	if !ok {
		return 0
	}
	return int32(number)
}

func qzoneInt64(message wire.Message, key string) int64 {
	number, _, ok := wire.Numeric(message[key])
	if !ok {
		return 0
	}
	return int64(number)
}

func qzoneString(message wire.Message, key string) string {
	value, _ := message[key].(string)
	return value
}

func qzoneBytes(message wire.Message, key string) []byte {
	value, _ := message[key].([]byte)
	out := make([]byte, len(value))
	copy(out, value)
	return out
}

func qzoneChild(message wire.Message, key string) wire.Message {
	value, _ := message[key].(wire.Message)
	return value
}

func qzoneMessages(message wire.Message, key string) []wire.Message {
	value, _ := message[key].([]wire.Message)
	return value
}

func qzoneInt32s(message wire.Message, key string) []int32 {
	out := make([]int32, 0)
	switch values := message[key].(type) {
	case []int32:
		out = append(out, values...)
	case []any:
		for _, value := range values {
			if number, _, ok := wire.Numeric(value); ok {
				out = append(out, int32(number))
			}
		}
	}
	return out
}

func parseQzoneDecimal(value string) (int64, bool) {
	if value == "" {
		return 0, false
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, false
	}
	return parsed, true
}

func mapGroupAlbumRights(raw wire.Message) *GroupAlbumRights {
	if raw == nil {
		return nil
	}
	rawRights := qzoneInt32s(raw, "rights")
	rights := make([]GroupAlbumRight, 0, len(rawRights))
	for _, value := range rawRights {
		rights = append(rights, GroupAlbumRightFromRawValue(value))
	}
	return &GroupAlbumRights{Rights: rights, NormalUpload: qzoneInt64(raw, "normalUpload") != 0}
}

func mapGroupAlbumUser(raw wire.Message) *GroupAlbumUser {
	if raw == nil {
		return nil
	}
	uin, ok := parseQzoneDecimal(qzoneString(raw, "uin"))
	if !ok {
		uin, _ = parseQzoneDecimal(qzoneString(raw, "dittoUin"))
	}
	return &GroupAlbumUser{
		UIN: uin, UID: qzoneString(raw, "uid"),
		Nickname: qzoneString(raw, "nick"), Portrait: qzoneString(raw, "portrait"),
	}
}

func mapGroupAlbumLbs(raw wire.Message) *GroupAlbumLbs {
	if raw == nil {
		return nil
	}
	lbs := &GroupAlbumLbs{Location: qzoneString(raw, "location"), Address: qzoneString(raw, "address")}
	if gps := qzoneChild(raw, "gps"); gps != nil {
		lbs.Latitude = qzoneInt64(gps, "lat")
		lbs.Longitude = qzoneInt64(gps, "lon")
	}
	return lbs
}

func mapGroupAlbumLike(raw wire.Message) *GroupAlbumLikeInfo {
	if raw == nil {
		return nil
	}
	return &GroupAlbumLikeInfo{
		Key: qzoneString(raw, "key"), Count: qzoneInt32(raw, "count"),
		Liked: qzoneInt64(raw, "liked") != 0,
	}
}

func mapGroupAlbumSpecURL(raw wire.Message) *GroupAlbumPicUrl {
	pic := qzoneChild(raw, "url")
	if pic == nil {
		return nil
	}
	url := qzoneString(pic, "url")
	if strings.TrimSpace(url) == "" {
		return nil
	}
	return &GroupAlbumPicUrl{
		Spec: GroupAlbumPhotoSpecFromRawValue(qzoneInt32(raw, "spec")),
		URL:  url, Width: qzoneInt32(pic, "width"), Height: qzoneInt32(pic, "height"),
	}
}

func mapGroupAlbumDefaultURL(raw wire.Message) *GroupAlbumPicUrl {
	if raw == nil {
		return nil
	}
	url := qzoneString(raw, "url")
	if strings.TrimSpace(url) == "" {
		return nil
	}
	return &GroupAlbumPicUrl{
		Spec: GroupAlbumPhotoSpecCurrent, URL: url,
		Width: qzoneInt32(raw, "width"), Height: qzoneInt32(raw, "height"),
	}
}

func mapGroupAlbumSpecURLs(raw wire.Message, key string) []GroupAlbumPicUrl {
	rawURLs := qzoneMessages(raw, key)
	urls := make([]GroupAlbumPicUrl, 0, len(rawURLs))
	for _, entry := range rawURLs {
		if mapped := mapGroupAlbumSpecURL(entry); mapped != nil {
			urls = append(urls, *mapped)
		}
	}
	return urls
}

func mapGroupAlbumImage(raw wire.Message) *GroupAlbumImage {
	if raw == nil {
		return nil
	}
	image := &GroupAlbumImage{
		Name: qzoneString(raw, "name"), Sloc: qzoneString(raw, "sloc"), Lloc: qzoneString(raw, "lloc"),
		URLs:       mapGroupAlbumSpecURLs(raw, "photoUrl"),
		DefaultURL: mapGroupAlbumDefaultURL(qzoneChild(raw, "defaultUrl")),
		IsGif:      qzoneInt64(raw, "isGif") != 0, HasRaw: qzoneInt64(raw, "hasRaw") != 0,
	}
	return image
}

func mapGroupAlbumVideo(raw wire.Message) *GroupAlbumVideo {
	if raw == nil {
		return nil
	}
	return &GroupAlbumVideo{
		ID: qzoneString(raw, "id"), URL: qzoneString(raw, "url"),
		Cover: mapGroupAlbumImage(qzoneChild(raw, "cover")),
		Width: qzoneInt32(raw, "width"), Height: qzoneInt32(raw, "height"),
		Duration: qzoneInt64(raw, "videoTime"), URLs: mapGroupAlbumSpecURLs(raw, "videoUrl"),
	}
}

func mapGroupAlbumMedia(raw wire.Message) GroupAlbumMedia {
	media := GroupAlbumMedia{
		Type:  GroupAlbumMediaTypeFromRawValue(qzoneInt32(raw, "type")),
		Image: mapGroupAlbumImage(qzoneChild(raw, "image")), Video: mapGroupAlbumVideo(qzoneChild(raw, "video")),
		Desc: qzoneString(raw, "desc"), Lbs: mapGroupAlbumLbs(qzoneChild(raw, "lbs")),
		Uploader: qzoneString(raw, "uploader"), UploadUser: mapGroupAlbumUser(qzoneChild(raw, "uploadUser")),
		BatchID: qzoneInt64(raw, "batchId"), UploadTime: qzoneInt64(raw, "uploadTime"),
		UploadOrder: qzoneInt32(raw, "uploadOrder"), ShootTime: qzoneInt64(raw, "shootTime"),
		Like:        mapGroupAlbumLike(qzoneChild(raw, "like")),
		IsLivePhoto: qzoneInt64(raw, "isLivePhoto") != 0,
		ClientKey:   qzoneString(raw, "clientKey"), FileSize: qzoneInt64(raw, "fileSize"),
	}
	if comment := qzoneChild(raw, "comment"); comment != nil {
		media.CommentCount = qzoneInt32(comment, "count")
	}
	return media
}

func mapGroupAlbumMedias(raw wire.Message, key string) []GroupAlbumMedia {
	rawMedias := qzoneMessages(raw, key)
	medias := make([]GroupAlbumMedia, 0, len(rawMedias))
	for _, entry := range rawMedias {
		medias = append(medias, mapGroupAlbumMedia(entry))
	}
	return medias
}

func mapGroupAlbum(raw wire.Message) *GroupAlbum {
	if raw == nil {
		return nil
	}
	album := &GroupAlbum{
		AlbumID: qzoneString(raw, "albumId"), Owner: qzoneString(raw, "owner"),
		Name: qzoneString(raw, "name"), Desc: qzoneString(raw, "desc"),
		CreateTime: qzoneInt64(raw, "createTime"), ModifyTime: qzoneInt64(raw, "modifyTime"),
		LastUploadTime: qzoneInt64(raw, "lastUploadTime"), UploadNumber: qzoneInt64(raw, "uploadNumber"),
		Creator: mapGroupAlbumUser(qzoneChild(raw, "creator")), TopFlag: qzoneInt64(raw, "topFlag"),
		AllowShare: qzoneInt64(raw, "allowShare") != 0, SortType: qzoneInt32(raw, "sortType"),
	}
	if cover := qzoneChild(raw, "cover"); cover != nil {
		mapped := mapGroupAlbumMedia(cover)
		album.Cover = &mapped
	}
	return album
}

func mapGroupAlbumBatch(raw wire.Message) GroupAlbumBatch {
	return GroupAlbumBatch{
		BatchID: qzoneInt64(raw, "batchId"), Desc: qzoneString(raw, "desc"),
		ShowTime: qzoneString(raw, "showTime"), User: mapGroupAlbumUser(qzoneChild(raw, "user")),
		Lbs: mapGroupAlbumLbs(qzoneChild(raw, "lbs")), Medias: mapGroupAlbumMedias(raw, "medias"),
		OriginUploadNumber: qzoneInt64(raw, "originUploadNumber"), UploadNumber: qzoneInt64(raw, "uploadNumber"),
		SubTitle: qzoneString(raw, "subTitle"), DayTime: qzoneInt64(raw, "dayTime"),
	}
}

func mapGroupAlbumSummary(raw wire.Message) GroupAlbumSummary {
	groupUIN, _ := parseQzoneDecimal(qzoneString(raw, "qunId"))
	latestPromptUIN, _ := parseQzoneDecimal(qzoneString(raw, "latestPromptUin"))
	return GroupAlbumSummary{
		GroupUIN: groupUIN, GroupName: qzoneString(raw, "qunName"),
		GroupIconURL: qzoneString(raw, "qunIconUrl"), AlbumCount: qzoneInt32(raw, "albumNum"),
		MediaCount: qzoneInt32(raw, "mediaNum"), LatestPromptText: qzoneString(raw, "latestPromptText"),
		LatestPromptUIN: latestPromptUIN, RecentMedias: mapGroupAlbumMedias(raw, "mediaList"),
		UnreadCount: qzoneInt32(raw, "unreadNum"), IsTopped: qzoneInt64(raw, "isTopped") != 0,
	}
}

func qzoneNonEmptyCursor(attachInfo string, hasMore int64) *string {
	if hasMore == 0 || attachInfo == "" {
		return nil
	}
	value := attachInfo
	return &value
}
