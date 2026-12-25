package logging

import (
	"errors"
	"io"
	"os"
	"reflect"
	"testing"
)

type record struct {
	level     Level
	tag       string
	message   string
	throwable error
}

func TestLoggerFiltersBeforeEvaluating(t *testing.T) {
	var records []record
	logger := New(Info, HandlerFunc(func(level Level, tag, message string, throwable error) {
		records = append(records, record{level: level, tag: tag, message: message, throwable: throwable})
	}), "example.Tag")
	calls := 0
	supplier := func() string { calls++; return "message" }
	logger.V(supplier)
	logger.D(supplier)
	if calls != 0 {
		t.Fatal("disabled levels evaluated their supplier")
	}
	logger.I(supplier)
	logger.W(supplier)
	logger.E(supplier)
	if calls != 3 || len(records) != 3 {
		t.Fatalf("calls=%d records=%#v", calls, records)
	}
	wantLevels := []Level{Info, Warn, Error}
	for i, level := range wantLevels {
		if records[i].level != level || records[i].tag != "example.Tag" || records[i].message != "message" || records[i].throwable != nil {
			t.Fatalf("record %d = %#v", i, records[i])
		}
	}
}

func TestLoggerThrowableAndNilHandler(t *testing.T) {
	want := errors.New("failure")
	var got record
	logger := New(Verbose, HandlerFunc(func(level Level, tag, message string, throwable error) {
		got = record{level: level, tag: tag, message: message, throwable: throwable}
	}), "tag")
	logger.WErr(want, func() string { return "warn" })
	if !reflect.DeepEqual(got.throwable, want) || got.level != Warn {
		t.Fatalf("warning = %#v", got)
	}
	logger.EErr(want, func() string { return "error" })
	if got.level != Error || !errors.Is(got.throwable, want) {
		t.Fatalf("error = %#v", got)
	}
	New(Error, nil, "nil").I(func() string { return "discarded" })
	var nilLogger *Logger
	nilLogger.E(func() string { return "also discarded" })
}

func TestShortenPackageName(t *testing.T) {
	for input, want := range map[string]string{
		"Bot":                     "Bot",
		"org.ntqqrev.acidify.Bot": "o.n.a.Bot",
		"org.ntqqrev.acidify.internal.context.MessageContext": "o.n.a.i.c.MessageContext",
	} {
		if got := ShortenPackageName(input); got != want {
			t.Fatalf("ShortenPackageName(%q) = %q, want %q", input, got, want)
		}
	}
}

func captureStandardOutput(t *testing.T, block func()) string {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stdout
	os.Stdout = writer
	defer func() { os.Stdout = original }()
	block()
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	os.Stdout = original
	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	return string(output)
}

func TestSimpleAndNopLogHandlers(t *testing.T) {
	output := captureStandardOutput(t, func() {
		SimpleLogHandler.HandleLog(Info, "example.Tag", "message", nil)
		SimpleLogHandler.HandleLog(Error, "example.Tag", "failed", errors.New("boom"))
	})
	if want := "[INFO] [example.Tag] message\n[ERROR] [example.Tag] failed\nboom\n"; output != want {
		t.Fatalf("simple output = %q, want %q", output, want)
	}
	output = captureStandardOutput(t, func() {
		NopLogHandler.HandleLog(Error, "tag", "discarded", errors.New("discarded"))
	})
	if output != "" {
		t.Fatalf("nop output = %q, want empty", output)
	}
}

func TestLevelStrings(t *testing.T) {
	levels := []Level{Verbose, Debug, Info, Warn, Error, 99}
	want := []string{"VERBOSE", "DEBUG", "INFO", "WARN", "ERROR", "UNKNOWN"}
	for i := range levels {
		if got := levels[i].String(); got != want[i] {
			t.Fatalf("level %d = %q, want %q", levels[i], got, want[i])
		}
	}
}
