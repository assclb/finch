package desktop

import (
	"context"
	"testing"
	"time"
)

func TestTaskSlotDiscardsStaleAndSwitchedCallbacks(t *testing.T) {
	a, tt := connected(t, &emojiFeed{})
	t.Cleanup(a.CloseMedia)
	waitJobs(t, a, tt, 0)

	var slot taskSlot
	releaseFirst := make(chan struct{})
	var applied []string

	slot.run(a, time.Second, func(context.Context) func() {
		<-releaseFirst
		return func() { applied = append(applied, "first") }
	})
	slot.run(a, time.Second, func(context.Context) func() {
		return func() { applied = append(applied, "second") }
	})
	waitJobs(t, a, tt, 1)
	close(releaseFirst)
	waitJobs(t, a, tt, 0)

	if len(applied) != 1 || applied[0] != "second" {
		t.Fatalf("expected only latest generation callback, got %v", applied)
	}

	// Invalidating before completion drops the callback cleanly.
	releaseThird := make(chan struct{})
	slot.run(a, time.Second, func(context.Context) func() {
		<-releaseThird
		return func() { applied = append(applied, "third") }
	})
	slot.invalidate()
	close(releaseThird)
	waitJobs(t, a, tt, 0)

	if len(applied) != 1 {
		t.Fatalf("expected invalidated callback to be dropped, got %v", applied)
	}
}
