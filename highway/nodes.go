package highway

import (
	"sync"
	"time"
)

const (
	NodeSuccessTTL      = 5 * time.Minute
	NodeFailureTTL      = 30 * time.Second
	MaxNodeObservations = 128
)

type nodeObservationKey struct {
	commandID int32
	host      string
	port      int
}

type nodeObservation struct {
	succeeded bool
	expiresAt time.Time
	serial    uint64
}

// UploadNodeHistory is short-lived scheduling evidence for one account
// session. It contains no tickets or payloads and never introduces a server
// that was not supplied for the current upload.
type UploadNodeHistory struct {
	mu           sync.Mutex
	observations map[nodeObservationKey]nodeObservation
	now          func() time.Time
	nextSerial   uint64
}

func NewUploadNodeHistory() *UploadNodeHistory {
	return &UploadNodeHistory{
		observations: make(map[nodeObservationKey]nodeObservation),
		now:          time.Now,
	}
}

func (h *UploadNodeHistory) initializeLocked() {
	if h.observations == nil {
		h.observations = make(map[nodeObservationKey]nodeObservation)
	}
	if h.now == nil {
		h.now = time.Now
	}
}

func (h *UploadNodeHistory) pruneLocked(now time.Time) {
	for key, observation := range h.observations {
		if !observation.expiresAt.After(now) {
			delete(h.observations, key)
		}
	}
}

// Order returns a deduplicated copy of the current candidates ranked as
// validated success, unknown, then recent transport failure. Ties retain the
// server-provided order. Failed candidates remain eligible.
func (h *UploadNodeHistory) Order(commandID int32, candidates []Server) []Server {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.initializeLocked()
	h.pruneLocked(h.now())

	ordered := make([]Server, 0, len(candidates))
	seen := make(map[Server]struct{}, len(candidates))
	for _, rank := range []int{0, 1, 2} {
		for _, server := range candidates {
			if _, exists := seen[server]; exists {
				continue
			}
			observation, exists := h.observations[nodeObservationKey{commandID: commandID, host: server.Host, port: server.Port}]
			serverRank := 1
			if exists {
				if observation.succeeded {
					serverRank = 0
				} else {
					serverRank = 2
				}
			}
			if serverRank == rank {
				seen[server] = struct{}{}
				ordered = append(ordered, server)
			}
		}
	}
	return ordered
}

// Record stores only a validated ACK as success. A new observation replaces an
// older observation for the same upload type and full host/port key.
func (h *UploadNodeHistory) Record(commandID int32, server Server, succeeded bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.initializeLocked()
	now := h.now()
	h.pruneLocked(now)
	key := nodeObservationKey{commandID: commandID, host: server.Host, port: server.Port}
	delete(h.observations, key)
	ttl := NodeFailureTTL
	if succeeded {
		ttl = NodeSuccessTTL
	}
	h.nextSerial++
	h.observations[key] = nodeObservation{succeeded: succeeded, expiresAt: now.Add(ttl), serial: h.nextSerial}

	if len(h.observations) > MaxNodeObservations {
		var oldestKey nodeObservationKey
		var oldestSerial uint64
		first := true
		for candidate, observation := range h.observations {
			if first || observation.serial < oldestSerial {
				oldestKey = candidate
				oldestSerial = observation.serial
				first = false
			}
		}
		delete(h.observations, oldestKey)
	}
}

// Len reports live observations after applying their TTLs.
func (h *UploadNodeHistory) Len() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.initializeLocked()
	h.pruneLocked(h.now())
	return len(h.observations)
}
