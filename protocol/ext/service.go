package ext

import (
	"context"
	"fmt"
	"time"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

// InvokeFunc can add service-specific pre/post validation around InvokeOidb.
type InvokeFunc[TCtx OidbSender, TParams, TResult any] func(context.Context, TCtx, TParams, ...time.Duration) (TResult, error)

// ExtensionService pairs a generic spec with its callable surface. Invoke and
// Build are methods rather than package-level wrappers so each bundled service
// has the same namespace-like shape as its SnowLuma counterpart.
type ExtensionService[TCtx OidbSender, TParams, TResult any] struct {
	Spec       *OidbCallSpec[TCtx, TParams, TResult]
	InvokeFunc InvokeFunc[TCtx, TParams, TResult]
	BuildFunc  func(context.Context, TCtx, TParams) (BuiltOidbRequest, error)
}

func NewExtensionService[TCtx OidbSender, TParams, TResult any](spec *OidbCallSpec[TCtx, TParams, TResult]) *ExtensionService[TCtx, TParams, TResult] {
	return &ExtensionService[TCtx, TParams, TResult]{Spec: spec}
}

// RawExtensionService keeps SnowLuma's deserializer result separate from its
// higher-level Invoke result. Parse returns TRawResult directly from Spec;
// InvokeFunc performs the service-specific validation and returns TResult.
type RawExtensionService[TCtx OidbSender, TParams, TRawResult, TResult any] struct {
	Spec       *OidbCallSpec[TCtx, TParams, TRawResult]
	InvokeFunc InvokeFunc[TCtx, TParams, TResult]
	BuildFunc  func(context.Context, TCtx, TParams) (BuiltOidbRequest, error)
}

func NewRawExtensionService[TCtx OidbSender, TParams, TRawResult, TResult any](spec *OidbCallSpec[TCtx, TParams, TRawResult]) *RawExtensionService[TCtx, TParams, TRawResult, TResult] {
	return &RawExtensionService[TCtx, TParams, TRawResult, TResult]{Spec: spec}
}

func (s *RawExtensionService[TCtx, TParams, TRawResult, TResult]) Build(ctx context.Context, runtimeCtx TCtx, params TParams) (BuiltOidbRequest, error) {
	if s != nil && s.BuildFunc != nil {
		return s.BuildFunc(ctx, runtimeCtx, params)
	}
	if s == nil {
		return BuiltOidbRequest{}, fmt.Errorf("ext: nil raw extension service")
	}
	return BuildOidbRequest(ctx, runtimeCtx, s.Spec, params)
}

func (s *RawExtensionService[TCtx, TParams, TRawResult, TResult]) Invoke(ctx context.Context, runtimeCtx TCtx, params TParams, timeout ...time.Duration) (TResult, error) {
	if s == nil {
		var zero TResult
		return zero, fmt.Errorf("ext: nil raw extension service")
	}
	if s.InvokeFunc == nil {
		var zero TResult
		return zero, fmt.Errorf("ext: raw extension service has no InvokeFunc")
	}
	return s.InvokeFunc(ctx, runtimeCtx, params, timeout...)
}

func (s *RawExtensionService[TCtx, TParams, TRawResult, TResult]) Parse(ctx context.Context, runtimeCtx TCtx, payload []byte) (TRawResult, error) {
	if s == nil {
		var zero TRawResult
		return zero, fmt.Errorf("ext: nil raw extension service")
	}
	return ParseOidbResponse(ctx, runtimeCtx, s.Spec, payload)
}

func ackService[TParams any](command, subCommand int32, requestSchema *wire.Schema, serialize SerializeFunc[*Context, TParams]) *ExtensionService[*Context, TParams, NoOutput] {
	return NewExtensionService(NewOidbCallSpec(command, subCommand, requestSchema, proton.OidbOidbEmptySchema, serialize, IgnoreBody[*Context]))
}

func rawBodyService[TParams any](command, subCommand int32, requestSchema, responseSchema *wire.Schema, serialize SerializeFunc[*Context, TParams]) *ExtensionService[*Context, TParams, wire.Message] {
	return NewExtensionService(NewOidbCallSpec(command, subCommand, requestSchema, responseSchema, serialize, RawBody[*Context]))
}

func (s *ExtensionService[TCtx, TParams, TResult]) Build(ctx context.Context, runtimeCtx TCtx, params TParams) (BuiltOidbRequest, error) {
	if s != nil && s.BuildFunc != nil {
		return s.BuildFunc(ctx, runtimeCtx, params)
	}
	if s == nil {
		return BuiltOidbRequest{}, fmt.Errorf("ext: nil extension service")
	}
	return BuildOidbRequest(ctx, runtimeCtx, s.Spec, params)
}

func (s *ExtensionService[TCtx, TParams, TResult]) Invoke(ctx context.Context, runtimeCtx TCtx, params TParams, timeout ...time.Duration) (TResult, error) {
	if s != nil && s.InvokeFunc != nil {
		return s.InvokeFunc(ctx, runtimeCtx, params, timeout...)
	}
	if s == nil {
		var zero TResult
		return zero, fmt.Errorf("ext: nil extension service")
	}
	return InvokeOidb(ctx, runtimeCtx, s.Spec, params, timeout...)
}

func (s *ExtensionService[TCtx, TParams, TResult]) Parse(ctx context.Context, runtimeCtx TCtx, payload []byte) (TResult, error) {
	if s == nil {
		var zero TResult
		return zero, fmt.Errorf("ext: nil extension service")
	}
	return ParseOidbResponse(ctx, runtimeCtx, s.Spec, payload)
}

func (s *ExtensionService[TCtx, TParams, TResult]) registryEntry(family, name string) Entry {
	var spec *OidbCallSpec[TCtx, TParams, TResult]
	if s != nil {
		spec = s.Spec
	}
	return makeRegistryEntry(family, name, spec, s.Build, s.Invoke)
}

func (s *RawExtensionService[TCtx, TParams, TRawResult, TResult]) registryEntry(family, name string) Entry {
	var spec *OidbCallSpec[TCtx, TParams, TRawResult]
	if s != nil {
		spec = s.Spec
	}
	return makeRegistryEntry(family, name, spec, s.Build, s.Invoke)
}

func makeRegistryEntry[TCtx OidbSender, TParams, TRawResult, TResult any](
	family, name string,
	spec *OidbCallSpec[TCtx, TParams, TRawResult],
	build func(context.Context, TCtx, TParams) (BuiltOidbRequest, error),
	invoke InvokeFunc[TCtx, TParams, TResult],
) Entry {
	entry := Entry{Family: family, Name: name}
	if spec != nil {
		entry.Command = spec.Command
		entry.SubCommand = spec.SubCommand
		entry.UINForm = spec.UINForm
		entry.DynamicCommand = spec.ResolveCommand != nil
		entry.DynamicSubCommand = spec.ResolveSubCommand != nil
	}
	entry.Build = func(ctx context.Context, dependencies, params any) (BuiltOidbRequest, error) {
		runtimeCtx, ok := dependencies.(TCtx)
		if !ok {
			return BuiltOidbRequest{}, fmt.Errorf("ext: %s/%s received incompatible dependencies %T", family, name, dependencies)
		}
		typedParams, ok := params.(TParams)
		if !ok {
			return BuiltOidbRequest{}, fmt.Errorf("ext: %s/%s received parameters %T, want %T", family, name, params, *new(TParams))
		}
		return build(ctx, runtimeCtx, typedParams)
	}
	entry.Invoke = func(ctx context.Context, dependencies, params any, timeout ...time.Duration) (any, error) {
		runtimeCtx, ok := dependencies.(TCtx)
		if !ok {
			return nil, fmt.Errorf("ext: %s/%s received incompatible dependencies %T", family, name, dependencies)
		}
		typedParams, ok := params.(TParams)
		if !ok {
			return nil, fmt.Errorf("ext: %s/%s received parameters %T, want %T", family, name, params, *new(TParams))
		}
		return invoke(ctx, runtimeCtx, typedParams, timeout...)
	}
	return entry
}
