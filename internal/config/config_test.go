package config

import (
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoad_Defaults(t *testing.T) {
	c, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.Port != 8750 || c.DataDir != "/data" || c.ThumbWorkers != 2 || c.BackgroundWorkers != 1 ||
		c.RescanInterval != 6*time.Hour || c.ShowHidden {
		t.Fatalf("bad defaults: %+v", c)
	}
	if len(c.Roots) != 1 || c.Roots[0] != (Root{Name: "media", Path: "/media"}) {
		t.Fatalf("bad roots: %+v", c.Roots)
	}
}

func TestLoad_BackgroundWorkers(t *testing.T) {
	c, err := Load(env(map[string]string{"ME_BACKGROUND_WORKERS": "2"}))
	if err != nil || c.BackgroundWorkers != 2 {
		t.Fatalf("got %d, %v", c.BackgroundWorkers, err)
	}
	for _, bad := range []string{"0", "-1", "x"} {
		if _, err := Load(env(map[string]string{"ME_BACKGROUND_WORKERS": bad})); err == nil {
			t.Errorf("ME_BACKGROUND_WORKERS=%q: want error", bad)
		}
	}
}

func TestLoad_TranscodeLimit(t *testing.T) {
	c, err := Load(env(nil))
	if err != nil || c.TranscodeLimit != 1 {
		t.Fatalf("default: %d %v", c.TranscodeLimit, err)
	}
	for v, want := range map[string]int{"0": 0, "3": 3} {
		if c, err := Load(env(map[string]string{"ME_TRANSCODE_LIMIT": v})); err != nil || c.TranscodeLimit != want {
			t.Errorf("%s: got %d, %v", v, c.TranscodeLimit, err)
		}
	}
	for _, bad := range []string{"-1", "x"} {
		if _, err := Load(env(map[string]string{"ME_TRANSCODE_LIMIT": bad})); err == nil {
			t.Errorf("ME_TRANSCODE_LIMIT=%q: want error", bad)
		}
	}
}

func TestLoad_Roots(t *testing.T) {
	c, err := Load(env(map[string]string{"ME_MEDIA_ROOTS": "Movies=/srv/movies,/srv/photos"}))
	if err != nil {
		t.Fatal(err)
	}
	want := []Root{{Name: "Movies", Path: "/srv/movies"}, {Name: "photos", Path: "/srv/photos"}}
	if len(c.Roots) != 2 || c.Roots[0] != want[0] || c.Roots[1] != want[1] {
		t.Fatalf("got %+v", c.Roots)
	}
}

func TestLoad_RejectsReservedPorts(t *testing.T) {
	for _, p := range []string{"8096", "8920"} {
		_, err := Load(env(map[string]string{"ME_PORT": p}))
		if err == nil || !strings.Contains(err.Error(), "reserved by Jellyfin/Emby") {
			t.Fatalf("port %s: err=%v", p, err)
		}
	}
}

func TestLoad_RejectsDuplicateRootNames(t *testing.T) {
	if _, err := Load(env(map[string]string{"ME_MEDIA_ROOTS": "a=/x,a=/y"})); err == nil {
		t.Fatal("expected error")
	}
}

func TestLoad_RemovableRoots(t *testing.T) {
	c, err := Load(env(map[string]string{
		"ME_MEDIA_ROOTS":     "media=/media,drives=/drives",
		"ME_REMOVABLE_ROOTS": "drives",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Roots[1].Removable != true || c.Roots[0].Removable != false {
		t.Fatalf("bad removable flags: %+v", c.Roots)
	}
}

func TestLoad_RemovableUnknown(t *testing.T) {
	_, err := Load(env(map[string]string{"ME_REMOVABLE_ROOTS": "usb"}))
	if err == nil || !strings.Contains(err.Error(), `unknown root "usb"`) {
		t.Fatalf("got %v", err)
	}
}

func TestLoad_VolumeCheck(t *testing.T) {
	c, err := Load(env(nil))
	if err != nil || c.VolumeCheck != "mount" {
		t.Fatalf("default: %q %v", c.VolumeCheck, err)
	}
	c, err = Load(env(map[string]string{"ME_VOLUME_CHECK": "exists"}))
	if err != nil || c.VolumeCheck != "exists" {
		t.Fatalf("exists: %q %v", c.VolumeCheck, err)
	}
	if _, err = Load(env(map[string]string{"ME_VOLUME_CHECK": "foo"})); err == nil {
		t.Fatal("want error for foo")
	}
}
