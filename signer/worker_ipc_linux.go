//go:build linux

package signer

import (
	"errors"
	"io"
	"os"
	"os/exec"
)

// prepareWorkerIPC gives the Linux worker dedicated inherited descriptors:
// child fd 3 reads requests and child fd 4 writes responses. The official
// module's stdout/stderr may contain native debug output and are sent to the
// null device, never into the binary IPC stream.
func prepareWorkerIPC(command *exec.Cmd) (io.WriteCloser, io.ReadCloser, []*os.File, error) {
	requestRead, requestWrite, err := os.Pipe()
	if err != nil {
		return nil, nil, nil, err
	}
	responseRead, responseWrite, err := os.Pipe()
	if err != nil {
		_ = requestRead.Close()
		_ = requestWrite.Close()
		return nil, nil, nil, err
	}
	command.Stdin = nil
	command.Stdout = nil
	command.Stderr = nil
	command.ExtraFiles = []*os.File{requestRead, responseWrite}
	return requestWrite, responseRead, []*os.File{requestRead, responseWrite}, nil
}

// WorkerStreams returns the dedicated inherited worker protocol descriptors.
// It is exported for cmd/acidify-signer's trusted internal worker mode.
func WorkerStreams() (io.Reader, io.Writer, func(), error) {
	input := os.NewFile(3, "worker-request")
	output := os.NewFile(4, "worker-response")
	if input == nil || output == nil {
		if input != nil {
			_ = input.Close()
		}
		if output != nil {
			_ = output.Close()
		}
		return nil, nil, nil, errors.New("signer: internal worker requires inherited descriptors 3 and 4")
	}
	return input, output, func() {
		_ = input.Close()
		_ = output.Close()
	}, nil
}
