package api

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"testing"
	"time"
)

func TestFilesBelowIsCapped(t *testing.T) {
	defer func(n int) { maxBelow = n }(maxBelow)
	maxBelow = 2
	e := newEnv(t)
	for _, n := range []string{"c", "a", "b"} {
		e.add(n+".mp3", "audio", 1, 1, false, "")
	}
	c := e.login()
	var l lsResponse
	if code := c.json("GET", "/api/files/below?path=media", "", &l); code != 200 || !l.Truncated || len(l.Entries) != 2 || l.Entries[1].Name != "b.mp3" {
		t.Fatal(code, l)
	}
	maxBelow = 3
	l = lsResponse{}
	if c.json("GET", "/api/files/below?path=media", "", &l); l.Truncated || len(l.Entries) != 3 {
		t.Fatal(l)
	}
}

// ME_BIG=1 measures the memory a full list takes.
func TestFilesBelowMemory(t *testing.T) {
	if os.Getenv("ME_BIG") == "" {
		t.Skip("set ME_BIG=1")
	}
	e := newEnv(t)
	tx, err := e.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for i := range 150_000 {
		rel := fmt.Sprintf("work %04d/track %06d.mp3", i/100, i)
		if _, err := tx.Exec(`INSERT INTO files(root,rel,parent_rel,name,is_dir,kind,size,mtime,probed_mtime)
			VALUES('media',?,?,?,0,'audio',1,1,1)`, rel, rel[:9], rel[10:]); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	c := e.login()
	runtime.GC()
	var before, peak runtime.MemStats
	runtime.ReadMemStats(&before)
	done := make(chan int64)
	go func() {
		r := c.do("GET", "/api/files/below?path=media", "")
		n, _ := io.Copy(io.Discard, r.Body)
		r.Body.Close()
		done <- n
	}()
	start, top := time.Now(), before.HeapAlloc
	for {
		select {
		case n := <-done:
			t.Logf("answer %d MB, heap peak %d MB over %d MB, %v", n>>20, (top-before.HeapAlloc)>>20, before.HeapAlloc>>20, time.Since(start))
			return
		case <-time.After(20 * time.Millisecond):
			runtime.ReadMemStats(&peak)
			top = max(top, peak.HeapAlloc)
		}
	}
}
