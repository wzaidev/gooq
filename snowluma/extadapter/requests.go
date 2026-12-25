package extadapter

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/wzaidev/gooq/protocol/ext"
	snowprotocol "github.com/wzaidev/gooq/protocol/snowluma"
	"github.com/wzaidev/gooq/snowluma/identity"
	"github.com/wzaidev/gooq/wire"
)

const maxRequestSequence = uint64(1<<53 - 1)

// FetchGroupRequestsByUID retrieves the UID-form inbox used to correlate live
// UID-only request pushes. It deliberately performs no profile lookups.
func (a *Adapter) FetchGroupRequestsByUID(ctx context.Context, filtered bool) ([]snowprotocol.GroupRequestInfo, error) {
	if a == nil || a.runtime == nil {
		return nil, errors.New("snowluma ext requests: nil adapter")
	}
	response, err := ext.FetchGroupRequestsByUid.Invoke(ctx, a.runtime, ext.FetchGroupRequestsParams{Filtered: filtered})
	if err != nil {
		return nil, err
	}
	rawRequests := ext.Messages(response, "requests")
	requests := make([]snowprotocol.GroupRequestInfo, 0, len(rawRequests))
	observations := make([]identity.GroupRequest, 0, len(rawRequests))
	for _, raw := range rawRequests {
		request, err := a.requestFromWire(raw, filtered)
		if err != nil {
			return nil, err
		}
		requests = append(requests, request)
		observations = append(observations, identity.GroupRequest{
			GroupID: request.GroupID,
			Target: identity.Observation{
				GroupID: request.GroupID, UID: request.TargetUID, UIN: request.TargetUIN,
				Nickname: request.TargetName, Source: "group_request",
			},
			Invitor: identity.Observation{
				GroupID: request.GroupID, UID: request.InvitorUID, UIN: request.InvitorUIN,
				Nickname: request.InvitorName, Source: "group_request",
			},
			Operator: identity.Observation{
				GroupID: request.GroupID, UID: request.OperatorUID, UIN: request.OperatorUIN,
				Nickname: request.OperatorName, Source: "group_request",
			},
		})
	}
	if err := a.identity.RememberGroupRequests(observations); err != nil {
		return nil, fmt.Errorf("snowluma ext requests: remember request identities: %w", err)
	}
	return requests, nil
}

func (a *Adapter) requestFromWire(raw wire.Message, filtered bool) (snowprotocol.GroupRequestInfo, error) {
	group := ext.Message(raw, "group")
	target := ext.Message(raw, "target")
	invitor := ext.Message(raw, "invitor")
	operator := ext.Message(raw, "operatorUser")
	groupID := uint64(ext.Uint32(group, "groupUin"))
	sequence := ext.Uint64(raw, "sequence")
	if sequence == 0 || sequence > maxRequestSequence {
		return snowprotocol.GroupRequestInfo{}, fmt.Errorf("snowluma ext requests: invalid group-request sequence: group=%d sequence=%d", groupID, sequence)
	}
	eventType := uint64(ext.Uint32(raw, "eventType"))
	request := snowprotocol.GroupRequestInfo{
		GroupID: groupID, GroupName: ext.String(group, "groupName"),
		TargetUID: ext.String(target, "uid"), TargetUIN: uint64(ext.Uint32(target, "uin")), TargetName: ext.String(target, "name"),
		InvitorUID: ext.String(invitor, "uid"), InvitorUIN: uint64(ext.Uint32(invitor, "uin")), InvitorName: ext.String(invitor, "name"),
		OperatorUID: ext.String(operator, "uid"), OperatorUIN: uint64(ext.Uint32(operator, "uin")), OperatorName: ext.String(operator, "name"),
		Sequence: sequence, State: ext.Uint32(raw, "state"), EventType: eventType,
		Comment: ext.String(raw, "comment"), Filtered: filtered,
		OperateTransInfo: append([]byte(nil), ext.Bytes(raw, "operateTransInfo")...),
	}
	if notifyType, known := ext.GroupRequestNotifyType(uint32(eventType)); known {
		request.NotifyType = new(uint32)
		*request.NotifyType = notifyType
	}
	request.TargetUIN = a.requestUIN(request.TargetUIN, request.TargetUID, groupID)
	request.InvitorUIN = a.requestUIN(request.InvitorUIN, request.InvitorUID, groupID)
	request.OperatorUIN = a.requestUIN(request.OperatorUIN, request.OperatorUID, groupID)
	return request, nil
}

func (a *Adapter) requestUIN(current uint64, uid string, groupID uint64) uint64 {
	if current > 0 || uid == "" {
		return current
	}
	if uin, found := a.identity.FindUINByUID(uid, groupID); found {
		return uin
	}
	uin, _ := a.identity.FindUINByUID(uid)
	return uin
}

// ResolveGroupJoinRequest queries normal and filtered inboxes independently.
// Both must succeed; a normal-inbox hit never hides a filtered-inbox transport
// failure. The first pending match preserves normal-before-filtered winner
// ordering, exactly as the source contacts API.
func (a *Adapter) ResolveGroupJoinRequest(
	ctx context.Context,
	groupID uint64,
	uid string,
	subType snowprotocol.GroupRequestSubtype,
	invitedUID string,
) (*snowprotocol.GroupRequestInfo, error) {
	if a == nil || a.runtime == nil {
		return nil, errors.New("snowluma ext requests: resolver is unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	type result struct {
		filtered bool
		requests []snowprotocol.GroupRequestInfo
		err      error
	}
	results := make(chan result, 2)
	var wait sync.WaitGroup
	wait.Add(2)
	for _, filtered := range []bool{false, true} {
		filtered := filtered
		go func() {
			defer wait.Done()
			requests, err := a.FetchGroupRequestsByUID(ctx, filtered)
			results <- result{filtered: filtered, requests: requests, err: err}
		}()
	}
	wait.Wait()
	close(results)
	ordered := make([][]snowprotocol.GroupRequestInfo, 2)
	failures := make([]error, 2)
	for result := range results {
		index := 0
		if result.filtered {
			index = 1
		}
		ordered[index] = result.requests
		failures[index] = result.err
	}
	for index, err := range failures {
		if err != nil {
			return nil, fmt.Errorf("snowluma ext requests: fetch filtered=%t inbox: %w", index == 1, err)
		}
	}
	for _, requests := range ordered {
		for i := range requests {
			request := &requests[i]
			if request.GroupID != groupID || request.State != 1 {
				continue
			}
			requestSubType, supported := snowprotocol.GroupRequestSubType(request.EventType)
			if !supported || requestSubType != subType {
				continue
			}
			matched := request.TargetUID == uid
			if subType == snowprotocol.GroupRequestInvite {
				matched = request.InvitorUID == uid && request.TargetUID == invitedUID
			}
			if matched {
				copy := *request
				copy.OperateTransInfo = append([]byte(nil), request.OperateTransInfo...)
				return &copy, nil
			}
		}
	}
	return nil, nil
}
