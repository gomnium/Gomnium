package gocron

import (
	"fmt"
	"slices"
	"strings"
	"time"

	engine "github.com/go-co-op/gocron/v2"
	"github.com/gomnium/gomnium/scheduler"
)

func definition(schedule scheduler.Schedule, now time.Time) (engine.JobDefinition, error) {
	if err := scheduler.Validate(schedule, now); err != nil {
		return nil, err
	}
	atTimes := func(at scheduler.TimeOfDay) engine.AtTimes {
		return engine.NewAtTimes(engine.NewAtTime(uint(at.Hour), uint(at.Minute), uint(at.Second)))
	}
	switch s := schedule.(type) {
	case scheduler.IntervalSchedule:
		return engine.DurationJob(s.Every), nil
	case scheduler.CronSchedule:
		fields := strings.Fields(s.Expression)
		count := 5
		if s.IncludeSeconds {
			count = 6
		}
		if len(fields) != count || strings.Contains(s.Expression, "=") {
			return nil, fmt.Errorf("%w: cron requires exactly %d fields without timezone prefixes", scheduler.ErrInvalidSchedule, count)
		}
		return engine.CronJob(s.Expression, s.IncludeSeconds), nil
	case scheduler.DailySchedule:
		return engine.DailyJob(s.Every, atTimes(s.At)), nil
	case scheduler.WeeklySchedule:
		days := slices.Clone(s.Days)
		return engine.WeeklyJob(s.Every, engine.NewWeekdays(days[0], days[1:]...), atTimes(s.At)), nil
	case scheduler.MonthlySchedule:
		days := slices.Clone(s.Days)
		return engine.MonthlyJob(s.Every, engine.NewDaysOfTheMonth(days[0], days[1:]...), atTimes(s.At)), nil
	default: // Validate accepted only the six concrete value types.
		once := schedule.(scheduler.OnceSchedule)
		return engine.OneTimeJob(engine.OneTimeJobStartDateTime(once.At)), nil
	}
}
