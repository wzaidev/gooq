//go:build linux && cgo && amd64

package signer

/*
#cgo CFLAGS: -std=c11 -O2 -Wall -Wextra -Werror
#cgo LDFLAGS: -ldl -Wl,-z,relro,-z,now -Wl,--export-dynamic
#include "native/native.c"
#include <stdlib.h>
*/
import "C"

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"
)

var nativeProcess struct {
	sync.Mutex
	attempted bool
	version   string
}

type nativeBackend struct {
	profile Profile
	mu      sync.Mutex

	// Sign is serialized by mu, so the C call can reuse these buffers instead
	// of allocating/freeing command, body and output memory on every call.
	// Each buffer is a separate allocation containing bytes only (no Go
	// pointers), so passing pointers into it to cgo does not point at any Go
	// pointer. C never retains them after neoluna_sign returns.
	commandBuf *[257]byte // max command length 256 + trailing NUL
	outputBuf  *[nativeOutputSize]byte
	bodyBuf    []byte
}

// OpenNative verifies all files before the first dlopen. The native shim has
// process-global state, so a process gets one initialization attempt and one
// pinned profile. Each backend serializes calls through its own mutex.
func OpenNative(directory, requestedVersion string) (Backend, error) {
	module, err := VerifyModule(directory, requestedVersion)
	if err != nil {
		return nil, err
	}
	return openVerifiedNative(module)
}

func openVerifiedNative(module VerifiedModule) (Backend, error) {
	if !module.verified {
		return nil, errors.New("signer: unverified native module")
	}
	nativeProcess.Lock()
	defer nativeProcess.Unlock()
	if nativeProcess.attempted {
		return nil, fmt.Errorf("signer: native backend already initialized or attempted for profile %q", nativeProcess.version)
	}
	nativeProcess.attempted = true
	nativeProcess.version = module.profile.Version

	modulePath := C.CString(module.modulePath)
	defer C.free(unsafe.Pointer(modulePath))
	result := C.neoluna_init(modulePath, C.ulonglong(module.profile.Offset))
	if result != 0 {
		detail := C.GoString(C.neoluna_error())
		return nil, fmt.Errorf("signer: native module initialization failed (%d): %s", int(result), detail)
	}
	return &nativeBackend{
		profile:    cloneProfile(module.profile),
		commandBuf: new([257]byte),
		outputBuf:  new([nativeOutputSize]byte),
	}, nil
}

func (b *nativeBackend) Version() string      { return b.profile.Version }
func (b *nativeBackend) ModuleSHA256() string { return b.profile.ModuleSHA256 }

func (b *nativeBackend) Sign(command string, sequence int32, body []byte) (Signature, error) {
	if !validCommand(command) || len(body) > MaxSourceBytes {
		return Signature{}, errors.New("signer: invalid native signing input")
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	copy(b.commandBuf[:], command)
	b.commandBuf[len(command)] = 0

	// Keep one extra byte so even an empty packet has a non-nil C pointer.
	if cap(b.bodyBuf) < len(body)+1 {
		b.bodyBuf = make([]byte, len(body)+1)
	} else {
		b.bodyBuf = b.bodyBuf[:len(body)+1]
	}
	if len(body) != 0 {
		copy(b.bodyBuf, body)
	} else {
		b.bodyBuf[0] = 0
	}

	result := C.neoluna_sign(
		(*C.char)(unsafe.Pointer(&b.commandBuf[0])),
		(*C.uchar)(unsafe.Pointer(&b.bodyBuf[0])),
		C.int(len(body)),
		C.int(sequence),
		(*C.uchar)(unsafe.Pointer(&b.outputBuf[0])),
	)
	if result != 0 {
		return Signature{}, ErrSignatureUnavailable
	}
	return decodeNativeOutput(b.outputBuf[:])
}
