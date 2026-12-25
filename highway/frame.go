// Package highway implements QQ's HTTP Highway block transport.
package highway

import (
	"encoding/binary"
	"errors"
	"fmt"
)

var ErrInvalidFrame = errors.New("highway: invalid frame")

func PackFrame(head, body []byte) []byte {
	frame := make([]byte, 10+len(head)+len(body))
	frame[0] = 0x28
	binary.BigEndian.PutUint32(frame[1:5], uint32(len(head)))
	binary.BigEndian.PutUint32(frame[5:9], uint32(len(body)))
	copy(frame[9:], head)
	copy(frame[9+len(head):], body)
	frame[len(frame)-1] = 0x29
	return frame
}

func UnpackFrame(frame []byte) (head, body []byte, err error) {
	if len(frame) < 10 || frame[0] != 0x28 || frame[len(frame)-1] != 0x29 {
		return nil, nil, ErrInvalidFrame
	}
	headLength := uint64(binary.BigEndian.Uint32(frame[1:5]))
	bodyLength := uint64(binary.BigEndian.Uint32(frame[5:9]))
	if headLength+bodyLength+10 != uint64(len(frame)) {
		return nil, nil, fmt.Errorf("%w: head=%d body=%d total=%d", ErrInvalidFrame, headLength, bodyLength, len(frame))
	}
	headEnd := 9 + int(headLength)
	bodyEnd := headEnd + int(bodyLength)
	return append([]byte(nil), frame[9:headEnd]...), append([]byte(nil), frame[headEnd:bodyEnd]...), nil
}
