//go:build !linux || !cgo || !amd64

package signer

// OpenNative reports a typed unsupported error on non-Linux, non-x86-64, and
// cgo-disabled builds. It deliberately does not inspect a directory or return
// a placeholder backend.
func OpenNative(directory, requestedVersion string) (Backend, error) {
	return nil, unsupportedError()
}
