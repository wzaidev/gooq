// Package service provides typed SSO service definitions and offline-testable
// request dispatch, including Acidify's OIDB envelope wrapper.
package service

import (
	"errors"

	"github.com/wzaidev/gooq/protocol/system"
)

const defaultSsoReservedMsgType int32 = 32

// Metadata contains the SSO fields that can vary between services.
// DefaultMetadata returns Acidify's normal service metadata.
type Metadata struct {
	RequestType        system.RequestType
	EncryptType        system.EncryptType
	SsoReservedMsgType int32
}

// DefaultMetadata returns D2 authentication, D2-key encryption and reserved
// message type 32. Constructors use this value explicitly; in particular,
// EncryptNone is not confused with an unset encryption type.
func DefaultMetadata() Metadata {
	return Metadata{
		RequestType:        system.RequestD2Auth,
		EncryptType:        system.EncryptWithD2Key,
		SsoReservedMsgType: defaultSsoReservedMsgType,
	}
}

// BuildFunc serializes a typed service input into an SSO request body.
type BuildFunc[T any] func(T) ([]byte, error)

// ParseFunc deserializes a successful SSO response body.
type ParseFunc[R any] func([]byte) (R, error)

// Service is a typed request/response definition. Implementations should
// return their complete metadata; NewService and NewOIDBService install the
// standard Acidify defaults.
type Service[T, R any] interface {
	Command() string
	Metadata() Metadata
	Build(T) ([]byte, error)
	Parse([]byte) (R, error)
}

// FuncService adapts functions into a Service. Meta is intentionally mutable
// so a definition can opt into Simple requests, another encryption mode, or a
// different reserved message type without replacing its build/parse logic.
type FuncService[T, R any] struct {
	Cmd       string
	Meta      Metadata
	BuildFunc BuildFunc[T]
	ParseFunc ParseFunc[R]
}

// NewService constructs a service with Acidify's default SSO metadata.
func NewService[T, R any](command string, build BuildFunc[T], parse ParseFunc[R]) *FuncService[T, R] {
	return &FuncService[T, R]{
		Cmd:       command,
		Meta:      DefaultMetadata(),
		BuildFunc: build,
		ParseFunc: parse,
	}
}

func (s *FuncService[T, R]) Command() string    { return s.Cmd }
func (s *FuncService[T, R]) Metadata() Metadata { return s.Meta }

func (s *FuncService[T, R]) Build(payload T) ([]byte, error) {
	if s.BuildFunc == nil {
		return nil, errors.New("service: nil build function")
	}
	return s.BuildFunc(payload)
}

func (s *FuncService[T, R]) Parse(payload []byte) (R, error) {
	if s.ParseFunc == nil {
		var zero R
		return zero, errors.New("service: nil parse function")
	}
	return s.ParseFunc(payload)
}

// NoInput is the input marker for services that take no business payload.
type NoInput struct{}

// NoOutput is the result marker for acknowledgement-only services.
type NoOutput struct{}

// NewNoInputService adapts a no-argument builder to a typed service.
func NewNoInputService[R any](command string, build func() ([]byte, error), parse ParseFunc[R]) *FuncService[NoInput, R] {
	return NewService(command, func(NoInput) ([]byte, error) {
		if build == nil {
			return nil, errors.New("service: nil build function")
		}
		return build()
	}, parse)
}

// NewNoOutputService constructs a service whose response body is deliberately
// ignored. SSO transport and return-code validation still apply.
func NewNoOutputService[T any](command string, build BuildFunc[T]) *FuncService[T, NoOutput] {
	return NewService(command, build, func([]byte) (NoOutput, error) {
		return NoOutput{}, nil
	})
}
