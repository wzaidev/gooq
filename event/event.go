// Package event converts unmatched SSO pushes into typed Acidify events.
package event

import (
	"context"
	"errors"
	"sync"

	"github.com/wzaidev/gooq/protocol/system"
)

type Event interface{ event() }

type Transformer interface {
	Command() string
	Parse(context.Context, []byte) ([]Event, error)
}

type TransformerFunc struct {
	Cmd   string
	Build func(context.Context, []byte) ([]Event, error)
}

func (t TransformerFunc) Command() string { return t.Cmd }
func (t TransformerFunc) Parse(ctx context.Context, payload []byte) ([]Event, error) {
	if t.Build == nil {
		return nil, errors.New("event: nil transformer")
	}
	return t.Build(ctx, payload)
}

type Registry struct {
	mu           sync.RWMutex
	transformers map[string]Transformer
}

func NewRegistry(transformers ...Transformer) *Registry {
	registry := &Registry{transformers: map[string]Transformer{}}
	for _, transformer := range transformers {
		registry.Register(transformer)
	}
	return registry
}

func (r *Registry) Register(transformer Transformer) {
	if transformer == nil || transformer.Command() == "" {
		return
	}
	r.mu.Lock()
	r.transformers[transformer.Command()] = transformer
	r.mu.Unlock()
}

func (r *Registry) Parse(ctx context.Context, response system.SsoResponse) ([]Event, error) {
	r.mu.RLock()
	transformer := r.transformers[response.Command]
	r.mu.RUnlock()
	if transformer == nil {
		return nil, nil
	}
	return transformer.Parse(ctx, response.Response)
}

// Run forwards events until the push channel or context closes. Transformer
// errors are reported and the loop continues, matching Acidify's collector.
func (r *Registry) Run(ctx context.Context, pushes <-chan system.SsoResponse, emit func(Event), onError func(error)) error {
	return r.RunWithCallback(ctx, pushes, emit, onError, nil)
}

// RunWithCallback is Run with an around-callback for Transformer.Parse and emit.
// Clients use it to mark user code active without holding registry locks. The
// error callback is deliberately separate so it can use the same lifecycle guard.
func (r *Registry) RunWithCallback(ctx context.Context, pushes <-chan system.SsoResponse, emit func(Event), onError func(error), around func(func())) error {
	if emit == nil {
		return errors.New("event: nil emitter")
	}
	if around == nil {
		around = func(callback func()) { callback() }
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case response, ok := <-pushes:
			if !ok {
				return nil
			}
			// Cancellation and a queued push may become ready together. Give
			// cancellation priority so a terminal offline cannot be followed by
			// stale business events.
			if err := ctx.Err(); err != nil {
				return err
			}
			var events []Event
			var err error
			around(func() { events, err = r.Parse(ctx, response) })
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				if onError != nil {
					onError(err)
				}
				continue
			}
			for _, event := range events {
				if err := ctx.Err(); err != nil {
					return err
				}
				around(func() { emit(event) })
				if err := ctx.Err(); err != nil {
					return err
				}
			}
		}
	}
}
