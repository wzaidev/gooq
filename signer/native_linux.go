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

const nativeOutputSize = 0x300

var nativeProcess struct {
	sync.Mutex
	attempted bool
	version   string
}

type nativeBackend struct {
	profile Profile
	mu      sync.Mutex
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
	return &nativeBackend{profile: cloneProfile(module.profile)}, nil
}

func (b *nativeBackend) Version() string      { return b.profile.Version }
func (b *nativeBackend) ModuleSHA256() string { return b.profile.ModuleSHA256 }

func (b *nativeBackend) Sign(command string, sequence int32, body []byte) (Signature, error) {
	if !validCommand(command) || len(body) > MaxSourceBytes {
		return Signature{}, errors.New("signer: invalid native signing input")
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	nativeCommand := C.CString(command)
	defer C.free(unsafe.Pointer(nativeCommand))
	// Allocate one extra byte so even an empty packet has a non-nil C pointer.
	nativeBody := C.malloc(C.size_t(len(body) + 1))
	if nativeBody == nil {
		return Signature{}, errors.New("signer: native input allocation failed")
	}
	defer C.free(nativeBody)
	if len(body) != 0 {
		copy(unsafe.Slice((*byte)(nativeBody), len(body)), body)
	}
	nativeOutput := C.malloc(nativeOutputSize)
	if nativeOutput == nil {
		return Signature{}, errors.New("signer: native output allocation failed")
	}
	defer C.free(nativeOutput)

	result := C.neoluna_sign(
		nativeCommand,
		(*C.uchar)(nativeBody),
		C.int(len(body)),
		C.int(sequence),
		(*C.uchar)(nativeOutput),
	)
	if result != 0 {
		return Signature{}, ErrSignatureUnavailable
	}
	output := unsafe.Slice((*byte)(nativeOutput), nativeOutputSize)
	signature := Signature{
		Token: append([]byte(nil), output[0:0+int(output[0xff])]...),
		Extra: append([]byte(nil), output[0x100:0x100+int(output[0x1ff])]...),
		Sign:  append([]byte(nil), output[0x200:0x200+int(output[0x2ff])]...),
	}
	if len(signature.Sign) == 0 {
		return Signature{}, ErrSignatureUnavailable
	}
	return signature, nil
}
