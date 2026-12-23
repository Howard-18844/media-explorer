package subs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVTTRoundTripKeepsLines(t *testing.T) {
	in := []Cue{{0, 1500, "こんにちは\n二行目"}, {1500, 3000, "a < b & c"}, {3600000, 3601000, "last\n\nline"}}
	out := ParseVTT(string(WriteVTT(in)))
	if len(out) != len(in) {
		t.Fatalf("got %d cues, want %d", len(out), len(in))
	}
	if out[0] != in[0] || out[1] != in[1] || out[2].Text != "last\nline" || out[2].Start != 3600000 {
		t.Fatalf("got %+v", out)
	}
}

func TestDocNamesTheTextNotTheTiming(t *testing.T) {
	a := []Cue{{0, 1, "one"}, {2, 3, "two"}}
	b := []Cue{{500, 600, "one"}, {700, 800, "two"}}
	if Doc(a) != Doc(b) || Doc(a) == Doc(a[:1]) {
		t.Fatal("Doc should follow the lines only")
	}
}

func TestFormat(t *testing.T) {
	for text, want := range map[string]string{
		"WEBVTT\n\n": "vtt", "1\n00:00:01,000 --> 00:00:02,000\nhi": "srt", "[00:01.00]歌": "lrc",
		"[Script Info]\n": "ass", "just words\nmore": "txt",
	} {
		if got := Format(text); got != want {
			t.Errorf("%q: %s, want %s", text, got, want)
		}
	}
	if p := Plain("a\n\n b \n"); len(p) != 2 || p[1].Text != "b" {
		t.Fatalf("plain: %+v", p)
	}
	if got := LastTime([]byte("[01:02.50]x\n00:03:00,000 --> 00:04:05,000")); got != 245000 {
		t.Fatalf("last time %d", got)
	}
}

func TestRate(t *testing.T) {
	// Japanese names, written differently.
	if m := Rate("01_耳かきの時間.wav", "01 耳かきの時間.vtt", false); m.Score < Sure {
		t.Errorf("japanese: %+v", m)
	}
	if m := Rate("01.wav", "01.wav.vtt", true); m.Score < Likely {
		t.Errorf("same number in the same work: %+v", m)
	}
	if m := Rate("01.wav", "1.srt", true); m.Score < Likely {
		t.Errorf("01 and 1: %+v", m)
	}
	if m := Rate("01.wav", "02.srt", true); m.Score >= Likely {
		t.Errorf("another number: %+v", m)
	}
	if m := Rate("01.wav", "01.srt", false); m.Score >= Likely {
		t.Errorf("a bare number of another work: %+v", m)
	}
	// WAV and MP3 twins take the same file.
	a, b := Rate("02 おやすみ.wav", "02 おやすみ.lrc", true), Rate("02 おやすみ.mp3", "02 おやすみ.lrc", true)
	if a.Score != b.Score || a.Score < Sure {
		t.Errorf("twins: %+v %+v", a, b)
	}
	// A title in the track, only the number in the file: the length tips it.
	m := Rate("01 耳かき.wav", "01.srt", true)
	m.Fit(590_000, 600_000)
	if m.Score < Likely {
		t.Errorf("number and length: %+v", m)
	}
	long := Rate("01.wav", "01.srt", true)
	long.Fit(900_000, 600_000)
	if long.Score >= Likely {
		t.Errorf("goes on after the end: %+v", long)
	}
}

func TestSaveBesideNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	mine := filepath.Join(dir, "song.srt")
	if err := os.WriteFile(mine, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"song (2).srt", "song (3).srt"} {
		got, err := SaveBeside(dir, "song", "srt", []byte("new"))
		if err != nil || got != want {
			t.Fatalf("got %q %v, want %q", got, err, want)
		}
	}
	if b, _ := os.ReadFile(mine); string(b) != "mine" {
		t.Fatalf("overwritten: %q", b)
	}
	if _, err := SaveBeside(dir, "../out", "srt", []byte("x")); err == nil {
		t.Fatal("a name out of the folder was accepted")
	}
}
