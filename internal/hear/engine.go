package hear

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/davidho/media-explorer/internal/execx"
)

var (
	errEngine   = errors.New("the speech program failed")
	errBroken   = errors.New("the speech program does not run")
	errNotSetUp = errors.New("not set up")
	// ErrUnreachable: the other computer is off, or a firewall keeps us out.
	ErrUnreachable  = errors.New("the other computer can't be reached")
	// ErrStarting: Google Colab is getting ready.
	ErrStarting     = errors.New("the graphics card is being got ready")
	errRemote       = errors.New("the other computer did not do the part")
	errOnlyJapanese = errors.New("the model only knows Japanese")
)

const (
	remoteKey     = "remote"
	AsmrKey       = "asmr" // in hear_speed and hear_tasks.model
	ColabKey      = "colab"
	connectWait   = 3 * time.Second
	remoteWait    = 30 * time.Minute // a part on a slow computer
	maxAnswer     = 16 << 20
	heardPath     = "/v1/audio/transcriptions"
	msgBadAddress = "Enter an address such as http://192.168.1.20:8080, without a name or password."
)

// engine is what listens to a part: this server or the second computer.
type engine struct {
	key  string // the model's, or "remote"
	hear func(ctx context.Context, wav, lang string, threads int) ([]Line, string, error)
}

// local is the installed model that can do lang: the chosen one, else any
// other that knows more than Japanese.
func (w *Worker) local(chosen, lang string) (Model, bool) {
	m, ok := w.model(chosen)
	if !ok || !w.installed(m) || !w.installed(vad) {
		return Model{}, false
	}
	if m.Japanese && lang != "ja" {
		for _, o := range w.models() {
			if !o.Japanese && w.installed(o) {
				return o, true
			}
		}
		return Model{}, false
	}
	return m, true
}

func (w *Worker) engine(ctx context.Context, s Settings, lang string) (*engine, error) {
	if lang == Asmr {
		colab := s.Colab && w.Colab != nil
		if s.Asmr == "" && !colab {
			return nil, errNotSetUp
		}
		// The computer at home first; Google's only while that is off.
		if s.Asmr == "" || !reachable(ctx, s.Asmr) {
			if !colab {
				return nil, ErrUnreachable
			}
			if err := w.Colab.Start(); err != nil {
				return nil, err
			}
			return &engine{ColabKey, func(ctx context.Context, wav, _ string, _ int) ([]Line, string, error) {
				lines, err := w.Colab.Hear(ctx, wav)
				if err != nil && ctx.Err() == nil && !errors.Is(err, ErrUnreachable) && !errors.Is(err, ErrStarting) {
					slog.Warn("Google Colab did not do a part", "err", err)
					err = errRemote
				}
				return lines, Asmr, err
			}}, nil
		}
		return &engine{AsmrKey, func(ctx context.Context, wav, lang string, _ int) ([]Line, string, error) {
			lines, found, err := remote(ctx, s.Asmr, wav, lang)
			if err != nil && ctx.Err() == nil {
				slog.Warn("the ASMR computer did not do a part", "err", err)
				if !reachable(ctx, s.Asmr) {
					return nil, "", ErrUnreachable
				}
				return nil, "", errRemote
			}
			return lines, found, err
		}}, nil
	}
	here, haveHere := w.local(s.Model, lang)
	haveHere = haveHere && w.Binary != ""
	var local *engine
	if haveHere {
		local = &engine{here.ID, w.onServer(here)}
	}
	if s.Address != "" {
		if reachable(ctx, s.Address) {
			e := &engine{key: remoteKey}
			e.hear = func(ctx context.Context, wav, lang string, threads int) ([]Line, string, error) {
				lines, found, err := remote(ctx, s.Address, wav, lang)
				if err != nil && ctx.Err() == nil {
					slog.Warn("the other computer did not do a part", "err", err)
					if haveHere {
						e.key = local.key // the speed is this server's
						return local.hear(ctx, wav, lang, threads)
					}
					// Gone meanwhile is waited for; there but failing is counted.
					if !reachable(ctx, s.Address) {
						return nil, "", ErrUnreachable
					}
					return nil, "", errRemote
				}
				return lines, found, err
			}
			return e, nil
		}
		if !haveHere {
			return nil, ErrUnreachable
		}
		return local, nil
	}
	if haveHere {
		return local, nil
	}
	if m, ok := w.model(s.Model); ok && m.Japanese && lang != "ja" && w.installed(m) && w.Binary != "" {
		return nil, errOnlyJapanese
	}
	return nil, errNotSetUp
}

// onServer runs whisper-cli with settings that suit whispered voices.
func (w *Worker) onServer(m Model) func(context.Context, string, string, int) ([]Line, string, error) {
	return func(ctx context.Context, wav, lang string, threads int) ([]Line, string, error) {
		out := strings.TrimSuffix(wav, ".wav")
		run := func(useVAD bool) ([]Line, string, error) {
			args := []string{"-m", w.path(m.File), "-l", lang, "-t", strconv.Itoa(threads), "-f", wav,
				"-ojf", "-of", out, "-sns", "-mc", "64", "-et", "2.8"}
			if useVAD {
				args = append(args, "--vad", "-vm", w.path(vad.File), "-vt", "0.3", "-vp", "200")
			}
			os.Remove(out + ".json")
			cmd := command(ctx, w.Binary, args...)
			var stderr tail
			var heard spokenLog
			cmd.Stderr = io.MultiWriter(&stderr, &heard)
			if err := execx.RunAside(cmd, w.Busy); err != nil {
				if ctx.Err() != nil {
					return nil, "", ctx.Err()
				}
				// Not started, or killed (too little memory, say): not the file's
				// fault. 126 and 127 are nice saying it could not start it.
				kind := errEngine
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.ExitCode() < 0 || exit.ExitCode() == 126 || exit.ExitCode() == 127 {
					kind = errBroken
				}
				return nil, "", fmt.Errorf("%w: %v: %s", kind, err, stderr.b)
			}
			b, err := os.ReadFile(out + ".json")
			if err != nil {
				return nil, "", fmt.Errorf("%w: no answer: %s", errEngine, stderr.b)
			}
			var r struct {
				Result struct {
					Language string `json:"language"`
				} `json:"result"`
				Transcription []struct {
					Offsets struct {
						From int64 `json:"from"`
						To   int64 `json:"to"`
					} `json:"offsets"`
					Text   string    `json:"text"`
					Tokens []rawWord `json:"tokens"`
				} `json:"transcription"`
			}
			if err := json.Unmarshal(b, &r); err != nil {
				return nil, "", fmt.Errorf("%w: %v", errEngine, err)
			}
			lines := []Line{}
			for _, t := range r.Transcription {
				lines = append(lines, retime(Line{t.Offsets.From, t.Offsets.To, t.Text}, wordsOf(t.Tokens), heard.all)...)
			}
			return lines, lower(r.Result.Language), nil
		}
		lines, found, err := run(true)
		// The part has sound: a whisper the voice detector missed is tried whole.
		if err == nil && len(Clean(lines)) == 0 {
			return run(false)
		}
		return lines, found, err
	}
}

// tail keeps the end of what a program says.
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if n := len(t.b) - 500; n > 0 {
		t.b = t.b[n:]
	}
	return len(p), nil
}

// CleanAddress checks the address of a second computer: http or https, with a
// host and no password. "" is none.
func CleanAddress(a string) (string, error) {
	a = strings.TrimRight(strings.TrimSpace(a), "/")
	if a == "" {
		return "", nil
	}
	u, err := url.Parse(a)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(a) > 200 {
		return "", errors.New(msgBadAddress)
	}
	a = strings.TrimSuffix(a, heardPath)
	return a, nil
}

func reachable(ctx context.Context, address string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return false
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	c, err := (&net.Dialer{Timeout: connectWait}).DialContext(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// direct talks to the second computer only: no proxy, and it can't send the
// sound on to another address.
var direct = &http.Client{
	Transport:     &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: connectWait}).DialContext, IdleConnTimeout: 30 * time.Second},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

var langCodes = map[string]string{"japanese": "ja", "english": "en", "chinese": "zh", "korean": "ko"}

func remote(ctx context.Context, address, wavPath, lang string) ([]Line, string, error) {
	sound, err := os.ReadFile(wavPath)
	if err != nil {
		return nil, "", err
	}
	return send(ctx, address, sound, lang)
}

func send(ctx context.Context, address string, sound []byte, lang string) ([]Line, string, error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	f, err := form.CreateFormFile("file", "part.wav")
	if err != nil {
		return nil, "", err
	}
	f.Write(sound)
	form.WriteField("response_format", "verbose_json")
	// Said even for "auto": whisper-server takes English when nothing is said.
	if lang == Asmr {
		form.WriteField("language", "ja")
		form.WriteField("task", "translate")
	} else {
		form.WriteField("language", lang)
	}
	form.Close()
	ctx, cancel := context.WithTimeout(ctx, remoteWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address+heardPath, &body)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	resp, err := direct.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("it answered %d", resp.StatusCode)
	}
	var r struct {
		Language string `json:"language"`
		Segments *[]struct {
			Start float64 `json:"start"`
			End   float64 `json:"end"`
			Text  string  `json:"text"`
		} `json:"segments"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(&r); err != nil || r.Segments == nil {
		return nil, "", errors.New("its answer has no segments")
	}
	lines := []Line{}
	for _, s := range *r.Segments {
		lines = append(lines, Line{int64(s.Start * 1000), int64(s.End * 1000), s.Text})
	}
	found := lower(r.Language)
	if c, ok := langCodes[found]; ok {
		found = c
	}
	// Any other program answers in Japanese, or translates to English.
	if lang == Asmr && found != Asmr {
		return nil, "", errors.New("it has another model")
	}
	return lines, found, nil
}

// Test sends a second of silence to address: it must answer as expected.
func Test(ctx context.Context, address, lang string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute) // a large model may have to be loaded first
	defer cancel()
	if !reachable(ctx, address) {
		return ErrUnreachable
	}
	_, _, err := send(ctx, address, wav(make([]int16, rate)), lang)
	return err
}
