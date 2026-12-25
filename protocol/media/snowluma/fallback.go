package snowluma

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"sync"
)

const (
	FallbackCoverWidth  = 720
	FallbackCoverHeight = 1280
)

var (
	fallbackCoverOnce  sync.Once
	fallbackCoverBytes []byte
)

// FallbackCover returns a real 720x1280 PNG for fingerprint sends and failed or
// unavailable cover probing. It is generated with the standard library, so the
// fallback never depends on FFmpeg, a native addon, or a fictitious 1x1 image.
func FallbackCover() []byte {
	fallbackCoverOnce.Do(func() {
		picture := image.NewNRGBA(image.Rect(0, 0, FallbackCoverWidth, FallbackCoverHeight))
		// Opaque neutral black matches the portrait fallback's purpose while
		// keeping its encoded representation small and fully standards-compliant.
		for i := 0; i < len(picture.Pix); i += 4 {
			picture.Pix[i+3] = color.NRGBA{A: 0xff}.A
		}
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, picture); err != nil {
			panic(err) // bytes.Buffer and a valid in-memory NRGBA cannot fail here
		}
		fallbackCoverBytes = encoded.Bytes()
	})
	return append([]byte(nil), fallbackCoverBytes...)
}
