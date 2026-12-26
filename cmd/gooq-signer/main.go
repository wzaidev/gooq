// gooq-signer serves one pinned QQ signing profile on an authenticated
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

type options struct {
	directory      string
	tokenFile      string
	version        string
	listen         string
	internalWorker bool
	workerIsolate  bool
}

func main() {
	config := options{}
	flag.StringVar(&config.directory, "directory", "", "directory containing module.json and verified native files (required)")
	flag.StringVar(&config.tokenFile, "token-file", "", "file containing exactly 64 lowercase hexadecimal token characters (required)")
	flag.StringVar(&config.version, "version", "", "profile version; defaults to module.json")
	flag.StringVar(&config.listen, "listen", signer.DefaultListenAddress, "literal loopback IP and port")
	flag.BoolVar(&config.workerIsolate, "worker-isolation", false, "run native signing in an isolated child process using the same executable")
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
	if config.directory == "" {
		return errors.New("signer: -directory is required")
	}
	if config.tokenFile == "" {
		return errors.New("signer: -token-file is required")
	}
	if err := signer.ValidateListenAddress(config.listen); err != nil {
		return err
	}
	if config.version != "" {
		if _, err := signer.LookupProfile(config.version); err != nil {
			return err
		}
	}
	token, err := signer.LoadTokenFile(config.tokenFile)
	if err != nil {
		return err
	}
	var backend signer.Backend
	if config.workerIsolate {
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
