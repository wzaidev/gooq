// Package qidian implements SnowLuma's standalone Qidian enterprise-profile
// request. It performs protocol I/O only; profile aggregation belongs to callers.
package qidian

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/wzaidev/gooq/protocol/ext"
	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

// QidianCorpInfoCommand is the SSO command for the Qidian enterprise data card.
const QidianCorpInfoCommand = "trpc.basic.corp.Datacard.SsoCorpInfo"

// RawSender is the raw-packet capability required by this service.
type RawSender = ext.OidbSender

// CorpInfo contains the seven best-effort fields exposed by SsoCorpInfo.
// Fields absent from a response remain empty strings.
type CorpInfo struct {
	Name    string
	Intro   string
	Website string
	Slogan  string
	Address string
	Phone   string
	Email   string
}

// FetchCorpInfo requests a Qidian enterprise data card for uin.
//
// A failed/no-response packet result, an empty response, or a response without
// corpName produces (nil, nil). Transport and protobuf failures are returned so
// a caller implementing a best-effort profile read can decide how to report or
// suppress them without hiding the cause at this layer.
func FetchCorpInfo(ctx context.Context, sender RawSender, uin uint32, timeout ...time.Duration) (*CorpInfo, error) {
	if ctx == nil {
		return nil, errors.New("qidian: nil context")
	}
	if sender == nil {
		return nil, errors.New("qidian: nil raw sender")
	}
	if len(timeout) > 1 {
		return nil, errors.New("qidian: multiple request timeouts")
	}

	request, err := wire.Marshal(proton.QidianCorpQidianCorpInfoRequestSchema, wire.Message{"uin": uin})
	if err != nil {
		return nil, fmt.Errorf("qidian: encode corp info request: %w", err)
	}
	result, err := sender.SendRawPacket(ctx, QidianCorpInfoCommand, request, timeout...)
	if err != nil {
		return nil, fmt.Errorf("qidian: fetch corp info: %w", err)
	}
	if !result.Success || !result.GotResponse || len(result.ResponseData) == 0 {
		return nil, nil
	}

	decoded, err := wire.Unmarshal(proton.QidianCorpQidianCorpInfoResponseSchema, result.ResponseData)
	if err != nil {
		return nil, fmt.Errorf("qidian: decode corp info response: %w", err)
	}
	name := ext.String(decoded, "corpName")
	if name == "" {
		return nil, nil
	}
	return &CorpInfo{
		Name:    name,
		Intro:   ext.String(decoded, "intro"),
		Website: ext.String(decoded, "website"),
		Slogan:  ext.String(decoded, "slogan"),
		Address: ext.String(decoded, "address"),
		Phone:   ext.String(decoded, "phone"),
		Email:   ext.String(decoded, "email"),
	}, nil
}

// FetchQidianCorpInfo retains the source helper's fully qualified name.
func FetchQidianCorpInfo(ctx context.Context, sender RawSender, uin uint32, timeout ...time.Duration) (*CorpInfo, error) {
	return FetchCorpInfo(ctx, sender, uin, timeout...)
}
