package snowluma

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	StageOrphanTTL      = 30 * time.Minute
	StageReaperInterval = 5 * time.Minute
)

// DefaultStageDir is shared by all media kinds, as in SnowLuma.
func DefaultStageDir() string { return filepath.Join(os.TempDir(), "media-stage") }

// Stager owns an active-path set and one stage directory. Its function fields
// are initialized to real OS operations; tests in this package can replace them
// to exercise copy fallback and failure cleanup deterministically.
type Stager struct {
	Dir        string
	Downloader Downloader

	mu         sync.RWMutex
	active     map[string]struct{}
	reaperOnce sync.Once
	link       func(string, string) error
	rename     func(string, string) error
	syncFile   func(*os.File) error
	syncDir    func(string) error
}

func NewStager(dir string) *Stager {
	if dir == "" {
		dir = DefaultStageDir()
	}
	if absolute, err := filepath.Abs(dir); err == nil {
		dir = absolute
	}
	return &Stager{
		Dir: dir, active: make(map[string]struct{}), link: os.Link, rename: os.Rename,
		syncFile: func(file *os.File) error { return file.Sync() }, syncDir: syncDirectory,
	}
}

// StagedSource is a pinned disk file. Cleanup is idempotent, best-effort and
// never removes the caller's original local file.
type StagedSource struct {
	FilePath string
	FileSize int64
	FileName string

	stager *Stager
	once   sync.Once
}

func (s *StagedSource) Cleanup() {
	if s == nil {
		return
	}
	s.once.Do(func() {
		if s.stager != nil {
			s.stager.setActive(s.FilePath, false)
		}
		_ = os.Remove(s.FilePath)
	})
}

// Stage classifies a source and produces a local file. Local/file sources are
// hardlinked first (with streamed-copy fallback on every link error); HTTP and
// inline sources use .part -> fsync -> atomic rename before becoming visible.
func (s *Stager) Stage(ctx context.Context, source string, maxBytes int64) (*StagedSource, error) {
	if s == nil {
		return nil, errors.New("snowluma media: nil stager")
	}
	if maxBytes < 0 {
		return nil, errors.New("snowluma media: negative stage size limit")
	}
	kind, err := ClassifySource(source)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return nil, err
	}
	switch kind {
	case SourceBase64:
		return s.stageBase64(source, maxBytes)
	case SourceHTTP:
		return s.stageHTTP(ctx, source, maxBytes)
	default:
		return s.stageLocal(source, maxBytes)
	}
}

// StageSourceToDisk uses an independent stager rooted at DefaultStageDir.
func StageSourceToDisk(ctx context.Context, source string, maxBytes int64) (*StagedSource, error) {
	return NewStager("").Stage(ctx, source, maxBytes)
}

func (s *Stager) stageBase64(source string, maxBytes int64) (*StagedSource, error) {
	payload, _, err := InlineBase64Payload(source)
	if err != nil {
		return nil, err
	}
	clean := cleanBase64(payload)
	if decodedLength(clean) > maxBytes {
		return nil, &SourceTooLargeError{Resource: "stage source", Size: decodedLength(clean), Limit: maxBytes}
	}
	decoded, err := decodeBase64(clean)
	if err != nil {
		return nil, fmt.Errorf("snowluma media: invalid base64 stage source: %w", err)
	}
	if int64(len(decoded)) > maxBytes {
		return nil, &SourceTooLargeError{Resource: "stage source", Size: int64(len(decoded)), Limit: maxBytes}
	}
	part, final := s.tempPaths(".bin")
	s.setActive(part, true)
	defer s.setActive(part, false)
	if err := s.writeFileAtomic(part, final, decoded); err != nil {
		_ = os.Remove(part)
		return nil, err
	}
	return s.register(final, int64(len(decoded)), ""), nil
}

func (s *Stager) stageHTTP(ctx context.Context, source string, maxBytes int64) (*StagedSource, error) {
	part, final := s.tempPaths(".bin")
	s.setActive(part, true)
	defer s.setActive(part, false)
	fileName, err := s.Downloader.DownloadHTTP(ctx, source, "stage", maxBytes, func() DownloadSink {
		return newStageFileSink(part, s.syncFile)
	})
	if err != nil {
		_ = os.Remove(part)
		return nil, err
	}
	if err := s.finalizeRename(part, final); err != nil {
		_ = os.Remove(part)
		return nil, err
	}
	stat, err := os.Stat(final)
	if err != nil {
		_ = os.Remove(final)
		return nil, err
	}
	return s.register(final, stat.Size(), fileName), nil
}

func (s *Stager) stageLocal(source string, maxBytes int64) (*StagedSource, error) {
	local, err := ResolveLocalFilePath(source)
	if err != nil {
		return nil, err
	}
	realPath, err := filepath.EvalSymlinks(local)
	if err != nil {
		return nil, err
	}
	stat, err := os.Stat(realPath)
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() {
		return nil, fmt.Errorf("snowluma media: stage source is not a regular file: %s", local)
	}
	if stat.Size() > maxBytes {
		return nil, &SourceTooLargeError{Resource: "stage source", Size: stat.Size(), Limit: maxBytes}
	}
	extension := filepath.Ext(local)
	if extension == "" {
		extension = ".bin"
	}
	part, final := s.tempPaths(extension)
	// Reserve before link: a hardlink inherits the source's potentially ancient
	// mtime, so TTL alone cannot protect the link/register window.
	s.setActive(final, true)
	stagedSize := stat.Size()
	if err := s.link(realPath, final); err != nil {
		s.setActive(part, true)
		copyErr := s.copyLocal(realPath, part, maxBytes)
		if copyErr == nil {
			copyErr = s.finalizeRename(part, final)
		}
		s.setActive(part, false)
		if copyErr != nil {
			s.setActive(final, false)
			_ = os.Remove(part)
			_ = os.Remove(final)
			return nil, copyErr
		}
		if copied, statErr := os.Stat(final); statErr == nil {
			stagedSize = copied.Size()
		}
	}
	return s.register(final, stagedSize, filepath.Base(local)), nil
}

func (s *Stager) copyLocal(source, part string, maxBytes int64) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	output, err := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		_ = input.Close()
		return err
	}
	written, copyErr := io.Copy(output, io.LimitReader(input, maxBytes+1))
	if copyErr == nil && written > maxBytes {
		copyErr = &SourceTooLargeError{Resource: "stage source", Size: written, Limit: maxBytes}
	}
	if copyErr == nil {
		copyErr = s.syncFile(output)
	}
	closeOutputErr := output.Close()
	closeInputErr := input.Close()
	return errors.Join(copyErr, closeOutputErr, closeInputErr)
}

func (s *Stager) writeFileAtomic(part, final string, data []byte) error {
	file, err := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	if writeErr == nil {
		writeErr = s.syncFile(file)
	}
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	return s.finalizeRename(part, final)
}

func (s *Stager) finalizeRename(part, final string) error {
	if err := s.rename(part, final); err != nil {
		return err
	}
	// Directory fsync is best-effort because Windows and some filesystems reject
	// syncing directory handles. File data was already synchronously persisted.
	if s.syncDir != nil {
		_ = s.syncDir(s.Dir)
	}
	return nil
}

func syncDirectory(dir string) error {
	handle, err := os.Open(dir)
	if err != nil {
		return err
	}
	syncErr := handle.Sync()
	closeErr := handle.Close()
	return errors.Join(syncErr, closeErr)
}

func (s *Stager) tempPaths(extension string) (string, string) {
	base := filepath.Join(s.Dir, "stage-"+randomUUID()+extension)
	return base + ".part", base
}

func randomUUID() string {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		// crypto/rand failures are exceptionally rare; include a timestamp and
		// counter-free process-local address entropy rather than a fixed temp name.
		return fmt.Sprintf("fallback-%d", time.Now().UnixNano())
	}
	value[6] = value[6]&0x0f | 0x40
	value[8] = value[8]&0x3f | 0x80
	encoded := hex.EncodeToString(value[:])
	return encoded[0:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:32]
}

func (s *Stager) register(path string, size int64, name string) *StagedSource {
	s.setActive(path, true)
	return &StagedSource{FilePath: path, FileSize: size, FileName: name, stager: s}
}

func (s *Stager) setActive(path string, active bool) {
	path = filepath.Clean(path)
	s.mu.Lock()
	defer s.mu.Unlock()
	if active {
		s.active[path] = struct{}{}
	} else {
		delete(s.active, path)
	}
}

func (s *Stager) isActive(path string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.active[filepath.Clean(path)]
	return ok
}

// Sweep removes crash-orphaned stage entries strictly older than 30 minutes.
// Active in-flight paths and unrelated directory entries are never touched.
// It is best-effort and returns the number successfully removed.
func (s *Stager) Sweep(now time.Time) int {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return 0
	}
	removed := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "stage-") {
			continue
		}
		path := filepath.Join(s.Dir, entry.Name())
		if s.isActive(path) {
			continue
		}
		info, err := entry.Info()
		if err != nil || now.Sub(info.ModTime()) <= StageOrphanTTL {
			continue
		}
		if os.Remove(path) == nil {
			removed++
		}
	}
	return removed
}

// StartReaper performs an immediate orphan sweep and then sweeps every five
// minutes until ctx is cancelled. The first call owns the reaper for s.
func (s *Stager) StartReaper(ctx context.Context) {
	if s == nil || ctx == nil {
		return
	}
	s.reaperOnce.Do(func() {
		go func() {
			s.Sweep(time.Now())
			ticker := time.NewTicker(StageReaperInterval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case now := <-ticker.C:
					s.Sweep(now)
				}
			}
		}()
	})
}

type stageFileSink struct {
	path     string
	syncFile func(*os.File) error
	file     *os.File
}

func newStageFileSink(path string, syncFile func(*os.File) error) *stageFileSink {
	return &stageFileSink{path: path, syncFile: syncFile}
}

func (s *stageFileSink) open() (*os.File, error) {
	if s.file != nil {
		return s.file, nil
	}
	file, err := os.OpenFile(s.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	s.file = file
	return file, nil
}

func (s *stageFileSink) Write(data []byte) (int, error) {
	file, err := s.open()
	if err != nil {
		return 0, err
	}
	return file.Write(data)
}

func (s *stageFileSink) Done() error {
	file, err := s.open() // create a real empty file for an empty body
	if err != nil {
		return err
	}
	if err := s.syncFile(file); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	s.file = nil
	return nil
}

func (s *stageFileSink) Discard() error {
	if s.file != nil {
		_ = s.file.Close()
		s.file = nil
	}
	_ = os.Remove(s.path)
	return nil
}
