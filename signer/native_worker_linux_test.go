//go:build linux && cgo && amd64

package signer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func nativeTestVersion() string {
	if version := os.Getenv("ACIDIFY_NATIVE_MODULE_VERSION"); version != "" {
		return version
	}
	return Version54395
}

func TestRealNativeWorkerBackendIdleKillAndRecovery(t *testing.T) {
	directory := os.Getenv("ACIDIFY_NATIVE_WORKER_TEST_DIR")
	executable := os.Getenv("ACIDIFY_NATIVE_WORKER_TEST_EXE")
	if directory == "" || executable == "" {
		t.Skip("set ACIDIFY_NATIVE_WORKER_TEST_DIR and ACIDIFY_NATIVE_WORKER_TEST_EXE for real native worker test")
	}
	backend, err := OpenWorkerBackend(context.Background(), WorkerBackendConfig{
		Executable: executable, Directory: directory, Version: nativeTestVersion(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer backend.Close()
	first, err := backend.SignContext(context.Background(), "wtlogin.trans_emp", -1, []byte{1, 2, 3, 4})
	if err != nil || len(first.Sign) == 0 || len(first.Sign) > 255 || len(first.Token) > 255 || len(first.Extra) > 255 {
		t.Fatalf("first real worker signature lengths=%d/%d/%d error=%v", len(first.Sign), len(first.Token), len(first.Extra), err)
	}
	stats := backend.Stats()
	if stats.Generation != 1 || stats.Started != 1 || stats.Requests != 1 || !stats.Active || stats.PID <= 0 {
		t.Fatalf("initial real worker stats=%+v", stats)
	}
	firstPID := stats.PID
	if err := syscall.Kill(firstPID, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for backend.Stats().Active && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	stats = backend.Stats()
	if stats.Active || stats.Retired != 1 || stats.LastOutcome != "WORKER_LOST" {
		t.Fatalf("real idle kill stats=%+v", stats)
	}
	second, err := backend.SignContext(context.Background(), "wtlogin.trans_emp", -1, []byte{1, 2, 3, 4})
	if err != nil || len(second.Sign) == 0 {
		t.Fatalf("real post-kill future request lengths=%d error=%v", len(second.Sign), err)
	}
	stats = backend.Stats()
	if stats.Generation != 2 || stats.Started != 2 || stats.Requests != 2 || !stats.Active || stats.PID == 0 || stats.PID == firstPID {
		t.Fatalf("real restarted stats=%+v first_pid=%d", stats, firstPID)
	}
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := backend.SignContext(context.Background(), "wtlogin.trans_emp", 1, nil); !errors.Is(err, ErrWorkerClosed) {
		t.Fatalf("real close error=%v", err)
	}
}

func waitWorkerExit(t *testing.T, backend *WorkerBackend, deadline time.Duration) WorkerStats {
	t.Helper()
	end := time.Now().Add(deadline)
	for backend.Stats().Active && time.Now().Before(end) {
		time.Sleep(10 * time.Millisecond)
	}
	stats := backend.Stats()
	if stats.Active || stats.LastOutcome != "WORKER_LOST" {
		t.Fatalf("worker did not become inactive after external death: %+v", stats)
	}
	return stats
}

func mustRealWorkerSign(t *testing.T, backend *WorkerBackend) (Signature, WorkerStats) {
	t.Helper()
	before := backend.Stats()
	result, err := backend.SignContext(context.Background(), "wtlogin.trans_emp", -1, []byte{1, 2, 3, 4})
	if err != nil || len(result.Sign) == 0 || len(result.Sign) > 255 || len(result.Token) > 255 || len(result.Extra) > 255 {
		t.Fatalf("real worker sign lengths=%d/%d/%d error=%v", len(result.Sign), len(result.Token), len(result.Extra), err)
	}
	after := backend.Stats()
	if after.Generation != before.Generation+1 || after.PID <= 0 || after.PID == before.PID || !after.Active {
		t.Fatalf("worker did not recover with a fresh generation: before=%+v after=%+v", before, after)
	}
	return result, after
}

func cgroupOOMKills(directory string) (int64, error) {
	events, err := os.ReadFile(filepath.Join(directory, "memory.events"))
	if err != nil {
		return 0, err
	}
	for _, line := range strings.Split(string(events), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "oom_kill" {
			return strconv.ParseInt(fields[1], 10, 64)
		}
	}
	return 0, errors.New("oom_kill field not found")
}

// forceWorkerOOM lowers memory.max below the dedicated worker cgroup's current
// charge with swap disabled. The worker was placed into this cgroup at spawn
// via CLONE_INTO_CGROUP, so the memcg OOM killer can only select the worker.
func forceWorkerOOM(t *testing.T, backend *WorkerBackend) {
	t.Helper()
	root := os.Getenv("ACIDIFY_TEST_CGROUP_ROOT")
	if root == "" {
		t.Fatal("OOM test requires ACIDIFY_TEST_CGROUP_ROOT")
	}
	pid := backend.Stats().PID
	if pid <= 0 {
		t.Fatal("missing worker pid for OOM test")
	}
	directory := filepath.Join(root, fmt.Sprintf("acidify-worker-oom-%d", os.Getpid()))
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatalf("create worker cgroup: %v", err)
	}
	defer os.Remove(directory)
	write := func(name, value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(directory, name), []byte(value+"\n"), 0600); err != nil {
			t.Fatalf("write cgroup %s=%s: %v", name, value, err)
		}
	}
	write("memory.swap.max", "0")
	write("memory.oom.group", "1")
	write("cgroup.procs", strconv.Itoa(pid))
	current := int64(0)
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		if data, err := os.ReadFile(filepath.Join(directory, "memory.current")); err == nil {
			current, _ = strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
		}
		if current > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	limit := current + 16*1024*1024
	write("memory.max", strconv.FormatInt(limit, 10))
	before, err := cgroupOOMKills(directory)
	if err != nil {
		t.Fatal(err)
	}
	script := `import os,time
time.sleep(0.05)
chunks=[]
for i in range(16):
    b=bytearray(4*1024*1024)
    for j in range(0,len(b),4096): b[j]=1
    chunks.append(b)
time.sleep(5)
`
	helper := exec.Command("python3", "-c", script)
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	write("cgroup.procs", strconv.Itoa(helper.Process.Pid))
	helperDone := make(chan error, 1)
	go func() { helperDone <- helper.Wait() }()
	end := time.Now().Add(10 * time.Second)
	for backend.Stats().Active && time.Now().Before(end) {
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case <-helperDone:
	case <-time.After(3 * time.Second):
		_ = helper.Process.Kill()
		t.Fatal("OOM helper did not terminate")
	}
	if backend.Stats().Active {
		t.Fatalf("cgroup OOM group did not terminate worker: limit=%d stats=%+v", limit, backend.Stats())
	}
	after, err := cgroupOOMKills(directory)
	if err != nil {
		t.Fatal(err)
	}
	// Restore the cgroup limit before the next new-request generation spawns.
	write("memory.max", "max")
	write("memory.swap.max", "max")
	if after <= before {
		t.Fatalf("worker died but cgroup oom_kill did not increase: before=%d after=%d stats=%+v", before, after, backend.Stats())
	}
	stats := backend.Stats()
	if stats.LastOutcome != "WORKER_LOST" {
		t.Fatalf("OOM worker outcome=%+v", stats)
	}
	events, _ := os.ReadFile(filepath.Join(directory, "memory.events"))
	t.Logf("oom_kill_delta=%d events=%s", after-before, strings.TrimSpace(string(events)))
}

func TestRealNativeWorkerFaultMatrix(t *testing.T) {
	directory := os.Getenv("ACIDIFY_NATIVE_WORKER_TEST_DIR")
	executable := os.Getenv("ACIDIFY_NATIVE_WORKER_TEST_EXE")
	if directory == "" || executable == "" {
		t.Skip("set ACIDIFY_NATIVE_WORKER_TEST_DIR and ACIDIFY_NATIVE_WORKER_TEST_EXE")
	}
	rounds := 1
	if value := os.Getenv("ACIDIFY_NATIVE_FAULT_ROUNDS"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > 20 {
			t.Fatalf("invalid ACIDIFY_NATIVE_FAULT_ROUNDS=%q", value)
		}
		rounds = parsed
	}
	backend, err := OpenWorkerBackend(context.Background(), WorkerBackendConfig{
		Executable: executable, Directory: directory, Version: nativeTestVersion(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer backend.Close()
	if _, err := backend.SignContext(context.Background(), "wtlogin.trans_emp", -1, []byte{1}); err != nil {
		t.Fatalf("initial sign: %v", err)
	}
	for round := 1; round <= rounds; round++ {
		t.Run(fmt.Sprintf("round%d", round), func(t *testing.T) {
			for _, signal := range []syscall.Signal{syscall.SIGKILL, syscall.SIGTERM} {
				before := backend.Stats()
				if err := syscall.Kill(before.PID, signal); err != nil {
					t.Fatalf("kill worker with %v: %v", signal, err)
				}
				waitWorkerExit(t, backend, 3*time.Second)
				mustRealWorkerSign(t, backend)
				t.Logf("idle signal=%v old_generation=%d new_generation=%d", signal, before.Generation, backend.Stats().Generation)
			}

			// Stop the worker before sending a real request frame; the parent then
			// hits its deadline after bytes left and must kill/replace the generation.
			before := backend.Stats()
			if err := syscall.Kill(before.PID, syscall.SIGSTOP); err != nil {
				t.Fatalf("SIGSTOP worker: %v", err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
			result, err := backend.SignContext(ctx, "wtlogin.trans_emp", -1, []byte{1, 2, 3, 4})
			cancel()
			if result.Sign != nil || !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, ErrWorkerAmbiguous) {
				t.Fatalf("in-flight timeout result lengths=%d error=%v", len(result.Sign), err)
			}
			stats := backend.Stats()
			if stats.Active || stats.LastOutcome != "TIMEOUT" || stats.Retired == 0 {
				t.Fatalf("timeout disposition stats=%+v", stats)
			}
			mustRealWorkerSign(t, backend)
			t.Logf("in-flight timeout old_generation=%d new_generation=%d", before.Generation, backend.Stats().Generation)

			if os.Getenv("ACIDIFY_NATIVE_OOM_TEST") == "1" {
				before := backend.Stats()
				forceWorkerOOM(t, backend)
				mustRealWorkerSign(t, backend)
				t.Logf("oom old_generation=%d new_generation=%d", before.Generation, backend.Stats().Generation)
			}
		})
	}
	final := backend.Stats()
	t.Logf("fault_matrix_complete rounds=%d generation=%d started=%d retired=%d requests=%d outcome=%s", rounds, final.Generation, final.Started, final.Retired, final.Requests, final.LastOutcome)
}
