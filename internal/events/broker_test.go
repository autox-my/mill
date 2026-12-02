package events_test

import (
	"testing"
	"time"

	"github.com/autox-my/mill/internal/events"
)

func TestBroker_PublishReplayAndFilter(t *testing.T) {
	b := events.NewBroker(4)

	e1 := b.Publish(events.Event{Type: "slice.created", SliceID: "S-01", Repo: "org/a"})
	e2 := b.Publish(events.Event{Type: "slice.updated", SliceID: "S-02", Repo: "org/b"})
	e3 := b.Publish(events.Event{Type: "run.recorded", SliceID: "S-01", Repo: "org/a", Verdict: "GREEN"})

	if e1.Seq != 1 || e2.Seq != 2 || e3.Seq != 3 {
		t.Fatalf("unexpected seqs: %d %d %d", e1.Seq, e2.Seq, e3.Seq)
	}

	replay, ch, cancel := b.Subscribe(1, events.Filter{SliceID: "S-01"})
	defer cancel()

	if len(replay) != 1 || replay[0].Seq != 3 {
		t.Fatalf("expected replay [seq=3], got %+v", replay)
	}

	// Non-matching live event should not arrive.
	b.Publish(events.Event{Type: "slice.updated", SliceID: "S-02", Repo: "org/b"})
	// Matching live event should arrive.
	b.Publish(events.Event{Type: "slice.blocked", SliceID: "S-01", Repo: "org/a"})

	select {
	case got := <-ch:
		if got.Type != "slice.blocked" || got.Seq != 5 {
			t.Fatalf("unexpected live event: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for live event")
	}
}
