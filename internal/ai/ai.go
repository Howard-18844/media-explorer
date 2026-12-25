// Package ai asks outside services about pictures and names: NVIDIA and
// Gemini read what a cover says, Google Cloud Vision finds pages that show
// the same picture, and NVIDIA translates names. Each request is counted by
// package services before it is sent, and Google's services are only asked
// through the proxy.
package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/davidho/media-explorer/internal/metadata"
	"github.com/davidho/media-explorer/internal/services"
)

// ErrBlocked: the service would not answer about this picture (its safety
// rules), or did not understand it. Asking again would give the same.
var ErrBlocked = metadata.ErrBlocked

const (
	maxSide   = 768 // pictures are made at most this big before they are sent
	maxAnswer = 1 << 20
	timeout   = 90 * time.Second
)

// Base URLs; tests replace them.
var (
	NVIDIABase = "https://integrate.api.nvidia.com/v1"
	GeminiBase = "https://generativelanguage.googleapis.com/v1beta"
	VisionBase = "https://vision.googleapis.com/v1"
)

// ErrBadTranslation: the translation came back in a form that can't be used.
var ErrBadTranslation = fmt.Errorf("%w: the translation came back in an unexpected form", ErrBlocked)

// Clients holds what every service needs.
type Clients struct {
	S *services.Store

	mu    sync.Mutex
	conns map[string]*http.Client // by proxy address ("" for none), so connections are reused
}

// client is a direct one for NVIDIA; Google's go through the proxy or not at all.
func (c *Clients) client(service string) (*http.Client, error) {
	var p *url.URL
	if service != services.NVIDIA {
		if p = c.S.Proxy(); p == nil {
			return nil, services.ErrNoProxy
		}
	}
	k := ""
	if p != nil {
		k = p.String()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conns == nil {
		c.conns = map[string]*http.Client{}
	}
	h := c.conns[k]
	if h == nil {
		if len(c.conns) > 8 { // proxies changed many times: start over
			clear(c.conns)
		}
		h = metadata.HTTPClient(p, timeout)
		c.conns[k] = h
	}
	return h, nil
}

// post sends body to u as JSON, counted against service, and reads the
// answer into out. Too many requests rests the service.
func (c *Clients) post(ctx context.Context, service, u string, header http.Header, body, out any) error {
	h, err := c.client(service)
	if err != nil {
		return err
	}
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	if err := c.S.Spend(service); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header = header
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "media-explorer/1.0")
	resp, err := h.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // without the address, which may hold the proxy's password
		}
		c.S.Note(service, "could not be reached: "+err.Error())
		return fmt.Errorf("%s could not be reached", service)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return fmt.Errorf("%s: answer cut off", service)
	}
	// A text to translate can be refused for what is in it; Google also
	// answers 400 for a bad key or an account that is not ready.
	text := ctx.Value(textKey{}) != nil
	bad := resp.StatusCode == http.StatusBadRequest && keyRe.Match(raw)
	switch {
	case resp.StatusCode == http.StatusOK:
	case resp.StatusCode == http.StatusPaymentRequired,
		resp.StatusCode == http.StatusTooManyRequests && quotaRe.Match(raw):
		c.S.Rest(service, "the service says its allowance is used up")
		return services.ErrLimit
	case resp.StatusCode == http.StatusTooManyRequests:
		// Most often too many in a minute: a short rest.
		wait := 2 * time.Minute
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 && s < 3600 {
			wait = time.Duration(s) * time.Second
		}
		c.S.RestFor(service, wait, "too many requests at once; going on shortly")
		return services.ErrLimit
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden, text && bad:
		why := "the key was not accepted"
		if strings.Contains(string(raw), "FREE_TIER") || strings.Contains(string(raw), "BILLING") || strings.Contains(string(raw), "billing") {
			why = "the service wants something set up in its account (billing or verification)"
		}
		c.S.Rest(service, why)
		return errors.New(service + ": " + why)
	case text && (resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusRequestEntityTooLarge ||
		resp.StatusCode == http.StatusUnprocessableEntity):
		return services.ErrRefused // the translator sends less; the service does not rest
	case resp.StatusCode == http.StatusBadRequest, resp.StatusCode == http.StatusNotFound, resp.StatusCode == http.StatusUnprocessableEntity:
		// Most likely a model it does not have: nothing more is sent until
		// the settings change (or a day has passed), so no allowance goes on it.
		c.S.RestFor(service, 24*time.Hour, fmt.Sprintf("refused the request (status %d): check the model name in Settings", resp.StatusCode))
		return fmt.Errorf("%s refused the request", service)
	default:
		c.S.Note(service, fmt.Sprintf("answered with status %d", resp.StatusCode))
		return fmt.Errorf("%s answered with status %d", service, resp.StatusCode)
	}
	c.S.Note(service, "")
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%s: unexpected answer", service)
	}
	return nil
}

// small makes a picture at most maxSide wide and high, as a JPEG.
func small(pic []byte) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(pic))
	if err != nil {
		return nil, ErrBlocked
	}
	if cfg.Width*cfg.Height > 40_000_000 {
		return nil, ErrBlocked
	}
	img, _, err := image.Decode(bytes.NewReader(pic))
	if err != nil {
		return nil, ErrBlocked
	}
	r := img.Bounds()
	w, h := r.Dx(), r.Dy()
	scale := 1.0
	if s := float64(maxSide) / float64(max(w, h)); s < 1 {
		scale = s
	}
	nw, nh := max(1, int(float64(w)*scale)), max(1, int(float64(h)*scale))
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	// Each new dot is the average of the dots it covers (a few at most are read).
	for y := 0; y < nh; y++ {
		y0, y1 := r.Min.Y+y*h/nh, r.Min.Y+(y+1)*h/nh
		for x := 0; x < nw; x++ {
			x0, x1 := r.Min.X+x*w/nw, r.Min.X+(x+1)*w/nw
			var sr, sg, sb, n uint32
			for py := y0; py < max(y1, y0+1); py += max(1, (y1-y0)/3) {
				for px := x0; px < max(x1, x0+1); px += max(1, (x1-x0)/3) {
					cr, cg, cb, _ := img.At(px, py).RGBA()
					sr, sg, sb, n = sr+cr>>8, sg+cg>>8, sb+cb>>8, n+1
				}
			}
			i := dst.PixOffset(x, y)
			dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2], dst.Pix[i+3] = uint8(sr/n), uint8(sg/n), uint8(sb/n), 255
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

const readPrompt = `This is the cover picture of a Japanese digital work sold on DLsite (often a voice/ASMR work).
Read the work's title as printed on the picture, the circle (maker) name if it is shown, and any product code like RJ01234567.
Answer with JSON only, no other text: {"title":"","circle":"","code":""}.
Write the text exactly as printed, in its own language; do not translate. Use "" for anything not on the picture.`

var objRe = regexp.MustCompile(`(?s)\{.*\}`)

// textKey marks a request made by Text.
type textKey struct{}

// keyRe is a 400 that is about the key or the account, not the request.
var keyRe = regexp.MustCompile(`(?i)API_KEY_INVALID|API key not valid|API key expired|FAILED_PRECONDITION`)

// quotaRe is an answer that says a day's or month's allowance is used up,
// rather than too many in a minute.
var quotaRe = regexp.MustCompile(`(?i)per ?day|perday|daily|per ?month|quota_exceeded|insufficient|credits?`)

// coverText reads a model's answer to readPrompt.
func coverText(answer string) (metadata.CoverText, error) {
	var t metadata.CoverText
	m := objRe.FindString(answer)
	if m == "" || json.Unmarshal([]byte(m), &t) != nil {
		return t, ErrBlocked
	}
	t.Title, t.Circle, t.Code = strings.TrimSpace(t.Title), strings.TrimSpace(t.Circle), strings.TrimSpace(t.Code)
	if t.Title == "" && t.Code == "" {
		return t, ErrBlocked
	}
	return t, nil
}

// ---- NVIDIA ----

// NVIDIA reads covers and translates names with NVIDIA's models.
type NVIDIA struct{ *Clients }

func (NVIDIA) Service() string { return services.NVIDIA }

type chatAnswer struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
}

func (n NVIDIA) chat(ctx context.Context, model string, content any, maxTokens int) (string, error) {
	h := http.Header{}
	h.Set("Authorization", "Bearer "+n.S.Key(services.NVIDIA))
	var a chatAnswer
	err := n.post(ctx, services.NVIDIA, NVIDIABase+"/chat/completions", h, map[string]any{
		"model": model, "max_tokens": maxTokens, "temperature": 0.1,
		"messages": []any{map[string]any{"role": "user", "content": content}},
	}, &a)
	if err != nil {
		return "", err
	}
	if len(a.Choices) == 0 {
		return "", ErrBlocked
	}
	return a.Choices[0].Message.Content, nil
}

// ReadCover asks a vision model what the cover says.
func (n NVIDIA) ReadCover(ctx context.Context, pic []byte) (metadata.CoverText, error) {
	b, err := small(pic)
	if err != nil {
		return metadata.CoverText{}, err
	}
	answer, err := n.chat(ctx, n.S.Get().NVIDIAVisionModel, []any{
		map[string]any{"type": "text", "text": readPrompt},
		map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(b)}},
	}, 400)
	if err != nil {
		return metadata.CoverText{}, err
	}
	return coverText(answer)
}

const translatePrompt = `Translate each of these names of audio works, videos, folders and files (most are Japanese) into Traditional Chinese as used in Taiwan.
Keep product codes (like RJ01234567), numbers, file extensions, brackets and symbols as they are. A name that is already Chinese stays as it is.
Answer with a JSON array of strings only, in the same order, one per name, no other text.
Names: `

var arrRe = regexp.MustCompile(`(?s)\[.*\]`)

// Translate turns names into traditional Chinese, in one request.
func (n NVIDIA) Translate(ctx context.Context, names []string) ([]string, error) {
	in, err := json.Marshal(names)
	if err != nil {
		return nil, err
	}
	// A name can be refused for what is in it, like any text.
	answer, err := n.chat(context.WithValue(ctx, textKey{}, true), n.S.Get().NVIDIATextModel, translatePrompt+string(in), 150*len(names)+600)
	if errors.Is(err, services.ErrRefused) {
		return nil, ErrBadTranslation
	}
	if err != nil {
		return nil, err
	}
	var out []string
	m := arrRe.FindString(answer)
	if m == "" || json.Unmarshal([]byte(m), &out) != nil || len(out) != len(names) {
		return nil, ErrBadTranslation
	}
	return out, nil
}

// Text answers a prompt with the text model.
func (n NVIDIA) Text(ctx context.Context, prompt string, maxTokens int) (string, error) {
	ctx = context.WithValue(ctx, textKey{}, true)
	return n.chat(ctx, n.S.Get().NVIDIATextModel, prompt, maxTokens)
}

// ---- Gemini ----

// Gemini reads covers with Google's Gemini (free tier).
type Gemini struct{ *Clients }

func (Gemini) Service() string { return services.Gemini }

// ReadCover asks Gemini what the cover says.
func (g Gemini) ReadCover(ctx context.Context, pic []byte) (metadata.CoverText, error) {
	b, err := small(pic)
	if err != nil {
		return metadata.CoverText{}, err
	}
	text, err := g.generate(ctx, []any{
		map[string]any{"text": readPrompt},
		map[string]any{"inline_data": map[string]string{"mime_type": "image/jpeg", "data": base64.StdEncoding.EncodeToString(b)}},
	}, map[string]any{"temperature": 0.1, "responseMimeType": "application/json"})
	if err != nil {
		return metadata.CoverText{}, err
	}
	return coverText(text)
}

// Text answers a prompt that asks for JSON.
func (g Gemini) Text(ctx context.Context, prompt string, maxTokens int) (string, error) {
	// No token limit: thinking models spend it before they write.
	return g.generate(context.WithValue(ctx, textKey{}, true), []any{map[string]any{"text": prompt}},
		map[string]any{"temperature": 0.1, "responseMimeType": "application/json"})
}

func (g Gemini) generate(ctx context.Context, parts []any, config map[string]any) (string, error) {
	h := http.Header{}
	h.Set("x-goog-api-key", g.S.Key(services.Gemini))
	var a struct {
		PromptFeedback struct {
			BlockReason string `json:"blockReason"`
		} `json:"promptFeedback"`
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
			FinishReason string `json:"finishReason"`
		} `json:"candidates"`
	}
	err := g.post(ctx, services.Gemini, GeminiBase+"/models/"+url.PathEscape(g.S.Get().GeminiModel)+":generateContent", h, map[string]any{
		"contents":         []any{map[string]any{"parts": parts}},
		"generationConfig": config,
	}, &a)
	if err != nil {
		return "", err
	}
	if a.PromptFeedback.BlockReason != "" || len(a.Candidates) == 0 {
		return "", ErrBlocked
	}
	var text strings.Builder
	for _, p := range a.Candidates[0].Content.Parts {
		text.WriteString(p.Text)
	}
	return text.String(), nil
}

// ---- Google Cloud Vision ----

// Vision finds pages that show the same picture with Google Cloud Vision.
type Vision struct{ *Clients }

func (Vision) Service() string { return services.Vision }

// imgCodeRe is the work in a DLsite picture's address; the folder above it
// is named after a code too (RJ01395000/RJ01394299_img_main.jpg).
var imgCodeRe = regexp.MustCompile(`(?i)\b(R[JE]\d{6}(?:\d{2})?)_img`)

var codeRe = regexp.MustCompile(`(?i)\b(R[JE]\d{6}(?:\d{2})?)\b|[/_=](R[JE]\d{6}(?:\d{2})?)(?:[._/]|$)`)

// FindPages lists the DLsite codes in the addresses of pages and pictures
// that show the cover, and what Google thinks it is.
func (v Vision) FindPages(ctx context.Context, pic []byte) (metadata.WebHits, error) {
	b, err := small(pic)
	if err != nil {
		return metadata.WebHits{}, err
	}
	h := http.Header{}
	h.Set("x-goog-api-key", v.S.Key(services.Vision))
	type img struct {
		URL string `json:"url"`
	}
	var a struct {
		Responses []struct {
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
			Web struct {
				Full    []img `json:"fullMatchingImages"`
				Partial []img `json:"partialMatchingImages"`
				Pages   []struct {
					URL   string `json:"url"`
					Title string `json:"pageTitle"`
				} `json:"pagesWithMatchingImages"`
				Labels []struct {
					Label string `json:"label"`
				} `json:"bestGuessLabels"`
			} `json:"webDetection"`
		} `json:"responses"`
	}
	err = v.post(ctx, services.Vision, VisionBase+"/images:annotate", h, map[string]any{
		"requests": []any{map[string]any{
			"image":    map[string]string{"content": base64.StdEncoding.EncodeToString(b)},
			"features": []any{map[string]any{"type": "WEB_DETECTION", "maxResults": 20}},
		}},
	}, &a)
	if err != nil {
		return metadata.WebHits{}, err
	}
	if len(a.Responses) == 0 || a.Responses[0].Error != nil {
		return metadata.WebHits{}, ErrBlocked
	}
	var hits metadata.WebHits
	seen := map[string]bool{}
	var add func(*regexp.Regexp, string)
	addCode := func(s string) { add(codeRe, s) }
	add = func(re *regexp.Regexp, s string) {
		for _, m := range re.FindAllStringSubmatch(s, -1) {
			c := strings.ToUpper(strings.Join(m[1:], ""))
			if !seen[c] {
				seen[c] = true
				hits.Codes = append(hits.Codes, c)
			}
		}
	}
	w := a.Responses[0].Web
	for _, p := range w.Pages { // pages first: a DLsite page is the surest
		addCode(p.URL)
		addCode(p.Title)
	}
	for _, i := range append(w.Full, w.Partial...) {
		if strings.Contains(i.URL, "dlsite.jp/") {
			add(imgCodeRe, i.URL)
		} else {
			addCode(i.URL)
		}
	}
	for _, l := range w.Labels {
		if l := strings.TrimSpace(l.Label); l != "" {
			hits.Labels = append(hits.Labels, l)
		}
	}
	return hits, nil
}
