package flash

import (
	"bytes"
	"image/png"
	"testing"
)

func TestFileTypeCodes(t *testing.T) {
	for _, test := range []struct {
		name       string
		typeCode   uint32
		formatCode uint32
	}{
		{"shot.PNG", 7, 26}, {"clip.mp4", 7, 2}, {"archive.zip", 6, 4}, {"archive.rar", 2, 4},
		{"voice.flac", 7, 1}, {"document.docx", 7, 3}, {"book.pdf", 7, 9}, {"unknown.bin", 7, 11},
		{"model.onnx", 7, 15}, {"program.exe", 7, 27},
	} {
		typeCode, formatCode := FileTypeCodes(test.name)
		if typeCode != test.typeCode || formatCode != test.formatCode {
			t.Errorf("%q = (%d,%d), want (%d,%d)", test.name, typeCode, formatCode, test.typeCode, test.formatCode)
		}
	}
}

func TestSolidPNGIsValidRGBImage(t *testing.T) {
	data, err := solidPNG(526, 360, 1, 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	image, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if image.Bounds().Dx() != 526 || image.Bounds().Dy() != 360 {
		t.Fatalf("bounds = %v", image.Bounds())
	}
	red, green, blue, _ := image.At(100, 100).RGBA()
	if red != 0x0101 || green != 0x0202 || blue != 0x0303 {
		t.Fatalf("pixel = (%x,%x,%x)", red, green, blue)
	}
}
