package hear

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Model is a speech model that can be downloaded.
type Model struct {
	ID       string `json:"id"`
	File     string `json:"-"`
	URL      string `json:"-"` // below Base
	SHA256   string `json:"-"`
	Size     int64  `json:"size"` // bytes, about
	Japanese bool   `json:"japaneseOnly"`
}

// DefaultModel is chosen until an admin chooses.
const DefaultModel = "kotoba"

var models = []Model{
	{"kotoba", "ggml-kotoba-whisper-v2.0-q5_0.bin", "kotoba-tech/kotoba-whisper-v2.0-ggml/resolve/main/ggml-kotoba-whisper-v2.0-q5_0.bin", "4a3b92192b5d3578ff854a5876213e2e27af0c2d357492c2d14271e82c303658", 538_000_000, true},
	{"small", "ggml-small.bin", "ggerganov/whisper.cpp/resolve/main/ggml-small.bin", "1be3a9b2063867b937e64e2ec7483364a79917e157fa98c5d94b5c1fffea987b", 488_000_000, false},
	{"turbo", "ggml-large-v3-turbo-q5_0.bin", "ggerganov/whisper.cpp/resolve/main/ggml-large-v3-turbo-q5_0.bin", "394221709cd5ad1f40c46e6031ca61bce88931e6e088c188294c6d5a55ffa7e2", 574_000_000, false},
	{"base", "ggml-base.bin", "ggerganov/whisper.cpp/resolve/main/ggml-base.bin", "60ed5bc3dd14eea856493d334349b405782ddcaf0028d4b5df4088345fba2efe", 148_000_000, false},
}

// vad finds where somebody speaks; every model is used with it.
var vad = Model{"vad", "ggml-silero-v6.2.0.bin", "ggml-org/whisper-vad/resolve/main/ggml-silero-v6.2.0.bin", "2aa269b785eeb53a82983a20501ddf7c1d9c48e33ab63a41391ac6c9f7fb6987", 900_000, false}

const (
	defaultBase = "https://huggingface.co/"
	spare       = 200_000_000 // left free on the disk
)

func (w *Worker) models() []Model {
	if w.Models != nil {
		return w.Models
	}
	return models
}

func (w *Worker) vad() Model { return vad }

func (w *Worker) model(id string) (Model, bool) {
	for _, m := range w.models() {
		if m.ID == id {
			return m, true
		}
	}
	return Model{}, false
}

// installed: a model gets its own name only once it has arrived whole.
func (w *Worker) installed(m Model) bool {
	_, err := os.Stat(w.path(m.File))
	return err == nil
}

// State is a model as the settings show it.
type State struct {
	Model
	Installed bool    `json:"installed"`
	Speed     float64 `json:"speed"`
}

// States are all models that can be chosen.
func (w *Worker) States() []State {
	var out []State
	for _, m := range w.models() {
		out = append(out, State{m, w.installed(m) && w.installed(vad), w.Speed(m.ID)})
	}
	return out
}

// Progress is the download under way, or how the last one ended.
type Progress struct {
	Model   string `json:"model"`
	Active  bool   `json:"active"`
	Done    int64  `json:"done"`
	Total   int64  `json:"total"`
	Problem string `json:"problem,omitempty"`
}

type download struct {
	parent context.Context
	Progress
	cancel context.CancelFunc
	over   chan struct{}
}

// Downloading is how the download goes.
func (w *Worker) Downloading() Progress {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.download.Progress
}

var (
	ErrBusy   = errors.New("a model is being downloaded already")
	ErrNoRoom = errors.New("there is not enough room on the disk for this model")
)

// Download starts fetching a model, and the voice detector if it is missing.
// What arrived before is kept and gone on from.
func (w *Worker) Download(id string) error {
	m, ok := w.model(id)
	if !ok {
		return errors.New("unknown model")
	}
	if err := os.MkdirAll(w.Dir, 0o755); err != nil {
		return err
	}
	if w.Free != nil {
		need := m.Size
		if info, err := os.Stat(w.path(m.File) + ".part"); err == nil {
			need -= info.Size()
		}
		if w.installed(m) {
			need = 0
		}
		if free, err := w.Free(w.Dir); err == nil && free < need+spare {
			return ErrNoRoom
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.download.Active {
		return ErrBusy
	}
	parent := w.download.parent
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	over := make(chan struct{})
	w.download.Progress = Progress{Model: id, Active: true, Total: m.Size}
	w.download.cancel, w.download.over = cancel, over
	go func() {
		defer close(over)
		defer cancel()
		var err error
		for _, f := range []Model{w.vad(), m} {
			if !w.installed(f) {
				if err = w.fetch(ctx, f, f.ID == id); err != nil {
					break
				}
			}
		}
		w.mu.Lock()
		w.download.Active = false
		switch {
		case err == nil:
			w.download.Done = w.download.Total
		case errors.Is(err, context.Canceled):
		default:
			slog.Warn("downloading a speech model", "model", id, "err", err)
			w.download.Problem = "The download did not finish. Try again; it goes on where it stopped."
			if errors.Is(err, errHash) {
				w.download.Problem = "What arrived is not the model. Try again."
			}
		}
		w.mu.Unlock()
		w.Wake()
	}()
	return nil
}

// CancelDownload stops it; what arrived stays for next time.
func (w *Worker) CancelDownload() {
	w.mu.Lock()
	cancel, over := w.download.cancel, w.download.over
	w.mu.Unlock()
	if cancel != nil {
		cancel()
		<-over
	}
}

var errHash = errors.New("wrong checksum")

func (w *Worker) client() *http.Client {
	t := &http.Transport{ResponseHeaderTimeout: 30 * time.Second}
	if w.Proxy != nil {
		if p := w.Proxy(); p != nil {
			t.Proxy = http.ProxyURL(p)
		}
	}
	return &http.Client{Transport: t}
}

// safe leaves out an error's addresses: they may spell out the proxy's password.
func safe(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		if errors.Is(ue, context.Canceled) {
			return context.Canceled
		}
		return errors.New("could not connect")
	}
	return err
}

func (w *Worker) fetch(ctx context.Context, m Model, show bool) error {
	part := w.path(m.File) + ".part"
	for try := 0; ; try++ {
		err := w.get(ctx, m, part, show)
		if err == nil {
			break
		}
		// 416: what is there is already as long as the file, or longer.
		if errors.Is(err, errRange) && try == 0 {
			if sum(part) == m.SHA256 {
				break
			}
			os.Remove(part)
			continue
		}
		return err
	}
	if sum(part) != m.SHA256 {
		os.Remove(part)
		return errHash
	}
	return os.Rename(part, w.path(m.File))
}

var errRange = errors.New("nothing is left to send")

func (w *Worker) get(ctx context.Context, m Model, part string, show bool) error {
	base := w.Base
	if base == "" {
		base = defaultBase
	}
	stall := w.StallWait
	if stall <= 0 {
		stall = time.Minute
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	quiet := time.AfterFunc(stall, func() { cancel(errors.New("nothing arrives")) })
	defer quiet.Stop()
	var have int64
	if info, err := os.Stat(part); err == nil {
		have = info.Size()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(base, "/")+"/"+m.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "media-explorer/1.0")
	if have > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(have, 10)+"-")
	}
	client := w.client()
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return safe(err)
	}
	defer resp.Body.Close()
	flags, total := os.O_CREATE|os.O_WRONLY, m.Size
	switch resp.StatusCode {
	case http.StatusPartialContent:
		var from int64
		if _, err := fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes %d-", &from); err != nil || from != have {
			os.Remove(part)
			return errors.New("the server sent another part than asked for")
		}
		flags |= os.O_APPEND
	case http.StatusOK: // from the start
		flags, have = flags|os.O_TRUNC, 0
	case http.StatusRequestedRangeNotSatisfiable:
		return errRange
	default:
		return fmt.Errorf("the server answered %d", resp.StatusCode)
	}
	if resp.ContentLength > 0 {
		total = have + resp.ContentLength
	}
	f, err := os.OpenFile(part, flags, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	buf := make([]byte, 256<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			quiet.Reset(stall)
			if _, err := f.Write(buf[:n]); err != nil {
				return err
			}
			// Never more than a model is, whatever the server says.
			if have += int64(n); have > m.Size*2+1<<20 {
				return errors.New("far more arrives than the model is")
			}
			if show {
				w.mu.Lock()
				w.download.Done, w.download.Total = have, max(total, have)
				w.mu.Unlock()
			}
		}
		if rerr == io.EOF {
			return f.Close()
		}
		if rerr != nil {
			if cause := context.Cause(ctx); cause != nil {
				return cause
			}
			return safe(rerr)
		}
	}
}

func sum(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}
