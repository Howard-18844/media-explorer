package api

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// argAfter is the value following flag in args, or "".
func argAfter(args []string, flag string) string {
	if i := slices.Index(args, flag); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

func TestTranscodeArgs(t *testing.T) {
	cases := []struct {
		name   string
		t      float64
		o      transcodeOpts
		vcodec string // -c:v
		vf     string // -vf ("" = none)
		has    []string
		hasNot []string
	}{
		{name: "audio file", o: transcodeOpts{AudioOnly: true},
			has: []string{"-vn", "0:a:0"}, hasNot: []string{"-c:v", "-hwaccel", "-init_hw_device", "-force_key_frames"}},
		{name: "vcopy", t: 12.5, o: transcodeOpts{VCopy: true, VAAPI: true, HWDecode: true}, vcodec: "copy",
			has: []string{"-ss", "12.500", "0:v:0", "0:a:0?"}, hasNot: []string{"-hwaccel", "-init_hw_device", "-vf", "-force_key_frames"}},
		{name: "vaapi original", o: transcodeOpts{VAAPI: true, HWDecode: true}, vcodec: "h264_vaapi", vf: "scale_vaapi=format=nv12",
			has: []string{"-hwaccel", "vaapi", vaapiDevice, "-hwaccel_output_format", "CQP", "-qp", "-force_key_frames"}, hasNot: []string{"-b:v", "-ss", "-init_hw_device"}},
		{name: "vaapi 1080", o: transcodeOpts{VAAPI: true, HWDecode: true, Height: 1080}, vcodec: "h264_vaapi",
			vf:  `scale_vaapi=w=-2:h=min(ih\,1080):format=nv12`,
			has: []string{"VBR", "8000000", "16000000"}, hasNot: []string{"CQP"}},
		{name: "vaapi 720 hdr10", o: transcodeOpts{VAAPI: true, HWDecode: true, Height: 720, HDR: true}, vcodec: "h264_vaapi",
			vf:  `tonemap_vaapi=format=nv12:t=bt709:m=bt709:p=bt709,scale_vaapi=w=-2:h=min(ih\,720):format=nv12`,
			has: []string{"4000000"}},
		{name: "vaapi original hdr10", o: transcodeOpts{VAAPI: true, HWDecode: true, HDR: true}, vcodec: "h264_vaapi",
			vf: "tonemap_vaapi=format=nv12:t=bt709:m=bt709:p=bt709"},
		{name: "sw decode, vaapi encode", o: transcodeOpts{VAAPI: true, Height: 720}, vcodec: "h264_vaapi",
			vf:  `format=nv12,hwupload,scale_vaapi=w=-2:h=min(ih\,720):format=nv12`,
			has: []string{"-init_hw_device", "vaapi=va:" + vaapiDevice, "-filter_hw_device", "va"}, hasNot: []string{"-hwaccel"}},
		{name: "sw decode, vaapi encode original", o: transcodeOpts{VAAPI: true}, vcodec: "h264_vaapi",
			vf: "format=nv12,hwupload,scale_vaapi=format=nv12"},
		{name: "sw original", t: 3, o: transcodeOpts{}, vcodec: "libx264", vf: "format=yuv420p",
			has: []string{"veryfast", "-crf", "23", "-ss", "3.000"}, hasNot: []string{"-hwaccel", "-init_hw_device", "-maxrate"}},
		{name: "sw 720", o: transcodeOpts{Height: 720}, vcodec: "libx264", vf: `scale=-2:min(ih\,720),format=yuv420p`,
			has: []string{"-maxrate", "4000000", "8000000"}},
		{name: "sw 1080 hdr", o: transcodeOpts{Height: 1080, HDR: true}, vcodec: "libx264",
			vf: `zscale=t=linear:npl=100,format=gbrpf32le,zscale=p=bt709,tonemap=tonemap=hable:desat=0,zscale=t=bt709:m=bt709:r=tv,scale=-2:min(ih\,1080),format=yuv420p`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := transcodeArgs("/m/x.mkv", c.t, c.o)
			if got := argAfter(a, "-c:v"); got != c.vcodec {
				t.Errorf("-c:v %q, want %q", got, c.vcodec)
			}
			if got := argAfter(a, "-vf"); got != c.vf {
				t.Errorf("-vf %q, want %q", got, c.vf)
			}
			// Always: AAC stereo, fragmented MP4 to stdout, input before output options.
			if argAfter(a, "-c:a") != "aac" || argAfter(a, "-ac") != "2" || a[len(a)-1] != "pipe:1" || argAfter(a, "-i") != "/m/x.mkv" {
				t.Errorf("common args wrong: %v", a)
			}
			in := slices.Index(a, "-i")
			for _, f := range []string{"-hwaccel", "-init_hw_device", "-filter_hw_device", "-ss"} {
				if h := slices.Index(a, f); h > in {
					t.Errorf("%s must come before -i: %v", f, a)
				}
			}
			for _, h := range c.has {
				if !slices.Contains(a, h) {
					t.Errorf("missing %q in %v", h, a)
				}
			}
			for _, h := range c.hasNot {
				if slices.Contains(a, h) {
					t.Errorf("unexpected %q in %v", h, a)
				}
			}
		})
	}
}

func TestTranscodeAttempts(t *testing.T) {
	// Each attempt as "<decode>|<-c:v>|<-vf>"; decode is hw (GPU decode), up (software decode + upload) or sw.
	sum := func(at [][]string) []string {
		var out []string
		for _, a := range at {
			dec := "sw"
			if slices.Contains(a, "-hwaccel") {
				dec = "hw"
			} else if slices.Contains(a, "-init_hw_device") {
				dec = "up"
			}
			out = append(out, dec+"|"+argAfter(a, "-c:v")+"|"+argAfter(a, "-vf"))
		}
		return out
	}
	const (
		swTone = `sw|libx264|zscale=t=linear:npl=100,format=gbrpf32le,zscale=p=bt709,tonemap=tonemap=hable:desat=0,zscale=t=bt709:m=bt709:r=tv,scale=-2:min(ih\,720),format=yuv420p`
		sw     = `sw|libx264|scale=-2:min(ih\,720),format=yuv420p`
		up     = `up|h264_vaapi|format=nv12,hwupload,scale_vaapi=w=-2:h=min(ih\,720):format=nv12`
	)
	o := transcodeOpts{Height: 720}
	cases := []struct {
		name             string
		vaapi            bool
		vcodec, transfer string
		want             []string
	}{
		{"hevc hdr10 on gpu", true, "hevc", transferPQ, []string{
			`hw|h264_vaapi|tonemap_vaapi=format=nv12:t=bt709:m=bt709:p=bt709,scale_vaapi=w=-2:h=min(ih\,720):format=nv12`, swTone, sw}},
		{"hlg skips vaapi", true, "hevc", transferHLG, []string{swTone, sw}},
		{"mpeg2 sdr", true, "mpeg2video", "", []string{`hw|h264_vaapi|scale_vaapi=w=-2:h=min(ih\,720):format=nv12`, sw}},
		{"vc1: software decode, gpu encode", true, "vc1", "bt709", []string{up, sw}},
		{"msmpeg4v3", true, "msmpeg4v3", "", []string{up, sw}},
		{"not probed yet", true, "", "", []string{up, sw}},
		{"hdr10 the gpu can't decode", true, "vc1", transferPQ, []string{swTone, sw}},
		{"no vaapi", false, "h264", "", []string{sw}},
	}
	for _, c := range cases {
		if got := sum(transcodeAttempts("x", 0, o, c.vaapi, c.vcodec, c.transfer)); !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
	if got := sum(transcodeAttempts("x", 0, transcodeOpts{VCopy: true}, true, "h264", transferPQ)); !slices.Equal(got, []string{"sw|copy|"}) {
		t.Fatalf("vcopy: %v", got)
	}
}

func TestTransferCache(t *testing.T) {
	var c transferCache
	if _, ok := c.get(1, 1); ok {
		t.Fatal("empty cache hit")
	}
	c.put(1, 1, transferPQ)
	if v, ok := c.get(1, 1); !ok || v != transferPQ {
		t.Fatalf("got %q %v", v, ok)
	}
	if _, ok := c.get(1, 2); ok {
		t.Fatal("a new file version must miss")
	}
	for i := range int64(transferCacheMax + 5) {
		c.put(100+i, 1, "")
	}
	if len(c.m) > transferCacheMax {
		t.Fatalf("cache grew to %d", len(c.m))
	}
}

func TestTransfer_ProbesOncePerVersion(t *testing.T) {
	e := newEnv(t)
	s := newServer(e.deps)
	calls := 0
	ok := fakeRemux("ok")
	s.probeCmd = func(ctx context.Context, args ...string) *exec.Cmd { calls++; return ok(ctx, args...) }
	for range 3 {
		if v := s.transfer(context.Background(), 7, 100, "/x"); v == "" {
			t.Fatal("empty transfer from fake probe")
		}
	}
	s.transfer(context.Background(), 7, 101, "/x") // the file changed
	if calls != 2 {
		t.Fatalf("probe ran %d times, want 2", calls)
	}
	s.probeCmd = fakeRemux("fail")
	if v := s.transfer(context.Background(), 8, 1, "/x"); v != "" {
		t.Fatalf("failed probe: %q", v)
	}
	if _, cached := s.transfers.get(8, 1); cached {
		t.Fatal("a failed probe must not be cached")
	}
}

func TestTranscode_FallsBackFromVAAPI(t *testing.T) {
	e := newEnv(t)
	v := e.diskFile("movie.mkv", "video")
	e.deps.TranscodeLimit = 1
	e.deps.VAAPI = true
	s, c := remuxServer(e, fakeRemux("failvaapi"))
	s.probeCmd = fakeRemux("fail") // ffprobe fails: treated as SDR

	resp := c.do("GET", fmt.Sprintf("/api/transcode/%d?t=5&q=720", v), "")
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "video/mp4" ||
		!strings.Contains(string(body), "libx264") || strings.Contains(string(body), "h264_vaapi") {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	// Everything failing → 422.
	s.remuxCmd = fakeRemux("fail")
	if code, body := c.body("GET", fmt.Sprintf("/api/transcode/%d", v), ""); code != 422 || !strings.Contains(body, "could not be converted") {
		t.Fatalf("all fail: %d %s", code, body)
	}
}

func TestTranscode_Validation(t *testing.T) {
	e := newEnv(t)
	v := e.diskFile("movie.mkv", "video")
	a := e.diskFile("song.wma", "audio")
	img := e.diskFile("pic.jpg", "image")
	e.deps.TranscodeLimit = 1
	s, c := remuxServer(e, fakeRemux("ok"))
	for _, q := range []string{"t=-1", "t=x", "q=480", "q=720&vcopy=1"} {
		if code, _ := c.body("GET", fmt.Sprintf("/api/transcode/%d?%s", v, q), ""); code != 400 {
			t.Errorf("%s: %d", q, code)
		}
	}
	if code, _ := c.body("GET", fmt.Sprintf("/api/transcode/%d", img), ""); code != 400 {
		t.Errorf("image: %d", code)
	}
	// An audio file streams as audio/mp4 with no video options.
	resp := c.do("GET", fmt.Sprintf("/api/transcode/%d?vcopy=1", a), "")
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "audio/mp4" || !strings.Contains(string(body), "-vn") {
		t.Fatalf("audio %d %s", resp.StatusCode, body)
	}
	// The video slot is taken: 429 after the wait.
	defer func(old time.Duration) { slotWait = old }(slotWait)
	slotWait = 50 * time.Millisecond
	s.transcodeSem <- struct{}{}
	if code, _ := c.body("GET", fmt.Sprintf("/api/transcode/%d", v), ""); code != 429 {
		t.Fatalf("busy %d", code)
	}
	<-s.transcodeSem
}

// With a real ffmpeg (software path here), an MPEG-2/MP2 clip and an AC-3
// clip both come back as fragmented MP4.
func TestTranscode_RealFFmpeg(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not on PATH")
	}
	e := newEnv(t)
	mk := func(name string, codec ...string) int64 {
		args := append([]string{"-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=duration=3:size=320x240:rate=24",
			"-f", "lavfi", "-i", "sine=duration=3", "-shortest"}, codec...)
		if out, err := exec.Command("ffmpeg", append(args, filepath.Join(e.media, name))...).CombinedOutput(); err != nil {
			t.Skipf("cannot make %s: %v %s", name, err, out)
		}
		return e.add(name, "video", 1, 1, false, "")
	}
	mpeg2 := mk("m2.mkv", "-c:v", "mpeg2video", "-c:a", "mp2")
	ac3 := mk("ac3.mkv", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "ac3")
	e.deps.TranscodeLimit = 1
	_, c := remuxServer(e, nil)
	for _, u := range []string{
		fmt.Sprintf("/api/transcode/%d?vcopy=0&t=1", mpeg2),
		fmt.Sprintf("/api/transcode/%d?vcopy=0&q=720", mpeg2),
		fmt.Sprintf("/api/transcode/%d?vcopy=1&t=1", ac3),
	} {
		resp := c.do("GET", u, "")
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || len(body) < 8 || string(body[4:8]) != "ftyp" {
			t.Fatalf("%s: %d, %d bytes, head %q", u, resp.StatusCode, len(body), body[:min(len(body), 64)])
		}
	}
}
