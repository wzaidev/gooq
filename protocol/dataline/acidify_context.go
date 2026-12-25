package dataline

import (
	"sort"
	"sync"
)

const maxPendingDatalineSessions = 128

// DatalineContext is the in-memory per-session state for QQ Dataline
// (0x211_0x7) decoding. It caches online device instanceId -> clientType
// mappings and reassembles multi-packet GenericSubCmd text fragments.
type DatalineContext struct {
	mu              sync.Mutex
	instClientTypes map[int32]int32
	textFragments   map[int64]map[int32][]byte
	fragmentOrder   []int64
}

func NewDatalineContext() *DatalineContext {
	return &DatalineContext{
		instClientTypes: make(map[int32]int32),
		textFragments:   make(map[int64]map[int32][]byte),
	}
}

func (c *DatalineContext) UpdateOnlineDevices(devices []OnlineDevice) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.instClientTypes = make(map[int32]int32, len(devices))
	for _, device := range devices {
		if device.InstanceID == 0 {
			continue
		}
		effectiveType := device.NewClientType
		if effectiveType == 0 {
			effectiveType = device.ClientType
		}
		if effectiveType != 0 {
			c.instClientTypes[device.InstanceID] = effectiveType
		}
	}
}

func (c *DatalineContext) GetClientTypeByInstID(instID int32) (int32, bool) {
	if c == nil || instID == 0 {
		return 0, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	clientType, ok := c.instClientTypes[instID]
	return clientType, ok
}

// AccumulateTextFragment buffers one fragment of a multi-packet Dataline text
// message (size > 1). It returns the assembled bytes once all totalSize
// fragments arrived, or nil while still waiting.
func (c *DatalineContext) AccumulateTextFragment(sessionID int64, totalSize, index int32, chunk []byte) []byte {
	if totalSize <= 1 || sessionID == 0 {
		return chunk
	}
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.textFragments == nil {
		c.textFragments = make(map[int64]map[int32][]byte)
	}
	bucket, exists := c.textFragments[sessionID]
	if !exists {
		bucket = make(map[int32][]byte)
		c.textFragments[sessionID] = bucket
		c.fragmentOrder = append(c.fragmentOrder, sessionID)
	}
	bucket[index] = append([]byte(nil), chunk...)
	if len(c.textFragments) > maxPendingDatalineSessions {
		for len(c.fragmentOrder) != 0 {
			oldest := c.fragmentOrder[0]
			c.fragmentOrder = c.fragmentOrder[1:]
			if oldest != sessionID {
				delete(c.textFragments, oldest)
				break
			}
		}
	}
	if len(bucket) < int(totalSize) {
		return nil
	}
	delete(c.textFragments, sessionID)
	for i, pending := range c.fragmentOrder {
		if pending == sessionID {
			c.fragmentOrder = append(c.fragmentOrder[:i], c.fragmentOrder[i+1:]...)
			break
		}
	}
	indexes := make([]int, 0, len(bucket))
	for fragmentIndex := range bucket {
		indexes = append(indexes, int(fragmentIndex))
	}
	sort.Ints(indexes)
	total := 0
	for _, fragmentIndex := range indexes {
		total += len(bucket[int32(fragmentIndex)])
	}
	out := make([]byte, 0, total)
	for _, fragmentIndex := range indexes {
		out = append(out, bucket[int32(fragmentIndex)]...)
	}
	return out
}

func (c *DatalineContext) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.instClientTypes = make(map[int32]int32)
	c.textFragments = make(map[int64]map[int32][]byte)
	c.fragmentOrder = nil
	c.mu.Unlock()
}

func concatDatalineBytes(chunks [][]byte) []byte {
	if len(chunks) == 0 {
		return []byte{}
	}
	total := 0
	for _, chunk := range chunks {
		total += len(chunk)
	}
	out := make([]byte, 0, total)
	for _, chunk := range chunks {
		out = append(out, chunk...)
	}
	return out
}
