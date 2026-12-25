package service

import "fmt"

// ServiceException reports a non-zero SSO response return code.
type ServiceException struct {
	Cmd     string
	RetCode int32
	Extra   string
}

func (e *ServiceException) Error() string {
	return fmt.Sprintf("Service (%s) call failed with code %d: %s", e.Cmd, e.RetCode, e.Extra)
}

// ServiceCode lets the heartbeat distinguish a server-side session rejection
// from transport failures without importing the concrete client package.
func (e *ServiceException) ServiceCode() int32 { return e.RetCode }

// OidbException reports a non-zero result in an OIDB response envelope.
type OidbException struct {
	OidbCommand  int32
	OidbService  int32
	OidbResult   int32
	OidbErrorMsg string
}

func (e *OidbException) Error() string {
	return fmt.Sprintf("Oidb(cmd=%x, svc=%d) failed with %d: %s", e.OidbCommand, e.OidbService, e.OidbResult, e.OidbErrorMsg)
}

// ServiceInternalException reports a business-level return code that is not
// represented by either the SSO or OIDB envelope status.
type ServiceInternalException struct {
	ServiceName string
	RetCode     int32
	RetMsg      string
}

func (e *ServiceInternalException) Error() string {
	return fmt.Sprintf("%s failed with %d: %s", e.ServiceName, e.RetCode, e.RetMsg)
}

// CheckRetCode converts a non-zero business return code to a
// ServiceInternalException. The optional message defaults to an empty string.
func CheckRetCode(serviceName string, retCode int32, retMsg ...string) error {
	if retCode == 0 {
		return nil
	}
	message := ""
	if len(retMsg) != 0 {
		message = retMsg[0]
	}
	return &ServiceInternalException{ServiceName: serviceName, RetCode: retCode, RetMsg: message}
}

// UrlSignException identifies an expected URL signing API failure. Under the
// explicit AllowUnsignedCompatibility policy, Acidify fails critical commands
// immediately for this error while allowing other requests to continue
// unsigned. The default SigningFailClosed policy treats every signer error as
// fatal regardless of its concrete type.
type UrlSignException struct {
	Message string
	Code    int
	// DisableUnsignedFallback preserves a provider's hard scope/context failure
	// while retaining the legacy UrlSignException type and HTTP status.
	DisableUnsignedFallback bool
}

func (e *UrlSignException) Error() string {
	return fmt.Sprintf("%s (%d)", e.Message, e.Code)
}

// NoUnsignedFallback lets the dispatcher enforce the hard failure before its
// compatibility policy considers the ordinary URL-signing exception rules.
func (e *UrlSignException) NoUnsignedFallback() bool { return e.DisableUnsignedFallback }
