package logger

import (
	"sync"
	"testing"
	"time"
)

func TestTimer(t *testing.T) {
	if (Timer{}).Elapsed() != 0 {
		t.Fatal("zero timer")
	}
	timer := StartTimer()
	if timer.start.IsZero() || timer.Elapsed() < 0 {
		t.Fatal("invalid timer")
	}
	// A known earlier monotonic start verifies that Elapsed measures from start.
	timer.start = timer.start.Add(-time.Hour)
	first := timer.Elapsed()
	if first < time.Hour || timer.Elapsed() < first {
		t.Fatal("timer reset")
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			if timer.Elapsed() < first {
				t.Error("elapsed time went backwards")
			}
		})
	}
	wg.Wait()
}
