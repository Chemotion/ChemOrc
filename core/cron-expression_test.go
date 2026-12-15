package core

import (
	"strings"
	"testing"
)

func TestValidateCronExpressionChecksEachField(t *testing.T) {
	for _, good := range []string{
		"0 2 * * *", "59 23 31 12 7", "0 0 1 1 0", "*/15 * * * *", "0 8-18/2 * * 1-5", "0,30 4 1,15 * *",
	} {
		if err := ValidateCronExpression(good); err != nil {
			t.Errorf("%q is refused: %v", good, err)
		}
	}
	for bad, field := range map[string]string{
		"61 * * * *":                   "minute",
		"0 24 * * *":                   "hour",
		"0 0 0 * *":                    "day of the month",
		"0 0 32 * *":                   "day of the month",
		"0 0 * 13 *":                   "month",
		"0 0 * * 8":                    "day of the week",
		"*/0 * * * *":                  "minute",
		"30-10 * * * *":                "minute",
		"1,,2 * * * *":                 "minute",
		"0 - * * *":                    "hour",
		"0 99999999999999999999 * * *": "hour",
		"0 2 * *":                      "5 fields",
		"0 2 * * mon":                  "invalid character",
	} {
		if err := ValidateCronExpression(bad); err == nil || !strings.Contains(err.Error(), field) {
			t.Errorf("%q: got %v, want an error about %q", bad, err, field)
		}
	}
}
