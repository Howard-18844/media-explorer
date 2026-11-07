package events

import (
	"testing"
	"time"
)

func recv(t *testing.T, ch <-chan Event) Event {
	t.Helper()
	select {
	case e, ok := <-ch:
		if !ok {
			t.Fatal("channel closed")
		}
		return e
	case <-time.After(time.Second):
		t.Fatal("timeout")
	}
	return Event{}
}

func TestBus_FanOut(t *testing.T) {
	b := NewBus()
	c1, u1 := b.Subscribe()
	c2, u2 := b.Subscribe()
	defer u2()
	b.Publish(Event{Type: "thumb", Data: 7})
	if e := recv(t, c1); e.Type != "thumb" || e.Data != 7 {
		t.Fatalf("c1 got %+v", e)
	}
	if e := recv(t, c2); e.Type != "thumb" {
		t.Fatalf("c2 got %+v", e)
	}
	u1()
	if _, ok := <-c1; ok {
		t.Fatal("c1 should be closed")
	}
	b.Publish(Event{Type: "dir"})
	if e := recv(t, c2); e.Type != "dir" {
		t.Fatalf("c2 got %+v", e)
	}
}

func TestBus_SlowSubscriberDoesNotBlock(t *testing.T) {
	b := NewBus()
	slow, u := b.Subscribe()
	defer u()
	done := make(chan struct{})
	go func() {
		for i := 0; i < 1000; i++ {
			b.Publish(Event{Type: "thumb", Data: i})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Publish blocked")
	}
	if n := len(slow); n != 64 {
		t.Fatalf("buffered %d, want 64", n)
	}
}

func TestBus_UnsubscribeIdempotent(t *testing.T) {
	b := NewBus()
	_, u := b.Subscribe()
	u()
	u()
	b.Publish(Event{Type: "x"})
}
