package logger

import "time"

// Timer measures elapsed time without resetting or emitting logs. Values returned
// by StartTimer retain Go's monotonic clock. A Timer can be copied and read
// concurrently; the zero value reports zero elapsed time.
type Timer struct{ start time.Time }

// StartTimer starts an independent duration measurement without background work.
func StartTimer() Timer { return Timer{start: time.Now()} }

// Elapsed returns time since construction. Repeated calls measure from the same
// start, so later logs include the total duration rather than resetting it.
func (t Timer) Elapsed() time.Duration {
	if t.start.IsZero() {
		return 0
	}
	return time.Since(t.start)
}
