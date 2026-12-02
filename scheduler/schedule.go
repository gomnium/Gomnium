package scheduler

import (
	"fmt"
	"time"
)

// ScheduleKind identifies a supported schedule without provider-specific types.
type ScheduleKind uint8

const (
	IntervalKind ScheduleKind = iota + 1
	CronKind
	DailyKind
	WeeklyKind
	MonthlyKind
	OnceKind
)

// String returns a stable schedule name, or "unknown" for an invalid value.
func (k ScheduleKind) String() string {
	switch k {
	case IntervalKind:
		return "interval"
	case CronKind:
		return "cron"
	case DailyKind:
		return "daily"
	case WeeklyKind:
		return "weekly"
	case MonthlyKind:
		return "monthly"
	case OnceKind:
		return "once"
	default:
		return "unknown"
	}
}

// Schedule is one of this package's six schedule value types. Use values, not
// pointers. Validation occurs at Add; providers validate cron syntax with their
// scheduling engine. Schedules contain no shared mutable builder state.
type Schedule interface {
	Kind() ScheduleKind
	schedule()
}

// TimeOfDay is a local wall-clock time with second precision (no leap seconds).
type TimeOfDay struct{ Hour, Minute, Second int }

// IntervalSchedule measures elapsed time; it is independent of wall-clock DST.
type IntervalSchedule struct{ Every time.Duration }

// CronSchedule uses exactly five fields, or six with IncludeSeconds.
type CronSchedule struct {
	Expression     string
	IncludeSeconds bool
}

// DailySchedule selects a local time at a positive interval of calendar days.
type DailySchedule struct {
	Every uint // Calendar days; must be positive.
	At    TimeOfDay
}

// WeeklySchedule selects weekdays and a local time at a calendar-week interval.
type WeeklySchedule struct {
	Every uint // Calendar weeks; must be positive.
	Days  []time.Weekday
	At    TimeOfDay
}

// MonthlySchedule selects month days and a local time at a calendar-month interval.
type MonthlySchedule struct {
	Every uint  // Calendar months; must be positive.
	Days  []int // Days 1..31; missing days in shorter months are skipped.
	At    TimeOfDay
}

// OnceSchedule selects one future absolute instant.
type OnceSchedule struct{ At time.Time }

func (IntervalSchedule) Kind() ScheduleKind { return IntervalKind }
func (CronSchedule) Kind() ScheduleKind     { return CronKind }
func (DailySchedule) Kind() ScheduleKind    { return DailyKind }
func (WeeklySchedule) Kind() ScheduleKind   { return WeeklyKind }
func (MonthlySchedule) Kind() ScheduleKind  { return MonthlyKind }
func (OnceSchedule) Kind() ScheduleKind     { return OnceKind }
func (IntervalSchedule) schedule()          {}
func (CronSchedule) schedule()              {}
func (DailySchedule) schedule()             {}
func (WeeklySchedule) schedule()            {}
func (MonthlySchedule) schedule()           {}
func (OnceSchedule) schedule()              {}

// Interval schedules elapsed durations, first running one interval after Start.
func Interval(every time.Duration) Schedule { return IntervalSchedule{Every: every} }

// Cron uses exactly five fields, without descriptors or timezone prefixes.
func Cron(expression string) Schedule { return CronSchedule{Expression: expression} }

// CronWithSeconds explicitly selects exactly six fields, beginning with seconds.
func CronWithSeconds(expression string) Schedule {
	return CronSchedule{Expression: expression, IncludeSeconds: true}
}

// DailyAt runs every calendar day at a local time in the provider's timezone.
func DailyAt(at TimeOfDay) Schedule { return DailySchedule{Every: 1, At: at} }

// WeeklyAt runs on the selected weekdays each week. It snapshots days.
func WeeklyAt(at TimeOfDay, days ...time.Weekday) Schedule {
	return WeeklySchedule{Every: 1, At: at, Days: append([]time.Weekday(nil), days...)}
}

// MonthlyAt runs on the selected days each month. It snapshots days.
func MonthlyAt(at TimeOfDay, days ...int) Schedule {
	return MonthlySchedule{Every: 1, At: at, Days: append([]int(nil), days...)}
}

// OnceAt selects an absolute instant, which must be in the future at Add.
func OnceAt(at time.Time) Schedule { return OnceSchedule{At: at} }

// Validate checks provider-neutral constraints relative to now. Cron parsing is
// the provider's responsibility. Nil, pointer and unsupported schedules fail.
func Validate(schedule Schedule, now time.Time) error {
	invalid := func(field string) error { return fmt.Errorf("%w: %s", ErrInvalidSchedule, field) }
	calendar := func(every uint, at TimeOfDay) error {
		// Bound calendar arithmetic to a useful, portable range. This also avoids
		// overflow inside engines converting uint intervals to int/date fields.
		if every == 0 || every > 1000 {
			return invalid("calendar interval must be 1..1000")
		}
		if at.Hour < 0 || at.Hour > 23 || at.Minute < 0 || at.Minute > 59 || at.Second < 0 || at.Second > 59 {
			return invalid("time of day")
		}
		return nil
	}
	switch s := schedule.(type) {
	case IntervalSchedule:
		if s.Every <= 0 {
			return invalid("interval must be positive")
		}
	case CronSchedule:
		if s.Expression == "" {
			return invalid("cron expression")
		}
	case DailySchedule:
		return calendar(s.Every, s.At)
	case WeeklySchedule:
		if err := calendar(s.Every, s.At); err != nil {
			return err
		}
		if len(s.Days) == 0 {
			return invalid("weekdays required")
		}
		for _, day := range s.Days {
			if day < time.Sunday || day > time.Saturday {
				return invalid("weekday")
			}
		}
	case MonthlySchedule:
		if err := calendar(s.Every, s.At); err != nil {
			return err
		}
		if len(s.Days) == 0 {
			return invalid("month days required")
		}
		for _, day := range s.Days {
			if day < 1 || day > 31 {
				return invalid("month day")
			}
		}
	case OnceSchedule:
		if !s.At.After(now) {
			return invalid("one-time instant must be in the future")
		}
	default:
		return invalid("unsupported schedule value")
	}
	return nil
}
