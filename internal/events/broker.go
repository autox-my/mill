// Package events provides a zero-dependency in-process pub/sub ring buffer for live mill board events.
package events

import (
	"sync"
	"time"
)

const defaultRingSize = 256

// Event represents a single board or run-ledger mutation broadcast over SSE.
type Event struct {
	Seq       int64     `json:"seq"`
	Type      string    `json:"type"`
	SliceID   string    `json:"slice_id,omitempty"`
	Repo      string    `json:"repo,omitempty"`
	State     string    `json:"state,omitempty"`
	Verdict   string    `json:"verdict,omitempty"`
	Actor     string    `json:"actor,omitempty"`
	Message   string    `json:"message,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

// Filter restricts which events a subscriber receives.
type Filter struct {
	SliceID string
	Repo    string
}

func (f Filter) matches(ev Event) bool {
	if f.SliceID != "" && ev.SliceID != f.SliceID {
		return false
	}
	if f.Repo != "" && ev.Repo != f.Repo {
		return false
	}
	return true
}

type subscriber struct {
	filter Filter
	ch     chan Event
}

// Broker fans out published events to active subscribers and keeps a bounded ring buffer for replay.
type Broker struct {
	mu       sync.RWMutex
	nextSeq  int64
	ringSize int
	ring     []Event
	subs     map[*subscriber]struct{}
}

// NewBroker constructs a Broker with the given ring buffer capacity (defaults to 256).
func NewBroker(ringSize int) *Broker {
	if ringSize <= 0 {
		ringSize = defaultRingSize
	}
	return &Broker{
		ringSize: ringSize,
		ring:     make([]Event, 0, ringSize),
		subs:     make(map[*subscriber]struct{}),
	}
}

// Publish assigns a monotonic sequence number and timestamp, records the event, and notifies matching subscribers.
func (b *Broker) Publish(ev Event) Event {
	if b == nil {
		return ev
	}
	b.mu.Lock()
	b.nextSeq++
	ev.Seq = b.nextSeq
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	if len(b.ring) >= b.ringSize {
		copy(b.ring, b.ring[1:])
		b.ring[len(b.ring)-1] = ev
	} else {
		b.ring = append(b.ring, ev)
	}
	for sub := range b.subs {
		if !sub.filter.matches(ev) {
			continue
		}
		select {
		case sub.ch <- ev:
		default:
			// Drop oldest buffered event on slow consumer so publishers never block.
			select {
			case <-sub.ch:
			default:
			}
			select {
			case sub.ch <- ev:
			default:
			}
		}
	}
	b.mu.Unlock()
	return ev
}

// Subscribe returns any buffered matching events with Seq > afterSeq, a live event channel, and an unsubscribe function.
func (b *Broker) Subscribe(afterSeq int64, filter Filter) ([]Event, <-chan Event, func()) {
	if b == nil {
		ch := make(chan Event)
		close(ch)
		return nil, ch, func() {}
	}
	sub := &subscriber{
		filter: filter,
		ch:     make(chan Event, 32),
	}
	b.mu.Lock()
	var replay []Event
	if afterSeq > 0 {
		for _, ev := range b.ring {
			if ev.Seq > afterSeq && filter.matches(ev) {
				replay = append(replay, ev)
			}
		}
	}
	b.subs[sub] = struct{}{}
	b.mu.Unlock()

	cancel := func() {
		b.mu.Lock()
		if _, ok := b.subs[sub]; ok {
			delete(b.subs, sub)
			close(sub.ch)
		}
		b.mu.Unlock()
	}
	return replay, sub.ch, cancel
}
