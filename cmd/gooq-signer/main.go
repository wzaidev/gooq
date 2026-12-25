// acidify-signer serves one pinned QQ signing profile on an authenticated
// loopback-only HTTP endpoint. It does not attach to a QQ process.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/wzaidev/gooq/signer"
)

const (
	backendNative = "native"
	backendPure   = "pure"
)

type options struct {
	backend        string
	directory      string
	tokenFile      string
	version        string
	listen         string
	entropyFile    string
	timeFile       string
	internalWorker bool
	workerIsolate  bool
}

func main() {
	config := options{}
	flag.StringVar(&config.backend, "backend", backendNative, "signing backend: native (default, production) or pure (fixed-profile bare-loader)")
	flag.StringVar(&config.directory, "directory", "", "directory containing module.json and verified native files (required for native; unused by pure)")
	flag.StringVar(&config.tokenFile, "token-file", "", "file containing exactly 64 lowercase hexadecimal token characters (required)")
	flag.StringVar(&config.version, "version", "", "profile version; native defaults to module.json, pure requires 3.2.35-54395")
	registerPureFixtureFlags(&config)
	flag.StringVar(&config.listen, "listen", signer.DefaultListenAddress, "literal loopback IP and port")
	flag.BoolVar(&config.workerIsolate, "worker-isolation", false, "experimental: run native signing in an isolated child process using the same executable")
	flag.BoolVar(&config.internalWorker, "internal-worker", false, "internal binary IPC worker mode; not for direct use")
	flag.Parse()
	if config.internalWorker {
		input, output, closeStreams, err := signer.WorkerStreams()
		if err == nil {
			err = runInternalWorker(config, input, output)
			closeStreams()
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, config, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, config options, output io.Writer) error {
	if config.internalWorker {
		return errors.New("signer: internal worker mode cannot start the HTTP service")
	}
	backendName := config.backend
	if backendName == "" {
		backendName = backendNative
	}
	switch backendName {
	case backendNative:
		if config.directory == "" {
			return errors.New("signer: -directory is required")
		}
	case backendPure:
	default:
		return fmt.Errorf("signer: invalid -backend %q (must be native or pure)", config.backend)
	}
	if config.workerIsolate && backendName != backendNative {
		return errors.New("signer: -worker-isolation supports only the native backend")
	}
	if config.tokenFile == "" {
		return errors.New("signer: -token-file is required")
	}
	if err := signer.ValidateListenAddress(config.listen); err != nil {
		return err
	}
	switch backendName {
	case backendNative:
		if config.version != "" {
			if _, err := signer.LookupProfile(config.version); err != nil {
				return err
			}
		}
	case backendPure:
		if config.version == "" {
			return errors.New("signer: -version 3.2.35-54395 is required for pure backend")
		}
		if config.version != signer.Version54395 {
			return fmt.Errorf("%w: pure backend supports only %q", signer.ErrUnsupportedProfile, signer.Version54395)
		}
	}
	if config.entropyFile != "" && backendName != backendPure {
		return errors.New("signer: -entropy-file requires the pure backend")
	}
	if config.timeFile != "" && backendName != backendPure {
		return errors.New("signer: -time-file requires the pure backend")
	}
	if !pureFixturesCompiled && (config.entropyFile != "" || config.timeFile != "") {
		return errors.New("signer: deterministic fixtures require a separate -tags purefixtures research build")
	}
	if config.timeFile != "" {
		if _, err := signer.PureTimeFile(config.timeFile); err != nil {
			return err
		}
	}
	token, err := signer.LoadTokenFile(config.tokenFile)
	if err != nil {
		return err
	}
	var backend signer.Backend
	if backendName == backendPure {
		backend, err = openPureBackend(config)
	} else if config.workerIsolate {
		executable, executableErr := os.Executable()
		if executableErr != nil {
			return executableErr
		}
		isolated, workerErr := signer.OpenWorkerBackend(ctx, signer.WorkerBackendConfig{
			Executable: executable, Directory: config.directory, Version: config.version,
		})
		if workerErr != nil {
			return workerErr
		}
		defer isolated.Close()
		backend = isolated
	} else {
		backend, err = signer.OpenNative(config.directory, config.version)
	}
	if err != nil {
		return err
	}
	handler, err := signer.NewHandler(backend, token)
	if err != nil {
		return err
	}
	listener, err := signer.Listen(ctx, config.listen)
	if err != nil {
		return err
	}
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 << 10,
		// In particular, net/http must never log a request or native bytes.
		ErrorLog: log.New(io.Discard, "", 0),
	}
	serveErrors := make(chan error, 1)
	go func() {
		serveErrors <- server.Serve(listener)
	}()
	ready := struct {
		Event        string `json:"event"`
		Version      string `json:"version"`
		ModuleSHA256 string `json:"module_sha256"`
	}{Event: "signer_ready", Version: backend.Version(), ModuleSHA256: backend.ModuleSHA256()}
	if err := json.NewEncoder(output).Encode(ready); err != nil {
		_ = server.Close()
		<-serveErrors
		return errors.New("signer: write readiness event failed")
	}
	select {
	case err := <-serveErrors:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownContext, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		shutdownErr := server.Shutdown(shutdownContext)
		if shutdownErr != nil {
			// A third-party native call cannot be interrupted safely. Do not wait
			// forever for Serve after the graceful-shutdown deadline expires.
			_ = server.Close()
			return shutdownErr
		}
		serveErr := <-serveErrors
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			return serveErr
		}
		return nil
	}
}
