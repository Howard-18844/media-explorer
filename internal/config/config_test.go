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
	if c.Port != 8750 || c.DataDir != "/data" || c.ThumbWorkers != 2 ||
		c.RescanInterval != time.Hour || c.ShowHidden {
		t.Fatalf("bad defaults: %+v", c)
	}
	if len(c.Roots) != 1 || c.Roots[0] != (Root{"media", "/media"}) {
		t.Fatalf("bad roots: %+v", c.Roots)
	}
}

func TestLoad_Roots(t *testing.T) {
	c, err := Load(env(map[string]string{"ME_MEDIA_ROOTS": "Movies=/srv/movies,/srv/photos"}))
	if err != nil {
		t.Fatal(err)
	}
	want := []Root{{"Movies", "/srv/movies"}, {"photos", "/srv/photos"}}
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
