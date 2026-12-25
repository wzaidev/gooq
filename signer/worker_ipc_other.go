//go:build !linux

package signer

import (
	"io"
	"os"
	"os/exec"
)

// Non-Linux builds use standard pipes. They are used by the offline fake
// worker tests on Windows; production native worker isolation targets Linux.
func prepareWorkerIPC(command *exec.Cmd) (io.WriteCloser, io.ReadCloser, []*os.File, error) {
	requestWrite, err := command.StdinPipe()
	if err != nil {
		return nil, nil, nil, err
	}
	responseRead, err := command.StdoutPipe()
	if err != nil {
		_ = requestWrite.Close()
		return nil, nil, nil, err
	}
	if command.Stderr == nil {
		command.Stderr = io.Discard
	}
	return requestWrite, responseRead, nil, nil
}

func WorkerStreams() (io.Reader, io.Writer, func(), error) {
	return os.Stdin, os.Stdout, func() {}, nil
}
