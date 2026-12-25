package snowluma

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"
)

type jsonSysFaceStorageOps struct {
	mkdir     func(string, os.FileMode) error
	readFile  func(string) ([]byte, error)
	writeFile func(string, []byte, os.FileMode) error
	rename    func(string, string) error
	remove    func(string) error
}

// JSONSysFaceCatalogStorage persists one schema-v1 snapshot using a unique
// same-directory temporary file followed by rename. A failed write/rename is
// cleaned up best-effort, with cleanup failures joined to the original error.
type JSONSysFaceCatalogStorage struct {
	filePath string
	ops      jsonSysFaceStorageOps
	now      func() int64
	pid      int
	counter  atomic.Uint64
}

// JsonSysFaceCatalogStorage retains the source class's spelling as an alias.
type JsonSysFaceCatalogStorage = JSONSysFaceCatalogStorage

// NewJSONSysFaceCatalogStorage constructs file-backed catalog storage.
func NewJSONSysFaceCatalogStorage(filePath string) *JSONSysFaceCatalogStorage {
	return &JSONSysFaceCatalogStorage{
		filePath: filePath,
		ops: jsonSysFaceStorageOps{
			mkdir: os.MkdirAll, readFile: os.ReadFile, writeFile: os.WriteFile,
			rename: os.Rename, remove: os.Remove,
		},
		now: func() int64 { return time.Now().UnixMilli() },
		pid: os.Getpid(),
	}
}

// Load returns nil for a missing cache. Other read errors and malformed JSON
// remain observable and include the cache path.
func (s *JSONSysFaceCatalogStorage) Load(ctx context.Context) (*SysFaceCatalogSnapshot, error) {
	if ctx == nil {
		return nil, errors.New("snowluma: nil context")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	encoded, err := s.ops.readFile(s.filePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("snowluma: failed to read system face catalog %s: %w", s.filePath, err)
	}
	var snapshot SysFaceCatalogSnapshot
	if err := json.Unmarshal(encoded, &snapshot); err != nil {
		return nil, fmt.Errorf("snowluma: failed to parse system face catalog %s: %w", s.filePath, err)
	}
	return &snapshot, nil
}

// Save serializes and atomically replaces the snapshot. Temporary names include
// process ID, milliseconds and a monotonic storage-local counter so concurrent
// saves through this instance cannot select the same path even with a frozen clock.
func (s *JSONSysFaceCatalogStorage) Save(ctx context.Context, snapshot SysFaceCatalogSnapshot) error {
	if ctx == nil {
		return errors.New("snowluma: nil context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.ops.mkdir(filepath.Dir(s.filePath), 0o700); err != nil {
		return fmt.Errorf("snowluma: failed to create system face catalog directory %s: %w", s.filePath, err)
	}
	encoded, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return fmt.Errorf("snowluma: failed to encode system face catalog %s: %w", s.filePath, err)
	}
	temporaryPath := fmt.Sprintf("%s.tmp-%d-%d-%d", s.filePath, s.pid, s.now(), s.counter.Add(1))
	cleanup := func(operationErr error) error {
		if cleanupErr := s.ops.remove(temporaryPath); cleanupErr != nil && !errors.Is(cleanupErr, os.ErrNotExist) {
			return errors.Join(
				fmt.Errorf("snowluma: failed to persist system face catalog %s: %w", s.filePath, operationErr),
				fmt.Errorf("snowluma: failed to remove temporary system face catalog %s: %w", temporaryPath, cleanupErr),
			)
		}
		return fmt.Errorf("snowluma: failed to persist system face catalog %s: %w", s.filePath, operationErr)
	}
	if err := s.ops.writeFile(temporaryPath, encoded, 0o600); err != nil {
		return cleanup(err)
	}
	if err := ctx.Err(); err != nil {
		return cleanup(err)
	}
	if err := s.ops.rename(temporaryPath, s.filePath); err != nil {
		return cleanup(err)
	}
	return nil
}

// MarshalJSON keeps the durable field names compatible with SnowLuma's
// lower-camel-case TypeScript snapshot rather than Go's exported field names.
func (s SysFaceCatalogSnapshot) MarshalJSON() ([]byte, error) {
	packs := make([]sysFacePackJSON, len(s.Packs))
	for i := range s.Packs {
		packs[i].PackName = s.Packs[i].PackName
		packs[i].Emojis = make([]sysFaceEntryJSON, len(s.Packs[i].Emojis))
		for j := range s.Packs[i].Emojis {
			packs[i].Emojis[j] = faceToJSON(&s.Packs[i].Emojis[j])
		}
	}
	return json.Marshal(sysFaceSnapshotJSON{SchemaVersion: s.SchemaVersion, FetchedAt: s.FetchedAt, Packs: packs})
}

// UnmarshalJSON decodes the compatible representation. Semantic validation is
// intentionally performed by SysFaceStore when it restores the snapshot.
func (s *SysFaceCatalogSnapshot) UnmarshalJSON(encoded []byte) error {
	var decoded sysFaceSnapshotJSON
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		return err
	}
	s.SchemaVersion = decoded.SchemaVersion
	s.FetchedAt = decoded.FetchedAt
	s.Packs = make([]SysFacePackEntry, len(decoded.Packs))
	for i := range decoded.Packs {
		s.Packs[i].PackName = decoded.Packs[i].PackName
		s.Packs[i].Emojis = make([]SysFaceEntry, len(decoded.Packs[i].Emojis))
		for j := range decoded.Packs[i].Emojis {
			s.Packs[i].Emojis[j] = faceFromJSON(&decoded.Packs[i].Emojis[j])
		}
	}
	return nil
}

type sysFaceSnapshotJSON struct {
	SchemaVersion int               `json:"schemaVersion"`
	FetchedAt     int64             `json:"fetchedAt"`
	Packs         []sysFacePackJSON `json:"packs"`
}

type sysFacePackJSON struct {
	PackName string             `json:"packName"`
	Emojis   []sysFaceEntryJSON `json:"emojis"`
}

type sysFaceEntryJSON struct {
	QSid             string   `json:"qSid"`
	QDes             string   `json:"qDes"`
	EmCode           string   `json:"emCode"`
	QCid             *int32   `json:"qCid"`
	AniStickerType   *int32   `json:"aniStickerType"`
	AniStickerPackID *int32   `json:"aniStickerPackId"`
	AniStickerID     *int32   `json:"aniStickerId"`
	URL              *string  `json:"url"`
	EmojiNameAlias   []string `json:"emojiNameAlias"`
	AniStickerWidth  *int32   `json:"aniStickerWidth"`
	AniStickerHeight *int32   `json:"aniStickerHeight"`
}

func faceToJSON(face *SysFaceEntry) sysFaceEntryJSON {
	return sysFaceEntryJSON{
		QSid: face.QSid, QDes: face.QDes, EmCode: face.EmCode, QCid: cloneInt32(face.QCid),
		AniStickerType: cloneInt32(face.AniStickerType), AniStickerPackID: cloneInt32(face.AniStickerPackID),
		AniStickerID: cloneInt32(face.AniStickerID), URL: face.URL,
		EmojiNameAlias:  cloneStrings(face.EmojiNameAlias),
		AniStickerWidth: cloneInt32(face.AniStickerWidth), AniStickerHeight: cloneInt32(face.AniStickerHeight),
	}
}

func faceFromJSON(face *sysFaceEntryJSON) SysFaceEntry {
	return SysFaceEntry{
		QSid: face.QSid, QDes: face.QDes, EmCode: face.EmCode, QCid: cloneInt32(face.QCid),
		AniStickerType: cloneInt32(face.AniStickerType), AniStickerPackID: cloneInt32(face.AniStickerPackID),
		AniStickerID: cloneInt32(face.AniStickerID), URL: face.URL,
		EmojiNameAlias:  cloneStrings(face.EmojiNameAlias),
		AniStickerWidth: cloneInt32(face.AniStickerWidth), AniStickerHeight: cloneInt32(face.AniStickerHeight),
	}
}
