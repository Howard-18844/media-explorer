package api

import (
	"testing"

	"github.com/davidho/media-explorer/internal/index"
	"github.com/davidho/media-explorer/internal/media"
)

func fr(id int64, parent, name string) index.FileRow {
	return index.FileRow{ID: id, ParentRel: parent, Rel: parent + "/" + name, Name: name, Kind: media.KindOf(name)}
}

func labels(ts []subTrack) map[string]string {
	m := map[string]string{}
	for _, t := range ts {
		m[t.ID] = t.Label
	}
	return m
}

func TestSidecarSubsMatchesByName(t *testing.T) {
	m := fr(1, "M", "Film.mkv")
	sib := []index.FileRow{
		m, fr(2, "M", "Other.mkv"),
		fr(3, "M", "Film.srt"),
		fr(4, "M", "Film.en.forced.srt"),
		fr(5, "M", "film.zh-TW.ass"),
		fr(6, "M", "Other.srt"),        // another video's
		fr(7, "M", "Film.idx"),         // VobSub index...
		fr(8, "M", "Film.sub"),         // ...makes this .sub a bitmap
		fr(9, "M", "Film.lrc"),         // lyrics are for songs
		fr(10, "M", "Film.ttml"),       // no reader
		fr(11, "M", "Filmography.srt"), // a longer name is not a tag
	}
	nested := []index.FileRow{fr(12, "M/Subs", "Film.ja.srt")}
	got := labels(sidecarSubs(m, sib, nested))
	want := map[string]string{
		"f3":  "SRT",
		"f4":  "English · forced (SRT)",
		"f5":  "Chinese (Traditional) (ASS)",
		"f12": "Japanese (SRT)",
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for id, l := range want {
		if got[id] != l {
			t.Errorf("%s: got %q, want %q", id, got[id], l)
		}
	}
}

func TestSidecarSubsOnlyVideoTakesAll(t *testing.T) {
	m := fr(1, "M", "Film.mkv")
	sib := []index.FileRow{m, fr(2, "M", "English.srt"), fr(3, "M", "poster.jpg")}
	got := sidecarSubs(m, sib, nil)
	if len(got) != 1 || got[0].Label != "English (SRT)" || got[0].Lang != "english" && got[0].Lang != "" {
		t.Fatalf("got %+v", got)
	}
}

func TestSidecarSubsLyrics(t *testing.T) {
	song := fr(1, "A", "01 Song.flac")
	sib := []index.FileRow{song, fr(2, "A", "02 Next.flac"), fr(3, "A", "01 Song.lrc"), fr(4, "A", "02 Next.lrc"), fr(5, "A", "01 Song.srt")}
	got := sidecarSubs(song, sib, nil)
	if len(got) != 2 || got[0].ID != "f3" || got[0].Format != "lrc" || got[0].URL != "/api/subtitle/3" || got[0].Label != "Lyrics" {
		t.Fatalf("got %+v", got)
	}
	// A song can have ordinary subtitles too (a talk, an audiobook).
	if got[1].ID != "f5" || got[1].Format != "srt" {
		t.Fatalf("srt: %+v", got[1])
	}
}

func TestSidecarSubsLoneSongSkipsOthers(t *testing.T) {
	song := fr(1, "A", "Song.flac")
	sib := []index.FileRow{song, fr(2, "A", "Song MV.mp4"), fr(3, "A", "Song MV.srt"), fr(4, "A", "words.lrc")}
	got := sidecarSubs(song, sib, nil)
	if len(got) != 1 || got[0].ID != "f4" {
		t.Fatalf("got %+v", got)
	}
}

func TestDescribeTag(t *testing.T) {
	cases := map[string]string{
		"":                    "",
		"en":                  "English",
		"eng.SDH":             "English · SDH",
		"pt-BR":               "Portuguese (pt-BR)",
		"Director Commentary": "Director · Commentary",
		"chs":                 "Chinese (Simplified)",
	}
	for tag, want := range cases {
		if got, _, _ := describeTag(tag); got != want {
			t.Errorf("%q: got %q, want %q", tag, got, want)
		}
	}
	if _, lang, forced := describeTag("zh-TW.forced"); lang != "zh-tw" || !forced {
		t.Errorf("lang %q forced %v", lang, forced)
	}
	for tag, want := range map[string]string{"eng": "en", "cht": "zh-tw", "chs": "zh-cn", "pt-BR": "pt-br"} {
		if _, lang, _ := describeTag(tag); lang != want {
			t.Errorf("%q: lang %q, want %q", tag, lang, want)
		}
	}
}

func TestEmbeddedSubs(t *testing.T) {
	js := []byte(`{"streams":[
		{"codec_name":"subrip","tags":{"language":"eng"},"disposition":{"default":1,"forced":0}},
		{"codec_name":"hdmv_pgs_subtitle","tags":{"language":"jpn"}},
		{"codec_name":"ass","tags":{"language":"chi","title":"繁體"},"disposition":{"forced":1}},
		{"codec_name":"mov_text","tags":{"language":"und"}}]}`)
	got := embeddedSubs(7, js)
	if len(got) != 3 {
		t.Fatalf("got %+v", got)
	}
	if got[0].ID != "s0" || got[0].Label != "English (embedded)" || !got[0].Default || got[0].URL != "/api/subtitle/7?stream=0" || got[0].Lang != "en" {
		t.Errorf("first: %+v", got[0])
	}
	if got[1].ID != "s2" || got[1].Label != "Chinese · 繁體 · forced (embedded)" || !got[1].Forced {
		t.Errorf("second: %+v", got[1])
	}
	if got[2].ID != "s3" || got[2].Label != "Track 4 (embedded)" || got[2].Lang != "" {
		t.Errorf("third: %+v", got[2])
	}
	if embeddedSubs(1, []byte("junk")) != nil {
		t.Error("junk should give nothing")
	}
}
