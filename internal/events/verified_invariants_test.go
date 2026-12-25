package events_test

import (
	"sync"
	"testing"
	"time"

	"github.com/autox-my/mill/internal/events"
)

func TestVerified_SlowAndDisconnectedSubscribersNeverBlockOrRace(t *testing.T) {
	b := events.NewBroker(64)

	// Slow subscriber that never drains its channel.
	_, _, cancelSlow := b.Subscribe(0, events.Filter{})
	defer cancelSlow()
	// Double-cancel safety check on a separate subscriber.
	_, chClosed, cancelTwice := b.Subscribe(0, events.Filter{})
	cancelTwice()
	cancelTwice()
	if _, ok := <-chClosed; ok {
		t.Fatal("expected canceled subscriber channel to be closed")
	}

	var wg sync.WaitGroup
	// Concurrent publishers.
	for p := 0; p < 4; p++ {
		wg.Add(1)
		go func(pid int) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				b.Publish(events.Event{
					Type:    "slice.updated",
					SliceID: "S-1",
					Repo:    "autox-my/mill",
				})
			}
		}(p)
	}
	// Concurrent short-lived subscribers that connect, read briefly, and disconnect.
	for s := 0; s < 8; s++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, ch, cancel := b.Subscribe(0, events.Filter{Repo: "autox-my/mill"})
			defer cancel()
			timer := time.NewTimer(5 * time.Millisecond)
			defer timer.Stop()
			for {
				select {
				case _, ok := <-ch:
					if !ok {
						return
					}
				case <-timer.C:
					return
				}
			}
		}()
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("broker Publish blocked on slow/disconnected subscribers")
	}
}
