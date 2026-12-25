package ext

import (
	"context"
	"testing"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func TestNtv2UploadRequestRealServiceNumericGroupTarget(t *testing.T) {
	sender := successfulSender()
	contractRespond(t, sender, proton.HighwayNTV2UploadRichMediaRespSchema, wire.Message{"upload": wire.Message{"msgInfo": wire.Message{}}})
	got := invokeContract(t, Ntv2UploadRequest, NewContext(sender), Ntv2UploadRequestParams{
		OIDBCmd: 0x11c5, IsGroup: true, TargetIDOrUID: uint32(12345), RequestID: 1, BusinessType: 1,
		UploadInfo: []wire.Message{}, CompatQmsgSceneType: 1, ExtBizInfo: wire.Message{}, TryFast: true, ClientRandomID: 1,
	})
	if Message(got, "msgInfo") == nil {
		t.Errorf("upload = %#v", got)
	}
	if len(sender.calls) != 1 || sender.calls[0].command != "OidbSvcTrpcTcp.0x11c5_100" {
		t.Fatalf("calls = %#v", sender.calls)
	}
	envelope, err := DecodeOidbEnvelope(proton.HighwayNTV2UploadRichMediaReqSchema, sender.calls[0].body)
	if err != nil {
		t.Fatal(err)
	}
	scene := Message(Message(envelope.Body, "reqHead"), "scene")
	if Uint32(scene, "sceneType") != 2 || Uint32(Message(scene, "group"), "groupUin") != 12345 {
		t.Errorf("numeric group scene = %#v", scene)
	}

	invalid := successfulSender()
	_, err = Ntv2UploadRequest.Invoke(context.Background(), NewContext(invalid), Ntv2UploadRequestParams{
		OIDBCmd: 0x11c5, IsGroup: true, TargetIDOrUID: int(-1), UploadInfo: []wire.Message{}, ExtBizInfo: wire.Message{},
	})
	checkContractError(t, err, "negative target")
	if len(invalid.calls) != 0 {
		t.Fatal("negative numeric target sent a packet")
	}
}
