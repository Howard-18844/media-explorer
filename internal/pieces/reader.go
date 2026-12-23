package pieces

import (
	"context"
	"io"
	"os"
	"time"
)

// Reader gives one piece to a viewer, as it is being written if need be.
type Reader struct {
	s  *Streamer
	st *stream
	p  *piece
}

// Start is the moment (ms) of the first picture.
func (r *Reader) Start() int64 { return r.p.start }

// Mime is the type of the stream with its codecs.
func (r *Reader) Mime() string { return r.p.head.mime }

// Head is what a player needs before the first piece.
func (r *Reader) Head() []byte { return r.p.head.bytes }

// End waits until the piece is complete and returns where the next begins;
// last when there is none.
func (r *Reader) End(ctx context.Context) (end int64, last bool, err error) {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	for !r.p.done {
		if err := r.wait(ctx); err != nil {
			return 0, false, err
		}
	}
	return r.p.end, r.p.last, nil
}

// wait releases the lock until something changed. It fails when the piece
// will not be finished.
func (r *Reader) wait(ctx context.Context) error {
	if r.p.gone {
		return io.ErrUnexpectedEOF
	}
	news := r.st.news
	r.s.mu.Unlock()
	defer r.s.mu.Lock()
	select {
	case <-news:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-r.s.ctx.Done():
		return r.s.ctx.Err()
	}
}

// Copy writes the piece (without its head) to w, calling flush whenever it
// has to wait for more.
func (r *Reader) Copy(ctx context.Context, w io.Writer, flush func()) error {
	f, err := os.Open(r.p.path)
	if err != nil {
		return err
	}
	defer f.Close()
	at := int64(0)
	for {
		r.s.mu.Lock()
		for r.p.size == at && !r.p.done {
			if err := r.wait(ctx); err != nil {
				r.s.mu.Unlock()
				return err
			}
		}
		size, done := r.p.size, r.p.done
		r.s.mu.Unlock()
		if size == at && done {
			return nil
		}
		n, err := io.Copy(w, io.NewSectionReader(f, at, size-at))
		at += n
		if err != nil {
			return err
		}
		if at != size {
			return io.ErrUnexpectedEOF
		}
		flush()
	}
}

// Close lets the piece be deleted when its time comes.
func (r *Reader) Close() {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	r.p.readers--
	r.p.used = time.Now()
	r.st.used = r.p.used
}
