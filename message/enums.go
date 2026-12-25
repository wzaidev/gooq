// Package message implements Acidify's public message models and pure
// protobuf element codecs. Network and media side effects are supplied through
// explicit interfaces on BuildOptions.
package message

import "strings"

// MessageScene identifies the conversation in which a message is sent or
// received.
type MessageScene uint8

const (
	MessageSceneFriend MessageScene = iota
	MessageSceneGroup
	MessageSceneTemp
)

func (s MessageScene) String() string {
	switch s {
	case MessageSceneFriend:
		return "FRIEND"
	case MessageSceneGroup:
		return "GROUP"
	case MessageSceneTemp:
		return "TEMP"
	default:
		return "UNKNOWN"
	}
}

// ImageFormat is QQ's numeric picture format. Its values are enum ordinals;
// use Underlying for the value placed on the wire.
type ImageFormat uint8

const (
	ImageFormatPNG ImageFormat = iota
	ImageFormatGIF
	ImageFormatJPEG
	ImageFormatBMP
	ImageFormatWEBP
	ImageFormatTIFF
)

var imageFormatInfo = [...]struct {
	ext        string
	underlying int32
}{
	{ext: "png", underlying: 1001},
	{ext: "gif", underlying: 2000},
	{ext: "jpg", underlying: 1000},
	{ext: "bmp", underlying: 1005},
	{ext: "webp", underlying: 1002},
	{ext: "tiff", underlying: 1006},
}

// Valid reports whether f is one of Acidify's image formats.
func (f ImageFormat) Valid() bool { return int(f) < len(imageFormatInfo) }

// Extension returns Acidify's lower-case filename extension without a dot.
func (f ImageFormat) Extension() string {
	if !f.Valid() {
		return ""
	}
	return imageFormatInfo[f].ext
}

// Underlying returns QQ's numeric picFormat value.
func (f ImageFormat) Underlying() int32 {
	if !f.Valid() {
		return 0
	}
	return imageFormatInfo[f].underlying
}

func (f ImageFormat) String() string {
	switch f {
	case ImageFormatPNG:
		return "PNG"
	case ImageFormatGIF:
		return "GIF"
	case ImageFormatJPEG:
		return "JPEG"
	case ImageFormatBMP:
		return "BMP"
	case ImageFormatWEBP:
		return "WEBP"
	case ImageFormatTIFF:
		return "TIFF"
	default:
		return "UNKNOWN"
	}
}

// ImageFormatFromExtension performs Acidify's case-insensitive extension
// lookup. The extension must not include a leading dot.
func ImageFormatFromExtension(ext string) (ImageFormat, bool) {
	for i, info := range imageFormatInfo {
		if strings.EqualFold(ext, info.ext) {
			return ImageFormat(i), true
		}
	}
	return 0, false
}

// ImageFormatFromUnderlying looks up QQ's numeric picFormat value.
func ImageFormatFromUnderlying(value int32) (ImageFormat, bool) {
	for i, info := range imageFormatInfo {
		if value == info.underlying {
			return ImageFormat(i), true
		}
	}
	return 0, false
}

// ImageSubType controls whether an image is displayed as a normal image or a
// sticker (usually labelled 动画表情).
type ImageSubType int32

const (
	ImageSubTypeNormal  ImageSubType = 0
	ImageSubTypeSticker ImageSubType = 1
)

// Underlying returns the protobuf pic.bizType value.
func (s ImageSubType) Underlying() int32 { return int32(s) }
