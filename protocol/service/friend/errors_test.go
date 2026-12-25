package friend

import (
	"context"
	"errors"
	"testing"

	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
)

func TestEveryServicePreservesOIDBBusinessErrors(t *testing.T) {
	tests := []struct {
		name       string
		command    int32
		subcommand int32
		parse      func([]byte) error
	}{
		{"FetchFriends", 0xfd4, 1, func(payload []byte) error { _, err := FetchFriends.Parse(payload); return err }},
		{"FetchFriendRequests", 0x5cf, 11, func(payload []byte) error { _, err := FetchFriendRequests.Parse(payload); return err }},
		{"FetchFilteredFriendRequests", 0xd69, 0, func(payload []byte) error { _, err := FetchFilteredFriendRequests.Parse(payload); return err }},
		{"SendProfileLike", 0x7e5, 104, func(payload []byte) error { _, err := SendProfileLike.Parse(payload); return err }},
		{"DeleteFriend", 0x126b, 0, func(payload []byte) error { _, err := DeleteFriend.Parse(payload); return err }},
		{"SetNormalFriendRequest", 0xb5d, 44, func(payload []byte) error { _, err := SetNormalFriendRequest.Parse(payload); return err }},
		{"SetFilteredFriendRequest", 0xd72, 0, func(payload []byte) error { _, err := SetFilteredFriendRequest.Parse(payload); return err }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// A malformed inner body also verifies that the envelope business
			// error takes precedence over response decoding.
			payload := oidbResponse(t, test.command, test.subcommand, 12345, "business denied", []byte{0x08})
			err := test.parse(payload)
			var oidbError *service.OidbException
			if !errors.As(err, &oidbError) {
				t.Fatalf("error type = %T: %v", err, err)
			}
			if oidbError.OidbCommand != test.command || oidbError.OidbService != test.subcommand || oidbError.OidbResult != 12345 || oidbError.OidbErrorMsg != "business denied" {
				t.Fatalf("OIDB error = %#v", oidbError)
			}
		})
	}
}

func TestDispatcherErrorsRemainVisible(t *testing.T) {
	extra := "sso denied"
	sender := &fakeSender{responses: []system.SsoResponse{{RetCode: 140400, Extra: &extra}}}
	err := CallDeleteFriend(context.Background(), testDispatcher(sender), DeleteFriendRequest{FriendUID: "target"})
	var serviceError *service.ServiceException
	if !errors.As(err, &serviceError) || serviceError.Cmd != "OidbSvcTrpcTcp.0x126b_0" || serviceError.RetCode != 140400 || serviceError.Extra != extra {
		t.Fatalf("SSO error = %#v (%v)", serviceError, err)
	}

	transportError := errors.New("network unavailable")
	sender = &fakeSender{err: transportError}
	err = CallSendProfileLike(context.Background(), testDispatcher(sender), SendProfileLikeRequest{TargetUID: "target", Count: 1})
	if !errors.Is(err, transportError) {
		t.Fatalf("transport error = %v", err)
	}
}
