package ext

import (
	"context"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

var groupRequestNotifyTypes = map[uint32]uint32{
	0: 0, 1: 7, 2: 1, 3: 8, 6: 9, 7: 10, 8: 16, 10: 2, 11: 3, 12: 4,
	13: 11, 15: 12, 16: 13, 17: 14, 19: 15, 22: 5, 35: 6, 100: 17,
}

func GroupRequestNotifyType(eventType uint32) (uint32, bool) {
	value, ok := groupRequestNotifyTypes[eventType]
	return value, ok
}

type DecodedGroupRequestUser struct {
	UID  string
	UIN  uint32
	Name string
}

type DecodedGroupRequest struct {
	Sequence         *uint64
	EventType        *uint32
	State            *uint32
	Group            wire.Message
	Target           DecodedGroupRequestUser
	Invitor          DecodedGroupRequestUser
	OperatorUser     DecodedGroupRequestUser
	Comment          string
	OperateTransInfo []byte
}

type DecodedGroupRequestList struct {
	Requests     []DecodedGroupRequest
	Field2       *uint64
	NewLatestSeq *uint64
	Field4       *uint32
	Field5       *uint64
	Field6       *uint32
}

type FetchGroupRequestsParams struct {
	Filtered bool
	Count    *uint32
	Cursor   uint64
}

func mergeRequestUser(byUIN, byUID wire.Message) DecodedGroupRequestUser {
	name := String(byUIN, "name")
	if name == "" {
		name = String(byUID, "name")
	}
	return DecodedGroupRequestUser{UID: String(byUID, "uid"), UIN: Uint32(byUIN, "uin"), Name: name}
}

func mergeRequestItem(byUIN, byUID wire.Message) DecodedGroupRequest {
	source := byUIN
	if source == nil {
		source = byUID
	}
	result := DecodedGroupRequest{
		Group:        Message(source, "group"),
		Target:       mergeRequestUser(Message(byUIN, "target"), Message(byUID, "target")),
		Invitor:      mergeRequestUser(Message(byUIN, "invitor"), Message(byUID, "invitor")),
		OperatorUser: mergeRequestUser(Message(byUIN, "operatorUser"), Message(byUID, "operatorUser")),
		Comment:      String(source, "comment"), OperateTransInfo: Bytes(source, "operateTransInfo"),
	}
	if Has(source, "sequence") {
		result.Sequence = Ptr(Uint64(source, "sequence"))
	}
	if Has(source, "eventType") {
		result.EventType = Ptr(Uint32(source, "eventType"))
	}
	if Has(source, "state") {
		result.State = Ptr(Uint32(source, "state"))
	}
	return result
}

func mergeRequestList(byUIN, byUID wire.Message) DecodedGroupRequestList {
	source := byUIN
	if source == nil {
		source = byUID
	}
	uinItems := Messages(byUIN, "requests")
	uidItems := Messages(byUID, "requests")
	count := len(uinItems)
	if len(uidItems) > count {
		count = len(uidItems)
	}
	result := DecodedGroupRequestList{Requests: make([]DecodedGroupRequest, 0, count)}
	for i := 0; i < count; i++ {
		var uinItem, uidItem wire.Message
		if i < len(uinItems) {
			uinItem = uinItems[i]
		}
		if i < len(uidItems) {
			uidItem = uidItems[i]
		}
		result.Requests = append(result.Requests, mergeRequestItem(uinItem, uidItem))
	}
	if Has(source, "field2") {
		result.Field2 = Ptr(Uint64(source, "field2"))
	}
	if Has(source, "newLatestSeq") {
		result.NewLatestSeq = Ptr(Uint64(source, "newLatestSeq"))
	}
	if Has(source, "field4") {
		result.Field4 = Ptr(Uint32(source, "field4"))
	}
	if Has(source, "field5") {
		result.Field5 = Ptr(Uint64(source, "field5"))
	}
	if Has(source, "field6") {
		result.Field6 = Ptr(Uint32(source, "field6"))
	}
	return result
}

func serializeGroupRequestList(_ context.Context, _ *Context, p FetchGroupRequestsParams) (wire.Message, error) {
	count := uint32(50)
	if p.Count != nil {
		count = *p.Count
	}
	return wire.Message{"count": count, "field2": p.Cursor}, nil
}

var FetchGroupRequests = func() *ExtensionService[*Context, FetchGroupRequestsParams, DecodedGroupRequestList] {
	service := NewExtensionService(NewOidbCallSpec(0x10c0, 0,
		proton.OidbActionsBaseOidbGroupRequestListSchema, proton.OidbOidbSvcTrpcTcp0x10C0ResponseByUinSchema,
		serializeGroupRequestList,
		func(_ context.Context, _ *Context, body wire.Message) (DecodedGroupRequestList, error) {
			return mergeRequestList(body, nil), nil
		}))
	service.Spec.UINForm = true
	service.Spec.ResolveSubCommand = func(p FetchGroupRequestsParams, _ *Context) int32 {
		if p.Filtered {
			return 2
		}
		return 1
	}
	service.Spec.Decode = func(payload []byte) (OidbEnvelope, error) {
		byUIN, err := DecodeOidbEnvelope(proton.OidbOidbSvcTrpcTcp0x10C0ResponseByUinSchema, payload)
		if err != nil {
			return OidbEnvelope{}, err
		}
		byUID, err := DecodeOidbEnvelope(proton.OidbOidbSvcTrpcTcp0x10C0ResponseSchema, payload)
		if err != nil {
			return OidbEnvelope{}, err
		}
		byUIN.Body = wire.Message{"merged": mergeRequestList(byUIN.Body, byUID.Body)}
		return byUIN, nil
	}
	// Store the merged value under the ordinary body fields rather than exposing
	// an implementation-only wrapper to the deserializer.
	originalDeserialize := service.Spec.Deserialize
	service.Spec.Deserialize = func(ctx context.Context, deps *Context, body wire.Message) (DecodedGroupRequestList, error) {
		if merged, ok := body["merged"].(DecodedGroupRequestList); ok {
			return merged, nil
		}
		return originalDeserialize(ctx, deps, body)
	}
	return service
}()

var FetchGroupRequestsByUid = func() *ExtensionService[*Context, FetchGroupRequestsParams, wire.Message] {
	service := rawBodyService(0x10c0, 0,
		proton.OidbActionsBaseOidbGroupRequestListSchema, proton.OidbOidbSvcTrpcTcp0x10C0ResponseSchema,
		serializeGroupRequestList)
	service.Spec.ResolveSubCommand = func(p FetchGroupRequestsParams, _ *Context) int32 {
		if p.Filtered {
			return 2
		}
		return 1
	}
	return service
}()

var FetchGroupRequestsByUID = FetchGroupRequestsByUid
