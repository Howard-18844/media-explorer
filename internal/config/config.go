// Package config loads media-explorer settings from environment variables.
package config

import (
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"
)

type Root struct {
	Name, Path string
	Removable  bool
}

type Config struct {
	Port         int
	DataDir      string
	Roots        []Root
	ThumbWorkers int
	// BackgroundWorkers caps how many of the ThumbWorkers may run
	// background (whole-library) jobs at once.
	BackgroundWorkers int
	// TranscodeLimit is how many video transcodes may run at once (0 = off).
	TranscodeLimit int
	RescanInterval time.Duration
	ShowHidden     bool
	VolumeCheck    string // "mount" | "exists"
}

func Load(getenv func(string) string) (Config, error) {
	get := func(k, def string) string {
		if v := strings.TrimSpace(getenv(k)); v != "" {
			return v
		}
		return def
	}
	var c Config
	var err error

	if c.Port, err = strconv.Atoi(get("ME_PORT", "8750")); err != nil {
		return Config{}, fmt.Errorf("ME_PORT: %w", err)
	}
	if c.Port < 1 || c.Port > 65535 {
		return Config{}, fmt.Errorf("ME_PORT: %d out of range", c.Port)
	}
	if c.Port == 8096 || c.Port == 8920 {
		return Config{}, fmt.Errorf("ME_PORT: port %d is reserved by Jellyfin/Emby", c.Port)
	}
	c.DataDir = get("ME_DATA_DIR", "/data")
	if c.ThumbWorkers, err = strconv.Atoi(get("ME_THUMB_WORKERS", "2")); err != nil || c.ThumbWorkers < 1 {
		return Config{}, fmt.Errorf("ME_THUMB_WORKERS: must be a positive integer")
	}
	if c.BackgroundWorkers, err = strconv.Atoi(get("ME_BACKGROUND_WORKERS", "1")); err != nil || c.BackgroundWorkers < 1 {
		return Config{}, fmt.Errorf("ME_BACKGROUND_WORKERS: must be a positive integer")
	}
	if c.TranscodeLimit, err = strconv.Atoi(get("ME_TRANSCODE_LIMIT", "1")); err != nil || c.TranscodeLimit < 0 {
		return Config{}, fmt.Errorf("ME_TRANSCODE_LIMIT: must be 0 or a positive integer")
	}
	// The watcher catches changes as they happen; the full rescan is only a
	// safety net, and walking several large drives is not free.
	if c.RescanInterval, err = time.ParseDuration(get("ME_RESCAN_INTERVAL", "6h")); err != nil {
		return Config{}, fmt.Errorf("ME_RESCAN_INTERVAL: %w", err)
	}
	if c.ShowHidden, err = strconv.ParseBool(get("ME_SHOW_HIDDEN", "false")); err != nil {
		return Config{}, fmt.Errorf("ME_SHOW_HIDDEN: %w", err)
	}
	if c.Roots, err = parseRoots(get("ME_MEDIA_ROOTS", "/media")); err != nil {
		return Config{}, err
	}
	for _, n := range strings.Split(get("ME_REMOVABLE_ROOTS", ""), ",") {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		found := false
		for i := range c.Roots {
			if c.Roots[i].Name == n {
				c.Roots[i].Removable = true
				found = true
			}
		}
		if !found {
			return Config{}, fmt.Errorf("ME_REMOVABLE_ROOTS: unknown root %q", n)
		}
	}
	c.VolumeCheck = get("ME_VOLUME_CHECK", "mount")
	if c.VolumeCheck != "mount" && c.VolumeCheck != "exists" {
		return Config{}, fmt.Errorf("ME_VOLUME_CHECK: must be \"mount\" or \"exists\", got %q", c.VolumeCheck)
	}
	return c, nil
}

func parseRoots(s string) ([]Root, error) {
	var roots []Root
	seen := map[string]bool{}
	for _, entry := range strings.Split(s, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		var r Root
		if name, p, ok := strings.Cut(entry, "="); ok {
			r = Root{Name: strings.TrimSpace(name), Path: strings.TrimSpace(p)}
		} else {
			r.Path = entry
			r.Name = path.Base(strings.TrimRight(entry, "/"))
		}
		if r.Name == "" || r.Name == "." || r.Name == "/" || r.Path == "" {
			return nil, fmt.Errorf("ME_MEDIA_ROOTS: invalid entry %q", entry)
		}
		if seen[r.Name] {
			return nil, fmt.Errorf("ME_MEDIA_ROOTS: duplicate root name %q", r.Name)
		}
		seen[r.Name] = true
		roots = append(roots, r)
	}
	if len(roots) == 0 {
		return nil, fmt.Errorf("ME_MEDIA_ROOTS: no roots configured")
	}
	return roots, nil
}
