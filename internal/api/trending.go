package api

import "github.com/davidho/media-explorer/internal/recommend"

// trendingPicks is the ranked works that are owned.
func (s *server) trendingPicks([]recommend.Pick) ([]recommend.Pick, error) { return nil, nil }
