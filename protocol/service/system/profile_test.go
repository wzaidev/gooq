package systemservice

import (
	"context"
	"errors"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

func TestSetUserProfileGoldenWire(t *testing.T) {
	sender, dispatcher := dispatcherWithGoldenResponse(t, `08aa221002`)
	svc := SetUserProfile(123456789)
	request := SetUserProfileRequest{
		StringProps: map[UserInfoKey]string{UserInfoKeyNickname: "new nick", UserInfoKeyBio: "new bio"},
		NumberProps: map[UserInfoKey]int32{UserInfoKeyAge: 34, UserInfoKeyGender: 1},
	}
	if err := service.CallNoOutput(context.Background(), dispatcher, svc, request); err != nil {
		t.Fatal(err)
	}
	assertGoldenPacket(t, sender.request, "OidbSvcTrpcTcp.0x112a_2", 32, `
		08aa221002223208959aef3a120b086612076e65772062696f120e08a29c0112086e6577206e69636b
		1a0608a99c0110011a0608c59c011022
	`)
}

func TestSetUserProfileDoesNotIgnoreOIDBError(t *testing.T) {
	sender, dispatcher := dispatcherWithGoldenResponse(t, `08aa221002`)
	sender.response.Response = wire.MustMarshal(acidifyschemas.OidbOidbSchema, wire.Message{
		"command": int32(0x112a), "service": int32(2), "result": int32(11), "message": "rejected",
	})
	err := service.CallNoOutput(context.Background(), dispatcher, SetUserProfile(123), SetUserProfileRequest{})
	var oidbError *service.OidbException
	if !errors.As(err, &oidbError) || oidbError.OidbResult != 11 || oidbError.OidbErrorMsg != "rejected" {
		t.Fatalf("profile OIDB error = %#v (%v)", oidbError, err)
	}
}
