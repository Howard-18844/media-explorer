package media

import "testing"

func TestKindOf(t *testing.T) {
	cases := map[string]Kind{
		"A.MKV": KindVideo, "x.ts": KindVideo, "s.ass": KindSubtitle,
		"p.HEIC": KindImage, "a.wav": KindAudio, "readme": KindOther,
	}
	for name, want := range cases {
		if got := KindOf(name); got != want {
			t.Errorf("KindOf(%q)=%q want %q", name, got, want)
		}
	}
}

func TestBrowserImage(t *testing.T) {
	for _, n := range []string{"a.jpg", "a.JPEG", "a.png", "a.webp", "a.gif", "a.bmp", "a.avif"} {
		if !BrowserImage(n) {
			t.Errorf("%q should be browser image", n)
		}
	}
	for _, n := range []string{"a.heic", "a.cr2", "a.mp4", "a"} {
		if BrowserImage(n) {
			t.Errorf("%q should not be browser image", n)
		}
	}
}
