package tracker

import (
	"sync"
	"testing"
)

// New Offline Characters are found by a goroutine other than the Check loop,
// so StartRun and Observe must be safe to call at the same time (run with
// -race).
func TestStartRunAndObserveMayRunConcurrently(t *testing.T) {
	tracker := New(quietLog(), true, &lockedSink{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			tracker.StartRun(start, "Hero")
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			tracker.Observe(start.Add(StartHold*2), Screen(i%2))
		}
	}()
	wg.Wait()
}

// lockedSink is a Sink that is safe for concurrent use and keeps nothing.
type lockedSink struct{ mu sync.Mutex }

func (s *lockedSink) SetLoading(bool) { s.mu.Lock(); s.mu.Unlock() }
func (s *lockedSink) StartRun(bool)   { s.mu.Lock(); s.mu.Unlock() }
