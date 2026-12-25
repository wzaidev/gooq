package systemservice

import (
	"context"
	"errors"
	"reflect"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

const goldenUserInfoResponse = `
08e11f10022287010a8401127d0a0608a99c0110020a04086910420a0a08ba9c011080e2cfaa06
0a0608c59c011021120a08a29c0112044e69636b12070866120342696f120a0867120652656d61726b
120d08a39c011207436f756e747279120a08b49c01120443697479120c08b59c0112065363686f6f6c
120f0882d60112097169642d76616c756518959aef3a
`

func TestFetchUserInfoByUinAndUidGoldenWire(t *testing.T) {
	sender, dispatcher := dispatcherWithGoldenResponse(t, goldenUserInfoResponse)
	got, err := service.Call(context.Background(), dispatcher, FetchUserInfoByUin, int64(123456789))
	if err != nil {
		t.Fatal(err)
	}
	assertGoldenPacket(t, sender.request, "OidbSvcTrpcTcp.0xfe1_2", 0, `
		08e11f1002224108959aef3a1a0408a29c011a0208661a0408a99c011a0208671a020869
		1a0408a39c011a0408b49c011a0408b59c011a0408ba9c011a0408c59c011a040882d6016001
	`)
	want := BotUserInfo{
		Uin: 123456789, Nickname: "Nick", Bio: "Bio", Gender: UserInfoGenderFemale,
		Remark: "Remark", Level: 66, Country: "Country", City: "City", School: "School",
		RegisterTime: 1700000000, Age: 33, Qid: "qid-value",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("user info = %#v, want %#v", got, want)
	}

	got, err = service.Call(context.Background(), dispatcher, FetchUserInfoByUid, "u_test")
	if err != nil {
		t.Fatal(err)
	}
	assertGoldenPacket(t, sender.request, "OidbSvcTrpcTcp.0xfe1_2", 32, `
		08e11f100222440a06755f746573741a0408a29c011a0208661a0408a99c011a0208671a020869
		1a0408a39c011a0408b49c011a0408b59c011a0408ba9c011a0408c59c011a040882d601
	`)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("UID user info = %#v, want %#v", got, want)
	}
}

func TestFetchUserInfoErrorsAndDefaults(t *testing.T) {
	sender, dispatcher := dispatcherWithGoldenResponse(t, goldenUserInfoResponse)
	sender.response.Response = wire.MustMarshal(acidifyschemas.OidbOidbSchema, wire.Message{
		"command": int32(0xfe1), "service": int32(2), "result": int32(7), "message": "no access",
	})
	_, err := service.Call(context.Background(), dispatcher, FetchUserInfoByUid, "u_test")
	var oidbError *service.OidbException
	if !errors.As(err, &oidbError) || oidbError.OidbCommand != 0xfe1 || oidbError.OidbService != 2 || oidbError.OidbResult != 7 || oidbError.OidbErrorMsg != "no access" {
		t.Fatalf("OIDB error = %#v (%v)", oidbError, err)
	}

	if _, err := FetchUserInfoByUid.Parse([]byte{0x80}); err == nil {
		t.Fatal("malformed OIDB envelope unexpectedly succeeded")
	}
	emptyResponse := wire.MustMarshal(acidifyschemas.OidbFetchUserInfoRespSchema, wire.Message{})
	emptyEnvelope, err := service.EncodeOIDBEnvelope(0xfe1, 2, emptyResponse, false)
	if err != nil {
		t.Fatal(err)
	}
	info, err := FetchUserInfoByUid.Parse(emptyEnvelope)
	if err != nil {
		t.Fatal(err)
	}
	if info.Gender != UserInfoGenderUnknown || info.Uin != 0 || info.Nickname != "" || info.RegisterTime != 0 {
		t.Fatalf("default user info = %#v", info)
	}
}
