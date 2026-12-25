//go:build !purefixtures

package main

import (
	"errors"

	"github.com/wzaidev/gooq/signer"
)

const pureFixturesCompiled = false

func registerPureFixtureFlags(*options) {}

func openPureBackend(config options) (signer.Backend, error) {
	if config.entropyFile != "" || config.timeFile != "" {
		return nil, errors.New("signer: deterministic fixtures require a separate -tags purefixtures research build")
	}
	return signer.OpenPure(config.version)
}
