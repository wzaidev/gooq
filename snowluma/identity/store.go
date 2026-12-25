package identity

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// SnapshotStore persists one complete, immutable JSON snapshot per Save call.
// Save must not retain or mutate data after returning.
type SnapshotStore interface {
	Load(context.Context) ([]byte, error)
	Save(context.Context, []byte) error
	Close() error
}

// JSONStore atomically replaces a JSON snapshot using a temporary file in the
// destination directory. It contains no live database or native resources.
type JSONStore struct {
	path string
}

func NewJSONStore(path string) (*JSONStore, error) {
	if path == "" {
		return nil, errors.New("identity: empty snapshot path")
	}
	return &JSONStore{path: path}, nil
}

func (s *JSONStore) Load(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("identity: load snapshot: %w", err)
	}
	return data, nil
}

func (s *JSONStore) Save(ctx context.Context, data []byte) (returnErr error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("identity: create snapshot directory: %w", err)
	}
	temporary, err := os.CreateTemp(dir, "."+filepath.Base(s.path)+"-*.tmp")
	if err != nil {
		return fmt.Errorf("identity: create temporary snapshot: %w", err)
	}
	temporaryPath := temporary.Name()
	defer func() {
		_ = temporary.Close()
		if returnErr != nil {
			_ = os.Remove(temporaryPath)
		}
	}()
	if err := temporary.Chmod(0o600); err != nil {
		return fmt.Errorf("identity: protect temporary snapshot: %w", err)
	}
	if _, err := temporary.Write(data); err != nil {
		return fmt.Errorf("identity: write temporary snapshot: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		return fmt.Errorf("identity: sync temporary snapshot: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("identity: close temporary snapshot: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(temporaryPath, s.path); err != nil {
		return fmt.Errorf("identity: replace snapshot: %w", err)
	}
	return nil
}

func (s *JSONStore) Close() error { return nil }
