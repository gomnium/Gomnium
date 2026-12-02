package gocron

import (
	"context"
	"testing"
	"time"

	"github.com/gomnium/gomnium/scheduler"
)

func TestTimezoneAndCalendarBoundaries(t *testing.T) {
	vienna, err := time.LoadLocation("Europe/Vienna")
	must(t, err)
	at := scheduler.TimeOfDay{Hour: 2, Minute: 30}
	cases := []struct {
		name     string
		location *time.Location
		now      time.Time
		schedule scheduler.Schedule
		want     []string
	}{
		{"UTC default", nil, time.Date(2026, 3, 28, 12, 0, 0, 0, time.UTC), scheduler.DailyAt(at), []string{"2026-03-29T02:30:00Z", "2026-03-30T02:30:00Z"}},
		{"Daily spring gap", vienna, time.Date(2026, 3, 28, 12, 0, 0, 0, vienna), scheduler.DailyAt(at), []string{"2026-03-30T02:30:00+02:00", "2026-03-31T02:30:00+02:00"}},
		{"Weekly spring gap", vienna, time.Date(2026, 3, 28, 12, 0, 0, 0, vienna), scheduler.WeeklyAt(at, time.Sunday), []string{"2026-04-05T02:30:00+02:00", "2026-04-12T02:30:00+02:00"}},
		{"Monthly spring gap", vienna, time.Date(2026, 3, 28, 12, 0, 0, 0, vienna), scheduler.MonthlyAt(at, 29), []string{"2026-04-29T02:30:00+02:00", "2026-05-29T02:30:00+02:00"}},
		{"Cron spring gap", vienna, time.Date(2026, 3, 28, 12, 0, 0, 0, vienna), scheduler.Cron("30 2 * * *"), []string{"2026-03-30T02:30:00+02:00", "2026-03-31T02:30:00+02:00"}},
		{"Daily fall fold", vienna, time.Date(2026, 10, 24, 12, 0, 0, 0, vienna), scheduler.DailyAt(at), []string{"2026-10-25T02:30:00+01:00", "2026-10-26T02:30:00+01:00"}},
		{"Cron fall fold", vienna, time.Date(2026, 10, 24, 12, 0, 0, 0, vienna), scheduler.Cron("30 2 * * *"), []string{"2026-10-25T02:30:00+02:00", "2026-10-26T02:30:00+01:00", "2026-10-27T02:30:00+01:00"}},
		{"Short month", vienna, time.Date(2026, 1, 31, 12, 0, 0, 0, vienna), scheduler.MonthlyAt(at, 31), []string{"2026-03-31T02:30:00+02:00", "2026-05-31T02:30:00+02:00"}},
		{"Leap day", time.UTC, time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC), scheduler.Cron("30 2 29 2 *"), []string{"2028-02-29T02:30:00Z", "2032-02-29T02:30:00Z"}},
		{"Elapsed duration across DST", vienna, time.Date(2026, 3, 28, 12, 0, 0, 0, vienna), scheduler.Interval(24 * time.Hour), []string{"2026-03-29T13:00:00+02:00", "2026-03-30T13:00:00+02:00"}},
		{"Weekly days", time.UTC, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), scheduler.WeeklyAt(scheduler.TimeOfDay{Hour: 8}, time.Friday, time.Monday, time.Friday), []string{"2026-01-02T08:00:00Z", "2026-01-05T08:00:00Z"}},
		{"Every second day", time.UTC, time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), scheduler.DailySchedule{Every: 2, At: at}, []string{"2026-01-03T02:30:00Z", "2026-01-05T02:30:00Z"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, _ := makeProvider(t, Options{Location: tc.location}, tc.now)
			id, err := p.Add(scheduler.JobSpec{Schedule: tc.schedule}, func(context.Context) error { return nil })
			must(t, err)
			must(t, p.Start())
			times, err := p.jobs[id].job.NextRuns(len(tc.want))
			must(t, err)
			if len(times) != len(tc.want) {
				t.Fatalf("times: %v", times)
			}
			for i, at := range times {
				if got := at.Format(time.RFC3339); got != tc.want[i] {
					t.Errorf("run %d: %s; want %s", i, got, tc.want[i])
				}
			}
		})
	}
}

func TestScheduleOptionsAreOwned(t *testing.T) {
	p, _ := makeProvider(t, Options{}, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	days := []time.Weekday{time.Friday}
	months := []int{15}
	weekID, err := p.Add(scheduler.JobSpec{Schedule: scheduler.WeeklySchedule{Every: 1, Days: days, At: scheduler.TimeOfDay{Hour: 8}}}, func(context.Context) error { return nil })
	must(t, err)
	monthID, err := p.Add(scheduler.JobSpec{Schedule: scheduler.MonthlySchedule{Every: 1, Days: months, At: scheduler.TimeOfDay{Hour: 8}}}, func(context.Context) error { return nil })
	must(t, err)
	days[0] = time.Monday
	months[0] = 1
	must(t, p.Start())
	week, err := p.Job(weekID)
	must(t, err)
	month, err := p.Job(monthID)
	must(t, err)
	if week.NextRun.Weekday() != time.Friday || month.NextRun.Day() != 15 {
		t.Fatal(week, month)
	}
}

func TestMissedOnceIsNotReplayed(t *testing.T) {
	p, clock := makeProvider(t, Options{}, time.Now())
	ran := make(chan struct{}, 1)
	id, err := p.Add(scheduler.JobSpec{Schedule: scheduler.OnceAt(clock.Now().Add(time.Second))}, func(context.Context) error { ran <- struct{}{}; return nil })
	must(t, err)
	clock.Advance(time.Hour)
	must(t, p.Start())
	info, err := p.Job(id)
	must(t, err)
	if !info.NextRun.IsZero() || info.RunCount != 0 {
		t.Fatal(info)
	}
	select {
	case <-ran:
		t.Fatal("replayed a missed one-time job")
	default:
	}
	must(t, p.Remove(id))
}
