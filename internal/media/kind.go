// Package media holds pure rules for classifying files and detecting item folders.
package media

import "strings"

// Kind is the coarse class of a directory entry.
type Kind string

const (
	KindDir      Kind = "dir"
	KindImage    Kind = "image"
	KindVideo    Kind = "video"
	KindAudio    Kind = "audio"
	KindSubtitle Kind = "subtitle"
	KindOther    Kind = "other"
)

func set(exts ...string) map[string]bool {
	m := make(map[string]bool, len(exts))
	for _, e := range exts {
		m[e] = true
	}
	return m
}

var (
	imageExts    = set("jpg", "jpeg", "png", "webp", "gif", "bmp", "heic", "heif", "avif", "cr2", "nef", "arw", "dng")
	videoExts    = set("mp4", "mkv", "ts", "mov", "avi", "webm", "m4v")
	audioExts    = set("mp3", "wav", "m4a", "flac")
	subtitleExts = set("srt", "vtt", "ass", "ssa", "sub", "idx", "smi", "sami", "ttml", "dfxp", "lrc", "sup")
	browserImg   = set("jpg", "jpeg", "png", "webp", "gif", "bmp", "avif")
)

// splitExt returns the lowercased base name and extension (no dot).
func splitExt(name string) (base, ext string) {
	name = strings.ToLower(name)
	i := strings.LastIndexByte(name, '.')
	if i < 0 {
		return name, ""
	}
	return name[:i], name[i+1:]
}

// KindOf classifies a file name by its lowercased extension.
func KindOf(name string) Kind {
	_, ext := splitExt(name)
	switch {
	case imageExts[ext]:
		return KindImage
	case videoExts[ext]:
		return KindVideo
	case audioExts[ext]:
		return KindAudio
	case subtitleExts[ext]:
		return KindSubtitle
	}
	return KindOther
}

// BrowserImage reports whether a browser can display the image natively.
func BrowserImage(name string) bool {
	_, ext := splitExt(name)
	return browserImg[ext]
}

// IsCover reports whether a file is its folder's cover art by name: "cover"
// and an extension, nothing more ("Cover.Girl.mkv" is a film).
func IsCover(name string) bool {
	base, _ := splitExt(name)
	return base == "cover"
}
