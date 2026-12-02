package scheduler

import (
	"errors"
	"math"
	"testing"
	"time"
)

func TestSchedules(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	at := TimeOfDay{Hour: 12, Minute: 30, Second: 5}
	for _, s := range []Schedule{Interval(time.Nanosecond), Cron("* * * * *"), CronWithSeconds("* * * * * *"), DailyAt(at), WeeklyAt(at, time.Sunday), MonthlyAt(at, 1, 31), OnceAt(now.Add(time.Second)), DailySchedule{Every: 2, At: at}, WeeklySchedule{Every: 3, At: at, Days: []time.Weekday{time.Monday}}, MonthlySchedule{Every: 2, At: at, Days: []int{15}}} {
		if err := Validate(s, now); err != nil {
			t.Fatal(err)
		}
		if s.Kind() < IntervalKind || s.Kind() > OnceKind {
			t.Error(s.Kind())
		}
	}
	var ptr *DailySchedule
	invalid := []Schedule{nil, ptr, &IntervalSchedule{Every: time.Hour}, Interval(0), Interval(-1), Cron(""), DailySchedule{}, DailySchedule{Every: 1001}, DailySchedule{Every: math.MaxUint}, DailyAt(TimeOfDay{Hour: -1}), DailyAt(TimeOfDay{Hour: 24}), DailyAt(TimeOfDay{Minute: -1}), DailyAt(TimeOfDay{Minute: 60}), DailyAt(TimeOfDay{Second: -1}), DailyAt(TimeOfDay{Second: 60}), WeeklySchedule{}, WeeklyAt(at), WeeklyAt(at, -1), WeeklyAt(at, 7), MonthlySchedule{}, MonthlyAt(at), MonthlyAt(at, 0), MonthlyAt(at, 32), OnceAt(time.Time{}), OnceAt(now), OnceAt(now.Add(-time.Second))}
	for _, s := range invalid {
		if err := Validate(s, now); !errors.Is(err, ErrInvalidSchedule) {
			t.Errorf("%#v: %v", s, err)
		}
	}
	days := []time.Weekday{time.Monday}
	weekly := WeeklyAt(at, days...).(WeeklySchedule)
	days[0] = time.Friday
	if weekly.Days[0] != time.Monday {
		t.Fatal("weekday alias")
	}
	monthdays := []int{15}
	monthly := MonthlyAt(at, monthdays...).(MonthlySchedule)
	monthdays[0] = 2
	if monthly.Days[0] != 15 {
		t.Fatal("month day alias")
	}
	// Ensure the sealed marker methods have the same implementations on all values.
	for _, s := range []Schedule{Interval(time.Second), Cron("* * * * *"), DailyAt(at), weekly, monthly, OnceAt(now)} {
		s.schedule()
	}
}

func FuzzValidateSchedule(f *testing.F) {
	f.Add(1, 12, 30, 0, 15)
	f.Add(-1, 24, 60, -1, 32)
	f.Fuzz(func(t *testing.T, every, hour, minute, second, day int) {
		now := time.Unix(0, 0)
		_ = Validate(MonthlySchedule{Every: uint(every), At: TimeOfDay{hour, minute, second}, Days: []int{day}}, now)
	})
}
