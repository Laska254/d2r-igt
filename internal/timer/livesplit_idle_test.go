package timer

import (
	"testing"
	"time"
)

// A wake-up that changes nothing sends nothing and keeps the connection usable.
func TestWakeWithoutChangeSendsNothing(t *testing.T) {
	f := listenFake(t, "127.0.0.1:0")
	l, _, _, _ := startLiveSplitClient(t, f.addr())
	c := f.accept(t)
	c.expect(t, lsResume)
	l.changed <- struct{}{}
	for len(l.changed) > 0 {
		time.Sleep(time.Millisecond)
	}
	l.SetLoading(true)
	c.expect(t, lsPause)
}
