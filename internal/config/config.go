// Package config loads media-explorer settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

type Root struct {
	Name, Path string
	Removable  bool
	// Shown is where the folder lies for the people who use the server, when
	// that is not Path: in a container it is mounted somewhere else.
	Shown string
}

type Config struct {
	Port         int
	DataDir      string
	Roots        []Root
	ThumbWorkers int
	// BackgroundWorkers caps how many of the ThumbWorkers may run
	// background (whole-library) jobs at once.
	BackgroundWorkers int
	// IdleWait is how long nobody must have used the app before background
	// work goes on (0: it never waits). The page says it is in use every 20
	// seconds at most, so it can't be much shorter than that.
	IdleWait time.Duration
	// TranscodeLimit is how many video transcodes may run at once (0 = off).
	TranscodeLimit int
	RescanInterval time.Duration
	ShowHidden     bool
	VolumeCheck    string // "mount" | "exists"
	// Metadata turns looking up details of ASMR and JAV works on.
	Metadata bool
	// MetadataProxy is always used for DLsite, and for r18.dev when it refuses
	// direct requests (nil: none).
	MetadataProxy *url.URL
	// MetaTube is where a MetaTube server for JAV details runs ("": nowhere),
	// MetaTubeToken what it asks for, if anything.
	MetaTube, MetaTubeToken string
	// ASMRFolders and JAVFolders are words (lower case) in the names of the
	// folders that hold such works.
	ASMRFolders, JAVFolders []string
	// LogDays is how long the log of actions is kept (0: there is none).
	LogDays int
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
	if c.IdleWait, err = time.ParseDuration(get("ME_IDLE_WAIT", "1m")); err != nil || (c.IdleWait != 0 && c.IdleWait < 30*time.Second) {
		return Config{}, fmt.Errorf("ME_IDLE_WAIT: must be at least 30s, such as 1m, or 0")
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
	// Only for showing, so what makes no sense is left out rather than an error.
	for _, entry := range strings.Split(get("ME_SHOWN_PATHS", ""), ",") {
		name, p, _ := strings.Cut(entry, "=")
		name, p = strings.TrimSpace(name), strings.TrimSpace(p)
		if !strings.HasPrefix(p, "/") && !(len(p) > 2 && p[1] == ':') {
			continue // relative to a folder this program does not know
		}
		for i := range c.Roots {
			if c.Roots[i].Name == name {
				c.Roots[i].Shown = p
			}
		}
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
	if c.Metadata, err = strconv.ParseBool(get("ME_METADATA", "true")); err != nil {
		return Config{}, fmt.Errorf("ME_METADATA: %w", err)
	}
	if c.MetaTube = get("ME_METATUBE_URL", ""); c.MetaTube != "" {
		if u, err := url.Parse(c.MetaTube); err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
			return Config{}, errors.New("ME_METATUBE_URL: must look like http://metatube:8080")
		}
	}
	c.MetaTubeToken = get("ME_METATUBE_TOKEN", "")
	if c.MetadataProxy, err = parseProxy(get("ME_METADATA_PROXY", ""), get("ME_METADATA_PROXY_USER", ""), getenv("ME_METADATA_PROXY_PASSWORD")); err != nil {
		return Config{}, err
	}
	if c.LogDays, err = strconv.Atoi(get("ME_LOG_DAYS", "90")); err != nil || c.LogDays < 0 {
		return Config{}, fmt.Errorf("ME_LOG_DAYS: must be 0 or a number of days")
	}
	c.ASMRFolders = words(get("ME_ASMR_FOLDERS", "asmr"))
	c.JAVFolders = words(get("ME_JAV_FOLDERS", "jav"))
	return c, nil
}

// parseProxy reads "host:port" (or a URL with scheme http, https or socks5).
// The name and password are separate so that they need no escaping.
func parseProxy(addr, user, password string) (*url.URL, error) {
	if addr == "" {
		return nil, nil
	}
	if !strings.Contains(addr, "://") {
		addr = "http://" + addr
	}
	u, err := url.Parse(addr)
	// The error is not passed on: it would repeat a password put in the address.
	if err != nil || u.Host == "" || u.Port() == "" || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5") {
		return nil, fmt.Errorf("ME_METADATA_PROXY: must look like host:port")
	}
	if user != "" {
		u.User = url.UserPassword(user, password)
	}
	return u, nil
}

func words(s string) []string {
	var out []string
	for _, w := range strings.Split(strings.ToLower(s), ",") {
		if w = strings.TrimSpace(w); w != "" {
			out = append(out, w)
		}
	}
	return out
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
