package ext

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

type SetFriendRemarkParams struct {
	UserID uint64
	Remark string
	// TargetUID is optional; Invoke resolves UserID when it is empty.
	TargetUID string
}

type FriendRemarkResult struct {
	TargetUID string
	TargetUIN uint64
	Remark    string
}

func decodeFriendRemarkResult(body wire.Message) (FriendRemarkResult, error) {
	if errorBody := Message(body, "error"); errorBody != nil {
		code := Int64(errorBody, "code")
		message := String(errorBody, "message")
		if code != 0 {
			return FriendRemarkResult{}, &OidbError{Code: code, ServerMsg: message, Command: 0x912e, SubCommand: 0}
		}
		suffix := ""
		if message != "" {
			suffix = " (" + message + ")"
		}
		return FriendRemarkResult{}, fmt.Errorf("invalid friend remark response: error result has no failure code%s", suffix)
	}
	result := Message(body, "result")
	if result == nil {
		return FriendRemarkResult{}, fmt.Errorf("invalid friend remark response: missing result")
	}
	target := Message(result, "target")
	decoded := FriendRemarkResult{
		TargetUID: String(target, "targetUid"), TargetUIN: Uint64(target, "targetUin"), Remark: String(result, "remark"),
	}
	if decoded.TargetUIN > maxSafeInteger {
		return FriendRemarkResult{}, fmt.Errorf("invalid friend remark response: invalid target UIN %d", decoded.TargetUIN)
	}
	return decoded, nil
}

var SetFriendRemark = func() *RawExtensionService[*Context, SetFriendRemarkParams, FriendRemarkResult, NoOutput] {
	service := NewRawExtensionService[*Context, SetFriendRemarkParams, FriendRemarkResult, NoOutput](NewOidbCallSpec(0x912e, 0,
		proton.OidbActionsBaseOidbSetFriendRemarkSchema, proton.OidbActionsBaseOidbSetFriendRemarkResponseSchema,
		func(_ context.Context, _ *Context, p SetFriendRemarkParams) (wire.Message, error) {
			return wire.Message{
				"change": wire.Message{"target": wire.Message{"targetUid": p.TargetUID}, "remark": p.Remark},
				"scene":  uint32(0),
			}, nil
		},
		func(_ context.Context, _ *Context, body wire.Message) (FriendRemarkResult, error) {
			return decodeFriendRemarkResult(body)
		}))
	service.InvokeFunc = func(ctx context.Context, deps *Context, p SetFriendRemarkParams, timeout ...time.Duration) (NoOutput, error) {
		if p.TargetUID == "" {
			uid, err := deps.ResolveUserUID(ctx, p.UserID)
			if err != nil {
				return NoOutput{}, err
			}
			p.TargetUID = uid
		}
		decoded, err := InvokeOidb(ctx, deps, service.Spec, p, timeout...)
		if err != nil {
			return NoOutput{}, err
		}
		if decoded.TargetUID != p.TargetUID {
			shown := decoded.TargetUID
			if shown == "" {
				shown = "(missing)"
			}
			return NoOutput{}, fmt.Errorf("friend remark response target mismatch: expected UID %s, got %s", p.TargetUID, shown)
		}
		if decoded.TargetUIN > 0 && decoded.TargetUIN != p.UserID {
			return NoOutput{}, fmt.Errorf("friend remark response target mismatch: expected UIN %d, got %d", p.UserID, decoded.TargetUIN)
		}
		if decoded.Remark != p.Remark {
			return NoOutput{}, fmt.Errorf("friend remark response value does not match the requested remark")
		}
		if identity, identityErr := requireIdentity(deps); identityErr == nil {
			uin := decoded.TargetUIN
			if uin == 0 {
				uin = p.UserID
			}
			deps.localError("local identity synchronization failed after confirmed friend remark update", identity.UpdateFriendRemark(decoded.TargetUID, uin, decoded.Remark))
		} else {
			deps.localError("local identity synchronization failed after confirmed friend remark update", identityErr)
		}
		return NoOutput{}, nil
	}
	return service
}()

// InvokeSetFriendRemark is the error-only form of SetFriendRemark.Invoke.
func InvokeSetFriendRemark(ctx context.Context, deps *Context, p SetFriendRemarkParams, timeout ...time.Duration) error {
	_, err := SetFriendRemark.Invoke(ctx, deps, p, timeout...)
	return err
}

type ClearFriendRemarkParams struct{ UserID uint64 }

var ClearFriendRemark = ackService(0x912f, 0, proton.OidbActionsBaseOidbClearFriendRemarkSchema,
	func(ctx context.Context, deps *Context, p ClearFriendRemarkParams) (wire.Message, error) {
		uid, err := deps.ResolveUserUID(ctx, p.UserID)
		if err != nil {
			return nil, err
		}
		return wire.Message{"target": wire.Message{"targetUid": uid}}, nil
	})

type DeleteFriendParams struct {
	UserID uint64
	Block  bool
}

var DeleteFriend = ackService(0x126b, 0, proton.OidbActionsBaseOidbDeleteFriendSchema,
	func(ctx context.Context, deps *Context, p DeleteFriendParams) (wire.Message, error) {
		uid, err := deps.ResolveUserUID(ctx, p.UserID)
		if err != nil {
			return nil, err
		}
		return wire.Message{"field1": wire.Message{
			"targetUid": uid,
			"field2": wire.Message{
				"field1": uint32(130), "field2": uint32(109),
				"field3": wire.Message{"field1": uint32(8), "field2": uint32(8), "field3": uint32(50)},
			},
			"block": p.Block, "field4": true,
		}}, nil
	})

var digitsOnly = regexp.MustCompile(`^\d+$`)

type HandleFriendRequestParams struct {
	UIDOrFlag string
	Approve   bool
}

var HandleFriendRequest = ackService(0xb5d, 44, proton.OidbActionsBaseOidbFriendRequestActionSchema,
	func(ctx context.Context, deps *Context, p HandleFriendRequestParams) (wire.Message, error) {
		uid := p.UIDOrFlag
		if digitsOnly.MatchString(uid) {
			uin, err := strconv.ParseUint(uid, 10, 64)
			if err != nil {
				return nil, err
			}
			uid, err = deps.ResolveUserUID(ctx, uin)
			if err != nil {
				return nil, err
			}
		}
		accept := uint32(5)
		if p.Approve {
			accept = 3
		}
		return wire.Message{"accept": accept, "targetUid": uid}, nil
	})

type GetDoubtBuddyReqParams struct {
	Count  uint32
	Cookie string
}

type DoubtBuddyRequest struct {
	UID       string
	UserID    uint64
	Nick      string
	Source    string
	Reason    string
	Msg       string
	GroupCode string
	ReqTime   uint64
}

var doubtNumericItemSchema = wire.NewSchema("OidbDoubtItemAccountOnTag1", wire.F("uin", 1, wire.Uint64))
var doubtNumericBodySchema = wire.NewSchema("OidbDoubtGetRespAccountOnTag1Body", wire.MR("list", 1, doubtNumericItemSchema))
var doubtNumericRespSchema = wire.NewSchema("OidbDoubtGetRespAccountOnTag1",
	wire.F("status", 1, wire.Uint32), wire.M("body", 2, doubtNumericBodySchema))

var GetDoubtBuddyReq = func() *ExtensionService[*Context, GetDoubtBuddyReqParams, []DoubtBuddyRequest] {
	service := NewExtensionService(NewOidbCallSpec(0xd69, 0,
		proton.OidbActionsDoubtBuddyOidbDoubtGetReqSchema, proton.OidbActionsDoubtBuddyOidbDoubtGetRespSchema,
		func(_ context.Context, _ *Context, p GetDoubtBuddyReqParams) (wire.Message, error) {
			return wire.Message{"field1": uint32(1), "inner": wire.Message{"num": p.Count, "uk": p.Cookie}}, nil
		},
		func(_ context.Context, _ *Context, body wire.Message) ([]DoubtBuddyRequest, error) {
			requests := []DoubtBuddyRequest{}
			for _, item := range Messages(Message(body, "body"), "list") {
				groupCode := ""
				if Uint64(item, "groupCode") != 0 {
					groupCode = strconv.FormatUint(Uint64(item, "groupCode"), 10)
				}
				requests = append(requests, DoubtBuddyRequest{
					UID: String(item, "uid"), UserID: Uint64(item, "uin"), Nick: String(item, "nick"),
					Source: String(item, "source"), Reason: String(item, "reason"), Msg: String(item, "msg"),
					GroupCode: groupCode, ReqTime: Uint64(item, "reqTime"),
				})
			}
			return requests, nil
		}))
	service.Spec.UINForm = true
	standardDecode := service.Spec.Decode
	service.Spec.Decode = func(payload []byte) (OidbEnvelope, error) {
		decoded, err := standardDecode(payload)
		if err != nil {
			return OidbEnvelope{}, err
		}
		numeric, err := DecodeOidbEnvelope(doubtNumericRespSchema, payload)
		if err != nil {
			return OidbEnvelope{}, err
		}
		items := Messages(Message(decoded.Body, "body"), "list")
		numericItems := Messages(Message(numeric.Body, "body"), "list")
		for i, item := range items {
			if i < len(numericItems) {
				item["uin"] = Uint64(numericItems[i], "uin")
			}
		}
		return decoded, nil
	}
	return service
}()

type ApproveDoubtBuddyReqParams struct{ UID string }

var ApproveDoubtBuddyReq = ackService(0xd72, 0, proton.OidbActionsDoubtBuddyOidbDoubtApprovalReqSchema,
	func(ctx context.Context, deps *Context, p ApproveDoubtBuddyReqParams) (wire.Message, error) {
		if strings.TrimSpace(p.UID) == "" {
			return nil, fmt.Errorf("cannot approve doubt request: applicant uid is unavailable")
		}
		uid, err := ResolveSelfUID(ctx, deps)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(uid) == "" {
			return nil, fmt.Errorf("cannot approve doubt request: self uid is unavailable")
		}
		return wire.Message{"selfUid": uid, "targetUid": p.UID, "field3": uint32(0), "field4": ""}, nil
	})

type RejectDoubtBuddyReqParams struct{ UID string }

var RejectDoubtBuddyReq = func() *ExtensionService[*Context, RejectDoubtBuddyReqParams, NoOutput] {
	service := ackService(0xd69, 0, proton.OidbActionsDoubtBuddyOidbDoubtDelReqSchema,
		func(_ context.Context, _ *Context, p RejectDoubtBuddyReqParams) (wire.Message, error) {
			return wire.Message{"field1": uint32(3), "inner": wire.Message{"uid": p.UID}}, nil
		})
	service.Spec.UINForm = true
	return service
}()
