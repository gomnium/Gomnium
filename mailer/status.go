package mailer

// FailureKind is safe to persist/log. Raw SMTP replies may contain secrets or PII.
type FailureKind string

const (
	Transient      FailureKind = "transient"
	Permanent      FailureKind = "permanent"
	Uncertain      FailureKind = "uncertain"
	Authentication FailureKind = "authentication"
	Security       FailureKind = "security"
)

// Failure intentionally contains no raw server/network diagnostics. Code is an
// SMTP reply code where available. Uncertain means acceptance cannot be known.
type Failure struct {
	Kind FailureKind
	Code int
}

func (f *Failure) Error() string {
	if f == nil {
		return "mailer: submission failed"
	}
	switch f.Kind {
	case Transient, Permanent, Uncertain, Authentication, Security:
		return "mailer: submission failed (" + string(f.Kind) + ")"
	}
	return "mailer: submission failed"
}
