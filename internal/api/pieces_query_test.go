package api

import (
	"net/url"
	"strings"
	"testing"

	"github.com/davidho/media-explorer/internal/index"
)

func TestPieceQueryIsChecked(t *testing.T) {
	for q, ok := range map[string]bool{
		"": true, "v=abc123n&mode=remux": true, "vcopy=0&q=720": true, "vcopy=1": true,
		"v=" + strings.Repeat("a", 32): true, "v=" + strings.Repeat("a", 33): false,
		"v=A": false, "v=a%0Ab": false, "v=a%26b": false, "mode=x": false, "vcopy=2": false,
	} {
		v, err := url.ParseQuery(q)
		if err != nil {
			t.Fatal(err)
		}
		if _, msg := pieceOpts(index.FileRow{}, v); (msg == "") != ok {
			t.Errorf("%q: %q", q, msg)
		}
	}
	c := newEnv(t).login()
	for q, want := range map[string]int{"v=abc": 204, "v=A%20B": 400} {
		if r := c.do("POST", "/api/pieces/leave?"+q, ""); r.StatusCode != want {
			t.Errorf("leave %s: %d", q, r.StatusCode)
		}
	}
}
