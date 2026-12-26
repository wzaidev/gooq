package main

import (
	"errors"
	"io"

	"github.com/wzaidev/gooq/signer"
)

// runInternalWorker is the trusted child side of --worker-isolation. It never
// reads the client token file, binds a listener or speaks HTTP. The same binary
// is re-executed so process identity/environment expected by the pinned module
// remains unchanged while the parent never dlopens the module.
func runInternalWorker(config options, input io.Reader, output io.Writer) error {
	if config.directory == "" {
		return errors.New("signer: isolated worker requires -directory")
	}
	if config.listen != signer.DefaultListenAddress && config.listen != "" {
		return errors.New("signer: isolated worker must not configure a listener")
	}
	if config.tokenFile != "" {
		return errors.New("signer: isolated worker must not receive a client token file")
	}
	backend, err := signer.OpenNative(config.directory, config.version)
	if err != nil {
		return err
	}
	return signer.ServeWorker(backend, input, output)
}
