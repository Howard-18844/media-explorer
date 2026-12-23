package api

import "net/http"

// adminOnly guards what every account sees the same: covers, series, tags,
// work details and which subtitle files belong to a video. What is a user's
// own (marks, ratings, lists, offsets, settings) stays open to everyone.
func (s *server) adminOnly(h http.HandlerFunc) http.Handler { return s.Auth.RequireAdmin(h) }
