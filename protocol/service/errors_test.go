package service

import (
	"errors"
	"testing"
)

func TestExceptionMessages(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
		want string
	}{
		{
			name: "SSO",
			err:  &ServiceException{Cmd: "Example.Cmd", RetCode: 12, Extra: "extra"},
			want: "Service (Example.Cmd) call failed with code 12: extra",
		},
		{
			name: "OIDB uses lower hex",
			err:  &OidbException{OidbCommand: 0xEAC, OidbService: 2, OidbResult: -1, OidbErrorMsg: "bad"},
			want: "Oidb(cmd=eac, svc=2) failed with -1: bad",
		},
		{
			name: "internal",
			err:  &ServiceInternalException{ServiceName: "FetchGroupFileList", RetCode: 3, RetMsg: "missing"},
			want: "FetchGroupFileList failed with 3: missing",
		},
		{
			name: "URL sign",
			err:  &UrlSignException{Message: "unavailable", Code: 503},
			want: "unavailable (503)",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := test.err.Error(); got != test.want {
				t.Fatalf("Error() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestCheckRetCode(t *testing.T) {
	if err := CheckRetCode("Example", 0, "ignored"); err != nil {
		t.Fatalf("zero return code produced %v", err)
	}
	err := CheckRetCode("Example", 9)
	var internal *ServiceInternalException
	if !errors.As(err, &internal) {
		t.Fatalf("error = %T %v, want *ServiceInternalException", err, err)
	}
	if internal.ServiceName != "Example" || internal.RetCode != 9 || internal.RetMsg != "" {
		t.Fatalf("exception = %#v", internal)
	}
	if got, want := internal.Error(), "Example failed with 9: "; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
	if err := CheckRetCode("Example", 10, "details"); err == nil || err.Error() != "Example failed with 10: details" {
		t.Fatalf("explicit message error = %v", err)
	}
}
