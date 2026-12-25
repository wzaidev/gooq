package snowluma

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const DownloadUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"

// SourceKind is the single classification shared by buffered loads and staging.
type SourceKind uint8

const (
	SourceLocal SourceKind = iota
	SourceFile
	SourceHTTP
	SourceBase64
)

func (k SourceKind) String() string {
	switch k {
	case SourceLocal:
		return "local"
	case SourceFile:
		return "file"
	case SourceHTTP:
		return "http"
	case SourceBase64:
		return "base64"
	default:
		return "unknown"
	}
}

// ClassifySource accepts raw local paths, file:// URLs, HTTP(S), base64:// and
// RFC 2397 base64 data URLs. Prefix matching is case-insensitive.
func ClassifySource(source string) (SourceKind, error) {
	if source == "" {
		return SourceLocal, errors.New("snowluma media: source is empty")
	}
	lower := strings.ToLower(source)
	switch {
	case strings.HasPrefix(lower, "base64://"), strings.HasPrefix(lower, "data:"):
		if _, _, err := InlineBase64Payload(source); err != nil {
			return SourceBase64, err
		}
		return SourceBase64, nil
	case strings.HasPrefix(lower, "http://"), strings.HasPrefix(lower, "https://"):
		if _, err := url.ParseRequestURI(source); err != nil {
			return SourceHTTP, fmt.Errorf("snowluma media: invalid HTTP source: %w", err)
		}
		return SourceHTTP, nil
	case strings.HasPrefix(lower, "file://"):
		return SourceFile, nil
	default:
		return SourceLocal, nil
	}
}

// InlineBase64Payload extracts a base64:// or data: payload. The boolean is
// false only for a non-inline source; malformed inline sources return an error.
func InlineBase64Payload(source string) (payload string, inline bool, err error) {
	lower := strings.ToLower(source)
	if strings.HasPrefix(lower, "base64://") {
		return source[len("base64://"):], true, nil
	}
	if !strings.HasPrefix(lower, "data:") {
		return "", false, nil
	}
	comma := strings.IndexByte(source, ',')
	if comma < 0 {
		return "", true, errors.New("snowluma media: data URL source is missing its payload separator")
	}
	if !strings.HasSuffix(strings.ToLower(source[5:comma]), ";base64") {
		return "", true, errors.New("snowluma media: data URL source must use base64 encoding")
	}
	return source[comma+1:], true, nil
}

// ResolveLocalFilePath converts file:// URLs and otherwise returns the raw path.
// It never classifies HTTP or inline data as a local filename.
func ResolveLocalFilePath(source string) (string, error) {
	kind, err := ClassifySource(source)
	if err != nil {
		return "", err
	}
	if kind == SourceHTTP || kind == SourceBase64 {
		return "", fmt.Errorf("snowluma media: %s source is not a local file", kind)
	}
	if kind != SourceFile {
		return source, nil
	}
	parsed, err := url.Parse(source)
	if err != nil {
		return "", fmt.Errorf("snowluma media: invalid file URL: %w", err)
	}
	path, err := url.PathUnescape(parsed.EscapedPath())
	if err != nil {
		return "", fmt.Errorf("snowluma media: invalid file URL escape: %w", err)
	}
	if len(parsed.Host) == 2 && parsed.Host[1] == ':' {
		// Go formats a Windows drive-only file URL as file://C:/...;
		// treat C: as the drive, not as a UNC host.
		path = parsed.Host + path
	} else if parsed.Host != "" && parsed.Host != "localhost" {
		path = "//" + parsed.Host + path
	}
	path = filepath.FromSlash(path)
	if len(path) >= 3 && (path[0] == '/' || path[0] == '\\') && ((path[1] >= 'A' && path[1] <= 'Z') || (path[1] >= 'a' && path[1] <= 'z')) && path[2] == ':' {
		path = path[1:]
	}
	if runtime.GOOS != "windows" && strings.HasPrefix(path, "//") && parsed.Host == "" {
		path = "/" + strings.TrimLeft(path, "/")
	}
	return path, nil
}

// SourceTooLargeError is terminal for the Referer retry: fetching the same body
// again cannot make it smaller. Size is -1 when only the streaming cap is known.
type SourceTooLargeError struct {
	Resource string
	Size     int64
	Limit    int64
}

func (e *SourceTooLargeError) Error() string {
	if e.Size >= 0 {
		return fmt.Sprintf("snowluma media: %s too large: %d > %d", e.Resource, e.Size, e.Limit)
	}
	return fmt.Sprintf("snowluma media: %s too large: > %d", e.Resource, e.Limit)
}

// LoadedBinary is an in-memory bounded source load.
type LoadedBinary struct {
	Bytes    []byte
	FileName string
}

// DownloadSink receives one HTTP attempt. A new sink is required for the
// Referer retry so failed bytes cannot leak into the successful result.
type DownloadSink interface {
	Write([]byte) (int, error)
	Done() error
	Discard() error
}

// Downloader owns HTTP policy. Timeout zero selects the 60-second default.
type Downloader struct {
	Client  *http.Client
	Timeout time.Duration
}

func (d Downloader) httpClient() *http.Client {
	if d.Client != nil {
		return d.Client
	}
	return http.DefaultClient
}

func (d Downloader) attemptTimeout() time.Duration {
	if d.Timeout != 0 {
		return d.Timeout
	}
	return DefaultHTTPDownloadTimeout
}

// Load classifies and loads a source, enforcing maxBytes for local, decoded
// inline and streamed HTTP data. Use a non-negative limit; zero permits only an
// empty resource.
func (d Downloader) Load(ctx context.Context, source, resource string, maxBytes int64) (LoadedBinary, error) {
	if resource == "" {
		resource = "binary"
	}
	if maxBytes < 0 {
		return LoadedBinary{}, fmt.Errorf("snowluma media: negative %s size limit", resource)
	}
	kind, err := ClassifySource(source)
	if err != nil {
		return LoadedBinary{}, err
	}
	if kind == SourceBase64 {
		payload, _, _ := InlineBase64Payload(source)
		clean := cleanBase64(payload)
		if decodedLength(clean) > maxBytes {
			return LoadedBinary{}, &SourceTooLargeError{Resource: resource, Size: decodedLength(clean), Limit: maxBytes}
		}
		decoded, err := decodeBase64(clean)
		if err != nil {
			return LoadedBinary{}, fmt.Errorf("snowluma media: invalid base64 %s: %w", resource, err)
		}
		if int64(len(decoded)) > maxBytes {
			return LoadedBinary{}, &SourceTooLargeError{Resource: resource, Size: int64(len(decoded)), Limit: maxBytes}
		}
		return LoadedBinary{Bytes: decoded}, nil
	}
	if kind == SourceHTTP {
		sink := newMemoryDownloadSink(maxBytes)
		fileName, err := d.DownloadHTTP(ctx, source, resource, maxBytes, func() DownloadSink { return sink })
		if err != nil {
			return LoadedBinary{}, err
		}
		return LoadedBinary{Bytes: sink.bytes, FileName: fileName}, nil
	}
	path, err := ResolveLocalFilePath(source)
	if err != nil {
		return LoadedBinary{}, err
	}
	info, err := filepath.Abs(path)
	if err == nil {
		path = info
	}
	stat, err := os.Stat(path)
	if err != nil {
		return LoadedBinary{}, err
	}
	if !stat.Mode().IsRegular() {
		return LoadedBinary{}, fmt.Errorf("snowluma media: %s source is not a regular file: %s", resource, path)
	}
	if stat.Size() > maxBytes {
		return LoadedBinary{}, &SourceTooLargeError{Resource: resource, Size: stat.Size(), Limit: maxBytes}
	}
	file, err := os.Open(path)
	if err != nil {
		return LoadedBinary{}, err
	}
	data, readErr := io.ReadAll(io.LimitReader(file, maxBytes+1))
	closeErr := file.Close()
	if readErr != nil {
		return LoadedBinary{}, readErr
	}
	if closeErr != nil {
		return LoadedBinary{}, closeErr
	}
	if int64(len(data)) > maxBytes {
		return LoadedBinary{}, &SourceTooLargeError{Resource: resource, Size: int64(len(data)), Limit: maxBytes}
	}
	return LoadedBinary{Bytes: data, FileName: filepath.Base(path)}, nil
}

// LoadDefault uses the process environment's timeout and buffered byte cap.
func LoadBinarySource(ctx context.Context, source, resource string) (LoadedBinary, error) {
	settings := ProcessDownloadSettings()
	return (Downloader{Timeout: settings.Timeout}).Load(ctx, source, resource, settings.MaxBytes)
}

// DownloadHTTP streams an HTTP source into a caller sink. It checks declared
// and actual lengths, sends a browser UA/Accept, follows the HTTP client's
// redirect policy and retries one non-size failure with Referer=<source>. If the
// retry also fails, the first error is retained as in SnowLuma.
func (d Downloader) DownloadHTTP(ctx context.Context, source, resource string, maxBytes int64, makeSink func() DownloadSink) (string, error) {
	if ctx == nil {
		return "", errors.New("snowluma media: nil download context")
	}
	if makeSink == nil {
		return "", errors.New("snowluma media: nil download sink factory")
	}
	if maxBytes < 0 {
		return "", errors.New("snowluma media: negative download size limit")
	}
	kind, err := ClassifySource(source)
	if err != nil {
		return "", err
	}
	if kind != SourceHTTP {
		return "", fmt.Errorf("snowluma media: %s source is not HTTP", kind)
	}
	fileName := GuessFileNameFromURL(source)
	firstErr := d.downloadAttempt(ctx, source, resource, maxBytes, false, makeSink)
	if firstErr == nil {
		return fileName, nil
	}
	var tooLarge *SourceTooLargeError
	if errors.As(firstErr, &tooLarge) || ctx.Err() != nil {
		return "", firstErr
	}
	if retryErr := d.downloadAttempt(ctx, source, resource, maxBytes, true, makeSink); retryErr == nil {
		return fileName, nil
	}
	return "", firstErr
}

func (d Downloader) downloadAttempt(parent context.Context, source, resource string, maxBytes int64, referer bool, makeSink func() DownloadSink) error {
	ctx, cancel := context.WithTimeout(parent, d.attemptTimeout())
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", DownloadUserAgent)
	request.Header.Set("Accept", "*/*")
	if referer {
		request.Header.Set("Referer", source)
	}
	response, err := d.httpClient().Do(request)
	if err != nil {
		return fmt.Errorf("snowluma media: HTTP download: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_ = response.Body.Close()
		return fmt.Errorf("snowluma media: HTTP download failed: %d", response.StatusCode)
	}
	if response.ContentLength > maxBytes {
		_ = response.Body.Close()
		return &SourceTooLargeError{Resource: resource, Size: response.ContentLength, Limit: maxBytes}
	}
	sink := makeSink()
	if sink == nil {
		_ = response.Body.Close()
		return errors.New("snowluma media: download sink factory returned nil")
	}
	fail := func(cause error) error {
		_ = response.Body.Close()
		_ = sink.Discard()
		return cause
	}
	buffer := make([]byte, 32*1024)
	var total int64
	for {
		n, readErr := response.Body.Read(buffer)
		if n > 0 {
			total += int64(n)
			if total > maxBytes {
				return fail(&SourceTooLargeError{Resource: resource, Size: -1, Limit: maxBytes})
			}
			written, writeErr := sink.Write(buffer[:n])
			if writeErr != nil {
				return fail(writeErr)
			}
			if written != n {
				return fail(io.ErrShortWrite)
			}
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				return fail(fmt.Errorf("snowluma media: read HTTP body: %w", readErr))
			}
			break
		}
	}
	if err := response.Body.Close(); err != nil {
		_ = sink.Discard()
		return err
	}
	if err := sink.Done(); err != nil {
		_ = sink.Discard()
		return err
	}
	return nil
}

// GuessFileNameFromURL returns the decoded URL path basename without query or
// fragment, retaining the raw basename if its escape is malformed.
func GuessFileNameFromURL(raw string) string {
	end := strings.IndexAny(raw, "?#")
	pathPart := raw
	if end >= 0 {
		pathPart = raw[:end]
	}
	slash := strings.LastIndexByte(pathPart, '/')
	if slash < 0 || slash == len(pathPart)-1 {
		return ""
	}
	name := pathPart[slash+1:]
	decoded, err := url.PathUnescape(name)
	if err != nil {
		return name
	}
	return decoded
}

type memoryDownloadSink struct {
	buffer bytes.Buffer
	bytes  []byte
	limit  int64
}

func newMemoryDownloadSink(limit int64) *memoryDownloadSink {
	return &memoryDownloadSink{limit: limit}
}

func (s *memoryDownloadSink) Write(data []byte) (int, error) {
	if int64(s.buffer.Len()+len(data)) > s.limit {
		return 0, errors.New("snowluma media: memory sink limit exceeded")
	}
	return s.buffer.Write(data)
}
func (s *memoryDownloadSink) Done() error {
	s.bytes = append([]byte(nil), s.buffer.Bytes()...)
	return nil
}
func (s *memoryDownloadSink) Discard() error {
	s.buffer.Reset()
	s.bytes = nil
	return nil
}

func cleanBase64(payload string) string {
	var builder strings.Builder
	builder.Grow(len(payload))
	for i := 0; i < len(payload); i++ {
		c := payload[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '+' || c == '/' || c == '=' {
			builder.WriteByte(c)
		}
	}
	return builder.String()
}

func decodedLength(clean string) int64 {
	padding := int64(0)
	if strings.HasSuffix(clean, "==") {
		padding = 2
	} else if strings.HasSuffix(clean, "=") {
		padding = 1
	}
	return int64(len(clean))*3/4 - padding
}

func decodeBase64(clean string) ([]byte, error) {
	decoded, err := base64.StdEncoding.DecodeString(clean)
	if err == nil {
		return decoded, nil
	}
	return base64.RawStdEncoding.DecodeString(strings.TrimRight(clean, "="))
}
