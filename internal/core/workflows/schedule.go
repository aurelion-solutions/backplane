// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package workflows

import (
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/robfig/cron/v3"
)

var spanRe = regexp.MustCompile(`^(\d{1,9})(s|m|h|d)$`)

var spanUnits = map[string]time.Duration{"s": time.Second, "m": time.Minute, "h": time.Hour, "d": 24 * time.Hour}

// span reads 30s, 15m, 6h or 1d.
func span(text string) (time.Duration, error) {
	m := spanRe.FindStringSubmatch(text)
	if m == nil {
		return 0, fmt.Errorf("%q is no span of time: 30s, 15m, 6h, 1d", text)
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n == 0 || n > 36500 && m[2] == "d" {
		return 0, fmt.Errorf("%q is no span of time", text)
	}
	return time.Duration(n) * spanUnits[m[2]], nil
}

// nextAfter is the first moment of a schedule after a time. `every` is
// counted from the epoch, so 15m is on the quarter hours whenever it was
// set; `cron` has five fields, on UTC's clock.
func nextAfter(every, line string, after time.Time) (time.Time, error) {
	if every != "" {
		d, err := span(every)
		if err != nil {
			return time.Time{}, err
		}
		secs := int64(d / time.Second)
		return time.Unix((after.Unix()/secs+1)*secs, 0).UTC(), nil
	}
	s, err := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow).Parse(line)
	if err != nil {
		return time.Time{}, fmt.Errorf("cron %q does not read: %w", line, err)
	}
	next := s.Next(after.UTC())
	if next.IsZero() {
		return time.Time{}, fmt.Errorf("cron %q never comes round", line)
	}
	return next, nil
}
