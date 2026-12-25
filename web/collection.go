package web

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net/http"
	"reflect"
	"regexp"
	"strconv"
	"time"

	schemas "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

const (
	collectionOperationID = 20000
	collectionTicketType  = 27
	collectionAppID       = 5004
	collectionPageSize    = 50
	collectionMaxCount    = 500
	collectionMaxPages    = 100
	collectionResponseMax = 16 * 1024 * 1024
)

var collectionMagic = []byte{0x20, 0x13, 0x03, 0x29}
var collectionVersion = []byte{0x00, 0x01}
var collectionUINPattern = regexp.MustCompile(`^[1-9]\d*$`)

// CollectionOptions controls filtering and result count. Category zero returns
// every category; Count zero selects 50.
type CollectionOptions struct {
	Category uint32
	Count    int
}

// CollectionAuthor identifies the author/source of a collection item.
type CollectionAuthor struct {
	Type      uint32 `json:"type"`
	NumID     string `json:"numId"`
	StrID     string `json:"strId"`
	GroupID   string `json:"groupId"`
	GroupName string `json:"groupName"`
	UID       string `json:"uid"`
}

// CollectionItem is the public, JSON-safe collection item representation.
type CollectionItem struct {
	CID           string           `json:"cid"`
	Type          uint32           `json:"type"`
	Status        uint32           `json:"status"`
	Author        CollectionAuthor `json:"author"`
	BID           uint32           `json:"bid"`
	Category      uint32           `json:"category"`
	CreateTime    string           `json:"createTime"`
	CollectTime   string           `json:"collectTime"`
	ModifyTime    string           `json:"modifyTime"`
	Sequence      string           `json:"sequence"`
	ShareURL      string           `json:"shareUrl"`
	CustomGroupID uint32           `json:"customGroupId"`
	SecurityBeat  bool             `json:"securityBeat"`
	Summary       JSONObject       `json:"summary"`
}

// CollectionSearchList contains matched items and the cursor for the last
// item actually returned (not a truncated, unreturned item).
type CollectionSearchList struct {
	CollectionItemList []CollectionItem `json:"collectionItemList"`
	HasMore            bool             `json:"hasMore"`
	BottomTimeStamp    string           `json:"bottomTimeStamp"`
}

// CollectionListResult is the normalized Weiyun collection result.
type CollectionListResult struct {
	ErrCode              int                  `json:"errCode"`
	ErrMsg               string               `json:"errMsg"`
	CollectionSearchList CollectionSearchList `json:"collectionSearchList"`
}

func encodeCollectionEnvelope(head, body []byte) ([]byte, error) {
	total := 16 + len(head) + len(body)
	if total > math.MaxUint32 || len(body) > math.MaxUint32 {
		return nil, errors.New("collection request is too large")
	}
	out := make([]byte, total)
	copy(out[0:4], collectionMagic)
	copy(out[4:6], collectionVersion)
	binary.BigEndian.PutUint32(out[6:10], uint32(total))
	binary.BigEndian.PutUint32(out[10:14], uint32(len(body)))
	binary.BigEndian.PutUint16(out[14:16], 0)
	copy(out[16:], head)
	copy(out[16+len(head):], body)
	return out, nil
}

func decodeCollectionEnvelope(data []byte) (wire.Message, wire.Message, error) {
	if len(data) <= 16 {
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
	if bodyLength == 0 || bodyLength >= total-16 {
		return nil, nil, errors.New("collection response has invalid body length")
	}
	bodyOffset := total - bodyLength
	head, err := wire.Unmarshal(schemas.CollectionCollectionResponseHeadSchema, data[16:bodyOffset])
	if err != nil {
		return nil, nil, fmt.Errorf("collection response head: %w", err)
	}
	body, err := wire.Unmarshal(schemas.CollectionCollectionResponseBodySchema, data[bodyOffset:])
	if err != nil {
		return nil, nil, fmt.Errorf("collection response body: %w", err)
	}
	return head, body, nil
}

func collectionRequestBytes(uin uint64, pskey string, sequence uint32, timestamp uint64) ([]byte, error) {
	head, err := wire.Marshal(schemas.CollectionCollectionRequestHeadSchema, wire.Message{
		"uin": uin, "sequence": sequence, "commandType": uint32(1), "operationId": uint32(collectionOperationID),
		"clientVersion": uint64(0x6105f5e164f), "platform": uint32(4), "ticketType": uint32(collectionTicketType),
		"reserved": uint32(0), "ticket": pskey, "field14": uint32(8), "field15": uint32(9),
	})
	if err != nil {
		return nil, err
	}
	body, err := wire.Marshal(schemas.CollectionCollectionRequestBodySchema, wire.Message{
		"operation": wire.Message{"getCollectionList": wire.Message{
			"field1": uint32(0), "field2": uint32(0), "field3": uint32(0), "timeStamp": timestamp,
			"orderType": uint32(2), "groupId": uint64(0), "count": uint32(collectionPageSize),
			"searchDown": uint32(1), "field9": uint32(0),
		}},
	})
	if err != nil {
		return nil, err
	}
	return encodeCollectionEnvelope(head, body)
}

func wireUint32(message wire.Message, key string) uint32 {
	value, _ := message[key].(uint32)
	return value
}

func wireUint64(message wire.Message, key string) uint64 {
	value, _ := message[key].(uint64)
	return value
}

func wireString(message wire.Message, key string) string {
	value, _ := message[key].(string)
	return value
}

func wireBool(message wire.Message, key string) bool {
	value, _ := message[key].(bool)
	return value
}

func collectionJSONSafe(value any) (any, error) {
	switch v := value.(type) {
	case nil:
		return nil, nil
	case uint64:
		return strconv.FormatUint(v, 10), nil
	case int64:
		return strconv.FormatInt(v, 10), nil
	case float64:
		if math.IsInf(v, 0) || math.IsNaN(v) {
			return nil, errors.New("collection response contains a non-finite number")
		}
		return v, nil
	case float32:
		if math.IsInf(float64(v), 0) || math.IsNaN(float64(v)) {
			return nil, errors.New("collection response contains a non-finite number")
		}
		return v, nil
	case []byte:
		return base64.StdEncoding.EncodeToString(v), nil
	case wire.Message:
		out := JSONObject{}
		for key, field := range v {
			if key == wire.UnknownKey {
				continue
			}
			mapped, err := collectionJSONSafe(field)
			if err != nil {
				return nil, err
			}
			out[key] = mapped
		}
		return out, nil
	case []wire.Message:
		out := make([]any, len(v))
		for i := range v {
			mapped, err := collectionJSONSafe(v[i])
			if err != nil {
				return nil, err
			}
			out[i] = mapped
		}
		return out, nil
	}
	rv := reflect.ValueOf(value)
	if rv.IsValid() && (rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array) {
		out := make([]any, rv.Len())
		for i := 0; i < rv.Len(); i++ {
			mapped, err := collectionJSONSafe(rv.Index(i).Interface())
			if err != nil {
				return nil, err
			}
			out[i] = mapped
		}
		return out, nil
	}
	switch value.(type) {
	case string, bool, uint32, int32, uint16, int16, uint8, int8, uint, int:
		return value, nil
	default:
		return nil, fmt.Errorf("collection response contains unsupported value type: %T", value)
	}
}

func summaryField(summary wire.Message, key string) (any, error) {
	value, exists := summary[key]
	if !exists {
		return nil, nil
	}
	return collectionJSONSafe(value)
}

func mapCollectionItem(item wire.Message) (CollectionItem, error) {
	cid := wireString(item, "cid")
	if cid == "" {
		return CollectionItem{}, errors.New("collection item is missing cid")
	}
	authorValue, exists := item["author"]
	author, ok := authorValue.(wire.Message)
	if !exists || !ok {
		return CollectionItem{}, fmt.Errorf("collection item %s is missing author", cid)
	}
	modifyTime, exists := item["modifyTime"].(uint64)
	if !exists || modifyTime == 0 {
		return CollectionItem{}, fmt.Errorf("collection item %s is missing modifyTime", cid)
	}
	summary, _ := item["summary"].(wire.Message)
	mappedSummary := JSONObject{}
	for _, key := range []string{"linkSummary", "gallerySummary", "audioSummary", "videoSummary", "fileSummary", "locationSummary"} {
		mapped, err := summaryField(summary, key)
		if err != nil {
			return CollectionItem{}, err
		}
		mappedSummary[key] = mapped
	}
	if text, ok := summary["textSummary"].(wire.Message); ok {
		mappedSummary["textSummary"] = JSONObject{"text": wireString(text, "text"), "truncated": wireBool(text, "truncated")}
	} else {
		mappedSummary["textSummary"] = nil
	}
	if rich, ok := summary["richMediaSummary"].(wire.Message); ok {
		pictures, err := collectionJSONSafe(rich["picList"])
		if err != nil {
			return CollectionItem{}, err
		}
		if pictures == nil {
			pictures = []any{}
		}
		mappedSummary["richMediaSummary"] = JSONObject{
			"title": wireString(rich, "title"), "subTitle": wireString(rich, "subTitle"), "brief": wireString(rich, "brief"),
			"picList": pictures, "contentType": wireUint32(rich, "contentType"), "originalUri": wireString(rich, "originalUri"),
			"publisher": wireString(rich, "publisher"), "richMediaVersion": wireUint32(rich, "richMediaVersion"),
		}
	} else {
		mappedSummary["richMediaSummary"] = nil
	}
	return CollectionItem{
		CID: cid, Type: wireUint32(item, "type"), Status: wireUint32(item, "status"),
		Author: CollectionAuthor{Type: wireUint32(author, "type"), NumID: strconv.FormatUint(wireUint64(author, "numId"), 10), StrID: wireString(author, "strId"), GroupID: strconv.FormatUint(wireUint64(author, "groupId"), 10), GroupName: wireString(author, "groupName"), UID: wireString(author, "uid")},
		BID:    wireUint32(item, "bid"), Category: wireUint32(item, "category"),
		CreateTime: strconv.FormatUint(wireUint64(item, "createTime"), 10), CollectTime: strconv.FormatUint(wireUint64(item, "collectTime"), 10),
		ModifyTime: strconv.FormatUint(modifyTime, 10), Sequence: strconv.FormatUint(wireUint64(item, "sequence"), 10),
		ShareURL: wireString(item, "shareUrl"), CustomGroupID: wireUint32(item, "customGroupId"), SecurityBeat: wireBool(item, "securityBeat"), Summary: mappedSummary,
	}, nil
}

func collectionPage(body wire.Message) (wire.Message, error) {
	operation, ok := body["operation"].(wire.Message)
	if !ok {
		return nil, errors.New("collection response is missing operation")
	}
	page, ok := operation["getCollectionList"].(wire.Message)
	if !ok {
		return nil, errors.New("collection response is missing operation 20000")
	}
	return page, nil
}

// GetCollectionList retrieves collection items through collector.weiyun.com.
// p_skey is obtained from the provider's weiyun.com cookie domain.
func (c *Client) GetCollectionList(ctx context.Context, uin string, options CollectionOptions) (*CollectionListResult, error) {
	if !collectionUINPattern.MatchString(uin) {
		return nil, errors.New("collection uin must be a positive uint64")
	}
	uin64, err := strconv.ParseUint(uin, 10, 64)
	if err != nil {
		return nil, errors.New("collection uin must be a positive uint64")
	}
	count := options.Count
	if count == 0 {
		count = collectionPageSize
	}
	if count < 1 || count > collectionMaxCount {
		return nil, fmt.Errorf("collection count must be between 1 and %d", collectionMaxCount)
	}
	cookies, err := c.getCookies(ctx, "weiyun.com")
	if err != nil {
		return nil, err
	}
	pskey := cookies["p_skey"]
	if pskey == "" {
		return nil, errors.New("collection p_skey is empty")
	}
	operationContext, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	started := c.now()
	matched := make([]CollectionItem, 0, count+1)
	seen := make(map[string]bool)
	sequence := uint32(1)
	timestamp := uint64(math.MaxUint64)
	serverHasMore := true
	errMsg := ""
	targetMatchCount := count
	if options.Category != 0 {
		targetMatchCount++
	}
	for pages := 0; len(matched) < targetMatchCount && serverHasMore; pages++ {
		if pages >= collectionMaxPages {
			return nil, fmt.Errorf("collection pagination exceeded %d pages", collectionMaxPages)
		}
		remaining := 60*time.Second - c.now().Sub(started)
		if remaining <= 0 {
			return nil, errors.New("collection pagination exceeded 60000ms")
		}
		timeout := 10 * time.Second
		if remaining < timeout {
			timeout = remaining
		}
		request, err := collectionRequestBytes(uin64, pskey, sequence, timestamp)
		if err != nil {
			return nil, err
		}
		headers := http.Header{
			"Content-Type": {"application/octet-stream"},
			"Cookie":       {fmt.Sprintf("uin=%s;vt=27;vi=%s;appid=5004", uin, pskey)},
			"Host":         {"collector.weiyun.com"}, "Range": {"bytes=0-"},
		}
		responseBytes, err := c.do(operationContext, http.MethodPost, c.endpoints.CollectionURL, request, headers, requestOptions{timeout: timeout, maxBytes: collectionResponseMax})
		if err != nil {
			return nil, err
		}
		if c.now().Sub(started) >= 60*time.Second {
			return nil, errors.New("collection pagination exceeded 60000ms")
		}
		head, body, err := decodeCollectionEnvelope(responseBytes)
		if err != nil {
			return nil, err
		}
		retCode, _ := head["retCode"].(int32)
		if retCode != 0 {
			message := wireString(head, "retMsg")
			if message == "" {
				message = wireString(head, "promptMsg")
			}
			if message == "" {
				message = "unknown error"
			}
			return nil, fmt.Errorf("collection service error %d: %s", retCode, message)
		}
		errMsg = wireString(head, "retMsg")
		page, err := collectionPage(body)
		if err != nil {
			return nil, err
		}
		wireItems, _ := page["items"].([]wire.Message)
		serverHasMore = wireUint32(page, "reachedBottom") == 0
		var nextTimestamp uint64
		for _, wireItem := range wireItems {
			item, err := mapCollectionItem(wireItem)
			if err != nil {
				return nil, err
			}
			modifyTime := wireUint64(wireItem, "modifyTime")
			if nextTimestamp == 0 || modifyTime < nextTimestamp {
				nextTimestamp = modifyTime
			}
			if seen[item.CID] {
				continue
			}
			seen[item.CID] = true
			if options.Category == 0 || item.Category == options.Category {
				matched = append(matched, item)
			}
		}
		if len(matched) >= targetMatchCount || !serverHasMore {
			break
		}
		if len(wireItems) == 0 || nextTimestamp == 0 {
			return nil, errors.New("collection pagination made no progress while more data was reported")
		}
		if nextTimestamp >= timestamp {
			return nil, fmt.Errorf("collection pagination cursor did not decrease: %d", nextTimestamp)
		}
		timestamp = nextTimestamp
		sequence++
	}
	items := matched
	if len(items) > count {
		items = items[:count]
	}
	bottom := uint64(0)
	for _, item := range items {
		modifyTime, _ := strconv.ParseUint(item.ModifyTime, 10, 64)
		if bottom == 0 || modifyTime < bottom {
			bottom = modifyTime
		}
	}
	hasMore := len(matched) > count
	if options.Category == 0 {
		hasMore = serverHasMore || hasMore
	}
	return &CollectionListResult{ErrMsg: errMsg, CollectionSearchList: CollectionSearchList{CollectionItemList: items, HasMore: hasMore, BottomTimeStamp: strconv.FormatUint(bottom, 10)}}, nil
}
