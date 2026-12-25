package highway

import (
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/wire"
)

const (
	MaxBlockSize             = 1024 * 1024
	DefaultUploadTimeout     = 30 * time.Minute
	DefaultResponseTimeout   = 30 * time.Second
	DefaultConnectTimeout    = 3 * time.Second
	DefaultMaxChunkAttempts  = 3
	DefaultMaxDelayRetries   = 8
	DefaultRetryBaseDelay    = 300 * time.Millisecond
	DefaultBackpressureDelay = 250 * time.Millisecond
	maxUploadLookahead       = 10
)

var (
	ErrServerRejected = errors.New("highway: server rejected upload")
	ErrAckMismatch    = errors.New("highway: acknowledgement mismatch")
	ErrRetryExhausted = errors.New("highway: chunk retry budget exhausted")
	ErrResponseIdle   = errors.New("highway: response idle timeout")
)

// Server is one upload destination supplied by the current Highway session.
// Observations never add destinations to this set.
type Server struct {
	Host string
	Port int
}

type UploadRequest struct {
	CommandID  int32
	Source     io.Reader
	DataSize   int64
	MD5        []byte
	ExtendInfo []byte

	// CloseSource transfers ownership of Source to the uploader. Cancellation
	// closes an owned source concurrently to interrupt a blocking Read; final
	// cleanup waits for all reads and requests and closes it exactly once. For
	// cancellation to interrupt Read, Close must unblock any in-flight Read.
	// The default preserves the original API: callers retain ownership of Source.
	CloseSource bool
}

type ownedUploadSource struct {
	closer    io.Closer
	closeOnce sync.Once
	closeErr  error
}

func (s *ownedUploadSource) close() error {
	s.closeOnce.Do(func() {
		s.closeErr = s.closer.Close()
	})
	return s.closeErr
}

// watchUploadSource stops its callback and waits for any callback already in
// progress. Together with ownedUploadSource.closeOnce, this prevents a context
// cancellation racing final cleanup from closing the source twice or after the
// upload has returned.
func watchUploadSource(ctx context.Context, source *ownedUploadSource) func() {
	finished := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(finished)
		_ = source.close()
	})
	return func() {
		if stop() {
			close(finished)
		}
		<-finished
	}
}

type Uploader struct {
	Host       string
	Port       int
	UIN        int64
	UINFunc    func() int64
	SigSession []byte
	Client     *http.Client
	Timeout    time.Duration
	BlockSize  int
	OnProgress func(offset int64)

	// Servers is the complete candidate set for this upload session. When empty,
	// Host and Port provide the backwards-compatible single candidate.
	Servers []Server

	// History contains short-lived observations owned by an account session. A
	// nil History is lazily created and retained by this Uploader. Sessions that
	// copy an Uploader should share its History explicitly.
	History *UploadNodeHistory

	ResponseTimeout   time.Duration
	ConnectTimeout    time.Duration
	RetryBaseDelay    time.Duration
	BackpressureDelay time.Duration
	MaxChunkAttempts  int
	MaxDelayRetries   int

	// Concurrency is one by default and may be set from one through four. Video
	// callers can also use UploadParallel to snapshot a per-file value.
	Concurrency int
}

// Upload sends a file using the uploader's snapshot configuration. Source is
// not closed unless UploadRequest.CloseSource is true.
func (u *Uploader) Upload(ctx context.Context, request UploadRequest) error {
	return u.upload(ctx, request, nil)
}

// UploadParallel sends a file with a per-file concurrency override. Values from
// one through four are accepted. Other uploader settings remain unchanged.
func (u *Uploader) UploadParallel(ctx context.Context, request UploadRequest, concurrency int) error {
	return u.upload(ctx, request, &concurrency)
}

func (u *Uploader) upload(ctx context.Context, request UploadRequest, concurrency *int) (returnErr error) {
	var owned *ownedUploadSource
	if request.CloseSource {
		if request.Source == nil {
			return errors.New("highway: invalid source or data size")
		}
		closer, ok := request.Source.(io.Closer)
		if !ok {
			return errors.New("highway: owned source does not implement io.Closer")
		}
		owned = &ownedUploadSource{closer: closer}
		defer func() {
			if err := owned.close(); err != nil {
				returnErr = errors.Join(returnErr, fmt.Errorf("highway: close source: %w", err))
			}
		}()
	}
	return u.uploadOperation(ctx, request, concurrency, owned)
}

type uploadConfig struct {
	client            *http.Client
	servers           []Server
	history           *UploadNodeHistory
	blockSize         int
	concurrency       int
	maxAttempts       int
	maxDelayRetries   int
	retryBaseDelay    time.Duration
	backpressureDelay time.Duration
	responseTimeout   time.Duration
	parallelSequences bool
}

func (u *Uploader) uploadOperation(ctx context.Context, request UploadRequest, concurrencyOverride *int, owned *ownedUploadSource) error {
	if ctx == nil {
		return errors.New("highway: nil upload context")
	}
	if request.Source == nil || request.DataSize < 0 {
		return errors.New("highway: invalid source or data size")
	}
	if len(request.MD5) != md5.Size {
		return fmt.Errorf("highway: file MD5 must contain %d bytes", md5.Size)
	}
	timeouts, err := ProcessHighwayUploadTimeouts()
	if err != nil {
		return err
	}
	servers, err := u.candidates()
	if err != nil {
		return err
	}
	blockSize := u.BlockSize
	if blockSize == 0 {
		blockSize = MaxBlockSize
	}
	if blockSize < 1 {
		return errors.New("highway: invalid block size")
	}
	concurrency := u.Concurrency
	if concurrencyOverride != nil {
		concurrency = *concurrencyOverride
	} else if concurrency == 0 {
		concurrency = 1
	}
	if concurrency < 1 || concurrency > 4 {
		return errors.New("highway: concurrency must be an integer from 1 to 4")
	}
	responseTimeout := u.ResponseTimeout
	if responseTimeout == 0 {
		responseTimeout = timeouts.Idle
	}
	if responseTimeout < 1 {
		return errors.New("highway: response timeout must be positive")
	}
	connectTimeout := u.ConnectTimeout
	if connectTimeout == 0 {
		connectTimeout = DefaultConnectTimeout
	}
	if connectTimeout < 1 {
		return errors.New("highway: connect timeout must be positive")
	}
	maxAttempts := u.MaxChunkAttempts
	if maxAttempts == 0 {
		maxAttempts = max(DefaultMaxChunkAttempts, len(servers))
	}
	if maxAttempts < 1 {
		return errors.New("highway: maximum chunk attempts must be positive")
	}
	maxDelayRetries := u.MaxDelayRetries
	if maxDelayRetries == 0 {
		maxDelayRetries = DefaultMaxDelayRetries
	}
	if maxDelayRetries < 1 {
		return errors.New("highway: maximum delay retries must be positive")
	}
	retryBaseDelay := u.RetryBaseDelay
	if retryBaseDelay == 0 {
		retryBaseDelay = DefaultRetryBaseDelay
	}
	if retryBaseDelay < 0 {
		return errors.New("highway: retry base delay cannot be negative")
	}
	backpressureDelay := u.BackpressureDelay
	if backpressureDelay == 0 {
		backpressureDelay = DefaultBackpressureDelay
	}
	if backpressureDelay < 0 {
		return errors.New("highway: backpressure delay cannot be negative")
	}

	history := u.uploadHistory()
	servers = history.Order(request.CommandID, servers)
	client, closeIdleConnections := u.httpClient(connectTimeout)
	defer closeIdleConnections()
	config := uploadConfig{
		client:            client,
		servers:           servers,
		history:           history,
		blockSize:         blockSize,
		concurrency:       concurrency,
		maxAttempts:       maxAttempts,
		maxDelayRetries:   maxDelayRetries,
		retryBaseDelay:    retryBaseDelay,
		backpressureDelay: backpressureDelay,
		responseTimeout:   responseTimeout,
		parallelSequences: concurrency > 1,
	}

	timeout := u.Timeout
	if timeout == 0 {
		timeout = timeouts.Total
	}
	fileCtx := ctx
	if timeout > 0 {
		var cancel context.CancelFunc
		fileCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	if owned != nil {
		stopWatching := watchUploadSource(fileCtx, owned)
		defer stopWatching()
	}
	if err := u.runUpload(fileCtx, request, config); err != nil {
		if fileCtx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			return fmt.Errorf("highway: upload timeout/cancelled: %w", fileCtx.Err())
		}
		return err
	}
	return nil
}

func (u *Uploader) candidates() ([]Server, error) {
	raw := u.Servers
	if len(raw) == 0 {
		if u.Host == "" || u.Port < 1 || u.Port > 65535 {
			return nil, errors.New("highway: invalid upload server")
		}
		raw = []Server{{Host: u.Host, Port: u.Port}}
	}
	servers := make([]Server, 0, len(raw))
	seen := make(map[Server]struct{}, len(raw))
	for _, server := range raw {
		if server.Host == "" || server.Port < 1 || server.Port > 65535 {
			return nil, fmt.Errorf("highway: invalid upload server %s:%d", server.Host, server.Port)
		}
		if _, exists := seen[server]; exists {
			continue
		}
		seen[server] = struct{}{}
		servers = append(servers, server)
	}
	if len(servers) == 0 {
		return nil, errors.New("highway: no upload servers")
	}
	return servers, nil
}

var historyInitMu sync.Mutex

func (u *Uploader) uploadHistory() *UploadNodeHistory {
	historyInitMu.Lock()
	defer historyInitMu.Unlock()
	if u.History == nil {
		u.History = NewUploadNodeHistory()
	}
	return u.History
}

type chunkResult struct {
	piece       int64
	slot        int
	serverIndex int
	length      int64
	err         error
}

func (u *Uploader) runUpload(fileCtx context.Context, request UploadRequest, config uploadConfig) error {
	workCtx, cancel := context.WithCancel(fileCtx)
	defer cancel()

	pieces := request.DataSize / int64(config.blockSize)
	if request.DataSize%int64(config.blockSize) != 0 {
		pieces++
	}
	effectiveConcurrency := config.concurrency
	if pieces <= 2 {
		effectiveConcurrency = 1
	}
	if effectiveConcurrency > int(pieces) && pieces > 0 {
		effectiveConcurrency = int(pieces)
	}
	if effectiveConcurrency < 1 {
		effectiveConcurrency = 1
	}

	gate := newRequestGate(effectiveConcurrency)
	results := make(chan chunkResult, effectiveConcurrency)
	free := make([]int, effectiveConcurrency)
	serverIndexes := make([]int, effectiveConcurrency)
	for i := range free {
		free[i] = i
	}
	confirmed := make(map[int64]int64, maxUploadLookahead)
	var sequence atomic.Int32
	var next, contiguous int64
	running := 0
	var firstErr error

	fail := func(err error) {
		if firstErr == nil {
			firstErr = err
		}
		cancel()
	}

	for contiguous < pieces {
		for firstErr == nil && len(free) > 0 && running < gate.limit() && next < pieces &&
			next-contiguous < maxUploadLookahead && (next != pieces-1 || contiguous == next) {
			if err := fileCtx.Err(); err != nil {
				fail(err)
				break
			}
			offset := next * int64(config.blockSize)
			length := int64(config.blockSize)
			if remaining := request.DataSize - offset; remaining < length {
				length = remaining
			}
			block := make([]byte, int(length))
			if _, err := io.ReadFull(request.Source, block); err != nil {
				if fileCtx.Err() != nil {
					fail(fileCtx.Err())
				} else {
					fail(fmt.Errorf("highway: read block at %d: %w", offset, err))
				}
				break
			}
			if err := fileCtx.Err(); err != nil {
				fail(err)
				break
			}

			slot := free[len(free)-1]
			free = free[:len(free)-1]
			piece := next
			next++
			running++
			go func() {
				serverIndex, err := u.uploadChunk(workCtx, request, config, gate, &sequence, offset, block, serverIndexes[slot])
				results <- chunkResult{piece: piece, slot: slot, serverIndex: serverIndex, length: length, err: err}
			}()
		}

		if firstErr == nil && contiguous == pieces {
			break
		}
		if running == 0 {
			if firstErr == nil {
				firstErr = errors.New("highway: upload stalled before all chunks were acknowledged")
			}
			break
		}

		select {
		case result := <-results:
			running--
			free = append(free, result.slot)
			serverIndexes[result.slot] = result.serverIndex
			if result.err != nil {
				fail(result.err)
				continue
			}
			confirmed[result.piece] = result.length
			for {
				length, ok := confirmed[contiguous]
				if !ok {
					break
				}
				delete(confirmed, contiguous)
				contiguous++
				if u.OnProgress != nil {
					u.OnProgress((contiguous-1)*int64(config.blockSize) + length)
				}
			}
		case <-fileCtx.Done():
			fail(fileCtx.Err())
		}
	}

	// A result channel slot is reserved for every worker, so all workers can
	// finish even while the coordinator is draining after an error or deadline.
	cancel()
	for running > 0 {
		<-results
		running--
	}
	if firstErr != nil {
		return firstErr
	}
	if err := fileCtx.Err(); err != nil {
		return err
	}
	if contiguous != pieces {
		return errors.New("highway: upload completed without confirming the whole file")
	}
	return nil
}

func (u *Uploader) buildRequestHead(request UploadRequest, offset int64, blockMD5 []byte, blockLength int) ([]byte, error) {
	return u.buildRequestHeadAttempt(request, offset, blockMD5, blockLength, 0, 0, strconv.FormatInt(u.currentUIN(), 10))
}

func (u *Uploader) buildRequestHeadAttempt(request UploadRequest, offset int64, blockMD5 []byte, blockLength int, sequence, retryTimes int32, uin string) ([]byte, error) {
	return wire.Marshal(acidifyschemas.MessageMediaReqDataHighwayHeadSchema, wire.Message{
		"msgBaseHead": wire.Message{
			"version": int32(1), "uin": uin, "command": "PicUp.DataUp",
			"seq": sequence, "retryTimes": retryTimes, "appId": int32(1600001604), "dataFlag": int32(16), "commandId": request.CommandID,
			"buildVer": []byte{},
		},
		"msgSegHead": wire.Message{
			"serviceId": int32(0), "filesize": request.DataSize, "dataOffset": offset, "dataLength": int32(blockLength),
			"serviceTicket": u.SigSession, "md5": blockMD5, "fileMd5": request.MD5, "cacheAddr": int32(0), "cachePort": int32(0),
		},
		"bytesReqExtendInfo": request.ExtendInfo, "timestamp": int64(0),
		"msgLoginSigHead": wire.Message{"uint32LoginSigType": int32(8), "bytesLoginSig": []byte{}, "appId": int32(1600001604)},
	})
}

func (u *Uploader) currentUIN() int64 {
	if u.UINFunc != nil {
		return u.UINFunc()
	}
	return u.UIN
}
