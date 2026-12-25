package ext

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

const UnidirectionalFriendListWireName = "MQUpdateSvc_com_qq_ti.web.OidbSvc.0xe17_0"

type UnidirectionalFriendEntry map[string]any

func BuildGetUnidirectionalFriendList(deps *Context) ([]byte, error) {
	uin, err := deps.SelfUIN()
	if err != nil {
		return nil, err
	}
	// Keep JSON.stringify's insertion order from the source request.
	jsonBody := fmt.Sprintf(`{"uint64_uin":"%d","uint64_top":0,"uint32_req_num":99,"bytes_cookies":""}`, uin)
	return wire.Marshal(proton.OidbActionsBaseOidb0xe17ReqSchema, wire.Message{"subCommand": uint32(0), "jsonBody": jsonBody})
}

func InvokeGetUnidirectionalFriendList(ctx context.Context, deps *Context, timeout ...time.Duration) ([]UnidirectionalFriendEntry, error) {
	body, err := BuildGetUnidirectionalFriendList(deps)
	if err != nil {
		return nil, err
	}
	result, err := deps.SendRawPacket(ctx, UnidirectionalFriendListWireName, body, timeout...)
	if err != nil {
		return nil, err
	}
	if !result.Success {
		message := result.ErrorMessage
		if message == "" {
			message = "unknown transport error"
		}
		return nil, fmt.Errorf("%s transport failed: %s", UnidirectionalFriendListWireName, message)
	}
	if !result.GotResponse || len(result.ResponseData) == 0 {
		return nil, fmt.Errorf("%s response is empty", UnidirectionalFriendListWireName)
	}
	response, err := wire.Unmarshal(proton.OidbActionsBaseOidb0xe17RespSchema, result.ResponseData)
	if err != nil {
		return nil, err
	}
	if code := int64(Uint32(response, "errorCode")); code != 0 {
		return nil, &OidbError{Code: code, ServerMsg: String(response, "errorMessage"), Command: 0xe17, SubCommand: 0}
	}
	jsonBody := String(response, "jsonBody")
	if jsonBody == "" {
		return nil, fmt.Errorf("get unidirectional friend list empty")
	}
	var parsed any
	if err := json.Unmarshal([]byte(jsonBody), &parsed); err != nil {
		return nil, err
	}
	object, ok := parsed.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("get unidirectional friend list invalid response")
	}
	status, _ := object["ActionStatus"].(string)
	code, codeOK := object["ErrorCode"].(float64)
	if status != "OK" || !codeOK || code != 0 {
		codeText := "missing"
		if codeOK {
			codeText = fmt.Sprint(code)
		}
		message, _ := object["ErrorInfo"].(string)
		return nil, fmt.Errorf("%s", strings.TrimSpace(fmt.Sprintf("get unidirectional friend list failed: %s %s", codeText, message)))
	}
	list, ok := object["rpt_block_list"].([]any)
	if !ok {
		return nil, fmt.Errorf("get unidirectional friend list invalid block list")
	}
	entries := make([]UnidirectionalFriendEntry, 0, len(list))
	for _, item := range list {
		entry, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("get unidirectional friend list invalid block list")
		}
		entries = append(entries, UnidirectionalFriendEntry(entry))
	}
	return entries, nil
}
