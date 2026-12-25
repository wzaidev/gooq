//go:build linux && cgo && amd64

package signer

import (
	"bytes"
	"fmt"
	"os"
	"testing"
)

// BenchmarkNativeDirectSign requires ACIDIFY_NATIVE_BENCH_DIR pointing at the
// verified official module directory. It never performs network I/O. Results
// are native-process measurements, not QQ acceptance or request prediction.
func BenchmarkNativeDirectSign(b *testing.B) {
	directory := os.Getenv("ACIDIFY_NATIVE_BENCH_DIR")
	if directory == "" {
		b.Skip("set ACIDIFY_NATIVE_BENCH_DIR for real native benchmark")
	}
	backend, err := OpenNative(directory, nativeTestVersion())
	if err != nil {
		b.Fatal(err)
	}
	for _, size := range []int{4, 256, 65536} {
		body := bytes.Repeat([]byte{0x5a}, size)
		b.Run(fmt.Sprintf("body=%d", size), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(size))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				signature, err := backend.Sign("wtlogin.trans_emp", int32(i), body)
				if err != nil || len(signature.Sign) == 0 {
					b.Fatalf("native sign lengths=%d/%d/%d error=%v", len(signature.Sign), len(signature.Token), len(signature.Extra), err)
				}
				benchmarkSink = len(signature.Sign)
			}
		})
	}
}

// BenchmarkNativeWorkerSign measures the real parent/worker process boundary
// with an official module worker binary built from cmd/acidify-signer.
func BenchmarkNativeWorkerSign(b *testing.B) {
	directory := os.Getenv("ACIDIFY_NATIVE_BENCH_DIR")
	executable := os.Getenv("ACIDIFY_NATIVE_BENCH_WORKER")
	if directory == "" || executable == "" {
		b.Skip("set ACIDIFY_NATIVE_BENCH_DIR and ACIDIFY_NATIVE_BENCH_WORKER")
	}
	backend, err := OpenWorkerBackend(b.Context(), WorkerBackendConfig{
		Executable: executable, Directory: directory, Version: nativeTestVersion(),
	})
	if err != nil {
		b.Fatal(err)
	}
	defer backend.Close()
	for _, size := range []int{4, 256, 65536} {
		body := bytes.Repeat([]byte{0x5a}, size)
		b.Run(fmt.Sprintf("body=%d", size), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(size))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				signature, err := backend.SignContext(b.Context(), "wtlogin.trans_emp", int32(i), body)
				if err != nil || len(signature.Sign) == 0 {
					b.Fatalf("worker sign lengths=%d/%d/%d error=%v", len(signature.Sign), len(signature.Token), len(signature.Extra), err)
				}
				benchmarkSink = len(signature.Sign)
			}
		})
	}
}
