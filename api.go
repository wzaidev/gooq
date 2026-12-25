// Package gooq is the small top-level facade for the unified PC and Android
// QQ protocol library. Both platforms live in this single Go module and share
// common models, signing, crypto and protocol services.
package gooq

import (
	"context"

	"github.com/wzaidev/gooq/client"
	"github.com/wzaidev/gooq/client/androidlogin"
	"github.com/wzaidev/gooq/common"
	"github.com/wzaidev/gooq/common/android"
	"github.com/wzaidev/gooq/common/sign"
	androidsign "github.com/wzaidev/gooq/common/sign/android"
)

// Core client types are aliases so advanced users can use the lower-level
// packages without conversion.
type (
	PCClient            = client.PCClient
	PCOptions           = client.PCOptions
	MessageSendOptions  = client.MessageSendOptions
	AndroidBot          = androidlogin.AndroidBot
	AndroidOptions      = androidlogin.Options
	AndroidSignProvider = androidsign.SignProvider
)

// NewPC constructs a pure-protocol PC client. It does not attach to, inject
// into, or inspect a QQ process. Signing remains fail-closed unless a signer is
// explicitly supplied according to the caller's policy.
func NewPC(ctx context.Context, appInfo common.AppInfo, session *common.SessionStore, signer sign.SignProvider, options PCOptions) (*PCClient, error) {
	return client.NewPC(ctx, appInfo, session, signer, options)
}

// NewAndroidBot constructs a pure-protocol Android client in the same module.
// Android protocols can differ substantially from PC, but share the unified
// release, common crypto/protocol packages and signing policy model.
func NewAndroidBot(ctx context.Context, appInfo android.AppInfo, session *android.SessionStore, signer AndroidSignProvider, options AndroidOptions) (*AndroidBot, error) {
	return androidlogin.NewAndroidBot(ctx, appInfo, session, signer, options)
}
