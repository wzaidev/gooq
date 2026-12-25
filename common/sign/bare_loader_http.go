package sign

import (
	"errors"
	"net/http"

	"github.com/wzaidev/gooq/signer"
)

// validateBareLoaderHTTPResponse preserves the pure backend's restricted scope
// across HTTP. Default providers reject marked responses. Explicit research
// providers require the marker so an unscoped/native endpoint cannot silently
// substitute a different backend. Native default responses retain their JSON.
func validateBareLoaderHTTPResponse(response *http.Response, bareLoaderOnly bool) error {
	marked := response != nil && len(response.Header.Values(signer.BareLoaderOnlyHeader)) != 0
	if marked && !bareLoaderOnly {
		return ErrPureSessionUnsupported
	}
	if !marked && bareLoaderOnly {
		return errors.New("sign: bare-loader research provider requires the scoped HTTP backend")
	}
	return nil
}
