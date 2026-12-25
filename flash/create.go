package flash

import (
	"context"
	"crypto/md5"
	cryptorand "crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"time"

	"github.com/wzaidev/gooq/common/media"
)

type createItem struct {
	source     media.MediaSource
	name       string
	uuid       string
	index      uint32
	formatCode uint32
	appID      uint32
	thumbnail  ThumbnailType
	width      uint32
	height     uint32
}

type preparedItem struct {
	item   createItem
	hashes Hashes
	rkey   string
	upload bool
}

// CreateFlashTask is an alias for Create.
func (c *Client) CreateFlashTask(ctx context.Context, request CreateRequest) (CreateResult, error) {
	return c.Create(ctx, request)
}

// Create runs the complete fileset transaction. All main files are prepared
// and applied before any main-file slice is sent, matching the multi-file QQ
// flow. Failures are returned immediately; no later stage reports fake success.
func (c *Client) Create(ctx context.Context, request CreateRequest) (CreateResult, error) {
	if c == nil {
		return CreateResult{}, errors.New("flash: nil client")
	}
	if ctx == nil {
		return CreateResult{}, errors.New("flash: nil create context")
	}
	if err := ctx.Err(); err != nil {
		return CreateResult{}, fmt.Errorf("flash: create: %w", err)
	}
	items, totalSize, err := c.mainItems(request.Files)
	if err != nil {
		return CreateResult{}, err
	}
	if len(items) == 0 {
		return CreateResult{}, errors.New("flash: create: files are empty")
	}
	title := strings.TrimSpace(request.Name)
	if title == "" {
		title = items[0].name
		if len(items) > 1 {
			title = fmt.Sprintf("%s等%d个文件", items[0].name, len(items))
		}
	}
	typeCode, _ := FileTypeCodes(items[0].name)
	created, err := CallApplyFileset(ctx, c.Dispatcher, ApplyFilesetInput{
		FileName: title, OrigName: title, FileSize: totalSize, TypeCode: typeCode, Uploader: c.Uploader,
	}, c.requestTimeout()...)
	if err != nil {
		return CreateResult{}, fmt.Errorf("flash: apply fileset: %w", err)
	}
	entries := make([]CommitEntry, 0, len(items))
	for _, item := range items {
		entries = append(entries, CommitEntry{
			FileUUID: item.uuid, FileName: item.name, OrigName: item.name, FileSize: uint64(item.source.Size()),
			FormatCode: item.formatCode, FileIndex: item.index,
		})
	}
	commit, err := CallCommitFile(ctx, c.Dispatcher, CommitFileInput{FilesetUUID: created.FilesetUUID, Entries: entries}, c.requestTimeout()...)
	if err != nil {
		return CreateResult{}, fmt.Errorf("flash: commit fileset: %w", err)
	}
	if commit.Field1 != 0 && commit.Field1 != 1 {
		return CreateResult{}, fmt.Errorf("flash: commit fileset returned acknowledgement %d", commit.Field1)
	}
	if commit.FilesetUUID != "" && commit.FilesetUUID != created.FilesetUUID {
		return CreateResult{}, errors.New("flash: commit fileset returned a different fileset UUID")
	}
	if err = CallCompleteFileset(ctx, c.Dispatcher, FilesetInput{FilesetUUID: created.FilesetUUID}, c.requestTimeout()...); err != nil {
		return CreateResult{}, fmt.Errorf("flash: complete fileset metadata: %w", err)
	}

	prepared := make([]preparedItem, 0, len(items))
	for _, item := range items {
		p, prepareErr := c.prepareAndApply(ctx, created.FilesetUUID, item)
		if prepareErr != nil {
			return CreateResult{}, prepareErr
		}
		if !p.upload {
			c.reportSecondsPass(created.FilesetUUID, p.item, p.hashes.Size)
			continue
		}
		prepared = append(prepared, p)
	}
	for _, p := range prepared {
		if err = c.uploadHashed(ctx, p.rkey, p.item.appID, p.item.source, p.hashes, uploadProgress{
			filesetUUID: created.FilesetUUID, fileUUID: p.item.uuid, fileName: p.item.name, fileIndex: p.item.index,
		}); err != nil {
			return CreateResult{}, fmt.Errorf("flash: upload %q: %w", p.item.name, err)
		}
	}

	// QQ requires both associated thumbnails before it exposes the main-file
	// download entry. Their indices follow all committed main files.
	if err = c.uploadThumbnail(ctx, created.FilesetUUID, items[0].uuid, ThumbnailPNG, uint32(len(items)+1)); err != nil {
		return CreateResult{}, fmt.Errorf("flash: PNG thumbnail: %w", err)
	}
	if err = c.uploadThumbnail(ctx, created.FilesetUUID, items[0].uuid, ThumbnailJPG, uint32(len(items)+2)); err != nil {
		return CreateResult{}, fmt.Errorf("flash: JPG thumbnail: %w", err)
	}
	if err = CallSetFilesetStatus(ctx, c.Dispatcher, SetStatusInput{FilesetUUID: created.FilesetUUID}, c.requestTimeout()...); err != nil {
		return CreateResult{}, fmt.Errorf("flash: set fileset status: %w", err)
	}
	return created, nil
}

func (c *Client) mainItems(files []FileInput) ([]createItem, uint64, error) {
	if len(files) == 0 {
		return nil, 0, errors.New("flash: create: files are empty")
	}
	if len(files) > math.MaxUint32-2 {
		return nil, 0, errors.New("flash: create: too many files")
	}
	items := make([]createItem, 0, len(files))
	seenUUIDs := make(map[string]struct{}, len(files))
	var total uint64
	for index, input := range files {
		if input.Source == nil {
			return nil, 0, fmt.Errorf("flash: create: file %d has a nil source", index+1)
		}
		size := input.Source.Size()
		if size <= 0 || size > MaxFileSize {
			return nil, 0, fmt.Errorf("flash: create: file %q size %d is outside 1..%d", input.Name, size, MaxFileSize)
		}
		if uint64(size) > math.MaxUint64-total {
			return nil, 0, errors.New("flash: create: total file size overflows uint64")
		}
		total += uint64(size)
		name := strings.TrimSpace(strings.NewReplacer("/", "_", "\\", "_").Replace(input.Name))
		if name == "" {
			return nil, 0, fmt.Errorf("flash: create: file %d has an empty name", index+1)
		}
		uuid := input.FileUUID
		if uuid == "" {
			var err error
			uuid, err = c.newUUID()
			if err != nil {
				return nil, 0, fmt.Errorf("flash: create file UUID: %w", err)
			}
		}
		if _, exists := seenUUIDs[uuid]; exists {
			return nil, 0, fmt.Errorf("flash: create: duplicate file UUID %q", uuid)
		}
		seenUUIDs[uuid] = struct{}{}
		_, formatCode := FileTypeCodes(name)
		items = append(items, createItem{
			source: input.Source, name: name, uuid: uuid, index: uint32(index + 1),
			formatCode: formatCode, appID: MainAppID,
		})
	}
	return items, total, nil
}

func (c *Client) prepareAndApply(ctx context.Context, filesetUUID string, item createItem) (preparedItem, error) {
	hashes, err := ScanSource(ctx, item.source)
	if err != nil {
		return preparedItem{}, fmt.Errorf("flash: hash %q: %w", item.name, err)
	}
	prepareInput := PrepareUploadInput{
		FilesetUUID: filesetUUID, FileUUID: item.uuid, FileName: item.name, FileSize: uint32(hashes.Size),
		SHA1: hashes.SHA1Hex(), FileIndex: item.index, FormatCode: item.formatCode,
		Thumbnail: item.thumbnail, Width: item.width, Height: item.height,
	}
	rkey, err := c.Prepare(ctx, prepareInput)
	if err != nil {
		return preparedItem{}, fmt.Errorf("flash: prepare %q: %w", item.name, err)
	}
	fileID, err := c.newFileID(hashes, item.appID)
	if err != nil {
		return preparedItem{}, fmt.Errorf("flash: build file ID for %q: %w", item.name, err)
	}
	timestamp, err := c.unixSeconds()
	if err != nil {
		return preparedItem{}, err
	}
	if err = c.Apply(ctx, ApplyUploadInput{
		Timestamp: timestamp, FilesetUUID: filesetUUID, FileUUID: item.uuid, FileID: fileID,
		FileName: item.name, FileSize: uint32(hashes.Size), MD5: hashes.MD5Hex(), SHA1: hashes.SHA1Hex(),
		FileIndex: item.index, FormatCode: item.formatCode, Thumbnail: item.thumbnail,
		Width: item.width, Height: item.height,
	}); err != nil {
		return preparedItem{}, fmt.Errorf("flash: apply %q: %w", item.name, err)
	}
	if rkey == nil {
		return preparedItem{item: item, hashes: hashes}, nil
	}
	if *rkey == "" {
		return preparedItem{}, fmt.Errorf("flash: prepare %q returned an empty upload key", item.name)
	}
	return preparedItem{item: item, hashes: hashes, rkey: *rkey, upload: true}, nil
}

func (c *Client) uploadThumbnail(ctx context.Context, filesetUUID, mainUUID string, kind ThumbnailType, index uint32) error {
	data, err := c.generateThumbnailPNG()
	if err != nil {
		return err
	}
	hasher := md5.Sum(data)
	uuid := mainUUID
	appID := JPGThumbAppID
	formatCode := uint32(2)
	name := hex.EncodeToString(hasher[:]) + ".jpg"
	if kind == ThumbnailPNG {
		uuid, err = c.newUUID()
		if err != nil {
			return err
		}
		appID = PNGThumbAppID
		formatCode = 26
		name = uuid[:8] + "_one.png"
	}
	item := createItem{
		source: media.NewByteArrayMediaSource(data), name: name, uuid: uuid, index: index,
		formatCode: formatCode, appID: appID, thumbnail: kind, width: 526, height: 360,
	}
	prepared, err := c.prepareAndApply(ctx, filesetUUID, item)
	if err != nil {
		return err
	}
	if !prepared.upload {
		return nil
	}
	return c.uploadHashed(ctx, prepared.rkey, appID, item.source, prepared.hashes, uploadProgress{})
}

func (c *Client) reportSecondsPass(filesetUUID string, item createItem, size int64) {
	if item.appID == MainAppID && c.OnProgress != nil {
		c.OnProgress(Progress{
			FilesetUUID: filesetUUID, FileUUID: item.uuid, FileName: item.name,
			FileIndex: item.index, Uploaded: size, Total: size,
		})
	}
}

func (c *Client) now() time.Time {
	if c != nil && c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Client) unixSeconds() (uint32, error) {
	seconds := c.now().Unix()
	if seconds < 0 || seconds > math.MaxUint32 {
		return 0, fmt.Errorf("flash: timestamp %d does not fit uint32", seconds)
	}
	return uint32(seconds), nil
}

func (c *Client) newFileID(hashes Hashes, appID uint32) (string, error) {
	milliseconds := c.now().UnixMilli()
	if milliseconds < 0 || uint64(milliseconds) > math.MaxUint64/1000 {
		return "", errors.New("flash: file ID timestamp is outside the supported range")
	}
	random, err := c.randomBytes(19)
	if err != nil {
		return "", err
	}
	return BuildFileID(hashes.SHA1, uint32(hashes.Size), appID, uint64(milliseconds)*1000, random[:16], random[16:])
}

func (c *Client) randomBytes(length int) ([]byte, error) {
	reader := io.Reader(cryptorand.Reader)
	if c != nil {
		c.randomMu.Lock()
		defer c.randomMu.Unlock()
		if c.Random != nil {
			reader = c.Random
		}
	}
	buffer := make([]byte, length)
	if _, err := io.ReadFull(reader, buffer); err != nil {
		return nil, err
	}
	return buffer, nil
}

func (c *Client) newUUID() (string, error) {
	bytes, err := c.randomBytes(16)
	if err != nil {
		return "", err
	}
	bytes[6] = (bytes[6] & 0x0f) | 0x40
	bytes[8] = (bytes[8] & 0x3f) | 0x80
	return fmt.Sprintf("%s-%s-%s-%s-%s",
		hex.EncodeToString(bytes[0:4]), hex.EncodeToString(bytes[4:6]), hex.EncodeToString(bytes[6:8]),
		hex.EncodeToString(bytes[8:10]), hex.EncodeToString(bytes[10:16])), nil
}
