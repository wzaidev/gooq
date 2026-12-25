package signer

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	pureEntropyLength = 16
	pureMaxInFlight   = 32
)

var (
	errPureNegativeUnixTime = errors.New("signer: negative Unix time is outside the validated pure profile")
	// ErrUnsupportedPureEnvironment reports a runtime environment with a known
	// native flags/reserved contradiction, or a platform without an environment
	// guard. It never enables a native or unsigned fallback.
	ErrUnsupportedPureEnvironment = errors.New("signer: unsupported pure runtime environment")
)

var pureProcess struct {
	sync.Mutex
	attempted bool
	version   string
}

type pureBackend struct {
	gate             chan struct{}
	inFlight         chan struct{}
	profile          Profile
	entropy          [pureEntropyLength]byte
	counter          uint16
	now              func() time.Time
	clockErr         error
	checkEnvironment bool
	environmentCheck func() error
	environmentErr   error
	fixture          bool
	readyCheck       func() error
	signState        func([]byte, pureSigningState) ([]byte, error)
}

// OpenPure constructs the opt-in, standard-library-only bare-loader backend.
// It supports only Version54395 with an empty context and empty token/extra.
// No module directory is consulted and no native module or CGO is used.
//
// Version and ModuleSHA256 expose metadata from LookupProfile for API
// compatibility. They do not mean that module bytes were loaded or verified.
// The 16-byte process entropy is read once from crypto/rand.Reader. Each valid
// signing call reads time.Now once and the complete operation is serialized.
// Like OpenNative, the default constructor permits one initialization attempt
// per OS process; fixture constructors below are explicitly independent virtual
// processes and are not native process-state equivalents.
func OpenPure(version string) (Backend, error) {
	if _, err := LookupProfile(version); err != nil {
		return nil, err
	}
	if version != Version54395 {
		return nil, fmt.Errorf("%w: pure backend supports only %q", ErrUnsupportedProfile, Version54395)
	}
	pureProcess.Lock()
	defer pureProcess.Unlock()
	if pureProcess.attempted {
		return nil, fmt.Errorf("signer: pure backend already initialized or attempted for profile %q", pureProcess.version)
	}
	pureProcess.attempted = true
	pureProcess.version = version
	if err := pureCheckEnvironment(); err != nil {
		return nil, err
	}
	opened, err := openPure(version, rand.Reader)
	if err != nil {
		return nil, err
	}
	opened.(*pureBackend).checkEnvironment = true
	return opened, nil
}

// OpenPureWithEntropy is the deterministic fixture constructor used for local
// differential testing. Production callers should use OpenPure, which always
// sources entropy from crypto/rand.Reader. The source is read exactly once.
func OpenPureWithEntropy(version string, source io.Reader) (Backend, error) {
	backend, err := openPure(version, source)
	if err != nil {
		return nil, err
	}
	backend.(*pureBackend).fixture = true
	return backend, nil
}

// OpenPureWithClock is a deterministic differential-test constructor. The
// default OpenPure path always uses time.Now; callers must not use a fixture
// clock as a claim of request-independent native prediction. An optional
// readiness function checks current clock availability without consuming the
// signing clock's observed sequence; it must be side-effect-free.
func OpenPureWithClock(version string, source io.Reader, now func() (time.Time, error), readiness ...func() error) (Backend, error) {
	if now == nil {
		return nil, errors.New("signer: pure clock is required")
	}
	if len(readiness) > 1 || (len(readiness) == 1 && readiness[0] == nil) {
		return nil, errors.New("signer: pure readiness check is invalid")
	}
	if source == nil {
		source = rand.Reader
	}
	backend, err := openPure(version, source)
	if err != nil {
		return nil, err
	}
	backend.(*pureBackend).fixture = true
	if len(readiness) == 1 {
		backend.(*pureBackend).readyCheck = readiness[0]
	}
	backend.(*pureBackend).now = func() time.Time {
		value, err := now()
		backend.(*pureBackend).clockErr = err
		return value
	}
	return backend, nil
}

// PureTimeFile reads one nonnegative Unix-nanosecond fixture value. It is
// intentionally small to keep the differential input bounded.
func PureTimeFile(path string) (time.Time, error) {
	file, err := os.Open(path)
	if err != nil {
		return time.Time{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return time.Time{}, err
	}
	if !info.Mode().IsRegular() {
		return time.Time{}, errors.New("signer: pure time file must be a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(file, 65))
	if err != nil {
		return time.Time{}, err
	}
	if len(data) > 64 {
		return time.Time{}, errors.New("signer: pure time file is too long")
	}
	value, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("signer: parse pure time file: %w", err)
	}
	if value < 0 {
		return time.Time{}, errPureNegativeUnixTime
	}
	return time.Unix(0, value), nil
}

// openPure is the deterministic constructor seam used by package tests. The
// public constructor always supplies crypto/rand.Reader.
func openPure(version string, source io.Reader) (Backend, error) {
	profile, err := LookupProfile(version)
	if err != nil {
		return nil, err
	}
	if version != Version54395 {
		return nil, fmt.Errorf("%w: pure backend supports only %q", ErrUnsupportedProfile, Version54395)
	}
	if source == nil {
		return nil, errors.New("signer: pure entropy reader is required")
	}
	var entropy [pureEntropyLength]byte
	if _, err := io.ReadFull(source, entropy[:]); err != nil {
		return nil, fmt.Errorf("signer: read 16-byte pure entropy: %w", err)
	}
	return &pureBackend{
		gate:      make(chan struct{}, 1),
		inFlight:  make(chan struct{}, pureMaxInFlight),
		profile:   cloneProfile(profile),
		entropy:   entropy,
		now:       time.Now,
		signState: pureSignState,
	}, nil
}

// Version returns the LookupProfile algorithm-profile version. It is not a
// claim that native module bytes were loaded or verified.
func (b *pureBackend) Version() string { return b.profile.Version }

// BareLoaderOnly identifies the restricted research scope across the HTTP
// boundary. It is metadata, not QQ session or server-acceptance evidence.
func (b *pureBackend) BareLoaderOnly() bool { return true }

// ModuleSHA256 returns the LookupProfile algorithm-profile digest. OpenPure
// does not read, load, or hash the corresponding native module.
func (b *pureBackend) ModuleSHA256() string { return b.profile.ModuleSHA256 }

func validPureInput(command string, body []byte) bool {
	// Keep the R6 raw-C-string ambiguity fail-closed even though validCommand
	// independently rejects NUL. This check must precede every class transition.
	return strings.IndexByte(command, 0) < 0 && validCommand(command) && len(body) <= MaxSourceBytes
}

func invalidPureInput() (Signature, error) {
	return Signature{}, errors.New("signer: invalid pure signing input")
}

// verifyEnvironment latches every known environment failure for the lifetime
// of the backend. Native workers can retain flags/reserved after a DSO unload
// or hostname restoration, so recovering the visible environment must not make
// pure silently return to its baseline output. A fresh process is required.
func (b *pureBackend) verifyEnvironment() error {
	if b.environmentErr != nil {
		return b.environmentErr
	}
	if !b.checkEnvironment {
		return nil
	}
	check := b.environmentCheck
	if check == nil {
		check = pureCheckEnvironment
	}
	if err := check(); err != nil {
		b.environmentErr = err
		return err
	}
	return nil
}

func (b *pureBackend) Sign(command string, sequence int32, body []byte) (Signature, error) {
	return b.SignContext(context.Background(), command, sequence, body)
}

// SignContext bounds queued work and supports cancellation before clock reads
// and class transitions. Once signing has begun, cancellation does not roll
// back native-compatible state transitions or pretend the outcome is known.
func (b *pureBackend) SignContext(ctx context.Context, command string, sequence int32, body []byte) (Signature, error) {
	if !validPureInput(command, body) {
		return invalidPureInput()
	}
	if b == nil || ctx == nil {
		return Signature{}, ErrSignatureUnavailable
	}
	if err := b.acquire(ctx); err != nil {
		return Signature{}, err
	}
	defer b.release()
	if err := ctx.Err(); err != nil {
		return Signature{}, ErrSignatureUnavailable
	}
	if err := b.verifyEnvironment(); err != nil {
		return Signature{}, err
	}
	if b.now == nil {
		return Signature{}, ErrSignatureUnavailable
	}
	return b.signLocked(command, sequence, body, b.now())
}

func (b *pureBackend) acquire(ctx context.Context) error {
	if b.gate == nil || b.inFlight == nil {
		return ErrSignatureUnavailable
	}
	select {
	case b.inFlight <- struct{}{}:
	default:
		return ErrSignatureUnavailable
	}
	select {
	case b.gate <- struct{}{}:
		return nil
	case <-ctx.Done():
		<-b.inFlight
		return ErrSignatureUnavailable
	}
}

func (b *pureBackend) release() {
	<-b.gate
	<-b.inFlight
}

// CheckReady enters the same bounded gate used for signing without reading a
// clock, advancing class, or producing a signature. It reports only current
// process readiness; it is not a native-authenticity or QQ-acceptance claim.
func (b *pureBackend) CheckReady(ctx context.Context) error {
	if b == nil || ctx == nil {
		return ErrSignatureUnavailable
	}
	if err := b.acquire(ctx); err != nil {
		return err
	}
	defer b.release()
	if err := ctx.Err(); err != nil {
		return ErrSignatureUnavailable
	}
	if err := b.verifyEnvironment(); err != nil {
		return err
	}
	if b.now == nil || b.signState == nil {
		return ErrSignatureUnavailable
	}
	if b.readyCheck != nil {
		if err := b.readyCheck(); err != nil {
			return ErrSignatureUnavailable
		}
	}
	return nil
}

// signAtTime preserves the research API's observed-state replay seam for
// package tests. Public callers always use Sign or SignContext.
func (b *pureBackend) signAtTime(command string, sequence int32, body []byte, now time.Time) (Signature, error) {
	if !validPureInput(command, body) {
		return invalidPureInput()
	}
	if b == nil {
		return Signature{}, ErrSignatureUnavailable
	}
	if err := b.acquire(context.Background()); err != nil {
		return Signature{}, err
	}
	defer b.release()
	if err := b.verifyEnvironment(); err != nil {
		return Signature{}, err
	}
	return b.signLocked(command, sequence, body, now)
}

func (b *pureBackend) signLocked(command string, sequence int32, body []byte, now time.Time) (Signature, error) {
	_ = sequence // The locked formula has no direct sequence input.
	if b.clockErr != nil {
		return Signature{}, ErrSignatureUnavailable
	}
	if b.signState == nil {
		return Signature{}, ErrSignatureUnavailable
	}
	counter, err := pureCounterAtTime(now)
	if err != nil {
		return Signature{}, ErrSignatureUnavailable
	}

	class := uint16(0)
	if pureIsClassCounted(command) {
		if b.counter != 0xffff {
			b.counter++
		}
		class = b.counter
	}
	commandField := pureCommandField(class)
	flags := byte(0x80 | 0x08) // Native bare-loader BaseFlags plus GateBit3.
	if pureUsesCommPath(command) {
		flags |= 0x02 // CommNonQQ only when this command executes the comm path.
	}

	// As in the reviewed command-go-signer composition, a later internal error
	// does not roll back an already evaluated class transition. It fails closed
	// without detailed errors, output, native fallback, or an unsigned result.
	signature, err := b.signState(body, pureSigningState{
		C:            counter[:],
		Flags:        flags,
		CommandField: commandField[:],
		Entropy:      b.entropy[:],
	})
	if err != nil || len(signature) != 48 {
		return Signature{}, ErrSignatureUnavailable
	}
	return Signature{Sign: signature}, nil
}

func pureCounterAtTime(now time.Time) ([4]byte, error) {
	var counter [4]byte
	if now.Unix() < 0 {
		return counter, errPureNegativeUnixTime
	}
	// For nonnegative time this is BE32((now_ns%1e9)/1000). Using the
	// nanosecond field also avoids UnixNano's int64 range restriction.
	binary.BigEndian.PutUint32(counter[:], uint32(now.Nanosecond()/1000))
	return counter, nil
}

func pureIsClassCounted(command string) bool {
	folded := []byte(command)
	for index, value := range folded {
		if value >= 0x80 {
			return false
		}
		if 'A' <= value && value <= 'Z' {
			folded[index] = value + ('a' - 'A')
		}
	}
	switch string(folded) {
	case "wtlogin.login",
		"trpc.login.ecdh.ecdhservice.ssontloginpasswordlogin",
		"trpc.login.ecdh.ecdhservice.ssontlogineasylogin",
		"trpc.login.ecdh.ecdhservice.ssontloginpasswordloginnewdevice",
		"trpc.login.ecdh.ecdhservice.ssontlogineasyloginunusualdevice",
		"trpc.login.ecdh.ecdhservice.ssontloginpasswordloginunusualdevice",
		"trpc.login.ecdh.ecdhservice.ssontloginauthlogin",
		"trpc.login.ecdh.ecdhservice.ssontlogintgtexchangefastlogin":
		return true
	default:
		return false
	}
}

func pureUsesCommPath(command string) bool {
	return strings.Contains(command, "login") || strings.Contains(command, "Login")
}

func pureCommandField(class uint16) [9]byte {
	// 06 || LE16(class) || LE16(empty-context word 00ff) || 00000000.
	return [9]byte{0x06, byte(class), byte(class >> 8), 0xff, 0x00, 0, 0, 0, 0}
}

type pureSigningState struct {
	C            []byte
	Flags        byte
	CommandField []byte
	Entropy      []byte
}

func pureSignState(body []byte, state pureSigningState) ([]byte, error) {
	if len(state.C) != 4 || len(state.CommandField) != 9 || len(state.Entropy) != pureEntropyLength {
		return nil, errors.New("signer: invalid internal pure state")
	}
	derived := pureDeriveFromSeed(binary.LittleEndian.Uint32(state.C))
	bodyDigest := md5.Sum(body)
	var earlyInput [20]byte
	copy(earlyInput[0:16], bodyDigest[:])
	copy(earlyInput[16:20], state.C)

	earlyValue, err := pureExecuteEarly(earlyInput[:], derived.w)
	if err != nil {
		return nil, err
	}
	earlyDigest := md5.Sum(earlyValue[:])

	var crcInput [16]byte
	copy(crcInput[0:4], derived.t[:])
	copy(crcInput[4:8], state.C)
	copy(crcInput[8:16], earlyDigest[:8])
	crc16 := uint16(crc32.ChecksumIEEE(crcInput[:]) >> 16)

	var boundary [46]byte
	binary.BigEndian.PutUint16(boundary[0:2], crc16)
	boundary[2] = derived.t[0]
	boundary[3] = state.Flags
	copy(boundary[4:7], derived.t[1:4])
	copy(boundary[7:11], state.C)
	copy(boundary[11:19], earlyDigest[:8])
	copy(boundary[19:28], state.CommandField)
	copy(boundary[28:44], state.Entropy)
	boundary[44] = 0xee
	boundary[45] = 0
	return pureEncryptFinalRaw(boundary[:])
}

// pureExecuteEarly is the locked compact form of the recovered 220-write
// program: little-endian W words XOR input and the constant 0x81. There is no
// address map, opcode interpreter, JSON, expected output, or hidden state.
func pureExecuteEarly(input []byte, words [5]uint32) ([20]byte, error) {
	var output [20]byte
	if len(input) != len(output) {
		return output, errors.New("signer: invalid internal early input")
	}
	for index := range output {
		word := words[index/4]
		shift := uint(index%4) * 8
		output[index] = input[index] ^ byte(word>>shift) ^ 0x81
	}
	return output, nil
}
