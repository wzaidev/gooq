package login

import (
	"context"
	"errors"
	"fmt"

	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/common/sign"
)

// SignProviderFactory constructs the fixed-identity provider used for one sign
// request. The login package calls it with a fresh SessionStore snapshot every
// time, so existing common/sign providers can remain unchanged.
type SignProviderFactory func(uin int64, guid string) (sign.SignProvider, error)

// DynamicSignProvider adapts fixed-UIN/GUID sign providers to a mutable login
// session. In particular, PCLogin no longer reuses the UIN zero and old GUID
// captured before QR confirmation.
type DynamicSignProvider struct {
	session     *common.SessionStore
	expectedUIN int64
	factory     SignProviderFactory
}

var _ sign.SignProvider = (*DynamicSignProvider)(nil)

// NewDynamicSignProvider constructs a dynamic adapter. expectedUIN may be zero
// for legacy QR behavior; when nonzero it also prevents UIN zero on the first QR
// signature and rejects a session belonging to another account.
func NewDynamicSignProvider(session *common.SessionStore, expectedUIN int64, factory SignProviderFactory) (*DynamicSignProvider, error) {
	if session == nil {
		return nil, errors.New("login: dynamic signer requires a session")
	}
	if factory == nil {
		return nil, errors.New("login: dynamic signer requires a provider factory")
	}
	if err := session.ValidateExpectedUIN(expectedUIN); err != nil {
		return nil, err
	}
	return &DynamicSignProvider{session: session, expectedUIN: expectedUIN, factory: factory}, nil
}

// Sign obtains the current account and GUID for every request. Provider
// construction is deliberately repeated: the standard Lagrange V2 provider
// stores both values in immutable private fields.
func (p *DynamicSignProvider) Sign(ctx context.Context, command string, sequence int32, body []byte) (*sign.SignResult, error) {
	if p == nil || p.session == nil || p.factory == nil {
		return nil, errors.New("login: incomplete dynamic signer")
	}
	identity, err := p.session.SignerIdentity(p.expectedUIN)
	if err != nil {
		return nil, err
	}
	provider, err := p.factory(identity.UIN, identity.GUID)
	if err != nil {
		return nil, fmt.Errorf("login: construct dynamic sign provider: %w", err)
	}
	if provider == nil {
		return nil, errors.New("login: dynamic signer factory returned a nil provider")
	}
	if scoped, ok := provider.(interface{ BareLoaderOnly() bool }); ok && scoped.BareLoaderOnly() {
		return nil, sign.ErrPureSessionUnsupported
	}
	return provider.Sign(ctx, command, sequence, body)
}
