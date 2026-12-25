package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadPlanBoundaries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plan.json")
	if err := os.WriteFile(path, []byte(`{"version":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	data, err := readPlan(path)
	if err != nil || string(data) != `{"version":1}` {
		t.Fatalf("plan = %q, %v", data, err)
	}
	if err := os.WriteFile(path, make([]byte, 1024*1024+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readPlan(path); err == nil {
		t.Fatal("oversized plan was accepted")
	}
	if _, err := readPlan(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("missing plan was accepted")
	}
}
