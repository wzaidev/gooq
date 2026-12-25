// Package logging provides Acidify's lazy, level-filtered Bot log abstraction.
package logging

import (
	"fmt"
	"os"
	"strings"
)

// Level is ordered from most to least verbose.
type Level uint8

const (
	Verbose Level = iota
	Debug
	Info
	Warn
	Error
)

func (l Level) String() string {
	switch l {
	case Verbose:
		return "VERBOSE"
	case Debug:
		return "DEBUG"
	case Info:
		return "INFO"
	case Warn:
		return "WARN"
	case Error:
		return "ERROR"
	default:
		return "UNKNOWN"
	}
}

// Handler receives one fully evaluated log message. Throwable is nil when the
// logger was called without an associated error.
type Handler interface {
	HandleLog(level Level, tag, message string, throwable error)
}

type HandlerFunc func(level Level, tag, message string, throwable error)

func (f HandlerFunc) HandleLog(level Level, tag, message string, throwable error) {
	f(level, tag, message, throwable)
}

// ShortenPackageName abbreviates every package component except the final
// class/component name. The unused padding in Kotlin's implementation is
// deliberately not reproduced.
func ShortenPackageName(tag string) string {
	parts := strings.Split(tag, ".")
	var shortened strings.Builder
	for _, part := range parts[:len(parts)-1] {
		for _, first := range part {
			shortened.WriteRune(first)
			break
		}
		shortened.WriteByte('.')
	}
	shortened.WriteString(parts[len(parts)-1])
	return shortened.String()
}

type simpleLogHandler struct{}

// HandleLog writes the same human-readable shape as Kotlin's SimpleLogHandler.
func (simpleLogHandler) HandleLog(level Level, tag, message string, throwable error) {
	var output strings.Builder
	fmt.Fprintf(&output, "[%s] [%s] %s", level, tag, message)
	if throwable != nil {
		fmt.Fprintf(&output, "\n%+v", throwable)
	}
	fmt.Fprintln(os.Stdout, output.String())
}

type nopLogHandler struct{}

func (nopLogHandler) HandleLog(Level, string, string, error) {}

// SimpleLogHandler writes log records to standard output.
var SimpleLogHandler = simpleLogHandler{}

// NopLogHandler discards every log record.
var NopLogHandler = nopLogHandler{}

// Logger filters before evaluating MessageSupplier, matching Kotlin's inline
// logging functions and avoiding work for disabled levels.
type Logger struct {
	minLevel Level
	tag      string
	handler  Handler
}

type MessageSupplier func() string

func New(minLevel Level, handler Handler, tag string) *Logger {
	if handler == nil {
		handler = NopLogHandler
	}
	return &Logger{minLevel: minLevel, tag: tag, handler: handler}
}

func (l *Logger) log(level Level, throwable error, message MessageSupplier) {
	if l == nil || message == nil || l.minLevel > level {
		return
	}
	l.handler.HandleLog(level, l.tag, message(), throwable)
}

func (l *Logger) V(message MessageSupplier) { l.log(Verbose, nil, message) }
func (l *Logger) D(message MessageSupplier) { l.log(Debug, nil, message) }
func (l *Logger) I(message MessageSupplier) { l.log(Info, nil, message) }
func (l *Logger) W(message MessageSupplier) { l.log(Warn, nil, message) }
func (l *Logger) WErr(err error, message MessageSupplier) {
	l.log(Warn, err, message)
}
func (l *Logger) E(message MessageSupplier) { l.log(Error, nil, message) }
func (l *Logger) EErr(err error, message MessageSupplier) {
	l.log(Error, err, message)
}
