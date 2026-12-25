package sign

import (
	"context"
	"errors"

	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/wire"
)

// DispatcherSigner adapts a PC SignProvider to the service dispatcher while
// preserving UrlSignError's compatibility semantics and reviewed nil results.
// A missing provider is an error, not an unsigned-by-policy decision.
func DispatcherSigner(provider SignProvider) service.SignFunc {
	return func(ctx context.Context, command string, sequence int32, body []byte) (wire.Message, error) {
		if provider == nil {
			return nil, service.ErrSignProviderRequired
		}
		result, err := provider.Sign(ctx, command, sequence, body)
		if err != nil {
			var noUnsigned interface{ NoUnsignedFallback() bool }
			hardFailure := errors.As(err, &noUnsigned) && noUnsigned.NoUnsignedFallback()
			var signError *UrlSignError
			if errors.As(err, &signError) {
				return nil, &service.UrlSignException{
					Message: signError.Message, Code: signError.Code,
					DisableUnsignedFallback: hardFailure,
				}
			}
			return nil, err
		}
		if result == nil {
			return nil, nil
		}
		if len(result.Sign) == 0 {
			return nil, service.ErrEmptySignature
		}
		return system.Secure(result.Sign, result.Token, result.Extra), nil
	}
}
