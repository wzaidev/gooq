package androidlogin

import "testing"

func TestAndroidSignRequiredCommandsComplete(t *testing.T) {
	if got := len(androidSignRequiredCommands); got != 508 {
		t.Fatalf("command count = %d, want 508 from KuromeClient", got)
	}
	for _, command := range []string{
		commandWtLogin,
		commandKeyExchange,
		commandNTEasyLogin,
		"trpc.msg.register_proxy.RegisterProxy.SsoInfoSync",
		"trpc.msg.msg_svc.MsgService.SsoGetPeerSeq",
		"OidbSvcTcp.0x102a",
		"OidbSvcTrpcTcp.0xe37_1200",
		"OidbSvcTrpcTcp.0xf67_1",
		"OidbSvcTRPCTcp.0xf67_1",
		"OidbSvcTrpcTcp.0x758_1",
		"OidbSvcTRPCTcp.0x758_1",
		"friendlist.GetTroopMemberList",
		"friendlist.getTroopMemberList",
	} {
		if _, ok := androidSignRequiredCommands[command]; !ok {
			t.Errorf("missing required command %q", command)
		}
	}
}
