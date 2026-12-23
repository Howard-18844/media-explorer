package fileops

import (
	"path"
	"runtime"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// maxName is the longest name most drives take: 255 bytes on Linux (about 85
// Japanese characters), 255 UTF-16 units on Windows.
const maxName = 255

func nameLen(s string) int {
	if runtime.GOOS == "windows" {
		return len(utf16.Encode([]rune(s)))
	}
	return len(s)
}

// reservedChars can't be in a name on Windows drives (exFAT, NTFS).
const reservedChars = `\/:*?"<>|`

func deviceName(s string) bool {
	base, _, _ := strings.Cut(s, ".")
	switch u := strings.ToUpper(strings.TrimRight(base, " ")); u {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	default:
		return len(u) == 4 && (strings.HasPrefix(u, "COM") || strings.HasPrefix(u, "LPT")) && u[3] >= '1' && u[3] <= '9'
	}
}

// checkName says why name can't be the new name of old (nil: it can). What
// Windows forbids is refused everywhere, since drives move between computers,
// unless the old name has it already.
func checkName(name, old string, isDir bool) error {
	switch {
	case strings.TrimSpace(name) == "":
		return Refusal("Type a name.")
	case name == "." || name == ".." || strings.ContainsAny(name, "/\x00"):
		return Refusal("A name can't contain “/”.")
	case !utf8.ValidString(name):
		return Refusal("That name has characters that can't be read.")
	case strings.HasPrefix(name, "."):
		return Refusal("A name starting with a dot would hide it.")
	case isDir && strings.HasSuffix(strings.ToLower(name), ".trickplay"):
		return Refusal("Folders ending in “.trickplay” are hidden here.")
	case nameLen(name) > maxName:
		return Refusal("That name is too long for a drive (about 250 letters, or 85 Chinese or Japanese characters).")
	case strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") || strings.HasPrefix(name, " "):
		return Refusal("A name can't start with a space, or end with a space or a dot.")
	case deviceName(name):
		return Refusal("Windows keeps that name for itself. Pick another one.")
	}
	for _, r := range name {
		if strings.ContainsRune(reservedChars, r) && !strings.ContainsRune(old, r) {
			return Refusal(`A name can't contain any of \ / : * ? " < > |`)
		}
		if unicode.IsControl(r) {
			return Refusal("A name can't contain line breaks or control characters.")
		}
	}
	return nil
}

// splitName cuts the extension off a file's name; a folder has none.
func splitName(name string, isDir bool) (stem, ext string) {
	if isDir {
		return name, ""
	}
	ext = path.Ext(name)
	if ext == name || len(ext) > 12 || strings.ContainsRune(ext, ' ') {
		return name, ""
	}
	return strings.TrimSuffix(name, ext), ext
}

// numbered is name with a number behind it: "Song (2).mp3".
func numbered(name string, isDir bool, n int) string {
	stem, ext := splitName(name, isDir)
	tail := " (" + strconv.Itoa(n) + ")" + ext
	return shorten(stem, maxName-nameLen(tail)) + tail
}

// shorten cuts s to at most n of what nameLen counts, never inside a
// character.
func shorten(s string, n int) string {
	if nameLen(s) <= n {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && nameLen(string(r)) > n {
		r = r[:len(r)-1]
	}
	return strings.TrimRight(string(r), " .")
}

// wide are the look-alikes DLsite itself puts in names for what drives forbid.
var wide = strings.NewReplacer(`\`, "＼", "/", "／", ":", "：", "*", "＊", "?", "？", `"`, "”", "<", "＜", ">", "＞", "|", "｜")

// clean makes a looked-up text fit to be part of a name.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	return strings.Join(strings.Fields(wide.Replace(s)), " ")
}

func parentOf(rel string) string {
	if i := strings.LastIndexByte(rel, '/'); i >= 0 {
		return rel[:i]
	}
	return ""
}

func joinRel(parent, name string) string {
	if parent == "" {
		return name
	}
	return parent + "/" + name
}

func below(rel, top string) bool { return strings.HasPrefix(rel, top+"/") }

func lower(s string) string { return strings.ToLower(s) }
