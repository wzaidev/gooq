package snowluma

import "encoding/binary"

// ImageFormat uses QQ's NTV2 picture format numbers.
type ImageFormat struct {
	Format uint32
	Width  uint32
	Height uint32
}

// DetectImageFormat reads dimensions without decoding the complete image. An
// unknown or truncated image retains SnowLuma's JPEG/0x0 fallback.
func DetectImageFormat(data []byte) ImageFormat {
	if len(data) >= 24 && string(data[:4]) == "\x89PNG" {
		return ImageFormat{Format: 1001, Width: binary.BigEndian.Uint32(data[16:20]), Height: binary.BigEndian.Uint32(data[20:24])}
	}
	if len(data) >= 10 && string(data[:4]) == "GIF8" && (data[4] == '7' || data[4] == '9') && data[5] == 'a' {
		return ImageFormat{Format: 2000, Width: uint32(binary.LittleEndian.Uint16(data[6:8])), Height: uint32(binary.LittleEndian.Uint16(data[8:10]))}
	}
	if len(data) >= 26 && string(data[:2]) == "BM" {
		return ImageFormat{Format: 1005, Width: binary.LittleEndian.Uint32(data[18:22]), Height: binary.LittleEndian.Uint32(data[22:26])}
	}
	if len(data) >= 30 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		switch string(data[12:16]) {
		case "VP8 ":
			return ImageFormat{Format: 1002, Width: uint32(binary.LittleEndian.Uint16(data[26:28])), Height: uint32(binary.LittleEndian.Uint16(data[28:30]))}
		case "VP8L":
			bits := binary.LittleEndian.Uint32(data[21:25])
			return ImageFormat{Format: 1002, Width: bits&0x3fff + 1, Height: (bits>>14)&0x3fff + 1}
		case "VP8X":
			return ImageFormat{Format: 1002, Width: le24(data[24:27]) + 1, Height: le24(data[27:30]) + 1}
		}
	}
	if len(data) >= 4 && data[0] == 0xff && data[1] == 0xd8 {
		for offset := 2; offset+9 <= len(data); {
			if data[offset] != 0xff {
				offset++
				continue
			}
			marker := data[offset+1]
			if marker == 0xd8 || marker == 0xd9 {
				offset += 2
				continue
			}
			if offset+4 > len(data) {
				break
			}
			segmentLength := int(binary.BigEndian.Uint16(data[offset+2 : offset+4]))
			if segmentLength < 2 || offset+2+segmentLength > len(data) {
				break
			}
			isSOF := marker >= 0xc0 && marker <= 0xcf && marker != 0xc4 && marker != 0xc8 && marker != 0xcc
			if isSOF && segmentLength >= 7 {
				return ImageFormat{
					Format: 1000, Height: uint32(binary.BigEndian.Uint16(data[offset+5 : offset+7])),
					Width: uint32(binary.BigEndian.Uint16(data[offset+7 : offset+9])),
				}
			}
			offset += 2 + segmentLength
		}
	}
	return ImageFormat{Format: 1000}
}

func le24(data []byte) uint32 {
	return uint32(data[0]) | uint32(data[1])<<8 | uint32(data[2])<<16
}
