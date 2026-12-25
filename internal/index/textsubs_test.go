package index

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/davidho/media-explorer/internal/execx"
	"github.com/davidho/media-explorer/internal/jobs"
	"github.com/davidho/media-explorer/internal/probe"
)

func (e *env) textSubs(t *testing.T, rel string) sql.NullInt64 {
	t.Helper()
	var n sql.NullInt64
	if err := e.d.QueryRow(`SELECT text_subs FROM files WHERE rel=?`, rel).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSetProbe_TextSubs(t *testing.T) {
	e := setup(t)
	e.write(t, "a.mkv", "x")
	e.scan(t)
	row := e.rel(t, "a.mkv")
	if e.textSubs(t, "a.mkv").Valid {
		t.Fatal("known before any probe")
	}
	for _, tc := range []struct {
		res  probe.Result
		want sql.NullInt64
	}{
		{probe.Result{TextSubs: 2}, sql.NullInt64{Int64: 2, Valid: true}},
		{probe.Result{}, sql.NullInt64{Valid: true}},
		{probe.Result{Broken: "no"}, sql.NullInt64{}},
	} {
		if err := e.sc.Store.SetProbe(row.ID, tc.res, row.MTime); err != nil {
			t.Fatal(err)
		}
		if got := e.textSubs(t, "a.mkv"); got != tc.want {
			t.Fatalf("%+v: %+v", tc.res, got)
		}
	}
}

func TestSubCounter(t *testing.T) {
	e := setup(t)
	for _, n := range []string{"a.mkv", "b.mkv", "c.mkv", "d.jpg", "new.mkv", "bad.mkv"} {
		e.write(t, n, "x")
	}
	e.scan(t)
	// As probed before the streams were counted; new.mkv is the probe job's.
	e.d.Exec(`UPDATE files SET probed_mtime=mtime, width=7 WHERE rel<>'new.mkv'`)
	e.d.Exec(`UPDATE files SET broken='bad' WHERE rel='bad.mkv'`)
	e.d.Exec(`DELETE FROM jobs`)

	var trouble error
	fake := &execx.Fake{Respond: func(_ string, args []string) ([]byte, error) {
		switch p := args[len(args)-1]; {
		case trouble != nil:
			return nil, trouble
		case p[len(p)-5:] == "b.mkv":
			return nil, &execx.ExitError{Code: 1, Stderr: "Invalid data found when processing input"}
		}
		return []byte(`{"streams":[{"codec_type":"video","codec_name":"h264"},{"codec_type":"subtitle","codec_name":"subrip"}],"format":{}}`), nil
	}}
	c := &SubCounter{Store: e.sc.Store, Roots: e.sc.Roots, R: fake, Q: e.sc.Q}
	ctx := context.Background()
	queued := func() []int64 {
		t.Helper()
		rows, err := e.d.Query(`SELECT target_id FROM jobs WHERE state='queued' AND kind=? AND priority<=?`, SubCountJob, jobs.PrioBackground)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []int64
		for rows.Next() {
			var id int64
			rows.Scan(&id)
			out = append(out, id)
		}
		return out
	}
	kick := func() []int64 {
		t.Helper()
		if err := c.Kick(ctx); err != nil {
			t.Fatal(err)
		}
		return queued()
	}
	run := func(id int64) error {
		t.Helper()
		e.d.Exec(`DELETE FROM jobs`)
		return c.Handler()(ctx, jobs.Job{Kind: SubCountJob, TargetID: id})
	}

	a, b, cc := e.rel(t, "a.mkv"), e.rel(t, "b.mkv"), e.rel(t, "c.mkv")
	kick()
	if q := kick(); len(q) != 1 || q[0] != a.ID {
		t.Fatalf("queued %v, want one job for a.mkv", q)
	}
	// ffprobe itself in trouble: nothing is written off.
	trouble = errors.New("executable file not found")
	if err := run(a.ID); err == nil || e.textSubs(t, "a.mkv").Valid {
		t.Fatalf("missing ffprobe: %v %+v", err, e.textSubs(t, "a.mkv"))
	}
	trouble = nil
	for _, id := range []int64{a.ID, b.ID} {
		if err := run(id); err != nil {
			t.Fatal(err)
		}
	}
	if got := e.textSubs(t, "a.mkv"); got.Int64 != 1 {
		t.Fatalf("a: %+v", got)
	}
	if got := e.textSubs(t, "b.mkv"); !got.Valid || got.Int64 != 0 {
		t.Fatalf("b, which ffprobe can't read: %+v", got)
	}
	if r := e.rel(t, "b.mkv"); r.Broken != "" || r.Width != 7 || !r.Probed {
		t.Fatalf("other data changed: %+v", r)
	}
	if q := queued(); len(q) != 1 || q[0] != cc.ID {
		t.Fatalf("next: %v, want c.mkv (and no thumbnails)", q)
	}
	if n := e.count(t, `SELECT count(*) FROM jobs`); n != 1 {
		t.Fatalf("jobs = %d", n)
	}
	// A job that gave up is not queued again.
	e.d.Exec(`UPDATE jobs SET state='failed'`)
	if q := kick(); len(q) != 0 {
		t.Fatalf("queued again: %v", q)
	}
	e.d.Exec(`DELETE FROM jobs`)
	c.Resting = func(FileRow) bool { return true }
	if q := kick(); len(q) != 0 {
		t.Fatalf("resting drive: %v", q)
	}
	c.Resting = nil
	if err := run(cc.ID); err != nil {
		t.Fatal(err)
	}
	e.d.Exec(`DELETE FROM jobs`)
	if q := kick(); len(q) != 0 {
		t.Fatalf("done, yet queued: %v", q)
	}
}
