package sign

import (
	"bytes"
	"context"
	"errors"
	"strings"

	"github.com/wzaidev/gooq/signer"
)

// PureSignProvider embeds the scoped pure Go signing backend in the existing PC
// SignProvider API. It performs no HTTP request and never falls back to native
// or unsigned signing. The backend is limited to 3.2.35-54395, the guarded
// Linux bare-loader profile, empty context and empty token/extra.
type PureSignProvider struct {
	backend         signer.Backend
	qua             string
	protocolVersion string
}

var _ SignProvider = (*PureSignProvider)(nil)

// NewPureSignProvider constructs the embedded bare-loader research provider.
// Entropy and time come from the guarded default OpenPure path, not fixtures.
// Real/resumed QQ Sessions reject this provider in client.NewPC.
func NewPureSignProvider(version, qua string) (*PureSignProvider, error) {
	backend, err := signer.OpenPure(version)
	if err != nil {
		return nil, err
	}
	return newPureSignProviderWithBackend(backend, qua)
}

// newPureSignProviderWithBackend is the deterministic differential-test seam.
// Production callers must use NewPureSignProvider instead of injecting fixtures.
func newPureSignProviderWithBackend(backend signer.Backend, qua string) (*PureSignProvider, error) {
	if backend == nil {
		return nil, errors.New("sign: pure backend is required")
	}
	if strings.TrimSpace(qua) != qua || containsControl(qua) || !strings.HasPrefix(qua, "V1_LNX_") {
		return nil, errors.New("sign: pure backend requires a Linux QUA")
	}
	protocolVersion := protocolVersionFromQUA(qua)
	if protocolVersion == "" || protocolVersion != backend.Version() {
		return nil, ErrVersionMismatch
	}
	return &PureSignProvider{backend: backend, qua: qua, protocolVersion: protocolVersion}, nil
}

// Version returns the algorithm profile version, not proof that native module
// bytes were loaded or that QQ accepts a signature.
func (p *PureSignProvider) Version() string { return p.protocolVersion }

// ModuleSHA256 returns profile metadata only; it does not attest a loaded module.
func (p *PureSignProvider) ModuleSHA256() string { return p.backend.ModuleSHA256() }

// BareLoaderOnly reports that this provider is restricted to offline bare-loader
// research and cannot be used as a general QQ Session provider.
func (p *PureSignProvider) BareLoaderOnly() bool { return true }

// TokenExtraMode returns the only supported output shape: empty token and extra.
// It never generates DeviceToken/O3 material or QUA-based secExtra.
func (p *PureSignProvider) TokenExtraMode() string { return "bare-loader-empty" }

// Sign signs whitelisted commands in process, preserving command/sequence/body
// order, explicit empty token/extra and fail-closed cancellation behavior.
func (p *PureSignProvider) Sign(ctx context.Context, cmd string, seq int32, src []byte) (*SignResult, error) {
	if ctx == nil || !validSignCommand(cmd) || len(src) > maxSignRequestBodySize {
		return nil, &SessionUnsupportedError{Cause: errors.New("sign: invalid embedded signing request")}
	}
	if _, ok := linuxCommandWhitelist[cmd]; !ok {
		return nil, nil
	}
	var (
		signature signer.Signature
		err       error
	)
	if backend, ok := p.backend.(signer.ContextBackend); ok {
		signature, err = backend.SignContext(ctx, cmd, seq, src)
	} else {
		signature, err = p.backend.Sign(cmd, seq, src)
	}
	if err != nil {
		return nil, &SessionUnsupportedError{Cause: err}
	}
	if len(signature.Sign) == 0 {
		return nil, &SessionUnsupportedError{Cause: ErrEmptySignature}
	}
	return &SignResult{
		Sign:  bytes.Clone(signature.Sign),
		Token: bytes.Clone(signature.Token),
		Extra: bytes.Clone(signature.Extra),
	}, nil
}
