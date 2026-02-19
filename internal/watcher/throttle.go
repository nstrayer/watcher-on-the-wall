package watcher

import (
	"context"
	"sync"
	"time"
)

// Debouncer accumulates commit events and fires after a quiet period.
type Debouncer struct {
	wait    time.Duration
	mu      sync.Mutex
	events  []CommitEvent
	timer   *time.Timer
	handler func([]CommitEvent)
}

// NewDebouncer creates a Debouncer that fires handler after wait duration
// of silence.
func NewDebouncer(wait time.Duration, handler func([]CommitEvent)) *Debouncer {
	if wait == 0 {
		wait = 30 * time.Second
	}
	return &Debouncer{
		wait:    wait,
		handler: handler,
	}
}

// Add adds a commit event. The debounce timer resets on each call.
func (d *Debouncer) Add(event CommitEvent) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.events = append(d.events, event)

	if d.timer != nil {
		d.timer.Stop()
	}
	d.timer = time.AfterFunc(d.wait, d.fire)
}

// fire is called when the debounce timer expires.
func (d *Debouncer) fire() {
	d.mu.Lock()
	events := d.events
	d.events = nil
	d.mu.Unlock()

	if len(events) > 0 {
		d.handler(events)
	}
}

// Flush immediately fires any accumulated events.
func (d *Debouncer) Flush() {
	d.mu.Lock()
	if d.timer != nil {
		d.timer.Stop()
	}
	d.mu.Unlock()

	d.fire()
}

// Throttle dispatches commit events according to the throttle strategy.
// For "every-commit", events are forwarded immediately.
// For "debounce", events are accumulated and forwarded after a quiet period.
type Throttle struct {
	strategy string
	debounce *Debouncer
	handler  func([]CommitEvent)
}

// NewThrottle creates a Throttle with the given strategy and quiet period.
func NewThrottle(strategy string, wait time.Duration, handler func([]CommitEvent)) *Throttle {
	t := &Throttle{
		strategy: strategy,
		handler:  handler,
	}
	if strategy == "debounce" {
		t.debounce = NewDebouncer(wait, handler)
	}
	return t
}

// Handle processes a commit event according to the throttle strategy.
func (t *Throttle) Handle(_ context.Context, event CommitEvent) {
	switch t.strategy {
	case "every-commit":
		t.handler([]CommitEvent{event})
	case "debounce":
		t.debounce.Add(event)
	default:
		// Default to debounce behavior.
		if t.debounce == nil {
			t.debounce = NewDebouncer(30*time.Second, t.handler)
		}
		t.debounce.Add(event)
	}
}

// Flush flushes any pending debounced events.
func (t *Throttle) Flush() {
	if t.debounce != nil {
		t.debounce.Flush()
	}
}
