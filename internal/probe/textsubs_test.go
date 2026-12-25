package probe

import (
	"context"
	"testing"
)

func TestProbe_CountsTextSubtitlesOnly(t *testing.T) {
	r := Probe(context.Background(), fakeJSON(t, "mkv_subs.json"), "/m/a.mkv")
	if r.Broken != "" || r.TextSubs != 2 || r.VideoCodec != "h264" {
		t.Fatalf("%+v", r)
	}
}
