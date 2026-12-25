package api

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/media"
	"github.com/davidho/media-explorer/internal/pieces"
)

// vaapiDevice is the render node ffmpeg uses for VAAPI.
const vaapiDevice = "/dev/dri/renderD128"

// Transfer functions of HDR video, as ffprobe names them.
const (
	transferPQ  = "smpte2084"    // HDR10: tonemap_vaapi handles it
	transferHLG = "arib-std-b67" // HLG: tonemap_vaapi can't, so software tone-mapping
)

// transcodeOpts describe one ffmpeg run of /api/transcode.
type transcodeOpts struct {
	AudioOnly bool // an audio file: no video stream at all
	VCopy     bool // copy the video, convert only the audio
	Height    int  // 0 = keep the source size
	HDR       bool // tone-map to SDR
	VAAPI     bool // hardware scale and encode (h264_vaapi)
	HWDecode  bool // with VAAPI: decode on the GPU too; otherwise decode in software and upload
	// Pieces: the stream is cut into pieces that must fit those of other runs,
	// so it keeps the file's own time. See package pieces.
	Pieces bool
	ACopy  bool // copy the sound too (pieces of a remux)
	HEVC   bool // the copied picture is HEVC
	ADTS   bool // the sound is AAC as in broadcasts, which MP4 holds differently
	Audio  int  // the audio track: the n-th of the file
}

// bitrates cap the video at the lower qualities (bits per second).
var bitrates = map[int]int{1080: 8_000_000, 720: 4_000_000}

// hwDecodable: codecs the N95's GPU decodes. Others (vc1, mpeg4, msmpeg4*,
// wmv*) are decoded in software and only encoded on the GPU. (10-bit H.264
// can't be told from the codec name; if the GPU refuses it, the software
// attempt takes over.)
func hwDecodable(vcodec string) bool {
	switch vcodec {
	case "h264", "hevc", "vp9", "av1", "mpeg2video":
		return true
	}
	return false
}

// transcodeArgs are ffmpeg's arguments to stream abs from second t as
// fragmented MP4 on stdout: H.264 video (or the copied original) and AAC
// stereo audio.
func transcodeArgs(abs string, t float64, o transcodeOpts) []string {
	full := !o.AudioOnly && !o.VCopy
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
	if full && o.VAAPI {
		if o.HWDecode {
			args = append(args, "-hwaccel", "vaapi", "-hwaccel_device", vaapiDevice, "-hwaccel_output_format", "vaapi")
		} else {
			args = append(args, "-init_hw_device", "vaapi=va:"+vaapiDevice, "-filter_hw_device", "va")
		}
	}
	if o.Pieces {
		if !full {
			args = append(args, "-noaccurate_seek") // or the sound starts later than the copied picture
		}
		args = append(args, "-copyts", "-start_at_zero")
	}
	if t > 0 {
		args = append(args, "-ss", strconv.FormatFloat(t, 'f', 3, 64))
	}
	args = append(args, "-i", abs)
	track := "0:a:" + strconv.Itoa(o.Audio)
	if o.AudioOnly {
		args = append(args, "-map", track, "-vn")
	} else if o.ACopy {
		args = append(args, "-map", "0:v:0?", "-map", track+"?")
	} else {
		args = append(args, "-map", "0:v:0", "-map", track+"?")
	}
	switch {
	case o.AudioOnly:
	case o.VCopy:
		args = append(args, "-c:v", "copy")
	case o.VAAPI:
		args = append(args, "-vf", vaapiFilter(o), "-c:v", "h264_vaapi")
		if b := bitrates[o.Height]; b > 0 {
			args = append(args, "-rc_mode", "VBR", "-b:v", strconv.Itoa(b), "-maxrate", strconv.Itoa(b), "-bufsize", strconv.Itoa(2*b))
		} else {
			args = append(args, "-rc_mode", "CQP", "-qp", "23")
		}
	default:
		args = append(args, "-vf", swFilter(o), "-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-profile:v", "high")
		if b := bitrates[o.Height]; b > 0 {
			args = append(args, "-maxrate", strconv.Itoa(b), "-bufsize", strconv.Itoa(2*b))
		}
	}
	if full && o.Pieces {
		args = append(args, "-force_key_frames", pieces.Keyframes(int64(math.Round(t*1000))))
	} else if full {
		// A keyframe every 2 s, so a later seek starts quickly.
		args = append(args, "-force_key_frames", "expr:gte(t,n_forced*2)")
	}
	if o.ACopy {
		args = append(args, "-c:a", "copy")
		if o.ADTS {
			args = append(args, "-bsf:a", "aac_adtstoasc")
		}
	} else {
		args = append(args, "-c:a", "aac", "-ac", "2", "-b:a", "192k")
	}
	args = append(args, "-sn", "-dn")
	if o.Pieces {
		if o.VCopy && !o.AudioOnly && o.HEVC {
			args = append(args, "-tag:v", "hvc1") // the only name Safari takes
		}
		return append(args, pieces.Output()...)
	}
	return append(args,
		"-movflags", fragMovflags, "-frag_duration", fragDuration, "-f", "mp4", "pipe:1")
}

// vaapiFilter: frames on the GPU (decoded there, or uploaded as nv12 after a
// software decode), HDR10 tone-mapped, scaled (never up), and always 8-bit
// nv12 (10-bit sources included) for h264_vaapi.
func vaapiFilter(o transcodeOpts) string {
	var f []string
	if !o.HWDecode {
		f = append(f, "format=nv12", "hwupload")
	}
	if o.HDR {
		f = append(f, "tonemap_vaapi=format=nv12:t=bt709:m=bt709:p=bt709")
	}
	switch {
	case o.Height > 0:
		f = append(f, `scale_vaapi=w=-2:h=min(ih\,`+strconv.Itoa(o.Height)+`):format=nv12`)
	case !o.HDR:
		f = append(f, "scale_vaapi=format=nv12")
	}
	return strings.Join(f, ",")
}

// swFilter is the software path: zscale tone-mapping for HDR, scaling that
// never upscales, 8-bit 4:2:0 out.
func swFilter(o transcodeOpts) string {
	var f []string
	if o.HDR {
		f = append(f, "zscale=t=linear:npl=100", "format=gbrpf32le", "zscale=p=bt709",
			"tonemap=tonemap=hable:desat=0", "zscale=t=bt709:m=bt709:r=tv")
	}
	if o.Height > 0 {
		f = append(f, `scale=-2:min(ih\,`+strconv.Itoa(o.Height)+`)`)
	}
	return strings.Join(append(f, "format=yuv420p"), ",")
}

// transcodeAttempts are the ffmpeg runs to try in order:
//   - VAAPI encode when available: with GPU decode for codecs it decodes,
//     else software decode + upload. Skipped for HLG (tonemap_vaapi can't
//     map it) and for HDR10 that the GPU can't decode.
//   - libx264, tone-mapping HDR with zscale.
//   - for HDR, libx264 without tone-mapping, in case this ffmpeg lacks zscale.
func transcodeAttempts(abs string, t float64, o transcodeOpts, vaapi bool, vcodec, transfer string) [][]string {
	if o.AudioOnly || o.VCopy {
		return [][]string{transcodeArgs(abs, t, o)}
	}
	hdr := transfer == transferPQ || transfer == transferHLG
	hwDec := hwDecodable(vcodec)
	var out [][]string
	if vaapi && transfer != transferHLG && (!hdr || hwDec) {
		hw := o
		hw.VAAPI, hw.HWDecode, hw.HDR = true, hwDec, hdr
		out = append(out, transcodeArgs(abs, t, hw))
	}
	sw := o
	sw.VAAPI, sw.HWDecode, sw.HDR = false, false, hdr
	out = append(out, transcodeArgs(abs, t, sw))
	if hdr {
		sw.HDR = false
		out = append(out, transcodeArgs(abs, t, sw))
	}
	return out
}

// transferCache remembers each file version's transfer function, so seeks
// don't probe again. Bounded: cleared when full.
type transferCache struct {
	mu sync.Mutex
	m  map[[2]int64]string
}

const transferCacheMax = 512

func (c *transferCache) get(id, mtime int64) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[[2]int64{id, mtime}]
	return v, ok
}

func (c *transferCache) put(id, mtime int64, v string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil || len(c.m) >= transferCacheMax {
		c.m = make(map[[2]int64]string)
	}
	c.m[[2]int64{id, mtime}] = v
}

// transfer is the first video stream's transfer function (e.g. smpte2084),
// "" when unknown. A quick ffprobe of the header, cached per file version.
// A failed probe isn't cached, so the next request tries again.
func (s *server) transfer(ctx context.Context, id, mtime int64, abs string) string {
	if v, ok := s.transfers.get(id, mtime); ok {
		return v
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := s.probeCmd(ctx, "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=color_transfer", "-of", "csv=p=0", abs).Output()
	if err != nil {
		return ""
	}
	v := strings.TrimSpace(string(out))
	s.transfers.put(id, mtime, v)
	return v
}

// transcode answers GET /api/transcode/{id}?t=&q=&vcopy=0|1.
func (s *server) transcode(w http.ResponseWriter, r *http.Request) {
	row, ok := s.rowByID(w, r)
	if !ok {
		return
	}
	if !isPlayable(row) {
		writeErr(w, http.StatusBadRequest, "not an audio or video file")
		return
	}
	q := r.URL.Query()
	var t float64
	if v := q.Get("t"); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f < 0 || f != f || f > 1e7 {
			writeErr(w, http.StatusBadRequest, "invalid t")
			return
		}
		t = f
	}
	o := transcodeOpts{AudioOnly: row.Kind == media.KindAudio, VCopy: q.Get("vcopy") == "1"}
	switch v := q.Get("q"); v {
	case "", "original":
	case "1080", "720":
		o.Height, _ = strconv.Atoi(v)
	default:
		writeErr(w, http.StatusBadRequest, "invalid q")
		return
	}
	if o.Height > 0 && (o.AudioOnly || o.VCopy) {
		writeErr(w, http.StatusBadRequest, "q needs vcopy=0")
		return
	}
	full := !o.AudioOnly && !o.VCopy
	if full && s.transcodeSem == nil {
		writeErr(w, http.StatusConflict, "transcoding is turned off on this server")
		return
	}
	if vol, off := s.offlineVolume(row.Root, row.Rel); off {
		writeOffline(w, vol)
		return
	}
	abs, err := s.absPath(row)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if o.Audio, _, ok = s.wantedAudio(w, r, row, abs); !ok {
		return
	}
	sem := s.remuxSem
	if full {
		sem = s.transcodeSem
	}
	if !acquire(r.Context(), sem) {
		writeErr(w, http.StatusTooManyRequests, "another video is being converted; try again when it finishes")
		return
	}
	defer func() { <-sem }()
	var vcodec, transfer string
	if full {
		vcodec, _, _ = s.codecs(row.ID)
		transfer = s.transfer(r.Context(), row.ID, row.MTime, abs)
	}
	s.streamFFmpeg(w, r, row, transcodeAttempts(abs, t, o, s.VAAPI, vcodec, transfer), "this file could not be converted for the browser")
}
