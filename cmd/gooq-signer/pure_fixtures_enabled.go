//go:build purefixtures

package main

import (
	"flag"
	"io"
	"os"
	"time"

	"github.com/wzaidev/gooq/signer"
)

const pureFixturesCompiled = true

func registerPureFixtureFlags(config *options) {
	flag.StringVar(&config.entropyFile, "entropy-file", "", "purefixtures research build: fixed entropy input; never a production entropy source")
	flag.StringVar(&config.timeFile, "time-file", "", "purefixtures research build: per-call Unix-nanosecond fixture; never native-time prediction")
}

func openPureBackend(config options) (signer.Backend, error) {
	var source io.Reader
	var file *os.File
	if config.entropyFile != "" {
		opened, err := os.Open(config.entropyFile)
		if err != nil {
			return nil, err
		}
		file = opened
		source = opened
	}
	var backend signer.Backend
	var err error
	if config.timeFile != "" {
		now := func() (time.Time, error) {
			return signer.PureTimeFile(config.timeFile)
		}
		ready := func() error {
			_, err := signer.PureTimeFile(config.timeFile)
			return err
		}
		backend, err = signer.OpenPureWithClock(config.version, source, now, ready)
	} else if source != nil {
		backend, err = signer.OpenPureWithEntropy(config.version, source)
	} else {
		backend, err = signer.OpenPure(config.version)
	}
	if file != nil {
		closeErr := file.Close()
		if err == nil && closeErr != nil {
			return nil, closeErr
		}
	}
	return backend, err
}
