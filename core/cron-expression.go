package core

import (
	"strconv"
	"strings"
	"unicode"
)

// cronFields are the five fields of a cron expression, in order, with the
// values each may take (0 and 7 are both Sunday).
var cronFields = [5]struct {
	name   string
	lo, hi int
}{{"minute", 0, 59}, {"hour", 0, 23}, {"day of the month", 1, 31}, {"month", 1, 12}, {"day of the week", 0, 7}}

// ValidateCronExpression checks that cron is five fields of numbers, *,
// lists, ranges and steps, each within the values the field may take: what
// chemOrc writes into a crontab line and into chem_orc.yml.
func ValidateCronExpression(cron string) error {
	_, err := ParseCronExpression(cron)
	return err
}

// ParseCronExpression reads a five-field cron expression into the set of
// values each field allows.
func ParseCronExpression(cron string) (sets [5]map[int]bool, err error) {
	// a line break or other control character would end the crontab line
	// early and start another one
	if strings.IndexFunc(cron, unicode.IsControl) >= 0 {
		return sets, ToError("cron expression must not contain control characters (such as a line break)")
	}
	fields := strings.Fields(cron)
	if len(fields) != len(cronFields) {
		return sets, ToError("cron expression must have exactly 5 fields")
	}
	for i, field := range fields {
		for _, r := range field {
			if !((r >= '0' && r <= '9') || r == '*' || r == ',' || r == '-' || r == '/') {
				return sets, ToError("invalid character in cron expression: %c. Only digits, asterisks, commas, hyphens, and slashes are allowed.", r)
			}
		}
		f := cronFields[i]
		values, ok := cronField(field, f.lo, f.hi)
		if !ok {
			return sets, ToError("invalid %s in cron expression: %s. It takes values from %d to %d.", f.name, field, f.lo, f.hi)
		}
		sets[i] = values
	}
	return sets, nil
}

// cronField reads one field of a cron expression into the set of values
// from lo to hi it allows.
func cronField(field string, lo, hi int) (map[int]bool, bool) {
	allowed := map[int]bool{}
	for item := range strings.SplitSeq(field, ",") {
		rangePart, stepPart, hasStep := strings.Cut(item, "/")
		step := 1
		if hasStep {
			n, err := strconv.Atoi(stepPart)
			if err != nil || n < 1 {
				return nil, false
			}
			step = n
		}
		from, to := lo, hi
		if rangePart != "*" {
			a, b, isRange := strings.Cut(rangePart, "-")
			var err error
			if from, err = strconv.Atoi(a); err != nil {
				return nil, false
			}
			to = from
			if isRange {
				if to, err = strconv.Atoi(b); err != nil {
					return nil, false
				}
			} else if hasStep {
				to = hi // "5/15": from 5 on
			}
		}
		if from < lo || to > hi || from > to {
			return nil, false
		}
		for v := from; v <= to; v += step {
			allowed[v] = true
		}
	}
	return allowed, true
}
