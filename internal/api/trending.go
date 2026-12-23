package api

import (
	"net/http"
	"slices"

	"github.com/davidho/media-explorer/internal/metadata"
	"github.com/davidho/media-explorer/internal/recommend"
	"github.com/davidho/media-explorer/internal/works"
)

// ---- DLsite's ranking against what is owned ----

// trendingPicks is the ranked works that are owned and still open, the week's
// first, filled up from the month's and then the year's.
func (s *server) trendingPicks(ranked []recommend.Pick) ([]recommend.Pick, error) {
	byCode := map[string]recommend.Pick{}
	for _, p := range ranked {
		if p.Work.Code != "" {
			byCode[p.Work.Code] = p
		}
	}
	rows, err := s.Store.DB.Query(`SELECT code FROM ranking WHERE period<>'day'
		ORDER BY CASE period WHEN 'week' THEN 0 WHEN 'month' THEN 1 ELSE 2 END, pos`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []recommend.Pick
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		if p, ok := byCode[code]; ok {
			delete(byCode, code)
			p.Why = recommend.Why{Kind: "rank"}
			out = append(out, p)
		}
	}
	return out, rows.Err()
}

type rankPlace struct {
	Pos    int    `json:"pos"`
	Code   string `json:"code"`
	Title  string `json:"title"`
	Circle string `json:"circle,omitempty"`
	Owned  bool   `json:"owned"`
	Entry  *Entry `json:"entry,omitempty"`
}

// getTrending is a whole ranking list, owned works with their entries.
func (s *server) getTrending(w http.ResponseWriter, r *http.Request) {
	period := r.URL.Query().Get("period")
	if !slices.Contains(metadata.Periods, period) {
		writeErr(w, http.StatusBadRequest, "no such period")
		return
	}
	fail := func() { writeErr(w, http.StatusInternalServerError, "internal error") }
	rows, err := s.Store.DB.Query(`SELECT k.pos, k.code, k.title, k.circle, COALESCE(w.root,''), COALESCE(w.rel,'')
		FROM ranking k LEFT JOIN works w ON w.code=k.code AND w.state='ok'
			AND EXISTS(SELECT 1 FROM files f WHERE f.root=w.root AND f.rel=w.rel)
		WHERE k.period=? ORDER BY k.pos, w.root, w.rel`, period)
	if err != nil {
		fail()
		return
	}
	defer rows.Close()
	out := []rankPlace{}
	var at []works.Key // of each place in out; zero when not owned
	for rows.Next() {
		var p rankPlace
		var k works.Key
		if err := rows.Scan(&p.Pos, &p.Code, &p.Title, &p.Circle, &k.Root, &k.Rel); err != nil {
			fail()
			return
		}
		if n := len(out); n > 0 && out[n-1].Code == p.Code {
			// Another copy: one that is online is the better one to offer.
			if _, off := s.offlineVolume(at[n-1].Root, at[n-1].Rel); off {
				at[n-1] = k
			}
			continue
		}
		p.Owned = k.Root != ""
		out, at = append(out, p), append(at, k)
	}
	if rows.Err() != nil {
		fail()
		return
	}
	var owned []works.Key
	for _, k := range at {
		if k.Root != "" {
			owned = append(owned, k)
		}
	}
	entries, err := s.entriesOf(userID(r), owned)
	if err != nil {
		fail()
		return
	}
	for i, k := range at {
		if e, ok := entries[k]; ok {
			out[i].Entry = &e
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"works": out})
}
