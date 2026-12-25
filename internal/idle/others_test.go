package idle

import (
	"errors"
	"testing"
)

func TestOthers(t *testing.T) {
	say := "cpu  100 50 10 800 10 1 1 0 0 0\ncpu0 1 1 1"
	var fail error
	o := Others{Read: func() ([]byte, error) { return []byte(say), fail }}
	if got := o.Share(); got != 0 {
		t.Fatal("nothing to compare with yet", got)
	}
	say = "cpu  130 90 10 830 10 1 1 0 0 0\n" // 30 of 100; our own 40 do not count
	if got := o.Share(); got != 0.3 {
		t.Fatal(got)
	}
	if got := o.Share(); got != 0 {
		t.Fatal("no time went by", got)
	}
	for _, say = range []string{"", "cpu x", "cpu 1 2 3 4 5 6 7 y"} {
		if got := o.Share(); got != 0 {
			t.Fatal(say, got)
		}
	}
	if fail = errors.New("not Linux"); o.Share() != 0 {
		t.Fatal()
	}
}
