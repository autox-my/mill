//go:build counterexample

package events_test

import (
	"testing"

	"github.com/autox-my/mill/internal/events"
)

// CE-EVT-01: Broker.Publish safely handles a nil *Broker receiver, but Broker.Subscribe
// panics with a nil-pointer dereference instead of failing safely or returning a closed channel.
func TestCounterexample_NilBrokerSubscribePanics(t *testing.T) {
	var b *events.Broker
	// Publish is nil-safe:
	_ = b.Publish(events.Event{Type: "test"})

	defer func() {
		if r := recover(); r != nil {
			t.Errorf("counterexample: (*events.Broker)(nil).Subscribe panicked: %v", r)
		}
	}()
	_, _, cancel := b.Subscribe(0, events.Filter{})
	if cancel != nil {
		cancel()
	}
}
