// Package web embeds the built single-page UI (web/dist).
package web

import "embed"

// Dist is the Vite build output. web/dist/.keep keeps the directory present
// so the embed compiles before the UI has been built.
//
//go:embed all:dist
var Dist embed.FS
