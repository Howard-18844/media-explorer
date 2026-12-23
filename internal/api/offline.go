package api

// The downloads API: what the phone app needs to play a work without the
// server.
//
//	GET /api/offline/manifest?path=<folder of a work, any folder, or one audio or video file>
//
//	{
//	  "title":   "name to show",
//	  "code":    "RJ01234567",          // "" when it is not a known work
//	  "version": "a1b2c3…",             // changes when a file or subtitle does: fetch again
//	  "cover":   "/api/thumb/…&v=512",  // or "/api/cover/…"; "" when there is none; 202: not made yet, ask again
//	  "files": [{                       // in play order
//	    "path": "Library/work/01.mp3", "name": "01.mp3",
//	    "size": 123, "mtime": 1700000000000,   // bytes, Unix ms
//	    "durationMs": 60000,                   // 0 when not measured yet
//	    "kind": "audio",                       // or "video"
//	    "url": "/api/file/42",                 // the original file
//	    "subs": [{"label": "…", "lang": "ja", "url": "…", "offsetMs": 0}]  // WebVTT
//	  }]
//	}
//
// All URLs are relative to the server, need the session cookie the app signed
// in with and take Range requests, so an interrupted download goes on where it
// stopped. offsetMs is how much later than written a subtitle is to be shown.
// 409 {"error":"offline","volume":…} when the drive is away; 413 for a folder
// too large to keep as one.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/davidho/media-explorer/internal/auth"
	"github.com/davidho/media-explorer/internal/covers"
	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
)

type offlineSub struct {
	Label    string `json:"label"`
	Lang     string `json:"lang"`
	URL      string `json:"url"`
	OffsetMs int64  `json:"offsetMs,omitempty"`
}

type offlineFile struct {
	Path       string       `json:"path"`
	Name       string       `json:"name"`
	Size       int64        `json:"size"`
	MTime      int64        `json:"mtime"`
	DurationMs int64        `json:"durationMs"`
	Kind       string       `json:"kind"`
	URL        string       `json:"url"`
	Subs       []offlineSub `json:"subs"`
}

type offlineManifest struct {
	Title   string        `json:"title"`
	Code    string        `json:"code"`
	Version string        `json:"version"`
	Cover   string        `json:"cover"`
	Files   []offlineFile `json:"files"`
}

func (s *server) manifest(w http.ResponseWriter, r *http.Request) {
	_, row, code, msg := s.resolveEntry(r.URL.Query().Get("path"))
	if code != 0 {
		writeErr(w, code, msg)
		return
	}
	if !row.IsDir && !isPlayable(row) {
		writeErr(w, http.StatusBadRequest, "not an audio or video file")
		return
	}
	if vol, off := s.offlineVolume(row.Root, row.Rel); off {
		writeOffline(w, vol)
		return
	}
	rows := []index.FileRow{row}
	if row.IsDir {
		var err error
		if rows, err = s.playOrder(r.Context(), row); err != nil {
			internalErr(w, "listing for download", err)
			return
		}
		if len(rows) > treeMax {
			writeErr(w, http.StatusRequestEntityTooLarge, "Too many files to keep as one. Choose a smaller folder.")
			return
		}
	}
	uid := userID(r)
	selves, err := buildEntries(s.Deps, uid, []index.FileRow{row}, sortSpec{Key: "name"})
	if err != nil {
		internalErr(w, "listing for download", err)
		return
	}
	self := selves[0]
	out := offlineManifest{Title: self.Name, Files: []offlineFile{}}
	if self.Label != "" {
		out.Title = self.Label
	}
	work, _, err := s.workNear(row.Root, row.Rel)
	if err != nil {
		internalErr(w, "listing for download", err)
		return
	}
	if work != nil {
		out.Code = work.Code
		if row.IsDir && work.Title != "" {
			out.Title = work.Title
		}
	}

	user, _ := auth.UserFrom(r.Context())
	sum := sha256.New()
	for _, f := range rows {
		tracks, err := s.tracksOf(r.Context(), f, user)
		if err != nil {
			internalErr(w, "listing subtitles", err)
			return
		}
		item := offlineFile{Path: join(f.Root, f.Rel), Name: f.Name, Size: f.Size, MTime: f.MTime,
			DurationMs: f.DurationMs, Kind: string(f.Kind), URL: "/api/file/" + strconv.FormatInt(f.ID, 10), Subs: []offlineSub{}}
		fmt.Fprintf(sum, "%s\x00%d\x00%d\n", item.Path, f.Size, f.MTime)
		for _, t := range tracks {
			item.Subs = append(item.Subs, offlineSub{Label: t.Label, Lang: t.Lang, URL: t.URL, OffsetMs: t.Offset})
			fmt.Fprintf(sum, "%s\x00%s\x00%d\n", t.ID, t.URL, t.Offset)
			// A subtitle edited in place keeps its address.
			if id, err := strconv.ParseInt(strings.TrimPrefix(t.ID, "f"), 10, 64); err == nil && strings.HasPrefix(t.ID, "f") {
				if file, err := s.Store.Get(id); err == nil {
					fmt.Fprintf(sum, "%d\x00%d\n", file.Size, file.MTime)
				}
			}
		}
		out.Files = append(out.Files, item)
	}
	out.Version = hex.EncodeToString(sum.Sum(nil))[:16]

	// The picture the work's page shows.
	page := folderResponse{Entry: self}
	if self.Item != nil {
		page.Poster = self.Item.Tile
	}
	if page.Poster == "" {
		page.Poster = self.Cover
	}
	if page.Poster == "" && len(rows) > 0 {
		first, err := buildEntries(s.Deps, uid, rows[:1], sortSpec{Key: "name"})
		if err != nil {
			internalErr(w, "listing for download", err)
			return
		}
		page.Poster = first[0].Thumb
	}
	if row.IsDir {
		if err := s.pageArt(uid, row, &page); err != nil {
			internalErr(w, "listing for download", err)
			return
		}
	}
	switch {
	case strings.HasPrefix(page.Poster, "/api/thumb/"), strings.HasPrefix(page.Poster, "/api/art/"):
		out.Cover = page.Poster + "&v=512" // thumbnails are made in sizes
	default:
		out.Cover = page.Poster // a chosen or fetched picture is one file
	}
	writeJSON(w, http.StatusOK, out)
}

// playOrder is everything to play in and below a folder, as its page lists it.
// Folders called Delete are left out.
func (s *server) playOrder(ctx context.Context, dir index.FileRow) ([]index.FileRow, error) {
	rows, err := s.Store.Select(ctx, `f.root=? AND f.rel > ? AND f.rel < ? AND f.is_dir=0 AND f.kind IN (?,?)`, "",
		[]any{dir.Root, dir.Rel + "/", dir.Rel + "0", string(media.KindAudio), string(media.KindVideo)}, treeMax+1, nil)
	if err != nil {
		return nil, err
	}
	if rows, err = covers.NotArt(s.Store.DB, rows); err != nil {
		return nil, err
	}
	var out []index.FileRow
	parts := map[int64][]string{}
next:
	for _, f := range rows {
		p := strings.Split(f.Rel[len(dir.Rel)+1:], "/")
		if media.IsCover(f.Name) {
			continue
		}
		for i, name := range p {
			if strings.HasPrefix(name, ".") || i < len(p)-1 && strings.EqualFold(name, "Delete") {
				continue next
			}
		}
		parts[f.ID] = p
		out = append(out, f)
	}
	sort.SliceStable(out, func(i, j int) bool { return treeLess(parts[out[i].ID], parts[out[j].ID], false, false) })
	return out, nil
}
