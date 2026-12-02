package scheduler

// RunOutcome describes the latest completed task, independently of failure history.
type RunOutcome uint8

const (
	OutcomeUnknown   RunOutcome = iota // No task has completed.
	OutcomeSuccess                     // The task returned nil, even if cancellation was signalled.
	OutcomeFailed                      // The task returned an application error or panicked.
	OutcomeCancelled                   // The task reported the cancellation of its execution context.
)

// String returns a stable diagnostic name, or "unknown" for an unrecognized value.
func (o RunOutcome) String() string {
	switch o {
	case OutcomeSuccess:
		return "success"
	case OutcomeFailed:
		return "failed"
	case OutcomeCancelled:
		return "cancelled"
	default:
		return "unknown"
	}
}

// MaxErrorMessageBytes bounds each retained failure message, after formatting.
// Providers store valid UTF-8 and must not retain the original unbounded string.
const MaxErrorMessageBytes = 2048
