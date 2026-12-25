package fileops

import (
	"bytes"
	"context"
	"errors"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/davidho/media-explorer/internal/config"
	"github.com/davidho/media-explorer/internal/volumes"
)

type upEnv struct {
	*env
	root  config.Root
	state string
}

func newUpEnv(t *testing.T) *upEnv {
	e := newEnv(t)
	root, _ := e.s.root("M")
	u := &upEnv{env: e, root: root, state: filepath.Join(t.TempDir(), "uploads.json")}
	if err := os.MkdirAll(e.abs("M/a"), 0o755); err != nil {
		t.Fatal(err)
	}
	e.s.KeepUploads(u.state)
	return u
}

// restart is a new Service over the same drives and data, as after a restart.
func (u *upEnv) restart() {
	old := u.s
	old.Stop()
	u.s = &Service{DB: old.DB, Roots: old.Roots, Scan: old.Scan, Online: old.Online}
	u.s.KeepUploads(u.state)
}

func (u *upEnv) begin(name string, size int) string {
	u.t.Helper()
	id, _, err := u.s.BeginUpload(1, u.root, "a", name, int64(size), 1_700_000_000_000, 0)
	if err != nil {
		u.t.Fatal(err)
	}
	return id
}

func (u *upEnv) put(id string, at int, body string) (int64, error) {
	return u.s.WriteUpload(context.Background(), 1, id, int64(at), crc32.ChecksumIEEE([]byte(body)), strings.NewReader(body), func() {})
}

func (u *upEnv) parts() int {
	m, _ := filepath.Glob(u.abs("M/a") + "/.me-upload-*")
	return len(m)
}

func (u *upEnv) content(p, want string) {
	u.t.Helper()
	b, err := os.ReadFile(u.abs(p))
	if err != nil || string(b) != want {
		u.t.Fatalf("%s: %q %v", p, b, err)
	}
}

func TestUpload_Pieces_WrongOffset_Restart_Finish(t *testing.T) {
	u := newUpEnv(t)
	id := u.begin("x.bin", 6)
	if n, err := u.put(id, 0, "abc"); n != 3 || err != nil {
		t.Fatal(n, err)
	}
	var at *OffsetError
	if _, err := u.put(id, 0, "abc"); !errors.As(err, &at) || at.Offset != 3 {
		t.Fatal(err)
	}
	if _, err := u.s.FinishUpload(1, id); !errors.As(err, &at) {
		t.Fatal("finished too early", err)
	}
	u.restart()
	if n, err := u.s.UploadOffset(1, id); n != 3 || err != nil {
		t.Fatal(n, err)
	}
	// The same file chosen again goes on where it was.
	if again, off, err := u.s.BeginUpload(1, u.root, "a", "x.bin", 6, 1_700_000_000_000, 0); again != id || off != 3 || err != nil {
		t.Fatal(again, off, err)
	}
	if _, err := u.put(id, 3, "defg"); !errors.Is(err, errPastEnd) {
		t.Fatal(err)
	}
	if n, err := u.put(id, 3, "def"); n != 6 || err != nil {
		t.Fatal(n, err)
	}
	up, err := u.s.FinishUpload(1, id)
	if err != nil || up.Path != "M/a/x.bin" || up.Dir != "a" {
		t.Fatal(up, err)
	}
	u.content("M/a/x.bin", "abcdef")
	if fi, _ := os.Stat(u.abs("M/a/x.bin")); fi.ModTime().UnixMilli() != 1_700_000_000_000 {
		t.Fatal(fi.ModTime())
	}
	u.restart() // an answer that was lost is asked for again
	if up, err = u.s.FinishUpload(1, id); err != nil || up.Path != "M/a/x.bin" || u.parts() != 0 {
		t.Fatal(up, err, u.parts())
	}
}

func TestUpload_TakenName_Empty_OtherUser(t *testing.T) {
	u := newUpEnv(t)
	u.write("M/a/x.mp3")
	old, _ := os.ReadFile(u.abs("M/a/x.mp3"))
	id := u.begin("x.mp3", 0)
	if _, err := u.s.UploadOffset(2, id); !errors.Is(err, ErrNoUpload) {
		t.Fatal(err)
	}
	up, err := u.s.FinishUpload(1, id)
	if err != nil || up.Path != "M/a/x (2).mp3" {
		t.Fatal(up, err)
	}
	u.content("M/a/x.mp3", string(old))
	u.content("M/a/x (2).mp3", "")
}

func TestUpload_Refusals(t *testing.T) {
	u := newUpEnv(t)
	for _, name := range []string{"", ".", "..", "a/b", `a\b`, "a\x01", "CON", "nul.txt", ".hidden", "x.", "x ", strings.Repeat("a", 201), "c:d"} {
		if _, _, err := u.s.BeginUpload(1, u.root, "a", name, 1, 0, 0); err == nil {
			t.Errorf("%q was taken", name)
		}
	}
	if _, _, err := u.s.BeginUpload(1, u.root, "", "Delete", 1, 0, 0); err == nil {
		t.Error("Delete at the top")
	}
	if _, _, err := u.s.BeginUpload(1, u.root, "a", "big", 100, 0, 99); !errors.Is(err, ErrNoSpace) {
		t.Error(err)
	}
	r, _ := u.s.root("R")
	if _, _, err := u.s.BeginUpload(1, r, "", "x", 1, 0, 0); err == nil {
		t.Error("beside the drives")
	}
	u.off["R/D1"] = true
	if _, _, err := u.s.BeginUpload(1, r, "D1", "x", 1, 0, 0); !errors.Is(err, ErrOffline) {
		t.Error(err)
	}
	if _, _, err := u.s.BeginUpload(1, u.root, "none", "x", 1, 0, 0); err == nil {
		t.Error("no such folder")
	}
	// A link in the way.
	if err := os.Symlink(u.abs("M/a"), u.abs("M/link")); err != nil {
		t.Log("no links here:", err)
		return
	}
	if _, _, err := u.s.BeginUpload(1, u.root, "link", "x", 1, 0, 0); !errors.Is(err, throughLink) {
		t.Error(err)
	}
}

// A later piece ends one that hangs.
func TestUpload_TakesOver(t *testing.T) {
	u := newUpEnv(t)
	id := u.begin("x", 6)
	r, w := io.Pipe()
	done := make(chan error)
	go func() {
		_, err := u.s.WriteUpload(context.Background(), 1, id, 0, 0, r, func() { w.CloseWithError(os.ErrDeadlineExceeded) })
		done <- err
	}()
	w.Write([]byte("ab"))
	var at *OffsetError
	// The piece that was cut off does not count: none of it was checked.
	if _, err := u.put(id, 2, "cdef"); !errors.As(err, &at) || at.Offset != 0 {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, ErrTorn) {
		t.Fatal(err)
	}
	if n, err := u.put(id, 0, "abcdef"); n != 6 || err != nil {
		t.Fatal(n, err)
	}
}

func TestUpload_ThreePiecesAtOnce(t *testing.T) {
	u := newUpEnv(t)
	var writers []*io.PipeWriter
	done := make(chan error, 4)
	for _, name := range []string{"a", "b", "c"} {
		id := u.begin(name, 1)
		r, w := io.Pipe()
		writers = append(writers, w)
		go func() {
			_, err := u.s.WriteUpload(context.Background(), 1, id, 0, 0, r, func() {})
			done <- err
		}()
		w.Write(nil) // being read: it has its place
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := u.s.WriteUpload(ctx, 1, u.begin("d", 1), 0, 0, bytes.NewReader([]byte("x")), func() {}); err == nil {
		t.Fatal("a fourth piece was written")
	}
	for _, w := range writers {
		w.Close()
	}
	for range writers {
		<-done
	}
}

func TestUpload_Cancel_Expiry(t *testing.T) {
	u := newUpEnv(t)
	a, b := u.begin("a", 5), u.begin("b", 5)
	u.put(a, 0, "12")
	if err := u.s.CancelUpload(1, a); err != nil || u.parts() != 1 {
		t.Fatal(err, u.parts())
	}
	u.restart()
	u.s.SweepUploads(time.Now().Add(23 * time.Hour))
	if u.parts() != 1 {
		t.Fatal("removed too soon")
	}
	u.off["M/"] = true
	u.s.SweepUploads(time.Now().Add(25 * time.Hour))
	if u.parts() != 1 {
		t.Fatal("judged a drive that is away")
	}
	delete(u.off, "M/")
	u.s.SweepUploads(time.Now().Add(25 * time.Hour))
	if _, err := u.s.UploadOffset(1, b); u.parts() != 0 || !errors.Is(err, ErrNoUpload) {
		t.Fatal(u.parts(), err)
	}
}

// A whole file that could not be given its name is not old for having an old date.
func TestUpload_FailedFinishIsKept(t *testing.T) {
	u := newUpEnv(t)
	id := u.begin("x", 1) // its date is years ago
	u.put(id, 0, "1")
	u.s.move = func(string, string) error { return errors.New("no") }
	if _, err := u.s.FinishUpload(1, id); err == nil {
		t.Fatal("finished")
	}
	u.s.SweepUploads(time.Now())
	if u.parts() != 1 {
		t.Fatal("removed")
	}
}

func TestUpload_NotDeletedWhileAPieceComes(t *testing.T) {
	u := newUpEnv(t)
	u.write("M/a/1.mp3")
	u.scan()
	id := u.begin("x", 2)
	r, w := io.Pipe()
	done := make(chan error)
	go func() {
		_, err := u.s.WriteUpload(context.Background(), 1, id, 0, 0, r, func() {})
		done <- err
	}()
	w.Write([]byte("1"))
	u.refused(u.s.Delete(context.Background(), []string{"M/a"}), "being uploaded")
	w.Close()
	<-done
}

func TestUpload_FolderRenamedOrDeleted(t *testing.T) {
	u := newUpEnv(t)
	u.write("M/a/1.mp3")
	u.scan()
	id := u.begin("x", 2)
	u.put(id, 0, "1")
	u.ok(u.s.Rename(context.Background(), []NewName{{Path: "M/a", Name: "b"}}, false))
	if n, err := u.put(id, 1, "2"); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	u.ok(u.s.Delete(context.Background(), []string{"M/b"}))
	if _, err := u.s.UploadOffset(1, id); !errors.Is(err, ErrNoUpload) {
		t.Fatal(err)
	}
	if m, _ := filepath.Glob(u.dir + "/M/*/b/.me-upload-*"); len(m) != 0 {
		t.Fatal("went to Delete too", m)
	}
}

func (u *upEnv) partPath(dir, id string) string { return u.abs("M/" + dir + "/.me-upload-" + id) }

func TestUpload_OnlyCheckedBytesCount(t *testing.T) {
	u := newUpEnv(t)
	id := u.begin("x", 6)
	u.put(id, 0, "abc")
	// A crash or an unplugged drive leaves rubbish behind what was synced.
	f, _ := os.OpenFile(u.partPath("a", id), os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("\x00\x00")
	f.Close()
	u.restart()
	if n, err := u.s.UploadOffset(1, id); n != 3 || err != nil {
		t.Fatal(n, err)
	}
	n, err := u.s.WriteUpload(context.Background(), 1, id, 3, 1234, strings.NewReader("def"), func() {})
	if n != 3 || !errors.Is(err, ErrDamaged) {
		t.Fatal("a wrong checksum:", n, err)
	}
	if fi, _ := os.Stat(u.partPath("a", id)); fi.Size() != 3 {
		t.Fatal("kept", fi.Size())
	}
	u.put(id, 3, "def")
	if _, err := u.s.FinishUpload(1, id); err != nil {
		t.Fatal(err)
	}
	u.content("M/a/x", "abcdef")
	// A file shorter than what was synced is not that file.
	id = u.begin("y", 6)
	u.put(id, 0, "abc")
	os.Truncate(u.partPath("a", id), 1)
	if n, err := u.s.UploadOffset(1, id); n != 0 || err != nil {
		t.Fatal(n, err)
	}
}

// renamedWhileWaiting runs f while the drive is held, and renames a to b before
// letting it go on.
func (u *upEnv) renamedWhileWaiting(f func()) {
	u.t.Helper()
	unlock := u.s.lock(volumes.Ref{Root: u.root, Rel: "a"})
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	time.Sleep(200 * time.Millisecond)
	if err := os.Rename(u.abs("M/a"), u.abs("M/b")); err != nil {
		u.t.Fatal(err)
	}
	u.s.movedUploads("M", "a", "b")
	unlock()
	<-done
}

func TestUpload_PlaceIsReadUnderTheDriveLock(t *testing.T) {
	u := newUpEnv(t)
	id := u.begin("x", 2)
	u.renamedWhileWaiting(func() {
		if err := u.s.CancelUpload(1, id); err != nil {
			t.Error(err)
		}
	})
	if _, err := os.Stat(u.partPath("b", id)); !os.IsNotExist(err) {
		t.Fatal("stranded by cancel")
	}

	u = newUpEnv(t)
	id = u.begin("x", 1)
	u.put(id, 0, "1")
	u.renamedWhileWaiting(func() {
		if up, err := u.s.FinishUpload(1, id); err != nil || up.Path != "M/b/x" {
			t.Error(up, err)
		}
	})

	u = newUpEnv(t)
	id = u.begin("x", 1)
	u.renamedWhileWaiting(func() { u.s.SweepUploads(time.Now().Add(25 * time.Hour)) })
	if _, err := os.Stat(u.partPath("b", id)); !os.IsNotExist(err) || len(u.s.allUploads()) != 0 {
		t.Fatal("stranded by the sweep", err)
	}
}

func TestUpload_LostAndStray(t *testing.T) {
	u := newUpEnv(t)
	id := u.begin("x", 2)
	if err := os.Rename(u.abs("M/a"), u.abs("M/b")); err != nil { // another program
		t.Fatal(err)
	}
	u.s.SweepUploads(time.Now().Add(29 * 24 * time.Hour))
	if len(u.s.allUploads()) != 1 {
		t.Fatal("forgotten")
	}
	old := time.Now().Add(-49 * time.Hour)
	stray := ".me-upload-" + strings.Repeat("a", 32)
	named := ".me-upload-" + id
	young := ".me-upload-" + strings.Repeat("b", 32)
	other := ".me-upload-notes"
	for _, n := range []string{stray, named, young, other} {
		u.write("M/b/" + n)
		if n != young {
			os.Chtimes(u.abs("M/b/"+n), old, old)
		}
	}
	u.scan()
	for n, want := range map[string]bool{stray: false, named: true, young: true, other: true} {
		u.exists("M/b/"+n, want)
	}
	u.s.SweepUploads(time.Now().Add(31 * 24 * time.Hour))
	if len(u.s.allUploads()) != 0 {
		t.Fatal("remembered for ever")
	}
}

func TestUpload_LimitCountsUnfinished(t *testing.T) {
	u := newUpEnv(t)
	was := maxUploads
	maxUploads = 1
	t.Cleanup(func() { maxUploads = was })
	id := u.begin("x", 0)
	if _, err := u.s.FinishUpload(1, id); err != nil {
		t.Fatal(err)
	}
	u.begin("y", 1)
	if _, _, err := u.s.BeginUpload(1, u.root, "a", "z", 1, 0, 0); !errors.Is(err, errTooMany) {
		t.Fatal(err)
	}
}

func TestUpload_TooBigForTheDrive(t *testing.T) {
	if !tooBig(&os.PathError{Op: "write", Err: syscall.EFBIG}) || tooBig(syscall.ENOSPC) {
		t.Fatal("EFBIG")
	}
}

// A slow write of the list must not hold up what does not write it.
func TestUpload_ListIsWrittenOutsideTheLock(t *testing.T) {
	u := newUpEnv(t)
	id := u.begin("x", 1)
	other := u.begin("y", 1)
	u.s.up.saving.Lock() // the disk is busy with the list
	done := make(chan struct{})
	go func() { defer close(done); u.put(id, 0, "1") }()
	time.Sleep(200 * time.Millisecond)
	answered := make(chan error, 1)
	go func() {
		_, _, err := u.s.findUpload(1, other)
		answered <- err
	}()
	select {
	case err := <-answered:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("held up")
	}
	u.s.up.saving.Unlock()
	<-done
}
