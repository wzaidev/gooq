package web

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/wzaidev/gooq/message"
	schemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

// Weiyun Collector command numbers (Acidify 2.0 WeiyunCollectorCmd).
const (
	collectionCmdGetCollectionList      int32 = 20000
	collectionCmdGetCollectionContent   int32 = 20001
	collectionCmdDelCollection          int32 = 20002
	collectionCmdAddLinkCollection      int32 = 20004
	collectionCmdAddAudioCollection     int32 = 20006
	collectionCmdAddFileCollection      int32 = 20007
	collectionCmdAddLocationCollection  int32 = 20008
	collectionCmdAddRichMediaCollection int32 = 20009
	collectionCmdFastUploadResource     int32 = 20010
	collectionCmdModCollection          int32 = 20012
	collectionCmdGetCollectionFullInfo  int32 = 20013
	collectionCmdApplyDownloadFile      int32 = 20014
	collectionCmdGetUserInfo            int32 = 20020
	collectionCmdGetCustomGroup         int32 = 20021
	collectionCmdGetCollectionGroupList int32 = 20026
	collectionCmdAddVideoCollection     int32 = 20028
)

// Weiyun Collector transport constants (Acidify 2.0 WeiyunCollectorTransport).
const (
	collectionHeaderSize     = 16
	collectionTicketType     = int32(27)
	collectionAppID          = int32(1600001602)
	collectionVersionNumber  = int32(1552)
	collectionNetType        = int32(4)
	collectionLoginType      = int32(27)
	collectionMajorVersion   = int32(8)
	collectionMinorVersion   = int32(9)
	collectionPageSize       = 50
	collectionResponseMax    = int64(64 * 1024 * 1024)
	collectionRequestTimeout = 60 * time.Second
)

var collectionMagic = []byte{0x20, 0x13, 0x03, 0x29}
var collectionVersion = []byte{0x00, 0x01}
var collectionUINPattern = regexp.MustCompile(`^[1-9]\d*$`)

// ErrCollectionMediaUploadUnsupported mirrors Acidify 2.0's reserved media
// upload entry point: local collection media upload is not implemented yet.
var ErrCollectionMediaUploadUnsupported = errors.New("Uploading collection media files is not supported yet")

// CollectionServiceError is a Weiyun Collector service or framing failure.
type CollectionServiceError struct {
	Command int32
	RetCode int32
	Message string
}

func (e *CollectionServiceError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Message == "" {
		return fmt.Sprintf("weiyun.collector.%d: service error %d", e.Command, e.RetCode)
	}
	return fmt.Sprintf("weiyun.collector.%d: service error %d: %s", e.Command, e.RetCode, e.Message)
}

// CollectionType is a QQ collection item type.
type CollectionType int32

const (
	CollectionTypeUnknown   CollectionType = 0
	CollectionTypeText      CollectionType = 1
	CollectionTypeLink      CollectionType = 2
	CollectionTypeGallery   CollectionType = 3
	CollectionTypeAudio     CollectionType = 4
	CollectionTypeVideo     CollectionType = 5
	CollectionTypeFile      CollectionType = 6
	CollectionTypeLocation  CollectionType = 7
	CollectionTypeRichMedia CollectionType = 8
)

// CollectionTypeFromRawValue maps unknown values to CollectionTypeUnknown.
func CollectionTypeFromRawValue(value int32) CollectionType {
	switch CollectionType(value) {
	case CollectionTypeText, CollectionTypeLink, CollectionTypeGallery, CollectionTypeAudio,
		CollectionTypeVideo, CollectionTypeFile, CollectionTypeLocation, CollectionTypeRichMedia:
		return CollectionType(value)
	default:
		return CollectionTypeUnknown
	}
}

// CollectionOrderType is the ordering direction for GetCollectionList (cmd 20000).
type CollectionOrderType int32

const (
	// CollectionOrderTypeAscending pulls newer items from a known timestamp.
	CollectionOrderTypeAscending CollectionOrderType = 0
	// CollectionOrderTypeDescending pulls from newest to oldest; use -1 as the
	// first startTime.
	CollectionOrderTypeDescending CollectionOrderType = 2
)

// CollectionAuthor identifies the author/source of a collection item.
type CollectionAuthor struct {
	Type      int32  `json:"type"`
	NumID     int64  `json:"numId"`
	StrID     string `json:"strId"`
	GroupID   int64  `json:"groupId"`
	GroupName string `json:"groupName"`
	UID       string `json:"uid"`
}

// CollectionPicInfo describes an image attachment stored in a collection item.
type CollectionPicInfo struct {
	URI    string            `json:"uri"`
	MD5    string            `json:"md5"`
	SHA1   string            `json:"sha1"`
	Name   string            `json:"name"`
	Note   string            `json:"note"`
	Width  int32             `json:"width"`
	Height int32             `json:"height"`
	Size   int32             `json:"size"`
	Type   int32             `json:"type"`
	Owner  *CollectionAuthor `json:"owner"`
	PicID  string            `json:"picId"`
}

// CollectionFileInfo describes a file attachment or stored video/file payload.
type CollectionFileInfo struct {
	Src      int32  `json:"src"`
	UID      int64  `json:"uid"`
	BID      int32  `json:"bid"`
	FID      string `json:"fid"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	MD5      string `json:"md5"`
	SHA1     string `json:"sha1"`
	Category int32  `json:"category"`
	NtUID    string `json:"ntUid"`
}

type CollectionTextSummary struct {
	Brief    string `json:"brief"`
	HasEmoji bool   `json:"hasEmoji"`
}

type CollectionLinkSummary struct {
	URL         string              `json:"url"`
	Title       string              `json:"title"`
	Publisher   string              `json:"publisher"`
	Brief       string              `json:"brief"`
	PicList     []CollectionPicInfo `json:"picList"`
	Type        int32               `json:"type"`
	ResourceURL string              `json:"resourceUrl"`
}

type CollectionGallerySummary struct {
	PicList []CollectionPicInfo `json:"picList"`
	Notes   string              `json:"notes"`
}

type CollectionAudioSummary struct {
	Duration int32  `json:"duration"`
	Stt      string `json:"stt"`
	Note     string `json:"note"`
}

type CollectionVideoSummary struct {
	Title          string              `json:"title"`
	Duration       int32               `json:"duration"`
	Format         int32               `json:"format"`
	Category       int32               `json:"category"`
	PreviewType    int32               `json:"previewType"`
	PreviewPicInfo *CollectionPicInfo  `json:"previewPicInfo"`
	StoreType      int32               `json:"storeType"`
	StoreFileInfo  *CollectionFileInfo `json:"storeFileInfo"`
}

type CollectionFileSummary struct {
	FileInfo    *CollectionFileInfo `json:"fileInfo"`
	SrcFileInfo *CollectionFileInfo `json:"srcFileInfo"`
}

type CollectionLocationSummary struct {
	Name      string  `json:"name"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Altitude  float64 `json:"altitude"`
	Address   string  `json:"address"`
	Note      string  `json:"note"`
}

type CollectionRichMediaSummary struct {
	Title            string              `json:"title"`
	SubTitle         string              `json:"subTitle"`
	Brief            string              `json:"brief"`
	PicList          []CollectionPicInfo `json:"picList"`
	ContentType      int32               `json:"contentType"`
	OriginalURI      string              `json:"originalUri"`
	Publisher        string              `json:"publisher"`
	RichMediaVersion int32               `json:"richMediaVersion"`
}

type CollectionSummary struct {
	Text      *CollectionTextSummary      `json:"text"`
	Link      *CollectionLinkSummary      `json:"link"`
	Gallery   *CollectionGallerySummary   `json:"gallery"`
	Audio     *CollectionAudioSummary     `json:"audio"`
	Video     *CollectionVideoSummary     `json:"video"`
	File      *CollectionFileSummary      `json:"file"`
	Location  *CollectionLocationSummary  `json:"location"`
	RichMedia *CollectionRichMediaSummary `json:"richMedia"`
}

// CollectionItem is normalized Weiyun collection metadata.
type CollectionItem struct {
	CID           string             `json:"cid"`
	Type          CollectionType     `json:"type"`
	RawType       int32              `json:"rawType"`
	Status        int32              `json:"status"`
	Author        CollectionAuthor   `json:"author"`
	BID           int32              `json:"bid"`
	Category      int32              `json:"category"`
	CreateTime    int64              `json:"createTime"`
	CollectTime   int64              `json:"collectTime"`
	ModifyTime    int64              `json:"modifyTime"`
	Sequence      int64              `json:"sequence"`
	BizKey        string             `json:"bizKey"`
	BizDataList   []string           `json:"bizDataList"`
	Summary       *CollectionSummary `json:"summary"`
	ShareURL      string             `json:"shareUrl"`
	CustomGroupID int32              `json:"customGroupId"`
	SecurityBeat  bool               `json:"securityBeat"`
	QzoneUGCKey   string             `json:"qzoneUgcKey"`
}

// CollectionPage is one page returned by GetCollectionList.
type CollectionPage struct {
	Items         []CollectionItem `json:"items"`
	TotalCount    int32            `json:"totalCount"`
	HasMore       bool             `json:"hasMore"`
	NextStartTime *int64           `json:"nextStartTime"`
}

type CollectionTextContent struct {
	Data     string `json:"data"`
	HasEmoji bool   `json:"hasEmoji"`
}

type CollectionAudioContent struct {
	Data []byte `json:"data"`
}

type CollectionRichMediaStyle struct {
	Style1 string `json:"style1"`
	Style2 string `json:"style2"`
	Style3 string `json:"style3"`
	Style4 string `json:"style4"`
}

type CollectionParagraph struct {
	Text  string                    `json:"text"`
	Style *CollectionRichMediaStyle `json:"style"`
}

type CollectionAnchor struct {
	Text string `json:"text"`
	URL  string `json:"url"`
}

type CollectionRichMediaItem struct {
	Type      int32                `json:"type"`
	Paragraph *CollectionParagraph `json:"paragraph"`
	Anchor    *CollectionAnchor    `json:"anchor"`
	PicInfo   *CollectionPicInfo   `json:"picInfo"`
}

type CollectionRichMediaSection struct {
	Items []CollectionRichMediaItem `json:"items"`
}

type CollectionRichMediaContent struct {
	Sections    []CollectionRichMediaSection `json:"sections"`
	RawData     string                       `json:"rawData"`
	BizDataList []string                     `json:"bizDataList"`
	PicList     []CollectionPicInfo          `json:"picList"`
	FileList    []CollectionFileInfo         `json:"fileList"`
}

// CollectionContent is the full content for a text, audio, or rich-media item.
type CollectionContent struct {
	Text      *CollectionTextContent      `json:"text"`
	Audio     *CollectionAudioContent     `json:"audio"`
	RichMedia *CollectionRichMediaContent `json:"richMedia"`
}

// CollectionFullItem combines metadata and content for one cid.
type CollectionFullItem struct {
	Item    *CollectionItem    `json:"item"`
	Content *CollectionContent `json:"content"`
}

type CollectionCustomGroup struct {
	GroupID    int32  `json:"groupId"`
	Name       string `json:"name"`
	CreateTime int64  `json:"createTime"`
	ModifyTime int64  `json:"modifyTime"`
	TotalCount int32  `json:"totalCount"`
}

type CollectionCustomGroupList struct {
	Groups            []CollectionCustomGroup `json:"groups"`
	ModifyGroupTime   int64                   `json:"modifyGroupTime"`
	ModifyGroupIDTime int64                   `json:"modifyGroupIdTime"`
}

type CollectionGroupMapping struct {
	CID        string `json:"cid"`
	GroupID    int32  `json:"groupId"`
	ModifyTime int64  `json:"modifyTime"`
}

type CollectionGroupMappingPage struct {
	Items    []CollectionGroupMapping `json:"items"`
	NextTime int32                    `json:"nextTime"`
	HasMore  bool                     `json:"hasMore"`
}

type CollectionUserInfo struct {
	TotalSpace int64 `json:"totalSpace"`
	UsedSpace  int64 `json:"usedSpace"`
}

type CollectionFileDownloadInfo struct {
	URL          string `json:"url"`
	Cookie       string `json:"cookie"`
	CookieName   string `json:"cookieName"`
	CookieValue  string `json:"cookieValue"`
	DownloadHost string `json:"downloadHost"`
	DownloadPort int32  `json:"downloadPort"`
	IsHTTPS      bool   `json:"isHttps"`
}

// CollectionMediaKind is a reserved media attachment kind for future Weiyun
// collection upload support (cmd 20010 + chunked upload pipeline).
type CollectionMediaKind int32

const (
	CollectionMediaKindImage CollectionMediaKind = iota
	CollectionMediaKindFile
	CollectionMediaKindVideo
	CollectionMediaKindAudio
)

// CollectionMediaAttachment is a reserved local media upload descriptor.
// Passing any media upload to create/edit currently returns
// ErrCollectionMediaUploadUnsupported.
type CollectionMediaAttachment struct {
	Kind     CollectionMediaKind `json:"kind"`
	Source   message.MediaSource `json:"-"`
	FileName string              `json:"fileName"`
}

type CollectionCreateResult struct {
	CID        string `json:"cid"`
	ModifyTime int64  `json:"modifyTime"`
	ShareURL   string `json:"shareUrl"`
}

type CollectionEditResult struct {
	ModifyTime int64 `json:"modifyTime"`
}

type CollectionDeleteResult struct {
	Results []int32 `json:"results"`
}

// CollectionFetchOptions controls GetCollectionList. A nil OrderType defaults
// to descending (newest first); Count zero defaults to 50. A nil StartTime is
// -1 for descending and 0 for ascending; a nil ReqSource is 1 for descending
// and 0 for ascending.
type CollectionFetchOptions struct {
	StartTime *int64
	Count     int
	OrderType *CollectionOrderType
	Type      int32
	Category  int32
	ReqSource *int32
}

// CollectionTextCreateOptions controls CreateCollectionTextItem.
type CollectionTextCreateOptions struct {
	Title         string
	CustomGroupID int32
	NeedShareURL  bool
	MediaUploads  []CollectionMediaAttachment
}

func parseCollectionUIN(uin string) (uint64, error) {
	if !collectionUINPattern.MatchString(uin) {
		return 0, errors.New("collection uin must be a positive uint64")
	}
	value, err := strconv.ParseUint(uin, 10, 64)
	if err != nil {
		return 0, errors.New("collection uin must be a positive uint64")
	}
	return value, nil
}

func encodeCollectionEnvelope(head, body []byte) ([]byte, error) {
	total := collectionHeaderSize + len(head) + len(body)
	if uint64(total) > math.MaxUint32 || uint64(len(body)) > math.MaxUint32 {
		return nil, errors.New("collection request is too large")
	}
	out := make([]byte, total)
	copy(out[0:4], collectionMagic)
	copy(out[4:6], collectionVersion)
	binary.BigEndian.PutUint32(out[6:10], uint32(total))
	binary.BigEndian.PutUint32(out[10:14], uint32(len(body)))
	binary.BigEndian.PutUint16(out[14:16], 0)
	copy(out[collectionHeaderSize:], head)
	copy(out[collectionHeaderSize+len(head):], body)
	return out, nil
}

func decodeCollectionFrame(cmd int32, data []byte) (wire.Message, wire.Message, error) {
	if len(data) < collectionHeaderSize {
		return nil, nil, errors.New("collection response is too short")
	}
	if string(data[:4]) != string(collectionMagic) {
		return nil, nil, errors.New("collection response has invalid magic")
	}
	if string(data[4:6]) != string(collectionVersion) {
		return nil, nil, errors.New("collection response has unsupported version")
	}
	total := int(binary.BigEndian.Uint32(data[6:10]))
	if total != len(data) {
		return nil, nil, fmt.Errorf("collection response length mismatch: %d != %d", total, len(data))
	}
	bodyLength := int(binary.BigEndian.Uint32(data[10:14]))
	if binary.BigEndian.Uint16(data[14:16]) != 0 {
		return nil, nil, errors.New("collection response has invalid reserved bytes")
	}
	headLength := total - collectionHeaderSize - bodyLength
	if headLength < 0 {
		return nil, nil, errors.New("collection response has invalid body length")
	}
	bodyOffset := collectionHeaderSize + headLength
	head, err := wire.Unmarshal(schemas.CollectionWeiyunMsgHeadRspSchema, data[collectionHeaderSize:bodyOffset])
	if err != nil {
		return nil, nil, fmt.Errorf("collection response head: %w", err)
	}
	if retCode := collectionInt32(head, "retCode"); retCode != 0 {
		message := collectionString(head, "promptMsg")
		if message == "" {
			message = collectionString(head, "retMsg")
		}
		return head, nil, &CollectionServiceError{Command: cmd, RetCode: retCode, Message: message}
	}
	envelope, err := wire.Unmarshal(schemas.CollectionWeiyunMsgBodyRspSchema, data[bodyOffset:total])
	if err != nil {
		return nil, nil, fmt.Errorf("collection response body: %w", err)
	}
	body, ok := envelope["rspMsgBody"].(wire.Message)
	if !ok {
		return head, nil, &CollectionServiceError{Command: cmd, RetCode: -1, Message: "Missing Weiyun response body"}
	}
	return head, body, nil
}

func collectionRequestBytes(uin uint64, pskey string, seq, cmd int32, reqBody wire.Message) ([]byte, error) {
	head, err := wire.Marshal(schemas.CollectionWeiyunMsgHeadReqSchema, wire.Message{
		"uin": int64(uin), "seq": seq, "type": int32(1), "cmd": cmd,
		"appId": collectionAppID, "version": collectionVersionNumber, "netType": collectionNetType,
		"loginType": collectionLoginType, "loginKey": pskey,
		"majorVersion": collectionMajorVersion, "minorVersion": collectionMinorVersion,
	})
	if err != nil {
		return nil, err
	}
	body, err := wire.Marshal(schemas.CollectionWeiyunMsgBodyReqSchema, wire.Message{"reqMsgBody": reqBody})
	if err != nil {
		return nil, err
	}
	return encodeCollectionEnvelope(head, body)
}

func (c *Client) collectionRequest(ctx context.Context, uin string, cmd int32, reqBody wire.Message) (wire.Message, error) {
	uinValue, err := parseCollectionUIN(uin)
	if err != nil {
		return nil, err
	}
	cookies, err := c.getCookies(ctx, "weiyun.com")
	if err != nil {
		return nil, err
	}
	pskey := cookies["p_skey"]
	if pskey == "" {
		return nil, errors.New("collection p_skey is empty")
	}
	seq := int32(c.collectionSeq.Add(1))
	payload, err := collectionRequestBytes(uinValue, pskey, seq, cmd, reqBody)
	if err != nil {
		return nil, err
	}
	headers := http.Header{
		"Content-Type": {"application/octet-stream"},
		"Cookie":       {fmt.Sprintf("uin=%s;vt=%d;vi=%s;appid=%d", uin, collectionLoginType, pskey, collectionAppID)},
		"Host":         {"collector.weiyun.com"},
		"Range":        {"bytes=0-"},
	}
	responseBytes, err := c.do(ctx, http.MethodPost, c.endpoints.CollectionURL, payload, headers,
		requestOptions{timeout: collectionRequestTimeout, maxBytes: collectionResponseMax})
	if err != nil {
		return nil, err
	}
	_, body, err := decodeCollectionFrame(cmd, responseBytes)
	if err != nil {
		return nil, err
	}
	return body, nil
}

func collectionUint32ToInt64(value int32) int64 {
	return int64(uint32(value))
}

func collectionInt32(message wire.Message, key string) int32 {
	number, _, ok := wire.Numeric(message[key])
	if !ok {
		return 0
	}
	return int32(number)
}

func collectionInt64(message wire.Message, key string) int64 {
	number, _, ok := wire.Numeric(message[key])
	if !ok {
		return 0
	}
	return int64(number)
}

func collectionString(message wire.Message, key string) string {
	value, _ := message[key].(string)
	return value
}

func collectionBool(message wire.Message, key string) bool {
	value, _ := message[key].(bool)
	return value
}

func collectionBytes(message wire.Message, key string) []byte {
	value, _ := message[key].([]byte)
	out := make([]byte, len(value))
	copy(out, value)
	return out
}

func collectionChild(message wire.Message, key string) wire.Message {
	value, _ := message[key].(wire.Message)
	return value
}

func collectionMessages(message wire.Message, key string) []wire.Message {
	value, _ := message[key].([]wire.Message)
	return value
}

func collectionStrings(message wire.Message, key string) []string {
	out := make([]string, 0)
	switch values := message[key].(type) {
	case []string:
		out = append(out, values...)
	case []any:
		for _, value := range values {
			if text, ok := value.(string); ok {
				out = append(out, text)
			}
		}
	}
	return out
}

func collectionInt32Values(message wire.Message, key string) []int32 {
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

func collectionToLowerHex(value []byte) string {
	if len(value) == 0 {
		return ""
	}
	return hex.EncodeToString(value)
}

func collectionHexDigit(value byte) (byte, error) {
	switch {
	case value >= '0' && value <= '9':
		return value - '0', nil
	case value >= 'a' && value <= 'f':
		return value - 'a' + 10, nil
	case value >= 'A' && value <= 'F':
		return value - 'A' + 10, nil
	default:
		return 0, fmt.Errorf("Invalid hex character: %c", value)
	}
}

func collectionHexToBytes(value string) ([]byte, error) {
	if value == "" {
		return make([]byte, 0), nil
	}
	if len(value)%2 != 0 {
		return nil, fmt.Errorf("Hex string must have even length: %d", len(value))
	}
	out := make([]byte, len(value)/2)
	for i := range out {
		high, err := collectionHexDigit(value[i*2])
		if err != nil {
			return nil, err
		}
		low, err := collectionHexDigit(value[i*2+1])
		if err != nil {
			return nil, err
		}
		out[i] = high<<4 | low
	}
	return out, nil
}

// collectionEncodeQueryComponent matches Ktor 3's
// encodeURLQueryComponent(encodeFull = false, spaceToPlus = false), which is
// what Acidify 2.0 calls for the download file name: space becomes %20, bytes
// in URL_PROTOCOL_PART remain literal, and everything else is percent-encoded.
func collectionEncodeQueryComponent(value string) string {
	const hexDigits = "0123456789ABCDEF"
	const protocolPart = ":/?#[]@!$&'()*,;=-._~+"
	var builder strings.Builder
	for i := 0; i < len(value); i++ {
		char := value[i]
		if char == ' ' {
			builder.WriteString("%20")
			continue
		}
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') ||
			strings.IndexByte(protocolPart, char) >= 0 {
			builder.WriteByte(char)
			continue
		}
		builder.WriteByte('%')
		builder.WriteByte(hexDigits[char>>4])
		builder.WriteByte(hexDigits[char&0x0f])
	}
	return builder.String()
}

func mapCollectionAuthor(raw wire.Message) CollectionAuthor {
	return CollectionAuthor{
		Type: collectionInt32(raw, "type"), NumID: collectionInt64(raw, "numId"),
		StrID: collectionString(raw, "strId"), GroupID: collectionInt64(raw, "groupId"),
		GroupName: collectionString(raw, "groupName"), UID: collectionString(raw, "uid"),
	}
}

func mapCollectionPicInfo(raw wire.Message) CollectionPicInfo {
	pic := CollectionPicInfo{
		URI:  collectionString(raw, "uri"),
		MD5:  collectionToLowerHex(collectionBytes(raw, "md5")),
		SHA1: collectionToLowerHex(collectionBytes(raw, "sha1")),
		Name: collectionString(raw, "name"), Note: collectionString(raw, "note"),
		Width: collectionInt32(raw, "width"), Height: collectionInt32(raw, "height"),
		Size: collectionInt32(raw, "size"), Type: collectionInt32(raw, "type"),
		PicID: collectionString(raw, "picId"),
	}
	if owner, ok := raw["owner"].(wire.Message); ok {
		mapped := mapCollectionAuthor(owner)
		pic.Owner = &mapped
	}
	return pic
}

func mapCollectionFileInfo(raw wire.Message) CollectionFileInfo {
	return CollectionFileInfo{
		Src: collectionInt32(raw, "src"), UID: collectionInt64(raw, "uid"),
		BID: collectionInt32(raw, "bid"), FID: collectionString(raw, "fid"),
		Name: collectionString(raw, "name"), Size: collectionInt64(raw, "size"),
		MD5:      collectionToLowerHex(collectionBytes(raw, "md5")),
		SHA1:     collectionToLowerHex(collectionBytes(raw, "sha1")),
		Category: collectionInt32(raw, "category"), NtUID: collectionString(raw, "ntUid"),
	}
}

func mapCollectionPics(raw wire.Message, key string) []CollectionPicInfo {
	values := collectionMessages(raw, key)
	out := make([]CollectionPicInfo, 0, len(values))
	for _, value := range values {
		out = append(out, mapCollectionPicInfo(value))
	}
	return out
}

func mapCollectionFiles(raw wire.Message, key string) []CollectionFileInfo {
	values := collectionMessages(raw, key)
	out := make([]CollectionFileInfo, 0, len(values))
	for _, value := range values {
		out = append(out, mapCollectionFileInfo(value))
	}
	return out
}

func mapCollectionSummary(raw wire.Message) *CollectionSummary {
	if raw == nil {
		return nil
	}
	summary := &CollectionSummary{}
	if child, ok := raw["textSummary"].(wire.Message); ok {
		summary.Text = &CollectionTextSummary{Brief: collectionString(child, "brief"), HasEmoji: collectionBool(child, "hasEmoji")}
	}
	if child, ok := raw["linkSummary"].(wire.Message); ok {
		summary.Link = &CollectionLinkSummary{
			URL: collectionString(child, "url"), Title: collectionString(child, "title"),
			Publisher: collectionString(child, "publisher"), Brief: collectionString(child, "brief"),
			PicList: mapCollectionPics(child, "picList"), Type: collectionInt32(child, "type"),
			ResourceURL: collectionString(child, "resourceUrl"),
		}
	}
	if child, ok := raw["gallerySummary"].(wire.Message); ok {
		summary.Gallery = &CollectionGallerySummary{PicList: mapCollectionPics(child, "picList"), Notes: collectionString(child, "notes")}
	}
	if child, ok := raw["audioSummary"].(wire.Message); ok {
		summary.Audio = &CollectionAudioSummary{
			Duration: collectionInt32(child, "duration"), Stt: collectionString(child, "stt"),
			Note: collectionString(child, "note"),
		}
	}
	if child, ok := raw["videoSummary"].(wire.Message); ok {
		video := &CollectionVideoSummary{
			Title: collectionString(child, "title"), Duration: collectionInt32(child, "duration"),
			Format: collectionInt32(child, "format"), Category: collectionInt32(child, "category"),
			PreviewType: collectionInt32(child, "previewType"), StoreType: collectionInt32(child, "storeType"),
		}
		if pic, ok := child["previewPicInfo"].(wire.Message); ok {
			mapped := mapCollectionPicInfo(pic)
			video.PreviewPicInfo = &mapped
		}
		if file, ok := child["storeFileInfo"].(wire.Message); ok {
			mapped := mapCollectionFileInfo(file)
			video.StoreFileInfo = &mapped
		}
		summary.Video = video
	}
	if child, ok := raw["fileSummary"].(wire.Message); ok {
		file := &CollectionFileSummary{}
		if info, ok := child["fileInfo"].(wire.Message); ok {
			mapped := mapCollectionFileInfo(info)
			file.FileInfo = &mapped
		}
		if info, ok := child["srcFileInfo"].(wire.Message); ok {
			mapped := mapCollectionFileInfo(info)
			file.SrcFileInfo = &mapped
		}
		summary.File = file
	}
	if child, ok := raw["locationSummary"].(wire.Message); ok {
		summary.Location = &CollectionLocationSummary{
			Name: collectionString(child, "name"), Latitude: collectionDouble(child, "latitude"),
			Longitude: collectionDouble(child, "longitude"), Altitude: collectionDouble(child, "altitude"),
			Address: collectionString(child, "address"), Note: collectionString(child, "note"),
		}
	}
	if child, ok := raw["richMediaSummary"].(wire.Message); ok {
		summary.RichMedia = &CollectionRichMediaSummary{
			Title: collectionString(child, "title"), SubTitle: collectionString(child, "subTitle"),
			Brief: collectionString(child, "brief"), PicList: mapCollectionPics(child, "picList"),
			ContentType: collectionInt32(child, "contentType"), OriginalURI: collectionString(child, "originalUri"),
			Publisher: collectionString(child, "publisher"), RichMediaVersion: collectionInt32(child, "richMediaVersion"),
		}
	}
	return summary
}

func collectionDouble(message wire.Message, key string) float64 {
	value, _ := message[key].(float64)
	return value
}

func mapCollectionItem(raw wire.Message) CollectionItem {
	rawType := collectionInt32(raw, "type")
	item := CollectionItem{
		CID: collectionString(raw, "cid"), Type: CollectionTypeFromRawValue(rawType), RawType: rawType,
		Status: collectionInt32(raw, "status"), Author: mapCollectionAuthor(collectionChild(raw, "author")),
		BID: collectionInt32(raw, "bid"), Category: collectionInt32(raw, "category"),
		CreateTime: collectionInt64(raw, "createTime"), CollectTime: collectionInt64(raw, "collectTime"),
		ModifyTime: collectionInt64(raw, "modifyTime"), Sequence: collectionInt64(raw, "sequence"),
		BizKey: collectionString(raw, "bizKey"), BizDataList: collectionStrings(raw, "bizDataList"),
		ShareURL: collectionString(raw, "shareUrl"), CustomGroupID: collectionInt32(raw, "customGroupId"),
		SecurityBeat: collectionInt32(raw, "securityBeat") != 0,
		QzoneUGCKey:  collectionString(raw, "qzoneUgcKey"),
	}
	if summary, ok := raw["summary"].(wire.Message); ok {
		item.Summary = mapCollectionSummary(summary)
	}
	return item
}

func mapCollectionRichMediaContent(raw wire.Message) *CollectionRichMediaContent {
	content := &CollectionRichMediaContent{
		Sections: make([]CollectionRichMediaSection, 0),
		RawData:  collectionString(raw, "rawData"), BizDataList: collectionStrings(raw, "bizDataList"),
		PicList: mapCollectionPics(raw, "picList"), FileList: mapCollectionFiles(raw, "fileList"),
	}
	if richMedia, ok := raw["richMedia"].(wire.Message); ok {
		for _, sectionRaw := range collectionMessages(richMedia, "sections") {
			section := CollectionRichMediaSection{Items: make([]CollectionRichMediaItem, 0)}
			for _, itemRaw := range collectionMessages(sectionRaw, "items") {
				item := CollectionRichMediaItem{Type: collectionInt32(itemRaw, "type")}
				if paragraphRaw, ok := itemRaw["paragraph"].(wire.Message); ok {
					paragraph := &CollectionParagraph{Text: collectionString(paragraphRaw, "text")}
					if styleRaw, ok := paragraphRaw["style"].(wire.Message); ok {
						paragraph.Style = &CollectionRichMediaStyle{
							Style1: collectionString(styleRaw, "style1"), Style2: collectionString(styleRaw, "style2"),
							Style3: collectionString(styleRaw, "style3"), Style4: collectionString(styleRaw, "style4"),
						}
					}
					item.Paragraph = paragraph
				}
				if anchorRaw, ok := itemRaw["anchor"].(wire.Message); ok {
					item.Anchor = &CollectionAnchor{Text: collectionString(anchorRaw, "text"), URL: collectionString(anchorRaw, "url")}
				}
				if picRaw, ok := itemRaw["picInfo"].(wire.Message); ok {
					mapped := mapCollectionPicInfo(picRaw)
					item.PicInfo = &mapped
				}
				section.Items = append(section.Items, item)
			}
			content.Sections = append(content.Sections, section)
		}
	}
	return content
}

func mapCollectionContent(raw wire.Message) CollectionContent {
	content := CollectionContent{}
	if textRaw, ok := raw["textContent"].(wire.Message); ok {
		content.Text = &CollectionTextContent{Data: collectionString(textRaw, "data"), HasEmoji: collectionBool(textRaw, "hasEmoji")}
	}
	if audioRaw, ok := raw["audioContent"].(wire.Message); ok {
		content.Audio = &CollectionAudioContent{Data: collectionBytes(audioRaw, "data")}
	}
	if richRaw, ok := raw["richMediaContent"].(wire.Message); ok {
		content.RichMedia = mapCollectionRichMediaContent(richRaw)
	}
	return content
}

func collectionAuthorToReq(author CollectionAuthor) wire.Message {
	return wire.Message{
		"type": author.Type, "numId": author.NumID, "strId": author.StrID,
		"groupId": author.GroupID, "groupName": author.GroupName, "uid": author.UID,
	}
}

func collectionPicToReq(pic CollectionPicInfo) (wire.Message, error) {
	md5, err := collectionHexToBytes(pic.MD5)
	if err != nil {
		return nil, err
	}
	sha1, err := collectionHexToBytes(pic.SHA1)
	if err != nil {
		return nil, err
	}
	out := wire.Message{
		"uri": pic.URI, "md5": md5, "sha1": sha1, "name": pic.Name, "note": pic.Note,
		"width": pic.Width, "height": pic.Height, "size": pic.Size, "type": pic.Type,
		"picId": pic.PicID,
	}
	if pic.Owner != nil {
		out["owner"] = collectionAuthorToReq(*pic.Owner)
	}
	return out, nil
}

func collectionPicsToReq(pics []CollectionPicInfo) ([]wire.Message, error) {
	out := make([]wire.Message, 0, len(pics))
	for _, pic := range pics {
		mapped, err := collectionPicToReq(pic)
		if err != nil {
			return nil, err
		}
		out = append(out, mapped)
	}
	return out, nil
}

func collectionFileToReq(file CollectionFileInfo) (wire.Message, error) {
	md5, err := collectionHexToBytes(file.MD5)
	if err != nil {
		return nil, err
	}
	sha1, err := collectionHexToBytes(file.SHA1)
	if err != nil {
		return nil, err
	}
	return wire.Message{
		"src": file.Src, "uid": file.UID, "bid": file.BID, "fid": file.FID,
		"name": file.Name, "size": file.Size, "md5": md5, "sha1": sha1,
		"category": file.Category, "ntUid": file.NtUID,
	}, nil
}

func collectionFilesToReq(files []CollectionFileInfo) ([]wire.Message, error) {
	out := make([]wire.Message, 0, len(files))
	for _, file := range files {
		mapped, err := collectionFileToReq(file)
		if err != nil {
			return nil, err
		}
		out = append(out, mapped)
	}
	return out, nil
}

func collectionSummaryToReq(summary *CollectionSummary) (wire.Message, error) {
	if summary == nil {
		return nil, nil
	}
	out := wire.Message{}
	if summary.Text != nil {
		out["textSummary"] = wire.Message{"brief": summary.Text.Brief, "hasEmoji": summary.Text.HasEmoji}
	}
	if summary.Link != nil {
		pics, err := collectionPicsToReq(summary.Link.PicList)
		if err != nil {
			return nil, err
		}
		out["linkSummary"] = wire.Message{
			"url": summary.Link.URL, "title": summary.Link.Title, "publisher": summary.Link.Publisher,
			"brief": summary.Link.Brief, "picList": pics, "type": summary.Link.Type,
			"resourceUrl": summary.Link.ResourceURL,
		}
	}
	if summary.Gallery != nil {
		pics, err := collectionPicsToReq(summary.Gallery.PicList)
		if err != nil {
			return nil, err
		}
		out["gallerySummary"] = wire.Message{"picList": pics, "notes": summary.Gallery.Notes}
	}
	if summary.Audio != nil {
		out["audioSummary"] = wire.Message{
			"duration": summary.Audio.Duration, "stt": summary.Audio.Stt, "note": summary.Audio.Note,
		}
	}
	if summary.Video != nil {
		video := wire.Message{
			"title": summary.Video.Title, "duration": summary.Video.Duration,
			"format": summary.Video.Format, "category": summary.Video.Category,
			"previewType": summary.Video.PreviewType, "storeType": summary.Video.StoreType,
		}
		if summary.Video.PreviewPicInfo != nil {
			pic, err := collectionPicToReq(*summary.Video.PreviewPicInfo)
			if err != nil {
				return nil, err
			}
			video["previewPicInfo"] = pic
		}
		if summary.Video.StoreFileInfo != nil {
			file, err := collectionFileToReq(*summary.Video.StoreFileInfo)
			if err != nil {
				return nil, err
			}
			video["storeFileInfo"] = file
		}
		out["videoSummary"] = video
	}
	if summary.File != nil {
		file := wire.Message{}
		if summary.File.FileInfo != nil {
			info, err := collectionFileToReq(*summary.File.FileInfo)
			if err != nil {
				return nil, err
			}
			file["fileInfo"] = info
		}
		if summary.File.SrcFileInfo != nil {
			info, err := collectionFileToReq(*summary.File.SrcFileInfo)
			if err != nil {
				return nil, err
			}
			file["srcFileInfo"] = info
		}
		out["fileSummary"] = file
	}
	if summary.Location != nil {
		out["locationSummary"] = wire.Message{
			"name": summary.Location.Name, "latitude": summary.Location.Latitude,
			"longitude": summary.Location.Longitude, "altitude": summary.Location.Altitude,
			"address": summary.Location.Address, "note": summary.Location.Note,
		}
	}
	if summary.RichMedia != nil {
		pics, err := collectionPicsToReq(summary.RichMedia.PicList)
		if err != nil {
			return nil, err
		}
		out["richMediaSummary"] = wire.Message{
			"title": summary.RichMedia.Title, "subTitle": summary.RichMedia.SubTitle,
			"brief": summary.RichMedia.Brief, "picList": pics,
			"contentType": summary.RichMedia.ContentType, "originalUri": summary.RichMedia.OriginalURI,
			"publisher": summary.RichMedia.Publisher, "richMediaVersion": summary.RichMedia.RichMediaVersion,
		}
	}
	return out, nil
}

func collectionItemToReq(item CollectionItem) (wire.Message, error) {
	rawType := item.RawType
	if rawType == 0 {
		rawType = int32(item.Type)
	}
	securityBeat := int32(0)
	if item.SecurityBeat {
		securityBeat = 1
	}
	bizDataList := item.BizDataList
	if bizDataList == nil {
		bizDataList = []string{}
	}
	out := wire.Message{
		"cid": item.CID, "type": rawType, "status": item.Status,
		"author": collectionAuthorToReq(item.Author), "bid": item.BID, "subBid": int32(0),
		"ext": "", "category": item.Category, "createTime": item.CreateTime,
		"collectTime": item.CollectTime, "modifyTime": item.ModifyTime, "sequence": item.Sequence,
		"bizKey": item.BizKey, "bizDataList": bizDataList, "isFavorite": false, "extTime": int64(0),
		"shareUrl": item.ShareURL, "shareStatus": int32(0), "customGroupId": item.CustomGroupID,
		"securityBeat": securityBeat, "qzoneUgcKey": item.QzoneUGCKey,
	}
	if item.Summary != nil {
		summary, err := collectionSummaryToReq(item.Summary)
		if err != nil {
			return nil, err
		}
		out["summary"] = summary
	}
	return out, nil
}

func collectionContentToReq(content CollectionContent) (wire.Message, error) {
	out := wire.Message{}
	if content.Text != nil {
		out["textContent"] = wire.Message{"data": content.Text.Data, "hasEmoji": content.Text.HasEmoji}
	}
	if content.Audio != nil {
		data := content.Audio.Data
		if data == nil {
			data = []byte{}
		}
		out["audioContent"] = wire.Message{"data": data}
	}
	if content.RichMedia != nil {
		pics, err := collectionPicsToReq(content.RichMedia.PicList)
		if err != nil {
			return nil, err
		}
		files, err := collectionFilesToReq(content.RichMedia.FileList)
		if err != nil {
			return nil, err
		}
		bizDataList := content.RichMedia.BizDataList
		if bizDataList == nil {
			bizDataList = []string{}
		}
		out["richMediaContent"] = wire.Message{
			"rawData": content.RichMedia.RawData, "bizDataList": bizDataList,
			"picList": pics, "fileList": files,
		}
	}
	return out, nil
}

func ensureNoCollectionMediaUploads(uploads []CollectionMediaAttachment) error {
	if len(uploads) != 0 {
		return ErrCollectionMediaUploadUnsupported
	}
	return nil
}

func collectionFetchCount(count int) (int32, error) {
	if count == 0 {
		count = collectionPageSize
	}
	if count < 0 {
		return 0, errors.New("collection count must be positive")
	}
	if count > math.MaxInt32 {
		return 0, fmt.Errorf("collection count exceeds int32: %d", count)
	}
	return int32(count), nil
}

// FetchCollectionItems fetches one page of collection metadata and summaries
// through collector.weiyun.com (cmd 20000). uin must be the canonical positive
// decimal QQ number; p_skey is read from the weiyun.com cookie domain.
func (c *Client) FetchCollectionItems(ctx context.Context, uin string, options CollectionFetchOptions) (*CollectionPage, error) {
	count, err := collectionFetchCount(options.Count)
	if err != nil {
		return nil, err
	}
	orderType := CollectionOrderTypeDescending
	if options.OrderType != nil {
		orderType = *options.OrderType
	}
	var orderRaw int32
	switch orderType {
	case CollectionOrderTypeDescending:
		orderRaw = 2
	case CollectionOrderTypeAscending:
		orderRaw = 0
	default:
		return nil, fmt.Errorf("collection order type must be ascending (0) or descending (2): %d", orderType)
	}
	startTime := int64(-1)
	if orderType == CollectionOrderTypeAscending {
		startTime = 0
	}
	if options.StartTime != nil {
		startTime = *options.StartTime
	}
	reqSource := int32(0)
	if orderType == CollectionOrderTypeDescending {
		reqSource = 1
	}
	if options.ReqSource != nil {
		reqSource = *options.ReqSource
	}
	body, err := c.collectionRequest(ctx, uin, collectionCmdGetCollectionList, wire.Message{
		"getCollectionList": wire.Message{
			"type": options.Type, "category": options.Category, "filter": int32(0),
			"startTime": startTime, "orderType": orderRaw, "endTime": int64(0),
			"count": count, "reqSource": reqSource, "status": int32(0),
		},
	})
	if err != nil {
		return nil, err
	}
	rsp := collectionChild(body, "getCollectionList")
	rawItems := collectionMessages(rsp, "items")
	items := make([]CollectionItem, 0, len(rawItems))
	for _, raw := range rawItems {
		items = append(items, mapCollectionItem(raw))
	}
	result := collectionInt32(rsp, "result")
	hasMore := result == 0 && len(items) > 0
	var nextStartTime *int64
	if hasMore {
		var cursor int64
		for index, item := range items {
			if index == 0 ||
				(orderType == CollectionOrderTypeDescending && item.ModifyTime < cursor) ||
				(orderType == CollectionOrderTypeAscending && item.ModifyTime > cursor) {
				cursor = item.ModifyTime
			}
		}
		if cursor != startTime {
			value := cursor
			nextStartTime = &value
		} else {
			hasMore = false
		}
	}
	return &CollectionPage{
		Items: items, TotalCount: collectionInt32(rsp, "totalCount"),
		HasMore: hasMore, NextStartTime: nextStartTime,
	}, nil
}

// FetchCollectionContents fetches full text/audio/rich-media content for cids
// (cmd 20001). An empty cid list returns an empty slice without a request.
func (c *Client) FetchCollectionContents(ctx context.Context, uin string, cids []string) ([]CollectionContent, error) {
	if len(cids) == 0 {
		return []CollectionContent{}, nil
	}
	cidList := append([]string(nil), cids...)
	body, err := c.collectionRequest(ctx, uin, collectionCmdGetCollectionContent, wire.Message{
		"getCollectionContent": wire.Message{"cidList": cidList},
	})
	if err != nil {
		return nil, err
	}
	rawContents := collectionMessages(collectionChild(body, "getCollectionContent"), "contents")
	contents := make([]CollectionContent, 0, len(rawContents))
	for _, raw := range rawContents {
		contents = append(contents, mapCollectionContent(raw))
	}
	return contents, nil
}

// FetchCollectionFullItems fetches metadata and full content together
// (cmd 20013). An empty cid list returns an empty slice without a request.
func (c *Client) FetchCollectionFullItems(ctx context.Context, uin string, cids []string) ([]CollectionFullItem, error) {
	if len(cids) == 0 {
		return []CollectionFullItem{}, nil
	}
	cidList := append([]string(nil), cids...)
	body, err := c.collectionRequest(ctx, uin, collectionCmdGetCollectionFullInfo, wire.Message{
		"getCollectionFullInfo": wire.Message{"cidList": cidList},
	})
	if err != nil {
		return nil, err
	}
	rawEntries := collectionMessages(collectionChild(body, "getCollectionFullInfo"), "entries")
	entries := make([]CollectionFullItem, 0, len(rawEntries))
	for _, raw := range rawEntries {
		entry := CollectionFullItem{}
		if infoRaw, ok := raw["info"].(wire.Message); ok {
			item := mapCollectionItem(infoRaw)
			entry.Item = &item
		}
		if contentRaw, ok := raw["content"].(wire.Message); ok {
			content := mapCollectionContent(contentRaw)
			entry.Content = &content
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// FetchCollectionCustomGroups fetches the account's custom collection groups
// (cmd 20021).
func (c *Client) FetchCollectionCustomGroups(ctx context.Context, uin string, modifyGroupIDTime, modifyGroupTime int32) (*CollectionCustomGroupList, error) {
	body, err := c.collectionRequest(ctx, uin, collectionCmdGetCustomGroup, wire.Message{
		"getCustomGroup": wire.Message{
			"modifyGroupIdTime": modifyGroupIDTime, "modifyGroupTime": modifyGroupTime,
		},
	})
	if err != nil {
		return nil, err
	}
	rsp := collectionChild(body, "getCustomGroup")
	rawGroups := collectionMessages(rsp, "groups")
	groups := make([]CollectionCustomGroup, 0, len(rawGroups))
	for _, raw := range rawGroups {
		groups = append(groups, CollectionCustomGroup{
			GroupID: collectionInt32(raw, "groupId"), Name: collectionString(raw, "name"),
			CreateTime: collectionUint32ToInt64(collectionInt32(raw, "createTime")),
			ModifyTime: collectionUint32ToInt64(collectionInt32(raw, "modifyTime")),
			TotalCount: collectionInt32(raw, "totalCount"),
		})
	}
	return &CollectionCustomGroupList{
		Groups:            groups,
		ModifyGroupTime:   collectionUint32ToInt64(collectionInt32(rsp, "modifyGroupTime")),
		ModifyGroupIDTime: collectionUint32ToInt64(collectionInt32(rsp, "modifyGroupIdTime")),
	}, nil
}

// FetchCollectionGroupMappings fetches one page of cid -> customGroupId
// mappings (cmd 20026). Count zero defaults to 50.
func (c *Client) FetchCollectionGroupMappings(ctx context.Context, uin string, startTime int32, count int) (*CollectionGroupMappingPage, error) {
	effectiveCount, err := collectionFetchCount(count)
	if err != nil {
		return nil, err
	}
	body, err := c.collectionRequest(ctx, uin, collectionCmdGetCollectionGroupList, wire.Message{
		"getCollectionGroupList": wire.Message{
			"startTime": startTime, "flag": int32(0), "count": effectiveCount,
		},
	})
	if err != nil {
		return nil, err
	}
	rsp := collectionChild(body, "getCollectionGroupList")
	rawItems := collectionMessages(rsp, "items")
	items := make([]CollectionGroupMapping, 0, len(rawItems))
	for _, raw := range rawItems {
		items = append(items, CollectionGroupMapping{
			CID: collectionString(raw, "cid"), GroupID: collectionInt32(raw, "groupId"),
			ModifyTime: collectionUint32ToInt64(collectionInt32(raw, "modifyTime")),
		})
	}
	return &CollectionGroupMappingPage{
		Items: items, NextTime: collectionInt32(rsp, "nextTime"),
		HasMore: collectionInt32(rsp, "hasMore") != 0 && len(items) != 0,
	}, nil
}

// FetchCollectionUserInfo fetches the account's collection storage quota
// (cmd 20020).
func (c *Client) FetchCollectionUserInfo(ctx context.Context, uin string) (*CollectionUserInfo, error) {
	body, err := c.collectionRequest(ctx, uin, collectionCmdGetUserInfo, wire.Message{
		"getUserInfo": wire.Message{"flag": int32(1)},
	})
	if err != nil {
		return nil, err
	}
	rsp := collectionChild(body, "getUserInfo")
	return &CollectionUserInfo{
		TotalSpace: collectionInt64(rsp, "totalSpace"),
		UsedSpace:  collectionInt64(rsp, "usedSpace"),
	}, nil
}

// ApplyCollectionFileDownload applies for a direct download URL and Cookie
// header for a file or video stored in a collection item (cmd 20014). When
// needThumb is true and thumbSize > 0, it appends the Acidify scaled-thumbnail
// query suffix.
func (c *Client) ApplyCollectionFileDownload(ctx context.Context, uin, cid string, fileInfo CollectionFileInfo, needThumb bool, thumbSize int) (*CollectionFileDownloadInfo, error) {
	if cid == "" {
		return nil, errors.New("cid must not be empty")
	}
	fileInfoReq, err := collectionFileToReq(fileInfo)
	if err != nil {
		return nil, err
	}
	body, err := c.collectionRequest(ctx, uin, collectionCmdApplyDownloadFile, wire.Message{
		"applyDownloadFile": wire.Message{
			"cid": cid, "fileInfo": fileInfoReq, "needThumb": needThumb,
		},
	})
	if err != nil {
		return nil, err
	}
	rsp, ok := body["applyDownloadFile"].(wire.Message)
	if !ok {
		return nil, &CollectionServiceError{Command: collectionCmdApplyDownloadFile, RetCode: -1, Message: "Missing ApplyDownloadFile response"}
	}
	if control, ok := rsp["downloadControl"].(wire.Message); ok {
		allowDownload := collectionInt32(control, "allowDownload")
		if allowDownload != 1 {
			message := collectionString(control, "message")
			if message == "" {
				message = "file is not allowed to download"
			}
			return nil, &CollectionServiceError{Command: collectionCmdApplyDownloadFile, RetCode: allowDownload, Message: message}
		}
	}
	isHTTPS := collectionString(rsp, "httpsDownloadHost") != ""
	host := collectionString(rsp, "downloadIp")
	port := collectionInt32(rsp, "downloadPort")
	if isHTTPS {
		host = collectionString(rsp, "httpsDownloadHost")
		port = collectionInt32(rsp, "httpsDownloadPort")
	}
	scheme := "http"
	if isHTTPS {
		scheme = "https"
	}
	authority := host
	if port != 0 {
		authority = host + ":" + strconv.FormatInt(int64(port), 10)
	}
	encryptHex := collectionToLowerHex(collectionBytes(rsp, "downloadEncryptUrl"))
	encodedName := collectionEncodeQueryComponent(fileInfo.Name)
	thumbSuffix := ""
	if needThumb && thumbSize > 0 {
		thumbSuffix = fmt.Sprintf("&pictype=scaled&size=%d*%d", thumbSize, thumbSize)
	}
	cookieName := collectionString(rsp, "cookieName")
	cookieValue := collectionString(rsp, "cookieValue")
	cookie := ""
	if cookieName != "" && cookieValue != "" {
		cookie = cookieName + "=" + cookieValue
	}
	return &CollectionFileDownloadInfo{
		URL:    fmt.Sprintf("%s://%s/ftn_handler/%s/?fname=%s%s", scheme, authority, encryptHex, encodedName, thumbSuffix),
		Cookie: cookie, CookieName: cookieName, CookieValue: cookieValue,
		DownloadHost: host, DownloadPort: port, IsHTTPS: isHTTPS,
	}, nil
}

func escapeCollectionHTML(text string) string {
	var builder strings.Builder
	runes := []rune(text)
	for index := 0; index < len(runes); index++ {
		switch char := runes[index]; char {
		case '&':
			builder.WriteString("&amp;")
		case '<':
			builder.WriteString("&lt;")
		case '>':
			builder.WriteString("&gt;")
		case '"':
			builder.WriteString("&quot;")
		case '\'':
			builder.WriteString("&#39;")
		case '\r':
			if index+1 < len(runes) && runes[index+1] == '\n' {
				index++
			}
			builder.WriteString("<br/>")
		case '\n':
			builder.WriteString("<br/>")
		default:
			builder.WriteRune(char)
		}
	}
	return builder.String()
}

// CreateCollectionTextItem creates a text/note collection item (cmd 20009).
// Local media uploads are reserved and currently return
// ErrCollectionMediaUploadUnsupported.
func (c *Client) CreateCollectionTextItem(ctx context.Context, uin, uid, text string, options CollectionTextCreateOptions) (*CollectionCreateResult, error) {
	if text == "" && options.Title == "" {
		return nil, errors.New("text and title cannot both be empty")
	}
	if err := ensureNoCollectionMediaUploads(options.MediaUploads); err != nil {
		return nil, err
	}
	uinValue, err := parseCollectionUIN(uin)
	if err != nil {
		return nil, err
	}
	escapedHTML := escapeCollectionHTML(text)
	rawData := `<div class="section last">` + escapedHTML + `</div>`
	brief := text
	if brief == "" {
		brief = options.Title
	}
	nowMilliseconds := c.now().UnixMilli()
	commonInfo := wire.Message{
		"bid": int32(1), "category": int32(2),
		"author":     collectionAuthorToReq(CollectionAuthor{Type: int32(1), NumID: int64(uinValue), UID: uid}),
		"createTime": nowMilliseconds, "collectTime": nowMilliseconds,
		"bizKey": "", "bizDataList": []string{}, "customGroupId": options.CustomGroupID,
		"flag": int32(0), "qzoneUgcKey": "",
	}
	richMediaSummary := wire.Message{
		"title": options.Title, "subTitle": "", "brief": brief, "picList": []wire.Message{},
		"contentType": int32(1), "originalUri": "", "publisher": "", "richMediaVersion": int32(1),
	}
	richMediaContent := wire.Message{
		"rawData": rawData, "bizDataList": []string{}, "picList": []wire.Message{}, "fileList": []wire.Message{},
	}
	body, err := c.collectionRequest(ctx, uin, collectionCmdAddRichMediaCollection, wire.Message{
		"addRichMediaCollection": wire.Message{
			"commonInfo": commonInfo, "richMediaSummary": richMediaSummary,
			"richMediaContent": richMediaContent, "needShareUrl": options.NeedShareURL,
		},
	})
	if err != nil {
		return nil, err
	}
	rsp := collectionChild(body, "addRichMediaCollection")
	return &CollectionCreateResult{
		CID: collectionString(rsp, "cid"), ModifyTime: collectionInt64(rsp, "modifyTime"),
		ShareURL: collectionString(rsp, "shareUrl"),
	}, nil
}

// CreateCollectionMediaItem is the reserved entry point for creating an image,
// file, video, or audio collection item through Weiyun upload. Acidify 2.0 has
// not implemented the upload pipeline yet, so this always returns
// ErrCollectionMediaUploadUnsupported.
func (c *Client) CreateCollectionMediaItem(ctx context.Context, media CollectionMediaAttachment, customGroupID int32) (*CollectionCreateResult, error) {
	if err := ensureNoCollectionMediaUploads([]CollectionMediaAttachment{media}); err != nil {
		return nil, err
	}
	return nil, ErrCollectionMediaUploadUnsupported
}

// EditCollectionItem modifies an existing item's metadata, summary, and
// content (cmd 20012). Local media uploads currently return
// ErrCollectionMediaUploadUnsupported.
func (c *Client) EditCollectionItem(ctx context.Context, uin string, item CollectionItem, content CollectionContent, mediaUploads []CollectionMediaAttachment) (*CollectionEditResult, error) {
	if item.CID == "" {
		return nil, errors.New("cid must not be empty")
	}
	if err := ensureNoCollectionMediaUploads(mediaUploads); err != nil {
		return nil, err
	}
	info, err := collectionItemToReq(item)
	if err != nil {
		return nil, err
	}
	contentReq, err := collectionContentToReq(content)
	if err != nil {
		return nil, err
	}
	body, err := c.collectionRequest(ctx, uin, collectionCmdModCollection, wire.Message{
		"modCollection": wire.Message{"info": info, "content": contentReq},
	})
	if err != nil {
		return nil, err
	}
	rsp := collectionChild(body, "modCollection")
	return &CollectionEditResult{ModifyTime: collectionInt64(rsp, "modifyTime")}, nil
}

// DeleteCollectionItems deletes one or more collection items by cid (cmd
// 20002). An empty cid list returns an empty result without a request.
func (c *Client) DeleteCollectionItems(ctx context.Context, uin string, cids []string) (*CollectionDeleteResult, error) {
	if len(cids) == 0 {
		return &CollectionDeleteResult{Results: []int32{}}, nil
	}
	cidList := append([]string(nil), cids...)
	body, err := c.collectionRequest(ctx, uin, collectionCmdDelCollection, wire.Message{
		"delCollection": wire.Message{"cidList": cidList},
	})
	if err != nil {
		return nil, err
	}
	rsp := collectionChild(body, "delCollection")
	return &CollectionDeleteResult{Results: collectionInt32Values(rsp, "results")}, nil
}
