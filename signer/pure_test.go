package signer

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	pureHistoricalEntropyHex = "0d27c4ef8a687118722c7697b11555b1"
	pureFreshEntropyHex      = "0b30557a9fc4e90e33587da2c7ec1136"
	pureEasyLoginCommand     = "trpc.login.ecdh.EcdhService.SsoNTLoginEasyLogin"
)

func mustPureHex(t testing.TB, value string) []byte {
	t.Helper()
	decoded, err := hex.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}

func newPureForTest(t testing.TB, entropyHex string) *pureBackend {
	t.Helper()
	backend, err := openPure(Version54395, bytes.NewReader(mustPureHex(t, entropyHex)))
	if err != nil {
		t.Fatal(err)
	}
	pure := backend.(*pureBackend)
	pure.now = func() time.Time { return time.Unix(1700000000, 1000) }
	return pure
}

func pureTimeFromC(t testing.TB, value string) time.Time {
	t.Helper()
	counter := mustPureHex(t, value)
	if len(counter) != 4 {
		t.Fatalf("C length = %d, want 4", len(counter))
	}
	micros := binary.BigEndian.Uint32(counter)
	if micros > 999999 {
		t.Fatalf("C micros = %d, want at most 999999", micros)
	}
	return time.Unix(1700000000, int64(micros)*1000)
}

func requirePureSignature(t testing.TB, got Signature, err error, expectedHex string) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	expected := mustPureHex(t, expectedHex)
	if !bytes.Equal(got.Sign, expected) {
		t.Fatalf("signature mismatch\n got: %x\nwant: %x", got.Sign, expected)
	}
	if len(got.Sign) != 48 || len(got.Token) != 0 || len(got.Extra) != 0 {
		t.Fatalf("unexpected output lengths: sign=%d token=%d extra=%d", len(got.Sign), len(got.Token), len(got.Extra))
	}
}

func TestOpenPureWithEntropy(t *testing.T) {
	backend, err := OpenPureWithEntropy(Version54395, bytes.NewReader(make([]byte, 16)))
	if err != nil {
		t.Fatal(err)
	}
	if backend.Version() != Version54395 {
		t.Fatalf("fixture backend version = %q", backend.Version())
	}
}

func TestOpenPureWithClockAndTimeFile(t *testing.T) {
	backend, err := OpenPureWithClock(Version54395, bytes.NewReader(mustPureHex(t, pureHistoricalEntropyHex)), func() (time.Time, error) {
		return pureTimeFromC(t, "000a8836"), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	signature, err := backend.Sign("wtlogin.trans_emp", 1, []byte{1, 2, 3, 4})
	requirePureSignature(t, signature, err, "18ff60d56c5c31f90a86c33352017d44e58adebb3781afe1fa4946f462a3d0a95babb605d0e9d2ecb2b24fe923a6e099")
}

func TestOpenPureWithClockRejectsInvalidReadiness(t *testing.T) {
	now := func() (time.Time, error) { return time.Unix(0, 1000), nil }
	if _, err := OpenPureWithClock(Version54395, bytes.NewReader(make([]byte, 16)), now, nil); err == nil {
		t.Fatal("nil readiness callback accepted")
	}
	check := func() error { return nil }
	if _, err := OpenPureWithClock(Version54395, bytes.NewReader(make([]byte, 16)), now, check, check); err == nil {
		t.Fatal("multiple readiness callbacks accepted")
	}
}

func TestPureTimeFileRejectsInvalidInput(t *testing.T) {
	if _, err := PureTimeFile(filepath.Join(t.TempDir(), "missing.time")); !os.IsNotExist(err) {
		t.Fatalf("missing time file error = %v", err)
	}
	path := filepath.Join(t.TempDir(), "bad.time")
	if err := os.WriteFile(path, []byte("not-a-number"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := PureTimeFile(path); err == nil {
		t.Fatal("invalid time file accepted")
	}
	if err := os.WriteFile(path, []byte("-1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := PureTimeFile(path); !errors.Is(err, errPureNegativeUnixTime) {
		t.Fatalf("negative time file error = %v", err)
	}
}

func TestOpenPurePublicAPI(t *testing.T) {
	// Fixture constructors represent an independent virtual process on every
	// OS. Default OpenPure is tested separately because it is Linux-guarded and
	// deliberately limited to one initialization attempt per OS process.
	backend, err := OpenPureWithEntropy(Version54395, bytes.NewReader(mustPureHex(t, pureHistoricalEntropyHex)))
	if err != nil {
		t.Fatal(err)
	}
	profile, err := LookupProfile(Version54395)
	if err != nil {
		t.Fatal(err)
	}
	if backend.Version() != profile.Version || backend.ModuleSHA256() != profile.ModuleSHA256 {
		t.Fatalf("metadata = %q/%q, want LookupProfile %q/%q", backend.Version(), backend.ModuleSHA256(), profile.Version, profile.ModuleSHA256)
	}
	handler, err := NewHandler(backend, strings.Repeat("0123456789abcdef", 4))
	if err != nil {
		t.Fatalf("pure backend does not satisfy the existing HTTP boundary: %v", err)
	}
	response := serveRequest(handler, authorizedRequest(http.MethodGet, "http://127.0.0.1/health", ""))
	if response.Header().Get(BareLoaderOnlyHeader) != "true" {
		t.Fatalf("pure response headers = %#v; bare-loader scope was not preserved", response.Header())
	}
	body := []byte{0, 1, 2, 0xff}
	original := bytes.Clone(body)
	signature, err := backend.Sign("wtlogin.trans_emp", -123, body)
	if err != nil {
		t.Fatal(err)
	}
	if len(signature.Sign) != 48 || len(signature.Token) != 0 || len(signature.Extra) != 0 {
		t.Fatalf("unexpected public output lengths: %+v", signature)
	}
	if !bytes.Equal(body, original) {
		t.Fatal("public Sign mutated its body")
	}
}

func TestOpenPureDefaultEnvironmentAndSingleInitialization(t *testing.T) {
	backend, err := OpenPure(Version54395)
	if runtime.GOOS != "linux" {
		if backend != nil || !errors.Is(err, ErrUnsupportedPureEnvironment) {
			t.Fatalf("unguarded default OpenPure result = %v/%v", backend, err)
		}
		return
	}
	if err != nil {
		if !errors.Is(err, ErrUnsupportedPureEnvironment) {
			t.Fatalf("default OpenPure error = %v", err)
		}
		t.Logf("host has a known unsupported native environment modifier: %v", err)
		return
	}
	second, err := OpenPure(Version54395)
	if second != nil || err == nil || !strings.Contains(err.Error(), "already initialized or attempted") {
		t.Fatalf("second default OpenPure result = %v/%v", second, err)
	}
	if backend.Version() != Version54395 {
		t.Fatalf("default backend version = %q", backend.Version())
	}
}

func TestPureKnownAnswerNativeAndFreshSubsets(t *testing.T) {
	// These four small fixtures are test-only expected outputs. Production code
	// contains no fixture lookup or expected-signature input.
	tests := []struct {
		name    string
		entropy string
		command string
		body    string
		counter string
		want    string
	}{
		{
			name:    "native47_repeat_0",
			entropy: pureHistoricalEntropyHex,
			command: "wtlogin.trans_emp",
			body:    "01020304",
			counter: "000a8836",
			want:    "18ff60d56c5c31f90a86c33352017d44e58adebb3781afe1fa4946f462a3d0a95babb605d0e9d2ecb2b24fe923a6e099",
		},
		{
			name:    "fresh15_oidb_gate_without_comm",
			entropy: pureFreshEntropyHex,
			command: "OidbSvcTrpcTcp.0x88d_0",
			body:    "c223543385eb0dbf977eb23a83be1a9a94",
			counter: "000361cb",
			want:    "93a63c28e52bf95fe85b2b6cc09f1eba908e9467bc92ba648f2c21d15c7ba79695878ff46a4e4636d459dde0e380cc55",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			backend := newPureForTest(t, test.entropy)
			signature, err := backend.signAtTime(test.command, 1, mustPureHex(t, test.body), pureTimeFromC(t, test.counter))
			requirePureSignature(t, signature, err, test.want)
			if backend.counter != 0 {
				t.Fatalf("ordinary command advanced class counter to %d", backend.counter)
			}
		})
	}

	t.Run("fresh15_reverse_class_order", func(t *testing.T) {
		backend := newPureForTest(t, pureFreshEntropyHex)
		first, err := backend.signAtTime(
			pureEasyLoginCommand,
			1,
			mustPureHex(t, "1249186101ce8bd4ac58474cc53f664a0808aee3307bcd817e55490a7003b0"),
			pureTimeFromC(t, "0003852b"),
		)
		requirePureSignature(t, first, err, "2233707c521e83338270d9f2528b27ad2c8ef61677a2221c99453e66e596b991925798a31a72a6c587d9219af4c8e077")
		if backend.counter != 1 {
			t.Fatalf("first counted class = %d, want 1", backend.counter)
		}
		second, err := backend.signAtTime(
			"wtlogin.login",
			2,
			mustPureHex(t, "259fb2351214f3"),
			pureTimeFromC(t, "0003a42e"),
		)
		requirePureSignature(t, second, err, "e59c4e53abe0a6543ec63df83c8157ae0cc413abde92673aa294700cf57a262f5ddad5c2515e0acfb572b634e50e6f20")
		if backend.counter != 2 {
			t.Fatalf("second counted class = %d, want 2", backend.counter)
		}
	})
}

func TestOpenPureRejectsUnsupportedVersionsBeforeEntropyRead(t *testing.T) {
	for _, version := range []string{"", Version39038, "3.2.35-99999", Version54395 + " "} {
		t.Run(fmt.Sprintf("version_%q", version), func(t *testing.T) {
			source := &pureTrackingReader{data: make([]byte, 16), chunk: 16}
			backend, err := openPure(version, source)
			if backend != nil || !errors.Is(err, ErrUnsupportedProfile) {
				t.Fatalf("backend = %v, error = %v, want nil/ErrUnsupportedProfile", backend, err)
			}
			if source.reads != 0 || source.position != 0 {
				t.Fatalf("unsupported version consumed entropy: reads=%d position=%d", source.reads, source.position)
			}
		})
	}
	if backend, err := OpenPure(Version39038); backend != nil || !errors.Is(err, ErrUnsupportedProfile) {
		t.Fatalf("public OpenPure unsupported result = %v/%v", backend, err)
	}
}

func TestOpenPureEntropyShortReadsAndErrors(t *testing.T) {
	for _, length := range []int{0, 1, 15} {
		t.Run(fmt.Sprintf("short_%d", length), func(t *testing.T) {
			backend, err := openPure(Version54395, bytes.NewReader(make([]byte, length)))
			if backend != nil || err == nil {
				t.Fatalf("backend = %v, error = %v, want nil/error", backend, err)
			}
			if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatalf("short-read error = %v, want EOF or unexpected EOF", err)
			}
		})
	}
	if backend, err := openPure(Version54395, nil); backend != nil || err == nil {
		t.Fatalf("nil entropy reader result = %v/%v", backend, err)
	}
	sentinel := errors.New("entropy source failed")
	if backend, err := openPure(Version54395, pureErrorReader{err: sentinel}); backend != nil || !errors.Is(err, sentinel) {
		t.Fatalf("entropy failure result = %v/%v", backend, err)
	}
}

type pureErrorReader struct{ err error }

func (r pureErrorReader) Read([]byte) (int, error) { return 0, r.err }

type pureTrackingReader struct {
	data     []byte
	chunk    int
	position int
	reads    int
}

func (r *pureTrackingReader) Read(destination []byte) (int, error) {
	r.reads++
	if r.position == len(r.data) {
		return 0, io.EOF
	}
	limit := len(destination)
	if r.chunk > 0 && limit > r.chunk {
		limit = r.chunk
	}
	if remaining := len(r.data) - r.position; limit > remaining {
		limit = remaining
	}
	n := copy(destination[:limit], r.data[r.position:r.position+limit])
	r.position += n
	return n, nil
}

func TestPureEntropyReadOnceCopiedAndResultsIsolated(t *testing.T) {
	data := append(mustPureHex(t, pureHistoricalEntropyHex), 0xde, 0xad, 0xbe, 0xef)
	source := &pureTrackingReader{data: data, chunk: 3}
	opened, err := openPure(Version54395, source)
	if err != nil {
		t.Fatal(err)
	}
	backend := opened.(*pureBackend)
	if source.position != 16 {
		t.Fatalf("constructor consumed %d bytes, want exactly 16", source.position)
	}
	constructorReads := source.reads
	if constructorReads < 2 {
		t.Fatal("test reader did not exercise chunked io.ReadFull")
	}
	for index := range source.data {
		source.data[index] ^= 0xff
	}
	backend.now = func() time.Time { return pureTimeFromC(t, "000a8836") }
	body := []byte{1, 2, 3, 4}
	originalBody := bytes.Clone(body)
	const expected = "18ff60d56c5c31f90a86c33352017d44e58adebb3781afe1fa4946f462a3d0a95babb605d0e9d2ecb2b24fe923a6e099"
	first, err := backend.Sign("wtlogin.trans_emp", 1, body)
	requirePureSignature(t, first, err, expected)
	for index := range first.Sign {
		first.Sign[index] = 0
	}
	second, err := backend.Sign("wtlogin.trans_emp", 1, body)
	requirePureSignature(t, second, err, expected)
	if !bytes.Equal(body, originalBody) {
		t.Fatal("Sign mutated body")
	}
	if source.reads != constructorReads || source.position != 16 {
		t.Fatalf("Sign reread entropy: reads %d -> %d, position %d", constructorReads, source.reads, source.position)
	}
}

func TestPureInvalidInputAndInternalFailuresFailClosed(t *testing.T) {
	backend := newPureForTest(t, pureFreshEntropyHex)
	clockCalls := 0
	backend.now = func() time.Time {
		clockCalls++
		return time.Unix(0, 1000)
	}
	oversize := make([]byte, MaxSourceBytes+1)
	tests := []struct {
		name    string
		command string
		body    []byte
	}{
		{"empty", "", nil},
		{"too_long", strings.Repeat("a", 257), nil},
		{"space", "wtlogin login", nil},
		{"non_ascii", "wtlogın.login", nil},
		{"nul_middle", "wtlogin.login\x00ignored", nil},
		{"nul_only", "\x00", nil},
		{"nul_comm", "pre\x00Login\x00post", nil},
		{"oversize", pureEasyLoginCommand, oversize},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			signature, err := backend.Sign(test.command, 1, test.body)
			if err == nil || err.Error() != "signer: invalid pure signing input" || errors.Is(err, ErrSignatureUnavailable) {
				t.Fatalf("invalid-input error = %v", err)
			}
			if len(signature.Sign) != 0 || len(signature.Token) != 0 || len(signature.Extra) != 0 {
				t.Fatalf("invalid input returned output: %+v", signature)
			}
			if backend.counter != 0 {
				t.Fatalf("invalid input advanced counter to %d", backend.counter)
			}
		})
	}
	if clockCalls != 0 {
		t.Fatalf("invalid input read the clock %d times", clockCalls)
	}

	signature, err := backend.signAtTime(pureEasyLoginCommand, 1, nil, time.Unix(-1, 999999999))
	if !errors.Is(err, ErrSignatureUnavailable) || len(signature.Sign) != 0 || backend.counter != 0 {
		t.Fatalf("negative time result = %+v/%v, counter=%d", signature, err, backend.counter)
	}
	valid, err := backend.Sign(pureEasyLoginCommand, 1, nil)
	if err != nil || len(valid.Sign) != 48 || backend.counter != 1 || clockCalls != 1 {
		t.Fatalf("valid call after rejection = %d bytes/%v, counter=%d clocks=%d", len(valid.Sign), err, backend.counter, clockCalls)
	}
	if _, err := backend.Sign(pureEasyLoginCommand, 1, nil); err != nil || clockCalls != 2 {
		t.Fatalf("second valid call error=%v clocks=%d, want one new clock read", err, clockCalls)
	}

	privateFailure := errors.New("private internal failure")
	ordinary := newPureForTest(t, pureFreshEntropyHex)
	ordinary.signState = func([]byte, pureSigningState) ([]byte, error) {
		return nil, privateFailure
	}
	failed, err := ordinary.signAtTime("local.synthetic", 1, nil, time.Unix(0, 1000))
	if !errors.Is(err, ErrSignatureUnavailable) || errors.Is(err, privateFailure) || len(failed.Sign) != 0 {
		t.Fatalf("internal failure leaked or returned output: %+v/%v", failed, err)
	}
	ordinary.signState = nil
	failed, err = ordinary.signAtTime("local.synthetic", 1, nil, time.Unix(0, 1000))
	if !errors.Is(err, ErrSignatureUnavailable) || len(failed.Sign) != 0 {
		t.Fatalf("missing internal implementation result = %+v/%v", failed, err)
	}
}

func TestPureMaximumInputAndCounterSaturation(t *testing.T) {
	backend := newPureForTest(t, pureFreshEntropyHex)
	command := strings.Repeat("a", 256)
	body := make([]byte, MaxSourceBytes)
	signature, err := backend.signAtTime(command, -1<<31, body, time.Unix(4102444800, 999999999))
	if err != nil || len(signature.Sign) != 48 {
		t.Fatalf("maximum accepted input returned %d bytes/%v", len(signature.Sign), err)
	}
	if backend.counter != 0 {
		t.Fatal("ordinary maximum command changed class counter")
	}

	counted := newPureForTest(t, pureFreshEntropyHex)
	counted.counter = 0xfffe
	for index, command := range []string{pureEasyLoginCommand, "wtlogin.login", "wtlogin.login", "local.synthetic"} {
		result, err := counted.signAtTime(command, int32(index), nil, time.Unix(0, 1000))
		if err != nil || len(result.Sign) != 48 {
			t.Fatalf("saturation call %d returned %d bytes/%v", index, len(result.Sign), err)
		}
	}
	if counted.counter != 0xffff {
		t.Fatalf("counter wrapped or failed to saturate: %#04x", counted.counter)
	}
	if got := pureCommandField(0xffff); got != [9]byte{0x06, 0xff, 0xff, 0xff, 0x00, 0, 0, 0, 0} {
		t.Fatalf("saturated command field = %x", got)
	}
}

func TestPureCounterTimeRemaindersAndSequence(t *testing.T) {
	for _, test := range []struct {
		nanoseconds int64
		want        string
	}{
		{0, "00000000"},
		{999, "00000000"},
		{1000, "00000001"},
		{999999, "000003e7"},
		{1000000, "000003e8"},
		{999999999, "000f423f"},
	} {
		counter, err := pureCounterAtTime(time.Unix(1700000000, test.nanoseconds))
		if err != nil {
			t.Fatal(err)
		}
		if got := hex.EncodeToString(counter[:]); got != test.want {
			t.Errorf("C at %dns = %s, want %s", test.nanoseconds, got, test.want)
		}
	}

	now := pureTimeFromC(t, "0003852b")
	body := mustPureHex(t, "1249186101ce8bd4ac58474cc53f664a0808aee3307bcd817e55490a7003b0")
	var expected []byte
	for _, sequence := range []int32{0, 1, -1, 1<<31 - 1, -1 << 31} {
		backend := newPureForTest(t, pureFreshEntropyHex)
		signature, err := backend.signAtTime(pureEasyLoginCommand, sequence, body, now)
		if err != nil {
			t.Fatal(err)
		}
		if expected == nil {
			expected = bytes.Clone(signature.Sign)
		} else if !bytes.Equal(signature.Sign, expected) {
			t.Fatalf("sequence %d changed the recovered formula output", sequence)
		}
	}
}

func TestPureEveryCountedCommandAdvancesProductionCounter(t *testing.T) {
	commands := []string{
		"wtlogin.login",
		"trpc.login.ecdh.EcdhService.SsoNTLoginPasswordLogin",
		"trpc.login.ecdh.EcdhService.SsoNTLoginEasyLogin",
		"trpc.login.ecdh.EcdhService.SsoNTLoginPasswordLoginNewDevice",
		"trpc.login.ecdh.EcdhService.SsoNTLoginEasyLoginUnusualDevice",
		"trpc.login.ecdh.EcdhService.SsoNTLoginPasswordLoginUnusualDevice",
		"trpc.login.ecdh.EcdhService.SsoNTLoginAuthLogin",
		"trpc.login.ecdh.EcdhService.SsoNTLoginTgtExchangeFastLogin",
	}
	for _, command := range commands {
		t.Run(command, func(t *testing.T) {
			backend := newPureForTest(t, pureFreshEntropyHex)
			if !pureIsClassCounted(command) || !pureIsClassCounted(strings.ToUpper(command)) {
				t.Fatal("counted command or its ASCII uppercase fold was not recognized")
			}
			signature, err := backend.Sign(command, 1, []byte{1, 2, 3, 4})
			if err != nil || len(signature.Sign) != 48 || backend.counter != 1 {
				t.Fatalf("counted call = %d bytes/%v, counter=%d", len(signature.Sign), err, backend.counter)
			}
			if pureIsClassCounted(command + ".synthetic") {
				t.Fatal("counted prefix was incorrectly accepted as an exact command")
			}
		})
	}
}

func TestPureSignContextCancellationAndQueueBound(t *testing.T) {
	backend := newPureForTest(t, pureFreshEntropyHex)
	entered := make(chan struct{})
	release := make(chan struct{})
	var clockCalls atomic.Int32
	backend.now = func() time.Time {
		if clockCalls.Add(1) == 1 {
			close(entered)
			<-release
		}
		return time.Unix(1700000000, 1000)
	}
	type result struct {
		signature Signature
		err       error
	}
	first := make(chan result, 1)
	go func() {
		signature, err := backend.Sign(pureEasyLoginCommand, 1, nil)
		first <- result{signature, err}
	}()
	<-entered

	ctx, cancel := context.WithCancel(context.Background())
	secondStarted := make(chan struct{})
	second := make(chan result, 1)
	go func() {
		close(secondStarted)
		signature, err := backend.SignContext(ctx, pureEasyLoginCommand, 2, nil)
		second <- result{signature, err}
	}()
	<-secondStarted
	cancel()
	select {
	case outcome := <-second:
		if !errors.Is(outcome.err, ErrSignatureUnavailable) || len(outcome.signature.Sign) != 0 {
			t.Fatalf("canceled queued call = %+v/%v", outcome.signature, outcome.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled queued call did not stop waiting")
	}
	close(release)
	outcome := <-first
	if outcome.err != nil || len(outcome.signature.Sign) != 48 {
		t.Fatalf("first call = %d bytes/%v", len(outcome.signature.Sign), outcome.err)
	}
	if backend.counter != 1 || clockCalls.Load() != 1 {
		t.Fatalf("canceled call changed state: counter=%d clocks=%d", backend.counter, clockCalls.Load())
	}

	precanceled, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	rejected, err := backend.SignContext(precanceled, pureEasyLoginCommand, 3, nil)
	if !errors.Is(err, ErrSignatureUnavailable) || len(rejected.Sign) != 0 || backend.counter != 1 || clockCalls.Load() != 1 {
		t.Fatalf("pre-canceled call changed state: %+v/%v counter=%d clocks=%d", rejected, err, backend.counter, clockCalls.Load())
	}

	for index := 0; index < pureMaxInFlight; index++ {
		backend.inFlight <- struct{}{}
	}
	saturated, err := backend.Sign(pureEasyLoginCommand, 4, nil)
	if !errors.Is(err, ErrSignatureUnavailable) || len(saturated.Sign) != 0 || backend.counter != 1 || clockCalls.Load() != 1 {
		t.Fatalf("saturated queue call changed state: %+v/%v counter=%d clocks=%d", saturated, err, backend.counter, clockCalls.Load())
	}
	for index := 0; index < pureMaxInFlight; index++ {
		<-backend.inFlight
	}
}

func TestPureConcurrentCallsMatchSerializedClassSet(t *testing.T) {
	const count = 32
	now := time.Unix(1700000000, 690230000)
	body := []byte{1, 2, 3, 4}
	serial := newPureForTest(t, pureFreshEntropyHex)
	expected := make(map[string]struct{}, count)
	for index := 0; index < count; index++ {
		signature, err := serial.signAtTime(pureEasyLoginCommand, 0, body, now)
		if err != nil {
			t.Fatal(err)
		}
		expected[hex.EncodeToString(signature.Sign)] = struct{}{}
	}
	if len(expected) != count {
		t.Fatalf("serial class set has %d unique signatures, want %d", len(expected), count)
	}

	concurrent := newPureForTest(t, pureFreshEntropyHex)
	var clockCalls atomic.Int32
	concurrent.now = func() time.Time {
		clockCalls.Add(1)
		return now
	}
	type result struct {
		signature Signature
		err       error
	}
	results := make(chan result, count)
	start := make(chan struct{})
	var group sync.WaitGroup
	for index := 0; index < count; index++ {
		group.Add(1)
		go func(sequence int32) {
			defer group.Done()
			<-start
			signature, err := concurrent.Sign(pureEasyLoginCommand, sequence, body)
			results <- result{signature: signature, err: err}
		}(int32(index))
	}
	close(start)
	group.Wait()
	close(results)

	seen := make(map[string]struct{}, count)
	for result := range results {
		if result.err != nil {
			t.Fatal(result.err)
		}
		key := hex.EncodeToString(result.signature.Sign)
		if _, ok := expected[key]; !ok {
			t.Fatalf("concurrent signature is outside serialized class set: %s", key)
		}
		if _, duplicate := seen[key]; duplicate {
			t.Fatalf("duplicate concurrent class/signature: %s", key)
		}
		seen[key] = struct{}{}
		if len(result.signature.Token) != 0 || len(result.signature.Extra) != 0 {
			t.Fatal("concurrent call returned token or extra")
		}
	}
	if len(seen) != count || concurrent.counter != count || clockCalls.Load() != count {
		t.Fatalf("unique=%d counter=%d clocks=%d, want %d each", len(seen), concurrent.counter, clockCalls.Load(), count)
	}
}
