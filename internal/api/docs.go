package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/japanese"

	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
)

// ---- reading text and PDF files in the app ----

const (
	textMax  = 2 << 20 // what of a text file is shown
	docsShow = 200     // files a folder page lists
)

var textExts = map[string]bool{".txt": true, ".md": true, ".log": true, ".lrc": true, ".srt": true,
	".vtt": true, ".ass": true, ".ssa": true, ".nfo": true, ".json": true, ".csv": true}

func isDocName(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	return textExts[ext] || ext == ".pdf"
}

func (s *server) registerDocs(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/text", s.text)
}

type textResponse struct {
	Text      string `json:"text"`
	Charset   string `json:"charset"`
	Guessed   bool   `json:"guessed"`
	Truncated bool   `json:"truncated"`
}

// text answers with a text file as UTF-8, in JSON: whatever it holds is shown
// as text and never read as a page.
func (s *server) text(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	_, row, code, msg := s.resolveEntry(q.Get("path"))
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	if row.IsDir || !textExts[strings.ToLower(path.Ext(row.Name))] {
		writeErr(w, http.StatusBadRequest, "not a text file")
		return
	}
	charset := q.Get("charset")
	switch charset {
	case "", "utf-8", "utf-16", "shift_jis", "euc-jp", "gbk", "big5":
	default:
		writeErr(w, http.StatusBadRequest, "unknown charset")
		return
	}
	if vol, off := s.offlineVolume(row.Root, row.Rel); off {
		writeOffline(w, vol)
		return
	}
	f, _, code, msg := s.openRow(row)
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, textMax+1))
	if err != nil {
		internalErr(w, "reading a text file", err)
		return
	}
	out := textResponse{Charset: charset, Guessed: charset == "", Truncated: len(b) > textMax}
	if out.Truncated {
		b = cutText(b[:textMax], charset)
	}
	var text []byte
	switch charset {
	case "":
		text, out.Charset = guessText(b)
	case "utf-16":
		bom := len(b) >= 2 && (b[0] == 0xFF && b[1] == 0xFE || b[0] == 0xFE && b[1] == 0xFF)
		if bom {
			text = utf16ToUTF8(b[2:], b[0] == 0xFE)
		} else {
			text = utf16ToUTF8(b, false)
		}
	case "euc-jp":
		text, err = japanese.EUCJP.NewDecoder().Bytes(b)
		if err != nil {
			text = b
		}
	default:
		text = decodeSub(b, charset)
	}
	out.Text = string(bytes.ToValidUTF8(text, []byte("�")))
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox")
	h.Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

// cutText ends a shortened file at a line, so no character is cut in half.
func cutText(b []byte, charset string) []byte {
	if charset == "utf-16" || len(b) >= 2 && (b[0] == 0xFF && b[1] == 0xFE || b[0] == 0xFE && b[1] == 0xFF) {
		return b[:len(b)&^1]
	}
	// UTF-8 is cut after its last whole character, wherever the lines end.
	for n := 0; n < utf8.UTFMax && n < len(b); n++ {
		if utf8.Valid(b[:len(b)-n]) {
			return b[:len(b)-n]
		}
	}
	if i := bytes.LastIndexByte(b, '\n'); i > len(b)/2 {
		return b[:i+1]
	}
	return b
}

// guessText reads b as what it looks like and names it. EUC-JP is told apart
// here only, so subtitles are guessed as before: it shares its kana with GBK,
// and Japanese text is full of them where Chinese has next to none.
func guessText(b []byte) ([]byte, string) {
	if len(b) >= 2 && (b[0] == 0xFF && b[1] == 0xFE || b[0] == 0xFE && b[1] == 0xFF) {
		return toUTF8(b), "utf-16"
	}
	if utf8.Valid(b) {
		return toUTF8(b), "utf-8"
	}
	if out, err := japanese.EUCJP.NewDecoder().Bytes(b); err == nil && !bytes.ContainsRune(out, utf8.RuneError) {
		kana, other := 0, 0
		for _, r := range string(out) {
			switch {
			case r >= 0x3041 && r <= 0x30FF:
				kana++
			case r >= 0x80:
				other++
			}
		}
		if kana > 0 && kana*4 >= other {
			return out, "euc-jp"
		}
	}
	text := toUTF8(b)
	for _, c := range charsetCands {
		if out, err := c.enc.NewDecoder().Bytes(b); err == nil && bytes.Equal(out, text) {
			return text, c.name
		}
	}
	return text, "cp1252"
}

// docsIn lists the text and PDF files of a folder page: of a work also those
// in its subfolders.
func (s *server) docsIn(uid int64, row index.FileRow, deep bool) ([]Entry, error) {
	cond, args := `f.root=? AND f.parent_rel=?`, []any{row.Root, row.Rel}
	if deep {
		cond, args = `f.root=? AND f.rel > ? AND f.rel < ?`, []any{row.Root, row.Rel + "/", row.Rel + "0"}
	}
	rows, err := s.Store.Select(context.Background(), cond+` AND f.is_dir=0 AND f.kind IN (?,?)`, "",
		append(args, string(media.KindOther), string(media.KindSubtitle)), treeMax, nil)
	if err != nil {
		return nil, err
	}
	var docs []index.FileRow
	for _, f := range rows {
		if isDocName(f.Name) && !strings.Contains("/"+f.Rel[len(row.Rel):], "/.") {
			docs = append(docs, f)
		}
	}
	if len(docs) == 0 {
		return nil, nil
	}
	sort.Slice(docs, func(i, j int) bool { return media.NaturalLess(docs[i].Rel, docs[j].Rel) })
	docs = docs[:min(len(docs), docsShow)]
	return buildEntries(s.Deps, uid, docs, sortSpec{Key: "name"})
}
