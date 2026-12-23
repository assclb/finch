package desktop

import (
	"context"
	"time"
)

// taskSlot coordinates generational background work bound to a single UI state
// slot. Starting a newer request or switching live connections automatically
// discards stale callbacks before they can mutate UI state.
type taskSlot struct {
	gen uint64
}

// invalidate advances the generation so any in-flight work for this slot is
// ignored when it finishes.
func (s *taskSlot) invalidate() { s.gen++ }

// run executes work in a background goroutine with an optional timeout derived
// from the current connection context, then runs the returned UI callback only
// if the live connection and slot generation still match.
func (s *taskSlot) run(a *App, timeout time.Duration, work func(context.Context) func()) {
	if a == nil || a.live == nil || work == nil {
		return
	}
	s.gen++
	gen := s.gen
	l := a.live
	l.job(func() func() {
		ctx := l.ctx
		if timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(l.ctx, timeout)
			defer cancel()
		}
		apply := work(ctx)
		return func() {
			if a.live != l || s.gen != gen || apply == nil {
				return
			}
			apply()
		}
	})
}
