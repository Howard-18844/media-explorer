package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/davidho/media-explorer/internal/services"
)

// Checks of the saved settings, each made so it costs nothing or as little
// as can be:
//   - proxy: DLsite is asked for one work through it;
//   - NVIDIA: its list of models (free) has both models, and a one-word
//     answer from the text model proves the key (one request, counted);
//   - Gemini: the model is looked up with the key, through the proxy (free);
//   - Google Vision: an empty request with the key, through the proxy (no
//     picture, so no units).

// Proxy is the service name of the proxy's check.
const Proxy = "proxy"

// DLsiteCheck is what the proxy's check asks for; tests replace it.
var DLsiteCheck = "https://www.dlsite.com/maniax/api/=/product.json?workno=RJ01394299"

// Check tells whether a service works with the saved settings: a short
// account of what was found, or why not.
func (c *Clients) Check(ctx context.Context, service string) (string, error) {
	switch service {
	case Proxy:
		return c.checkProxy(ctx)
	case services.NVIDIA:
		return c.checkNVIDIA(ctx)
	case services.Gemini:
		return c.checkGemini(ctx)
	case services.Vision:
		return c.checkVision(ctx)
	}
	return "", errors.New("no such service")
}

// get asks u without counting it: only for checks that cost nothing.
func (c *Clients) get(ctx context.Context, service, method, u string, header http.Header, body string) (int, []byte, time.Duration, error) {
	h, err := c.client(service)
	if err != nil {
		return 0, nil, 0, err
	}
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return 0, nil, 0, err
	}
	if header != nil {
		req.Header = header
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", "media-explorer/1.0")
	start := time.Now()
	resp, err := h.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // without the address, which may hold the proxy's password
		}
		return 0, nil, 0, reachErr(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	return resp.StatusCode, b, time.Since(start), nil
}

// reachErr says in plain words why a server could not be reached.
func reachErr(err error) error {
	s := err.Error()
	switch {
	case strings.Contains(s, "Proxy Authentication Required"):
		return errors.New("the proxy refused the user name or password")
	case strings.Contains(s, "connection refused"):
		return errors.New("nothing answers at the proxy's address and port")
	case strings.Contains(s, "timeout") || strings.Contains(s, "deadline"):
		return errors.New("no answer in time: check the address and port")
	case strings.Contains(s, "no such host"):
		return errors.New("the address can't be found")
	}
	return errors.New("could not connect: " + s)
}

func secs(d time.Duration) string { return fmt.Sprintf("%.1f s", d.Seconds()) }

func (c *Clients) checkProxy(ctx context.Context) (string, error) {
	if c.S.Proxy() == nil {
		if c.S.ProxySet() {
			return "", errors.New("the saved proxy address is not valid")
		}
		return "", errors.New("no proxy is set")
	}
	code, b, took, err := c.get(ctx, services.Gemini, http.MethodGet, DLsiteCheck, nil, "") // Gemini's way: through the proxy
	if err != nil {
		return "", err
	}
	if code == http.StatusProxyAuthRequired {
		return "", errors.New("the proxy refused the user name or password")
	}
	if code != http.StatusOK {
		return "", fmt.Errorf("DLsite answered through the proxy with status %d", code)
	}
	var list []map[string]any
	if json.Unmarshal(b, &list) != nil || len(list) == 0 {
		return "", errors.New("DLsite's answer through the proxy was not what it should be")
	}
	return "DLsite answered through the proxy in " + secs(took), nil
}

func (c *Clients) checkNVIDIA(ctx context.Context) (string, error) {
	if c.S.Key(services.NVIDIA) == "" {
		return "", services.ErrNoKey
	}
	set := c.S.Get()
	code, b, _, err := c.get(ctx, services.NVIDIA, http.MethodGet, NVIDIABase+"/models", nil, "")
	if err != nil {
		return "", err
	}
	if code == http.StatusOK {
		var m struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		json.Unmarshal(b, &m)
		have := map[string]bool{}
		for _, d := range m.Data {
			have[d.ID] = true
		}
		for _, x := range []struct{ id, what string }{{set.NVIDIAVisionModel, "picture"}, {set.NVIDIATextModel, "translation"}} {
			if len(have) > 0 && !have[x.id] {
				return "", fmt.Errorf("NVIDIA has no model %q (the %s model); pick one from build.nvidia.com", x.id, x.what)
			}
		}
	}
	// A model that thinks first may use the few words allowed on that: an
	// empty answer still proves the key.
	_, err = NVIDIA{c}.chat(ctx, set.NVIDIATextModel, "Answer with the single word OK.", 20)
	if err != nil && !errors.Is(err, services.ErrLimit) {
		// A test that failed does not leave NVIDIA resting: fix and test again.
		c.S.Unrest(services.NVIDIA)
	}
	switch {
	case errors.Is(err, services.ErrLimit):
		return "", errors.New("today's allowance is used up, or NVIDIA asks to wait a moment")
	case errors.Is(err, ErrBlocked):
	case err != nil:
		return "", keyErr(err)
	}
	return "Key accepted, both models found (1 request used)", nil
}

// keyErr turns what post() says into the reason a check failed.
func keyErr(err error) error {
	s := err.Error()
	switch {
	case strings.Contains(s, "key was not accepted"):
		return errors.New("the key was not accepted")
	case strings.Contains(s, "refused the request"):
		return errors.New("the request was refused: check the model name")
	}
	return err
}

// keyReasonRe is an error answer about the key rather than the request.
var keyReasonRe = regexp.MustCompile(`API_KEY_|API key|SERVICE_DISABLED|BILLING|PERMISSION_DENIED|ACCESS_DENIED`)

// googleErr reads the reason out of a Google error answer.
func googleErr(code int, b []byte) error {
	var e struct {
		Error struct {
			Message string `json:"message"`
			Status  string `json:"status"`
			Details []struct {
				Reason string `json:"reason"`
			} `json:"details"`
		} `json:"error"`
	}
	json.Unmarshal(b, &e)
	reason := e.Error.Status
	for _, d := range e.Error.Details {
		if d.Reason != "" {
			reason = d.Reason
		}
	}
	switch {
	case reason == "API_KEY_EXPIRED":
		return errors.New("the key has expired: make a new one")
	case reason == "API_KEY_INVALID" || strings.Contains(e.Error.Message, "API key not valid"):
		return errors.New("the key was not accepted")
	case reason == "API_KEY_SERVICE_BLOCKED":
		return errors.New("this key may not use this API: in Google Cloud → Credentials, edit the key and allow this API under API restrictions")
	case reason == "CONSUMER_INVALID" || reason == "PROJECT_DENIED":
		return errors.New("the key's project can't use this API: check the project in Google Cloud")
	case reason == "SERVICE_DISABLED" || strings.Contains(e.Error.Message, "has not been used") || strings.Contains(e.Error.Message, "is disabled"):
		return errors.New("the API is not turned on for this key's project")
	case reason == "BILLING_DISABLED" || strings.Contains(e.Error.Message, "billing"):
		return errors.New("billing is not turned on for this key's project")
	case reason == "ACCESS_DENIED" || code == http.StatusForbidden:
		return errors.New("Google refused this key for the API: in the key's Google Cloud project, turn the API on and billing on, and check that the key's API restrictions allow it")
	case code == http.StatusNotFound:
		return errors.New("no such model: check the model name")
	case code == http.StatusTooManyRequests:
		return errors.New("the key works, but its limit is reached for now")
	case code == http.StatusProxyAuthRequired:
		return errors.New("the proxy refused the user name or password")
	}
	msg := e.Error.Message
	if len(msg) > 160 {
		msg = msg[:160] + "…"
	}
	if msg == "" {
		msg = fmt.Sprintf("status %d", code)
	}
	if reason != "" && reason != e.Error.Status {
		msg += " (" + reason + ")"
	}
	return errors.New("Google said: " + msg)
}

func (c *Clients) checkGemini(ctx context.Context) (string, error) {
	key := c.S.Key(services.Gemini)
	if key == "" {
		return "", services.ErrNoKey
	}
	h := http.Header{}
	h.Set("x-goog-api-key", key)
	code, b, took, err := c.get(ctx, services.Gemini, http.MethodGet, GeminiBase+"/models/"+url.PathEscape(c.S.Get().GeminiModel), h, "")
	if err != nil {
		return "", err
	}
	if code == http.StatusTooManyRequests {
		return "Key accepted; Google says its limit is reached for now", nil
	}
	if code != http.StatusOK {
		return "", googleErr(code, b)
	}
	return "Key accepted and model found, through the proxy in " + secs(took) + " (free check)", nil
}

func (c *Clients) checkVision(ctx context.Context) (string, error) {
	key := c.S.Key(services.Vision)
	if key == "" {
		return "", services.ErrNoKey
	}
	h := http.Header{}
	h.Set("x-goog-api-key", key)
	// No picture: nothing to bill, but the key, the API and billing are checked.
	code, b, took, err := c.get(ctx, services.Vision, http.MethodPost, VisionBase+"/images:annotate", h, `{"requests":[]}`)
	if err != nil {
		return "", err
	}
	if code != http.StatusOK {
		// Only the empty request itself refused (no reason about the key):
		// the key got past Google's checks.
		if code != http.StatusBadRequest || keyReasonRe.Match(b) {
			return "", googleErr(code, b)
		}
	}
	return "Key accepted and the API is on, through the proxy in " + secs(took) + " (free check)", nil
}
