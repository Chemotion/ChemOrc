package backup

import (
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// cronIntervalStart and cronIntervalDays are the window CronInterval walks:
// two years, from a fixed day, in UTC (no daylight saving gaps).
var cronIntervalStart = time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC)

const cronIntervalDays = 2 * 366

// CronInterval is the longest time between two runs of the five-field cron
// expression expr (minute, hour, day of month, month, day of week; numbers,
// *, lists, ranges and steps, as core.ValidateCronExpression accepts them): the
// time a backup made on that schedule may be old just before the next run.
// 0 when expr can't be read or runs less than twice in two years.
func CronInterval(expr string) time.Duration {
	sets, err := core.ParseCronExpression(expr)
	if err != nil {
		return 0
	}
	fields := strings.Fields(expr)
	minutes, hours, days, months, weekdays := sets[0], sets[1], sets[2], sets[3], sets[4]
	if weekdays[7] {
		weekdays[0] = true // 7 is Sunday too
	}
	var times []time.Duration // the runs of a matching day
	for h := 0; h <= 23; h++ {
		for m := 0; m <= 59; m++ {
			if hours[h] && minutes[m] {
				times = append(times, time.Duration(h)*time.Hour+time.Duration(m)*time.Minute)
			}
		}
	}
	// cron: when day of month and day of week are both restricted, a day
	// matching either runs; otherwise both must match
	either := fields[2] != "*" && fields[4] != "*"
	var longest time.Duration
	var previous time.Time
	runs := 0
	for d := 0; d < cronIntervalDays && len(times) > 0; d++ {
		day := cronIntervalStart.AddDate(0, 0, d)
		if !months[int(day.Month())] {
			continue
		}
		dom, dow := days[day.Day()], weekdays[int(day.Weekday())]
		if (either && !dom && !dow) || (!either && (!dom || !dow)) {
			continue
		}
		for _, t := range times {
			at := day.Add(t)
			if runs > 0 && at.Sub(previous) > longest {
				longest = at.Sub(previous)
			}
			previous = at
			runs++
		}
	}
	if runs < 2 {
		return 0
	}
	return longest
}
