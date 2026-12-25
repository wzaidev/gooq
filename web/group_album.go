package web

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
)

const (
	albumDefaultSliceSize = 16384
	albumVideoMaxBytes    = int64(1536 * 1024 * 1024)
)

// GroupAlbumInfo describes one album while preserving unknown upstream fields.
type GroupAlbumInfo struct {
	ID         string
	Name       string
	PicNum     int64
	CreateTime int64
	Raw        JSONObject
}

// GroupAlbumListResult is the data object returned by qun_list_album_v2.
type GroupAlbumListResult struct {
	Albums []GroupAlbumInfo
	Raw    JSONObject
}

// GetGroupAlbumList lists up to 1000 albums in a group. A valid response object
// without a data member returns (nil, nil), matching the source API's undefined.
func (c *Client) GetGroupAlbumList(ctx context.Context, groupID, uin string) (*GroupAlbumListResult, error) {
	cookies, err := c.getCookies(ctx, "qzone.qq.com")
	if err != nil {
		return nil, err
	}
	query := url.Values{
		"random": {"7570"}, "g_tk": {BKN(cookies)}, "format": {"json"}, "inCharset": {"utf-8"}, "outCharset": {"utf-8"},
		"qua": {"V1_IPH_SQ_6.2.0_0_HDBM_T"}, "cmd": {"qunGetAlbumList"}, "qunId": {groupID}, "qunid": {groupID},
		"start": {"0"}, "num": {"1000"}, "uin": {uin}, "getMemberRole": {"0"},
	}
	value, err := c.json(ctx, http.MethodGet, withQuery(endpoint(c.endpoints.QzoneH5, "/proxy/domain/u.photo.qzone.qq.com/cgi-bin/upp/qun_list_album_v2"), query), nil, cookieHeader(cookies), requestOptions{})
	if err != nil {
		return nil, err
	}
	response, ok := object(value)
	if !ok {
		return nil, errors.New("invalid response from qzone api")
	}
	if _, exists := response["data"]; !exists {
		// The TypeScript API resolves to undefined when a valid response object
		// has no data member. A nil result with nil error is Go's closest match
		// without changing the existing method signature.
		return nil, nil
	}
	data, ok := childObject(response, "data")
	if !ok {
		return nil, errors.New("group album list response data is not an object")
	}
	entries, ok := array(data["album"])
	if !ok {
		return nil, errors.New("group album list response is missing album array")
	}
	albums := make([]GroupAlbumInfo, 0, len(entries))
	for index, entry := range entries {
		album, ok := object(entry)
		if !ok {
			return nil, fmt.Errorf("group album %d must be an object", index)
		}
		id, err := requiredString(album, "id")
		if err != nil {
			return nil, err
		}
		name, err := requiredString(album, "name")
		if err != nil {
			return nil, err
		}
		picNum, err := optionalInt(album, "picNum", 0)
		if err != nil {
			return nil, err
		}
		createTime, err := optionalInt(album, "createTime", 0)
		if err != nil {
			return nil, err
		}
		albums = append(albums, GroupAlbumInfo{ID: id, Name: name, PicNum: picNum, CreateTime: createTime, Raw: album})
	}
	return &GroupAlbumListResult{Albums: albums, Raw: data}, nil
}

func albumCookie(uin, skey, pskey string) string {
	return "p_uin=o" + uin + "; p_skey=" + pskey + "; skey=" + skey + "; uin=o" + uin
}

func albumHeader(uin, skey, pskey, contentType string) http.Header {
	h := make(http.Header)
	h.Set("Cookie", albumCookie(uin, skey, pskey))
	if contentType != "" {
		h.Set("Content-Type", contentType)
	}
	return h
}

func albumGTK(skey, pskey string) string {
	return BKN(map[string]string{"skey": skey, "p_skey": pskey})
}

type albumSliceSession struct {
	session   string
	sliceSize int
	timestamp int64
}

type albumSliceBiz struct {
	vid      string
	photoID  string
	photoURL string
}

type albumUploadResponse struct {
	Ret     int64
	Message string
	Data    JSONObject
}

func parseAlbumUploadResponse(value any) (*albumUploadResponse, error) {
	response, ok := object(value)
	if !ok {
		return nil, errors.New("group album upload returned a non-object response")
	}
	ret, ok := int64Value(response["ret"])
	if !ok {
		return nil, errors.New("group album upload response is missing integer ret")
	}
	message, _ := response["msg"].(string)
	data, _ := childObject(response, "data")
	return &albumUploadResponse{Ret: ret, Message: message, Data: data}, nil
}

func (c *Client) createAlbumSession(ctx context.Context, checksum, bkn, skey, pskey, uin string, timestamp int64, control JSONObject) (*albumSliceSession, error) {
	body, err := marshalJSON(JSONObject{"control_req": []any{control}})
	if err != nil {
		return nil, err
	}
	api := withQuery(endpoint(c.endpoints.QzoneH5, "/webapp/json/sliceUpload/FileBatchControl/"+url.PathEscape(checksum)), url.Values{"g_tk": {bkn}})
	value, err := c.json(ctx, http.MethodPost, api, body, albumHeader(uin, skey, pskey, "application/json"), requestOptions{})
	if err != nil {
		return nil, err
	}
	response, err := parseAlbumUploadResponse(value)
	if err != nil {
		return nil, err
	}
	session, _ := response.Data["session"].(string)
	if response.Ret != 0 || session == "" {
		return nil, fmt.Errorf("创建上传会话失败: %s", response.Message)
	}
	sliceSize := albumDefaultSliceSize
	if value, ok := nonNegativeSafeInteger(response.Data["slice_size"]); ok && value > 0 {
		sliceSize = int(value)
	}
	return &albumSliceSession{session: session, sliceSize: sliceSize, timestamp: timestamp}, nil
}

func albumMultipart(fields url.Values, chunk []byte) ([]byte, string, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, key := range []string{"uin", "appid", "session", "offset"} {
		if err := writer.WriteField(key, fields.Get(key)); err != nil {
			return nil, "", err
		}
	}
	part, err := writer.CreateFormFile("data", "blob")
	if err != nil {
		return nil, "", err
	}
	if _, err := part.Write(chunk); err != nil {
		return nil, "", err
	}
	for _, key := range []string{"checksum", "check_type", "retry", "seq", "end", "cmd", "slice_size", "biz_req.iUploadType"} {
		if values, exists := fields[key]; exists {
			if err := writer.WriteField(key, values[0]); err != nil {
				return nil, "", err
			}
		}
	}
	if err := writer.Close(); err != nil {
		return nil, "", err
	}
	return body.Bytes(), writer.FormDataContentType(), nil
}

func (c *Client) uploadAlbumSlices(ctx context.Context, session, appid, uploadCmd, skey, pskey, uin string, file []byte, sliceSize int, checkType int, fixedSliceField bool) (albumSliceBiz, error) {
	if sliceSize <= 0 {
		sliceSize = albumDefaultSliceSize
	}
	var last albumSliceBiz
	for sequence, offset := 0, 0; offset < len(file); sequence++ {
		end := offset + sliceSize
		if end > len(file) {
			end = len(file)
		}
		chunk := file[offset:end]
		sliceField := len(chunk)
		if fixedSliceField {
			sliceField = sliceSize
		}
		fields := url.Values{
			"uin": {uin}, "appid": {appid}, "session": {session}, "offset": {strconv.Itoa(offset)},
			"checksum": {""}, "check_type": {strconv.Itoa(checkType)}, "retry": {"0"}, "seq": {strconv.Itoa(sequence)},
			"end": {strconv.Itoa(end)}, "cmd": {"FileUpload"}, "slice_size": {strconv.Itoa(sliceField)},
		}
		if uploadCmd == "FileUpload" && appid == "qun" && checkType == 0 && !fixedSliceField {
			// Video-cover requests in SnowLuma do not include this legacy field.
		} else if uploadCmd == "FileUpload" {
			fields.Set("biz_req.iUploadType", "0")
		}
		body, contentType, err := albumMultipart(fields, chunk)
		if err != nil {
			return last, err
		}
		query := url.Values{
			"seq": {strconv.Itoa(sequence)}, "retry": {"0"}, "offset": {strconv.Itoa(offset)}, "end": {strconv.Itoa(end)},
			"total": {strconv.Itoa(len(file))}, "type": {"form"}, "g_tk": {albumGTK(skey, pskey)},
		}
		api := withQuery(endpoint(c.endpoints.QzoneH5, "/webapp/json/sliceUpload/"+uploadCmd), query)
		value, err := c.json(ctx, http.MethodPost, api, body, albumHeader(uin, skey, pskey, contentType), requestOptions{})
		if err != nil {
			return last, err
		}
		response, err := parseAlbumUploadResponse(value)
		if err != nil {
			return last, err
		}
		if response.Ret != 0 {
			return last, fmt.Errorf("分片 %d 上传失败: %s", sequence, response.Message)
		}
		biz, _ := childObject(response.Data, "biz")
		if value, _ := biz["sVid"].(string); value != "" {
			last.vid = value
		}
		if value, _ := biz["sPhotoID"].(string); value != "" {
			last.photoID = value
		}
		if value, _ := biz["sBURL"].(string); value != "" {
			last.photoURL = value
		}
		offset = end
	}
	if len(file) == 0 {
		return last, errors.New("相册分片上传不完整")
	}
	return last, nil
}

func knownAlbumImage(data []byte) bool {
	if len(data) >= 2 && ((data[0] == 0xff && data[1] == 0xd8) || (data[0] == 'B' && data[1] == 'M')) {
		return true
	}
	if len(data) >= 4 && string(data[:4]) == "\x89PNG" {
		return true
	}
	if len(data) >= 4 && string(data[:3]) == "GIF" && data[3] == '8' {
		return true
	}
	return len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP"
}

func knownISOVideo(data []byte) bool {
	return len(data) >= 8 && string(data[4:8]) == "ftyp"
}

// UploadGroupAlbumImage uploads prepared JPEG, PNG, GIF, WebP or BMP bytes
// through the slice-upload web API and validates every session/chunk
// acknowledgement. It does not acquire source strings; use
// UploadGroupAlbumImageFromSource for path, URL, base64, and data: inputs.
func (c *Client) UploadGroupAlbumImage(ctx context.Context, groupID, albumID, albumName, filename, uin string, image []byte) error {
	if !knownAlbumImage(image) {
		return errors.New("群相册上传仅支持 JPEG、PNG、GIF、WebP 或 BMP 图片")
	}
	if filename == "" {
		filename = "image.jpg"
	}
	cookies, err := c.getCookies(ctx, "qzone.qq.com")
	if err != nil {
		return err
	}
	skey, pskey := cookies["skey"], cookies["p_skey"]
	digest := md5.Sum(image)
	checksum := hex.EncodeToString(digest[:])
	timestamp := c.now().Unix()
	control := JSONObject{
		"uin": uin, "token": JSONObject{"type": 4, "data": pskey, "appid": 5}, "appid": "qun", "checksum": checksum,
		"check_type": 0, "file_len": len(image), "env": JSONObject{"refer": "qzone", "deviceInfo": "h5"}, "model": 0,
		"biz_req": JSONObject{
			"sPicTitle": filename, "sPicDesc": "", "sAlbumName": albumName, "sAlbumID": albumID,
			"iAlbumTypeID": 0, "iBitmap": 0, "iUploadType": 0, "iUpPicType": 0, "iBatchID": timestamp,
			"sPicPath": "", "iPicWidth": 0, "iPicHight": 0, "iWaterType": 0, "iDistinctUse": 0,
			"iNeedFeeds": 1, "iUploadTime": timestamp, "mapExt": JSONObject{"appid": "qun", "userid": groupID},
			"stExtendInfo": JSONObject{"mapParams": JSONObject{"photo_num": "1", "video_num": "0", "batch_num": "1"}},
		},
		"session": "", "asy_upload": 0, "cmd": "FileUpload",
	}
	session, err := c.createAlbumSession(ctx, checksum, CalculateBKN(skey), skey, pskey, uin, timestamp, control)
	if err != nil {
		return err
	}
	_, err = c.uploadAlbumSlices(ctx, session.session, "qun", "FileUpload", skey, pskey, uin, image, albumDefaultSliceSize, 0, true)
	return err
}

// GroupAlbumVideo contains prepared video bytes and their client-generated
// cover for the lower-level UploadGroupAlbumVideo API. Duration is in seconds.
// Supplying the probe result keeps this API standalone; source acquisition and
// automatic probing belong to UploadGroupAlbumVideoFromSource.
type GroupAlbumVideo struct {
	Data     []byte
	Filename string
	Duration float64
	Cover    []byte
}

// GroupAlbumVideoUploadResult contains the server-assigned video id.
type GroupAlbumVideoUploadResult struct {
	ID string `json:"id"`
}

// UploadGroupAlbumVideo uploads the video with SHA1, then a cover bound to the
// returned vid. Missing vid/photo metadata is an error, never fake success.
func (c *Client) UploadGroupAlbumVideo(ctx context.Context, groupID, albumID, albumName, uin string, video GroupAlbumVideo) (*GroupAlbumVideoUploadResult, error) {
	if int64(len(video.Data)) > albumVideoMaxBytes || knownAlbumImage(video.Data) || !knownISOVideo(video.Data) {
		return nil, errors.New("群相册视频上传仅支持 MP4 等 ISO BMFF 视频")
	}
	if len(video.Cover) == 0 {
		return nil, errors.New("无法从视频提取封面")
	}
	filename := video.Filename
	if filename == "" {
		filename = "video.mp4"
	}
	cookies, err := c.getCookies(ctx, "qzone.qq.com")
	if err != nil {
		return nil, err
	}
	skey, pskey := cookies["skey"], cookies["p_skey"]
	videoDigest := sha1.Sum(video.Data)
	videoChecksum := hex.EncodeToString(videoDigest[:])
	coverDigest := md5.Sum(video.Cover)
	coverChecksum := hex.EncodeToString(coverDigest[:])
	videoTimestamp := c.now().Unix()
	playTime := video.Duration * 1000
	videoControl := JSONObject{
		"uin": uin, "token": JSONObject{"type": 4, "data": pskey, "appid": 5}, "appid": "video_qun", "checksum": videoChecksum,
		"check_type": 1, "file_len": len(video.Data), "env": JSONObject{"refer": "qzone", "deviceInfo": "h5"}, "model": 0,
		"biz_req": JSONObject{
			"sPicTitle": filename, "sPicDesc": "", "sAlbumName": "", "sAlbumID": "", "iAlbumTypeID": 0,
			"iBitmap": 0, "iUploadType": 3, "iUpPicType": 0, "iBatchID": 0, "sPicPath": "", "iPicWidth": 0,
			"iPicHight": 0, "iWaterType": 0, "iDistinctUse": 0, "sTitle": filename, "sDesc": "", "iFlag": 0,
			"iUploadTime": videoTimestamp, "iPlayTime": playTime, "sCoverUrl": "", "iIsNew": 111,
			"iIsOriginalVideo": 0, "iIsFormatF20": 0,
			"extend_info": JSONObject{"video_type": "3", "domainid": "5", "photo_num": "0", "video_num": "1", "qun_id": groupID},
		},
		"session": "", "asy_upload": 0, "cmd": "FileUploadVideo",
	}
	videoSession, err := c.createAlbumSession(ctx, videoChecksum, albumGTK(skey, pskey), skey, pskey, uin, videoTimestamp, videoControl)
	if err != nil {
		return nil, err
	}
	videoBiz, err := c.uploadAlbumSlices(ctx, videoSession.session, "video_qun", "FileUploadVideo", skey, pskey, uin, video.Data, videoSession.sliceSize, 1, false)
	if err != nil {
		return nil, err
	}
	if videoBiz.vid == "" {
		return nil, errors.New("视频上传未返回视频 id")
	}
	coverTimestamp := c.now().Unix()
	coverControl := JSONObject{
		"uin": uin, "token": JSONObject{"type": 4, "data": pskey, "appid": 5}, "appid": "qun", "checksum": coverChecksum,
		"check_type": 0, "file_len": len(video.Cover), "env": JSONObject{"refer": "huodong", "deviceInfo": "h5"}, "model": 0,
		"biz_req": JSONObject{
			"sPicTitle": filename, "sPicDesc": "", "sAlbumName": albumName, "sAlbumID": albumID, "iAlbumTypeID": 0,
			"iBitmap": 0, "iUploadType": 2, "iUpPicType": 0, "iBatchID": videoTimestamp, "sPicPath": "", "iPicWidth": 0,
			"iPicHight": 0, "iWaterType": 0, "iDistinctUse": 0, "iNeedFeeds": 1, "iUploadTime": coverTimestamp,
			"mapExt":            JSONObject{"appid": "qun", "userid": groupID},
			"mutliPicInfo":      JSONObject{"iBatUploadNum": 1, "iCurUpload": 0, "iSuccNum": 0, "iFailNum": 0},
			"stExtendInfo":      JSONObject{"mapParams": JSONObject{"vid": videoBiz.vid, "photo_num": "0", "video_num": "1"}},
			"stExternalMapExt":  JSONObject{"is_client_upload_cover": "1", "is_pic_video_mix_feeds": "1"},
			"sExif_CameraMaker": "", "sExif_CameraModel": "", "sExif_Time": "", "sExif_LatitudeRef": "",
			"sExif_Latitude": "", "sExif_LongitudeRef": "", "sExif_Longitude": "",
		},
		"session": "", "asy_upload": 0, "cmd": "",
	}
	coverSession, err := c.createAlbumSession(ctx, coverChecksum, albumGTK(skey, pskey), skey, pskey, uin, coverTimestamp, coverControl)
	if err != nil {
		return nil, err
	}
	coverBiz, err := c.uploadAlbumSlices(ctx, coverSession.session, "qun", "FileUpload", skey, pskey, uin, video.Cover, coverSession.sliceSize, 0, false)
	if err != nil {
		return nil, err
	}
	if coverBiz.photoID == "" || coverBiz.photoURL == "" {
		return nil, errors.New("视频封面上传未返回图片 id")
	}
	return &GroupAlbumVideoUploadResult{ID: videoBiz.vid}, nil
}
