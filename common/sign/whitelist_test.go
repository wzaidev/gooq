package sign

import "testing"

func TestCommandWhitelists(t *testing.T) {
	if got, want := len(linuxCommandWhitelist), 94; got != want {
		t.Errorf("Linux whitelist length = %d, want %d", got, want)
	}
	if got, want := len(macCommandWhitelist), 432; got != want {
		t.Errorf("Mac whitelist length = %d, want %d", got, want)
	}

	assertWhitelisted := func(t *testing.T, whitelist map[string]struct{}, command string) {
		t.Helper()
		if _, ok := whitelist[command]; !ok {
			t.Errorf("command %q is not whitelisted", command)
		}
	}
	assertWhitelisted(t, linuxCommandWhitelist, "trpc.o3.ecdh_access.EcdhAccess.SsoEstablishShareKey")
	assertWhitelisted(t, linuxCommandWhitelist, "trpc.login.ecdh.EcdhService.SsoNTLoginRefreshTicket")
	assertWhitelisted(t, macCommandWhitelist, "AvatarInfoSvr.QQHeadUrlReq")
	assertWhitelisted(t, macCommandWhitelist, "wtlogin_device.tran_sim_emp")

	if _, ok := linuxCommandWhitelist["AvatarInfoSvr.QQHeadUrlReq"]; ok {
		t.Error("Mac-only command unexpectedly present in Linux whitelist")
	}
	if _, ok := macCommandWhitelist["wtlogin.log_report"]; !ok {
		t.Error("Mac-specific wtlogin.log_report is missing")
	}
	if _, ok := linuxCommandWhitelist["wtlogin.log_report"]; ok {
		t.Error("Mac-specific wtlogin.log_report unexpectedly present in Linux whitelist")
	}
	if _, ok := linuxCommandWhitelist["WTLOGIN.LOGIN"]; ok {
		t.Error("whitelist matching must remain case-sensitive")
	}
}
