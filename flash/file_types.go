package flash

import "strings"

var imageExtensions = extensionSet("jpg", "jpeg", "png", "gif", "bmp", "webp", "heic", "avif", "tiff", "tif", "ico", "dib", "heif")
var audioExtensions = extensionSet("mp3", "wav", "aac", "flac")
var videoExtensions = extensionSet("mp4", "avi", "mkv", "mov", "3gp", "mpeg", "rmvb", "rm", "wmv", "flv", "asf", "webm", "mpg", "vob", "m4v", "f4v")
var archiveExtensions = extensionSet("zip", "rar", "tar", "bz2", "xz", "tgz", "gz", "7z")
var modelExtensions = extensionSet("pt", "pth", "onnx", "model", "mlmodel")

func extensionSet(values ...string) map[string]struct{} {
	result := make(map[string]struct{}, len(values))
	for _, value := range values {
		result[value] = struct{}{}
	}
	return result
}

func fileExtension(name string) string {
	name = strings.ToLower(name)
	dot := strings.LastIndexByte(name, '.')
	if dot < 0 || dot == len(name)-1 {
		return ""
	}
	return name[dot+1:]
}

// FileTypeCodes returns the coarse 0x93cf type code and the commit/0x12a9
// format code used by QQ's file icons.
func FileTypeCodes(fileName string) (typeCode, formatCode uint32) {
	ext := fileExtension(fileName)
	typeCode = 7
	if ext == "zip" {
		typeCode = 6
	} else if _, archive := archiveExtensions[ext]; archive {
		typeCode = 2
	}

	switch {
	case hasExtension(imageExtensions, ext):
		formatCode = 26
	case hasExtension(audioExtensions, ext):
		formatCode = 1
	case hasExtension(videoExtensions, ext):
		formatCode = 2
	case ext == "doc" || ext == "docx":
		formatCode = 3
	case hasExtension(archiveExtensions, ext):
		formatCode = 4
	case ext == "apk":
		formatCode = 5
	case ext == "xls" || ext == "xlsx":
		formatCode = 6
	case ext == "ppt" || ext == "pptx":
		formatCode = 7
	case ext == "html" || ext == "htm":
		formatCode = 8
	case ext == "pdf":
		formatCode = 9
	case ext == "txt":
		formatCode = 10
	case ext == "psd":
		formatCode = 12
	case hasExtension(modelExtensions, ext):
		formatCode = 15
	case ext == "ttf" || ext == "otf":
		formatCode = 16
	case ext == "ipa":
		formatCode = 17
	case ext == "key":
		formatCode = 18
	case ext == "note":
		formatCode = 19
	case ext == "numbers":
		formatCode = 20
	case ext == "pages":
		formatCode = 21
	case ext == "sketch":
		formatCode = 22
	case ext == "dmg":
		formatCode = 23
	case ext == "pkg":
		formatCode = 24
	case ext == "exe":
		formatCode = 27
	default:
		formatCode = 11
	}
	return typeCode, formatCode
}

func hasExtension(set map[string]struct{}, extension string) bool {
	_, present := set[extension]
	return present
}
