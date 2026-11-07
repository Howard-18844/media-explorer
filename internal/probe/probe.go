// Package probe reads media metadata via ffprobe (and exiftool for RAW).
package probe

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/davidho/media-explorer/internal/execx"
)

// Result is the probed metadata. Broken is "" when the file is OK.
type Result struct {
	Width, Height          int
	DurationMs             int64
	VideoCodec, AudioCodec string
	HasEmbeddedArt         bool
	Broken                 string
	// Canceled is set when ctx ended mid-probe; the result must not be persisted.
	Canceled bool
}

var rawExts = map[string]bool{".cr2": true, ".nef": true, ".arw": true, ".dng": true}

type ffprobeOut struct {
	Streams []struct {
		CodecType   string `json:"codec_type"`
		CodecName   string `json:"codec_name"`
		Width       int    `json:"width"`
		Height      int    `json:"height"`
		Disposition struct {
			AttachedPic int `json:"attached_pic"`
		} `json:"disposition"`
	} `json:"streams"`
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
}

// Probe never returns an error; failures are reported in Result.Broken.
func Probe(ctx context.Context, r execx.Runner, absPath string) Result {
	if rawExts[strings.ToLower(filepath.Ext(absPath))] {
		return probeRAW(ctx, r, absPath)
	}
	out, err := r.Run(ctx, "ffprobe", "-v", "error", "-print_format", "json", "-show_format", "-show_streams", absPath)
	if err != nil {
		if canceled(ctx, err) {
			return Result{Canceled: true}
		}
		return Result{Broken: brokenReason(err)}
	}
	var p ffprobeOut
	if err := json.Unmarshal(out, &p); err != nil {
		return Result{Broken: "probe failed: invalid ffprobe output"}
	}
	if len(p.Streams) == 0 {
		return Result{Broken: "no media streams"}
	}
	var res Result
	for _, s := range p.Streams {
		switch {
		case s.CodecType == "video" && s.Disposition.AttachedPic == 1:
			res.HasEmbeddedArt = true
		case s.CodecType == "video":
			if res.VideoCodec == "" {
				res.VideoCodec, res.Width, res.Height = s.CodecName, s.Width, s.Height
			}
		case s.CodecType == "audio":
			if res.AudioCodec == "" {
				res.AudioCodec = s.CodecName
			}
		}
	}
	if d, err := strconv.ParseFloat(p.Format.Duration, 64); err == nil && d > 0 {
		res.DurationMs = int64(math.Round(d * 1000))
	}
	return res
}

func probeRAW(ctx context.Context, r execx.Runner, absPath string) Result {
	out, err := r.Run(ctx, "exiftool", "-j", "-ImageWidth", "-ImageHeight", absPath)
	if err != nil {
		if canceled(ctx, err) {
			return Result{Canceled: true}
		}
		return Result{Broken: brokenReason(err)}
	}
	var arr []struct{ ImageWidth, ImageHeight int }
	if err := json.Unmarshal(out, &arr); err != nil || len(arr) == 0 {
		return Result{Broken: "probe failed: invalid exiftool output"}
	}
	return Result{Width: arr[0].ImageWidth, Height: arr[0].ImageHeight}
}

func brokenReason(err error) string {
	var stderr string
	var ee *execx.ExitError
	if errors.As(err, &ee) {
		stderr = ee.Stderr
	} else {
		stderr = err.Error()
	}
	switch {
	case strings.Contains(stderr, "moov atom not found"):
		return "corrupt or incomplete file (moov atom not found)"
	case strings.Contains(stderr, "Invalid data found when processing input"):
		return "unreadable or unsupported format"
	}
	first, _, _ := strings.Cut(strings.TrimSpace(stderr), "\n")
	first = strings.TrimSpace(first)
	if len(first) > 200 {
		first = first[:200]
	}
	return "probe failed: " + first
}

func canceled(ctx context.Context, err error) bool {
	return ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
