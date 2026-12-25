package web

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

const (
	defaultGroupAlbumImageSourceMaxBytes = int64(1024 * 1024 * 1024)
	maxGroupAlbumImageSourceBytes        = int64(4 * 1024 * 1024 * 1024)
	defaultGroupAlbumDownloadTimeout     = 60 * time.Second
	groupAlbumDownloadUserAgent          = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"
)

// GroupAlbumSourceOptions controls image source acquisition. Zero values use a
// 1 GiB size limit and a 60-second timeout for each HTTP attempt. MaxBytes may
// be raised to at most 4 GiB; HTTP responses are still bounded incrementally.
// TempDir optionally selects the parent for the short-lived staging directory.
type GroupAlbumSourceOptions struct {
	MaxBytes    int64
	TempDir     string
	HTTPTimeout time.Duration
}

// GroupAlbumVideoSourceOptions controls video staging and probing. MaxBytes
// defaults to (and cannot exceed) the 1536 MiB album-video ceiling. HTTPTimeout
// defaults to 60 seconds per attempt, and TempDir optionally selects the parent
// for staging and default-probe temporaries. Probe, when non-nil, replaces the
// default ffmpeg/ffprobe prober. Otherwise the named
// executables and CommandRunner are used; empty paths mean "ffmpeg" and
// "ffprobe", and a nil runner uses os/exec. MaxCoverBytes defaults to 32 MiB
// for the default prober; a custom Probe owns its own output bounds.
type GroupAlbumVideoSourceOptions struct {
	MaxBytes      int64
	TempDir       string
	HTTPTimeout   time.Duration
	Probe         GroupAlbumVideoProber
	FFmpegPath    string
	FFprobePath   string
	CommandRunner GroupAlbumCommandRunner
	MaxCoverBytes int64
}

type groupAlbumSourceConfig struct {
	maxBytes    int64
	tempDir     string
	httpTimeout time.Duration
}

func resolveGroupAlbumSourceConfig(maxBytes int64, tempDir string, timeout time.Duration, defaultMax, hardMax int64) (groupAlbumSourceConfig, error) {
	if maxBytes < 0 || timeout < 0 {
		return groupAlbumSourceConfig{}, errors.New("web: group album source limits must not be negative")
	}
	if maxBytes == 0 {
		maxBytes = defaultMax
	}
	if maxBytes > hardMax {
		return groupAlbumSourceConfig{}, fmt.Errorf("web: group album source limit %d exceeds maximum %d", maxBytes, hardMax)
	}
	if timeout == 0 {
		timeout = defaultGroupAlbumDownloadTimeout
	}
	return groupAlbumSourceConfig{maxBytes: maxBytes, tempDir: tempDir, httpTimeout: timeout}, nil
}

// UploadGroupAlbumImageFromSource stages a raw local path, file:// URL,
// http(s):// URL, base64:// payload, or base64 data: URL, derives the upload
// filename, and then uses the prepared-byte image uploader. At most one options
// value may be supplied. The staged copy is removed on every return.
//
// The existing transport consumes []byte, so acquisition is disk-bounded but
// the completed staging file is subsequently read into memory before upload.
func (c *Client) UploadGroupAlbumImageFromSource(ctx context.Context, groupID, albumID, albumName, source, uin string, options ...GroupAlbumSourceOptions) error {
	if len(options) > 1 {
		return errors.New("web: at most one group album image source options value is allowed")
	}
	var option GroupAlbumSourceOptions
	if len(options) == 1 {
		option = options[0]
	}
	config, err := resolveGroupAlbumSourceConfig(option.MaxBytes, option.TempDir, option.HTTPTimeout, defaultGroupAlbumImageSourceMaxBytes, maxGroupAlbumImageSourceBytes)
	if err != nil {
		return err
	}
	staged, err := stageGroupAlbumSource(ctx, c, source, "album image", config)
	if err != nil {
		return err
	}
	defer staged.cleanup()
	data, err := readGroupAlbumStagedFile(staged.path, staged.size, config.maxBytes, "album image")
	if err != nil {
		return err
	}
	return c.UploadGroupAlbumImage(ctx, groupID, albumID, albumName, staged.fileName, uin, data)
}

// UploadGroupAlbumVideoFromSource stages a raw local path, file:// URL,
// http(s):// URL, base64:// payload, or base64 data: URL, validates the ISO
// BMFF header, probes duration and extracts a cover, then uses the prepared-byte
// video uploader. At most one options value may be supplied. Staging and probe
// temporaries are removed on success and failure.
//
// This is the source-acquiring API; UploadGroupAlbumVideo remains a lower-level
// prepared-byte API and does not perform staging or probing. The current upload
// transport still reads the staged video into memory before sending it.
func (c *Client) UploadGroupAlbumVideoFromSource(ctx context.Context, groupID, albumID, albumName, source, uin string, options ...GroupAlbumVideoSourceOptions) (*GroupAlbumVideoUploadResult, error) {
	if len(options) > 1 {
		return nil, errors.New("web: at most one group album video source options value is allowed")
	}
	var option GroupAlbumVideoSourceOptions
	if len(options) == 1 {
		option = options[0]
	}
	config, err := resolveGroupAlbumSourceConfig(option.MaxBytes, option.TempDir, option.HTTPTimeout, albumVideoMaxBytes, albumVideoMaxBytes)
	if err != nil {
		return nil, err
	}
	staged, err := stageGroupAlbumSource(ctx, c, source, "album video", config)
	if err != nil {
		return nil, err
	}
	defer staged.cleanup()
	if err := validateGroupAlbumVideoHead(staged.path); err != nil {
		return nil, err
	}
	prober := option.Probe
	if prober == nil {
		prober = GroupAlbumFFmpegProbe{
			FFmpegPath:    option.FFmpegPath,
			FFprobePath:   option.FFprobePath,
			Runner:        option.CommandRunner,
			TempDir:       option.TempDir,
			MaxCoverBytes: option.MaxCoverBytes,
		}
	}
	probe, err := prober.Probe(ctx, staged.path)
	if err != nil {
		return nil, fmt.Errorf("web: probe group album video: %w", err)
	}
	if len(probe.Cover) == 0 {
		return nil, errors.New("无法从视频提取封面")
	}
	data, err := readGroupAlbumStagedFile(staged.path, staged.size, config.maxBytes, "album video")
	if err != nil {
		return nil, err
	}
	return c.UploadGroupAlbumVideo(ctx, groupID, albumID, albumName, uin, GroupAlbumVideo{
		Data: data, Filename: staged.fileName, Duration: probe.Duration, Cover: probe.Cover,
	})
}

type groupAlbumStagedSource struct {
	path     string
	dir      string
	size     int64
	fileName string
}

func (s *groupAlbumStagedSource) cleanup() {
	if s != nil && s.dir != "" {
		_ = os.RemoveAll(s.dir)
	}
}

type groupAlbumSourceSizeError struct {
	resource string
	size     int64
	max      int64
	unknown  bool
}

func (e *groupAlbumSourceSizeError) Error() string {
	if e.unknown {
		return fmt.Sprintf("web: %s too large: > %d", e.resource, e.max)
	}
	return fmt.Sprintf("web: %s too large: %d > %d", e.resource, e.size, e.max)
}

func stageGroupAlbumSource(ctx context.Context, client *Client, source, resource string, config groupAlbumSourceConfig) (staged *groupAlbumStagedSource, returnErr error) {
	if ctx == nil {
		return nil, errors.New("web: nil context")
	}
	if source == "" {
		return nil, fmt.Errorf("web: %s source is empty", resource)
	}
	if config.maxBytes <= 0 {
		return nil, errors.New("web: group album staging size limit must be positive")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	inline, isInline, err := groupAlbumInlineBase64(source)
	if err != nil {
		return nil, err
	}
	remote := hasGroupAlbumHTTPPrefix(source)
	localPath, fileName := "", ""
	if !isInline && !remote {
		localPath, err = resolveGroupAlbumLocalPath(source)
		if err != nil {
			return nil, err
		}
		fileName = filepath.Base(localPath)
	} else if remote {
		fileName = groupAlbumURLFileName(source)
	}

	if isInline {
		normalized, err := normalizeGroupAlbumBase64(inline, config.maxBytes, resource)
		if err != nil {
			return nil, err
		}
		inline = normalized
	}

	parent := config.tempDir
	if parent == "" {
		parent = os.TempDir()
	}
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return nil, fmt.Errorf("web: create group album staging parent: %w", err)
	}
	dir, err := os.MkdirTemp(parent, "acidify-group-album-")
	if err != nil {
		return nil, fmt.Errorf("web: create group album staging directory: %w", err)
	}
	staged = &groupAlbumStagedSource{dir: dir, fileName: fileName}
	defer func() {
		if returnErr != nil {
			_ = os.RemoveAll(dir)
		}
	}()
	partPath := filepath.Join(dir, "source.part")
	staged.path = filepath.Join(dir, "source.bin")

	switch {
	case isInline:
		decoder := base64.NewDecoder(base64.StdEncoding, strings.NewReader(inline))
		err = writeGroupAlbumPart(ctx, partPath, decoder, config.maxBytes, resource)
	case remote:
		err = downloadGroupAlbumHTTP(ctx, client, source, partPath, resource, config)
	default:
		err = stageGroupAlbumLocalFile(ctx, localPath, partPath, resource, config.maxBytes)
	}
	if err != nil {
		return nil, err
	}
	if err := os.Rename(partPath, staged.path); err != nil {
		return nil, fmt.Errorf("web: finalize group album staging file: %w", err)
	}
	info, err := os.Stat(staged.path)
	if err != nil {
		return nil, fmt.Errorf("web: stat group album staging file: %w", err)
	}
	staged.size = info.Size()
	return staged, nil
}

func groupAlbumInlineBase64(source string) (payload string, inline bool, err error) {
	if len(source) >= 9 && strings.EqualFold(source[:9], "base64://") {
		return source[9:], true, nil
	}
	if len(source) < 5 || !strings.EqualFold(source[:5], "data:") {
		return "", false, nil
	}
	comma := strings.IndexByte(source, ',')
	if comma < 0 {
		return "", false, errors.New("web: data URL source is missing its payload separator")
	}
	metadata := source[5:comma]
	if len(metadata) < 7 || !strings.EqualFold(metadata[len(metadata)-7:], ";base64") {
		return "", false, errors.New("web: data URL source must use base64 encoding")
	}
	return source[comma+1:], true, nil
}

func normalizeGroupAlbumBase64(payload string, maxBytes int64, resource string) (string, error) {
	compact := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, payload)
	// Node's base64 decoder accepts both standard and URL-safe alphabets.
	compact = strings.NewReplacer("-", "+", "_", "/").Replace(compact)
	unpadded := strings.TrimRight(compact, "=")
	remainder := len(unpadded) % 4
	if remainder == 1 {
		return "", errors.New("web: invalid base64 group album source")
	}
	decodedSize := int64(len(unpadded)/4) * 3
	if remainder == 2 {
		decodedSize++
	} else if remainder == 3 {
		decodedSize += 2
	}
	if decodedSize > maxBytes {
		return "", &groupAlbumSourceSizeError{resource: resource, size: decodedSize, max: maxBytes}
	}
	normalized := unpadded + strings.Repeat("=", (4-remainder)%4)
	return normalized, nil
}

func hasGroupAlbumHTTPPrefix(source string) bool {
	return (len(source) >= 7 && strings.EqualFold(source[:7], "http://")) ||
		(len(source) >= 8 && strings.EqualFold(source[:8], "https://"))
}

func groupAlbumURLFileName(source string) string {
	pathPart := source
	if index := strings.IndexAny(pathPart, "?#"); index >= 0 {
		pathPart = pathPart[:index]
	}
	if index := strings.LastIndexByte(pathPart, '/'); index >= 0 {
		pathPart = pathPart[index+1:]
	}
	if pathPart == "" {
		return ""
	}
	decoded, err := url.PathUnescape(pathPart)
	if err != nil {
		return pathPart
	}
	return decoded
}

func resolveGroupAlbumLocalPath(source string) (string, error) {
	if len(source) < 7 || !strings.EqualFold(source[:7], "file://") {
		// fileURLToPath consumers on Windows commonly pass the /C:/... form
		// directly too; the TypeScript resolver strips that leading slash for
		// both raw paths and file URLs.
		if len(source) >= 3 && source[0] == '/' && source[2] == ':' {
			source = source[1:]
		}
		return filepath.FromSlash(source), nil
	}
	parsed, err := url.Parse(source)
	if err == nil {
		path, unescapeErr := url.PathUnescape(parsed.EscapedPath())
		if unescapeErr != nil {
			path = parsed.Path
		}
		if len(parsed.Host) == 2 && parsed.Host[1] == ':' {
			path = parsed.Host + path
		} else if parsed.Host != "" && !strings.EqualFold(parsed.Host, "localhost") {
			path = "//" + parsed.Host + path
		}
		if len(path) >= 3 && path[0] == '/' && path[2] == ':' {
			path = path[1:]
		}
		if filepath.Separator == '/' && strings.HasPrefix(path, "//") {
			path = "/" + strings.TrimLeft(path, "/")
		}
		return filepath.FromSlash(path), nil
	}

	// Match the permissive fallback used by the TypeScript loader when URL
	// parsing fails: strip file:/+, retain an absolute slash, and best-effort
	// percent-decode the remainder.
	rest := source[len("file://"):]
	path := "/" + strings.TrimLeft(rest, "/")
	if decoded, decodeErr := url.PathUnescape(path); decodeErr == nil {
		path = decoded
	}
	if len(path) >= 3 && path[0] == '/' && path[2] == ':' {
		path = path[1:]
	}
	return filepath.FromSlash(path), nil
}

func stageGroupAlbumLocalFile(ctx context.Context, localPath, partPath, resource string, maxBytes int64) error {
	info, err := os.Stat(localPath)
	if err != nil {
		return fmt.Errorf("web: stat %s source: %w", resource, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("web: %s source is not a regular file: %s", resource, localPath)
	}
	if info.Size() > maxBytes {
		return &groupAlbumSourceSizeError{resource: resource, size: info.Size(), max: maxBytes}
	}
	file, err := os.Open(localPath)
	if err != nil {
		return fmt.Errorf("web: open %s source: %w", resource, err)
	}
	defer file.Close()
	return writeGroupAlbumPart(ctx, partPath, file, maxBytes, resource)
}

func writeGroupAlbumPart(ctx context.Context, path string, reader io.Reader, maxBytes int64, resource string) (returnErr error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("web: create group album staging file: %w", err)
	}
	defer func() {
		if closeErr := file.Close(); returnErr == nil && closeErr != nil {
			returnErr = fmt.Errorf("web: close group album staging file: %w", closeErr)
		}
		if returnErr != nil {
			_ = os.Remove(path)
		}
	}()
	written, err := io.Copy(file, groupAlbumContextReader{ctx: ctx, reader: io.LimitReader(reader, maxBytes+1)})
	if err != nil {
		return fmt.Errorf("web: read %s source: %w", resource, err)
	}
	if written > maxBytes {
		return &groupAlbumSourceSizeError{resource: resource, max: maxBytes, unknown: true}
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("web: sync group album staging file: %w", err)
	}
	return nil
}

type groupAlbumContextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r groupAlbumContextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}

func downloadGroupAlbumHTTP(ctx context.Context, client *Client, source, partPath, resource string, config groupAlbumSourceConfig) error {
	if client == nil || client.http == nil {
		return errors.New("web: HTTP client is required for a remote group album source")
	}
	var firstErr error
	for attempt := 0; attempt < 2; attempt++ {
		referer := ""
		if attempt == 1 {
			referer = source
		}
		err := downloadGroupAlbumHTTPAttempt(ctx, client, source, partPath, resource, referer, config)
		if err == nil {
			return nil
		}
		var sizeErr *groupAlbumSourceSizeError
		if errors.As(err, &sizeErr) || ctx.Err() != nil {
			return err
		}
		if attempt == 0 {
			firstErr = err
			continue
		}
		// The source implementation preserves the initial failure when its
		// anti-hotlink Referer retry also fails.
		return firstErr
	}
	return firstErr
}

func downloadGroupAlbumHTTPAttempt(ctx context.Context, client *Client, source, partPath, resource, referer string, config groupAlbumSourceConfig) (returnErr error) {
	requestCtx, cancel := context.WithTimeout(ctx, config.httpTimeout)
	defer cancel()
	requestURL := source
	if separator := strings.Index(source, "://"); separator >= 0 {
		// Source classification is case-insensitive; normalize the scheme for
		// net/http while retaining the original URL for names and Referer.
		requestURL = strings.ToLower(source[:separator]) + source[separator:]
	}
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, requestURL, nil)
	if err != nil {
		return fmt.Errorf("web: create %s download request: %w", resource, err)
	}
	request.Header.Set("User-Agent", groupAlbumDownloadUserAgent)
	request.Header.Set("Accept", "*/*")
	if referer != "" {
		request.Header.Set("Referer", referer)
	}
	httpClient := *client.http
	// Media downloads are credential-less like fetch in the source protocol;
	// never attach the API client's cookie jar to arbitrary remote hosts.
	httpClient.Jar = nil
	httpClient.CheckRedirect = func(_ *http.Request, via []*http.Request) error {
		if len(via) > defaultMaxRedirects {
			return errors.New("web: too many group album source redirects")
		}
		return nil
	}
	response, err := httpClient.Do(request)
	if err != nil {
		return fmt.Errorf("web: download %s: %w", resource, err)
	}
	defer func() {
		if closeErr := response.Body.Close(); returnErr == nil && closeErr != nil {
			returnErr = fmt.Errorf("web: close %s download: %w", resource, closeErr)
		}
		if returnErr != nil {
			_ = os.Remove(partPath)
		}
	}()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("web: HTTP download failed: %s", response.Status)
	}
	if response.ContentLength > config.maxBytes {
		return &groupAlbumSourceSizeError{resource: resource, size: response.ContentLength, max: config.maxBytes}
	}
	return writeGroupAlbumPart(requestCtx, partPath, response.Body, config.maxBytes, resource)
}

func readGroupAlbumStagedFile(path string, size, maxBytes int64, resource string) ([]byte, error) {
	if size > maxBytes {
		return nil, &groupAlbumSourceSizeError{resource: resource, size: size, max: maxBytes}
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("web: open staged %s: %w", resource, err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("web: read staged %s: %w", resource, err)
	}
	if int64(len(data)) > maxBytes {
		return nil, &groupAlbumSourceSizeError{resource: resource, max: maxBytes, unknown: true}
	}
	return data, nil
}

func validateGroupAlbumVideoHead(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("web: open staged album video: %w", err)
	}
	head := make([]byte, 16)
	n, readErr := io.ReadFull(file, head)
	closeErr := file.Close()
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return fmt.Errorf("web: read staged album video header: %w", readErr)
	}
	if closeErr != nil {
		return fmt.Errorf("web: close staged album video header: %w", closeErr)
	}
	head = head[:n]
	if knownAlbumImage(head) || !knownISOVideo(head) {
		return errors.New("群相册视频上传仅支持 MP4 等 ISO BMFF 视频")
	}
	return nil
}
