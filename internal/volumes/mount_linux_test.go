//go:build linux

package volumes

import "testing"

func TestIsMount_Linux(t *testing.T) {
	if ok, err := isMount(t.TempDir()); err != nil || ok {
		t.Errorf("temp dir: ok=%v err=%v", ok, err)
	}
	if ok, err := isMount("/proc"); err != nil || !ok {
		t.Errorf("/proc: ok=%v err=%v", ok, err)
	}
}
