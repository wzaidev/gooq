package qzone

import (
	"crypto/rand"
	"fmt"
	"math"
	"math/big"
	"sort"
	"strconv"

	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

const (
	qzoneQWebQUA             = "V1_AND_SQ_9.3.85_16920_YYB_D"
	qzoneQWebGroupAlbumAppID = "100"
)

var qzoneQWebGroupAlbumExtInfo = map[string]string{"fc-appid": qzoneQWebGroupAlbumAppID}

type FetchGroupAlbumMainPageParams struct {
	GroupUIN int64
}

type FetchGroupAlbumListParams struct {
	GroupUIN   int64
	AttachInfo string
}

type FetchGroupAlbumInfoParams struct {
	GroupUIN int64
	AlbumID  string
}

type FetchGroupAlbumMediaListParams struct {
	GroupUIN           int64
	AlbumID            string
	BatchID            int64
	Lloc               string
	AttachInfo         string
	DownloadStatus     int32
	NeedDownloadedMask bool
}

type FetchAllGroupAlbumListParams struct {
	AttachInfo string
}

type FetchGroupAlbumRightsParams struct {
	GroupUIN int64
}

func randomQzoneSequence() (int64, error) {
	const upper = int64(math.MaxInt32 - 1) // Kotlin Random.nextLong(1, Int.MAX_VALUE.toLong())
	value, err := rand.Int(rand.Reader, big.NewInt(upper))
	if err != nil {
		return 0, err
	}
	return value.Int64() + 1, nil
}

func randomQzoneTraceID() (string, error) {
	data := make([]byte, 16)
	if _, err := rand.Read(data); err != nil {
		return "", err
	}
	data[6] = (data[6] & 0x0f) | 0x40
	data[8] = (data[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", data[0:4], data[4:6], data[6:8], data[8:10], data[10:16]), nil
}

func buildQzoneQWebRequest(busiBuff []byte, extInfo map[string]string) ([]byte, error) {
	seq, err := randomQzoneSequence()
	if err != nil {
		return nil, fmt.Errorf("qzone: generate QWeb sequence: %w", err)
	}
	traceID, err := randomQzoneTraceID()
	if err != nil {
		return nil, fmt.Errorf("qzone: generate QWeb trace id: %w", err)
	}
	if busiBuff == nil {
		busiBuff = []byte{}
	}
	keys := make([]string, 0, len(extInfo))
	for key := range extInfo {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	entries := make([]wire.Message, 0, len(keys))
	for _, key := range keys {
		entries = append(entries, wire.Message{"key": key, "value": extInfo[key]})
	}
	return wire.Marshal(schemas.QzoneQWebReqSchema, wire.Message{
		"seq": seq, "qua": qzoneQWebQUA, "busiBuff": busiBuff,
		"traceId": traceID, "extInfo": entries,
	})
}

func buildQzoneQWebService[T, R any](
	name, command string,
	extInfo map[string]string,
	buildInner func(T) ([]byte, error),
	parseInner func([]byte) (R, error),
) *service.FuncService[T, R] {
	qwebService := service.NewService(command,
		func(payload T) ([]byte, error) {
			busiBuff, err := buildInner(payload)
			if err != nil {
				return nil, err
			}
			return buildQzoneQWebRequest(busiBuff, extInfo)
		},
		func(payload []byte) (R, error) {
			var zero R
			response, err := wire.Unmarshal(schemas.QzoneQWebRspSchema, payload)
			if err != nil {
				return zero, fmt.Errorf("qzone: %s: decode QWebRsp: %w", name, err)
			}
			retCode := int32(qzoneInt64(response, "retCode"))
			errMsg := string(qzoneBytes(response, "errMsg"))
			if err := service.CheckRetCode(name, retCode, errMsg); err != nil {
				return zero, err
			}
			result, err := parseInner(qzoneBytes(response, "busiBuff"))
			if err != nil {
				return zero, fmt.Errorf("qzone: %s: %w", name, err)
			}
			return result, nil
		},
	)
	// QZone QWeb services use SSO reserved message type 0, unlike normal
	// Acidify services (32).
	qwebService.Meta.SsoReservedMsgType = 0
	return qwebService
}

var FetchGroupAlbumMainPage = buildQzoneQWebService(
	"FetchGroupAlbumMainPage",
	"QunAlbum.trpc.qzone.webapp_qun_media.QunMedia.GetMainPage",
	qzoneQWebGroupAlbumExtInfo,
	func(params FetchGroupAlbumMainPageParams) ([]byte, error) {
		return wire.Marshal(schemas.QzoneQunGetMainPageReqSchema, wire.Message{
			"qunId": strconv.FormatInt(params.GroupUIN, 10),
		})
	},
	func(payload []byte) (GroupAlbumMainPage, error) {
		response, err := wire.Unmarshal(schemas.QzoneQunGetMainPageRspSchema, payload)
		if err != nil {
			return GroupAlbumMainPage{}, fmt.Errorf("decode GetMainPage response: %w", err)
		}
		return GroupAlbumMainPage{
			AlbumCount: qzoneInt32(response, "albumCount"), MediaCount: qzoneInt32(response, "mediaCount"),
		}, nil
	},
)

var FetchGroupAlbumList = buildQzoneQWebService(
	"FetchGroupAlbumList",
	"QunAlbum.trpc.qzone.webapp_qun_media.QunMedia.GetAlbumList",
	qzoneQWebGroupAlbumExtInfo,
	func(params FetchGroupAlbumListParams) ([]byte, error) {
		return wire.Marshal(schemas.QzoneQunGetAlbumListReqSchema, wire.Message{
			"qunId": strconv.FormatInt(params.GroupUIN, 10), "attachInfo": params.AttachInfo,
		})
	},
	func(payload []byte) (GroupAlbumPage, error) {
		response, err := wire.Unmarshal(schemas.QzoneQunGetAlbumListRspSchema, payload)
		if err != nil {
			return GroupAlbumPage{}, fmt.Errorf("decode GetAlbumList response: %w", err)
		}
		rawAlbums := qzoneMessages(response, "albumList")
		albums := make([]GroupAlbum, 0, len(rawAlbums))
		for _, raw := range rawAlbums {
			if album := mapGroupAlbum(raw); album != nil {
				albums = append(albums, *album)
			}
		}
		return GroupAlbumPage{
			Albums:         albums,
			NextAttachInfo: qzoneNonEmptyCursor(qzoneString(response, "attachInfo"), qzoneInt64(response, "hasMore")),
			Rights:         mapGroupAlbumRights(qzoneChild(response, "right")),
		}, nil
	},
)

var FetchGroupAlbumInfo = buildQzoneQWebService(
	"FetchGroupAlbumInfo",
	"QunAlbum.trpc.qzone.webapp_qun_media.QunMedia.GetAlbumInfo",
	qzoneQWebGroupAlbumExtInfo,
	func(params FetchGroupAlbumInfoParams) ([]byte, error) {
		return wire.Marshal(schemas.QzoneQunGetAlbumInfoReqSchema, wire.Message{
			"qunId": strconv.FormatInt(params.GroupUIN, 10), "albumId": params.AlbumID,
		})
	},
	func(payload []byte) (*GroupAlbum, error) {
		response, err := wire.Unmarshal(schemas.QzoneQunGetAlbumInfoRspSchema, payload)
		if err != nil {
			return nil, fmt.Errorf("decode GetAlbumInfo response: %w", err)
		}
		return mapGroupAlbum(qzoneChild(response, "albumInfo")), nil
	},
)

var FetchGroupAlbumMediaList = buildQzoneQWebService(
	"FetchGroupAlbumMediaList",
	"QunAlbum.trpc.qzone.webapp_qun_media.QunMedia.GetMediaList",
	qzoneQWebGroupAlbumExtInfo,
	func(params FetchGroupAlbumMediaListParams) ([]byte, error) {
		return wire.Marshal(schemas.QzoneQunGetMediaListReqSchema, wire.Message{
			"qunId": strconv.FormatInt(params.GroupUIN, 10), "albumId": params.AlbumID,
			"batchId": params.BatchID, "lloc": params.Lloc, "attachInfo": params.AttachInfo,
			"downloadStatus": params.DownloadStatus, "needDownloadedMask": params.NeedDownloadedMask,
		})
	},
	func(payload []byte) (GroupAlbumMediaPage, error) {
		response, err := wire.Unmarshal(schemas.QzoneQunGetMediaListRspSchema, payload)
		if err != nil {
			return GroupAlbumMediaPage{}, fmt.Errorf("decode GetMediaList response: %w", err)
		}
		rawBatches := qzoneMessages(response, "batchList")
		batches := make([]GroupAlbumBatch, 0, len(rawBatches))
		for _, raw := range rawBatches {
			batches = append(batches, mapGroupAlbumBatch(raw))
		}
		rawMedias := qzoneMessages(response, "mediaList")
		medias := make([]GroupAlbumMedia, 0, len(rawMedias))
		for _, raw := range rawMedias {
			medias = append(medias, mapGroupAlbumMedia(raw))
		}
		return GroupAlbumMediaPage{
			Album:          mapGroupAlbum(qzoneChild(response, "album")),
			Batches:        batches,
			Medias:         medias,
			PrevAttachInfo: qzoneNonEmptyCursor(qzoneString(response, "prevAttachInfo"), qzoneInt64(response, "prevHasMore")),
			NextAttachInfo: qzoneNonEmptyCursor(qzoneString(response, "nextAttachInfo"), qzoneInt64(response, "nextHasMore")),
			MediaIndex:     qzoneInt32(response, "mediaIndex"),
			Rights:         mapGroupAlbumRights(qzoneChild(response, "right")),
			TotalCount:     qzoneInt32(response, "totalCount"),
		}, nil
	},
)

var FetchAllGroupAlbumList = buildQzoneQWebService(
	"FetchAllGroupAlbumList",
	"QunAlbum.trpc.qzone.webapp_qun_media.QunMedia.GetAllAlbumList",
	qzoneQWebGroupAlbumExtInfo,
	func(params FetchAllGroupAlbumListParams) ([]byte, error) {
		return wire.Marshal(schemas.QzoneQunGetAllAlbumListReqSchema, wire.Message{"attachInfo": params.AttachInfo})
	},
	func(payload []byte) (AllGroupAlbumPage, error) {
		response, err := wire.Unmarshal(schemas.QzoneQunGetAllAlbumListRspSchema, payload)
		if err != nil {
			return AllGroupAlbumPage{}, fmt.Errorf("decode GetAllAlbumList response: %w", err)
		}
		rawGroups := qzoneMessages(response, "qunList")
		groups := make([]GroupAlbumSummary, 0, len(rawGroups))
		for _, raw := range rawGroups {
			groups = append(groups, mapGroupAlbumSummary(raw))
		}
		return AllGroupAlbumPage{
			Groups:         groups,
			NextAttachInfo: qzoneNonEmptyCursor(qzoneString(response, "attachInfo"), qzoneInt64(response, "hasMore")),
		}, nil
	},
)

var FetchGroupAlbumRights = buildQzoneQWebService(
	"FetchGroupAlbumRights",
	"QunAlbum.trpc.qzone.webapp_qun_feeds.FeedsReader.GetQunRight",
	qzoneQWebGroupAlbumExtInfo,
	func(params FetchGroupAlbumRightsParams) ([]byte, error) {
		return wire.Marshal(schemas.QzoneQunGetRightReqSchema, wire.Message{
			"qunId": strconv.FormatInt(params.GroupUIN, 10),
		})
	},
	func(payload []byte) (GroupAlbumRights, error) {
		response, err := wire.Unmarshal(schemas.QzoneQunGetRightRspSchema, payload)
		if err != nil {
			return GroupAlbumRights{}, fmt.Errorf("decode GetQunRight response: %w", err)
		}
		rights := mapGroupAlbumRights(qzoneChild(response, "right"))
		if rights == nil {
			return GroupAlbumRights{Rights: []GroupAlbumRight{}, NormalUpload: false}, nil
		}
		return *rights, nil
	},
)
