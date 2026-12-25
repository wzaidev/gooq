package flash

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"hash/crc32"
)

func (c *Client) generateThumbnailPNG() ([]byte, error) {
	color, err := c.randomBytes(3)
	if err != nil {
		return nil, fmt.Errorf("flash: generate thumbnail color: %w", err)
	}
	return solidPNG(526, 360, color[0], color[1], color[2])
}

func solidPNG(width, height int, red, green, blue byte) ([]byte, error) {
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("flash: invalid PNG dimensions %dx%d", width, height)
	}
	rowLength := 1 + width*3
	raw := make([]byte, rowLength*height)
	for y := 0; y < height; y++ {
		offset := y * rowLength
		raw[offset] = 0 // PNG filter: none.
		for x := 0; x < width; x++ {
			pixel := offset + 1 + x*3
			raw[pixel], raw[pixel+1], raw[pixel+2] = red, green, blue
		}
	}
	var compressed bytes.Buffer
	writer := zlib.NewWriter(&compressed)
	if _, err := writer.Write(raw); err != nil {
		return nil, fmt.Errorf("flash: compress thumbnail: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("flash: finish thumbnail compression: %w", err)
	}
	result := append([]byte(nil), 0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n')
	header := make([]byte, 13)
	binary.BigEndian.PutUint32(header[0:4], uint32(width))
	binary.BigEndian.PutUint32(header[4:8], uint32(height))
	header[8], header[9] = 8, 2 // 8-bit RGB.
	result = appendPNGChunk(result, "IHDR", header)
	result = appendPNGChunk(result, "IDAT", compressed.Bytes())
	result = appendPNGChunk(result, "IEND", nil)
	return result, nil
}

func appendPNGChunk(destination []byte, kind string, data []byte) []byte {
	length := make([]byte, 4)
	binary.BigEndian.PutUint32(length, uint32(len(data)))
	destination = append(destination, length...)
	start := len(destination)
	destination = append(destination, kind...)
	destination = append(destination, data...)
	checksum := crc32.ChecksumIEEE(destination[start:])
	binary.BigEndian.PutUint32(length, checksum)
	return append(destination, length...)
}
