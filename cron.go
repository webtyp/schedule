// cron parser adapted from github.com/cdvelop/crontask@6e802ea (MIT)
package schedule

import (
	"webtyp.com/calendar"
	"webtyp.com/fmt"
	"webtyp.com/time"
)

// Cron is the When of a five-field crontab expression in the installation's zone:
// minute (0–59) hour (0–23) day of month (1–31) month (1–12) day of week (0–6, Sunday = 0).
// Each field: *, a number, a range a-b, a list a,b,c and a step */n or a-b/n. As in every cron, when both
// day fields are restricted the task runs on either; when one is *, only the other counts.
// Cron skips months that do not have the requested day (e.g. 31 in February).
// It panics on a malformed or never-matching expression, naming it: a wrong literal fails when the app starts, not at 3 a.m.
//
//	schedule.Cron("0 3 * * *")         // every day at 03:00
//	schedule.Cron("30 7 * * 1,4")      // Monday and Thursday at 07:30
//	schedule.Cron("0 6 1 * *")         // the 1st of every month at 06:00
//	schedule.Cron("0 4 2 1 *")         // January 2nd at 04:00
//	schedule.Cron("*/15 8-18 * * 1-5") // every 15 minutes, 8:00–18:45, Monday to Friday
func Cron(expr string) When {
	c, err := parseCron(expr)
	if err != nil {
		panic(fmt.Sprintf("schedule: invalid cron %q: %s", expr, err.Error()))
	}
	utc, err := time.LoadZone("UTC")
	if err != nil {
		panic(fmt.Sprintf("schedule: cron %q: %s", expr, err.Error()))
	}
	if c.Next(time.DateUTC(2026, 1, 1, 0, 0, 0), utc) == 0 {
		panic(fmt.Sprintf("schedule: cron %q never matches", expr))
	}
	return c
}

type cronSchedule struct {
	minute            [60]bool
	hour              [24]bool
	day               [32]bool
	month             [13]bool
	weekday           [7]bool
	dayRestricted     bool
	weekdayRestricted bool
}

func (c cronSchedule) dayMatches(day, weekday int) bool {
	if c.dayRestricted && !c.weekdayRestricted {
		return c.day[day]
	}
	if c.weekdayRestricted && !c.dayRestricted {
		return c.weekday[weekday]
	}
	return c.day[day] || c.weekday[weekday]
}

func (c cronSchedule) Next(after time.Unix, zone time.Zone) time.Unix {
	dateStr := zone.Date(after)
	y, m, d := parseDateParts(dateStr)
	mins := zone.Minutes(after)
	h := mins / 60
	mi := mins % 60

	// Start at the next local minute after `after`.
	mi++
	if mi >= 60 {
		mi = 0
		h++
	}
	if h >= 24 {
		h = 0
		y, m, d = nextDay(y, m, d)
	}

	maxYear := y + 5
	for y <= maxYear {
		if !c.month[m] {
			m++
			if m > 12 {
				m = 1
				y++
			}
			d = 1
			h = 0
			mi = 0
			continue
		}
		if d > calendar.DaysInMonth(y, m) {
			m++
			if m > 12 {
				m = 1
				y++
			}
			d = 1
			h = 0
			mi = 0
			continue
		}
		wd := calendar.Weekday(y, m, d)
		if !c.dayMatches(d, wd) {
			d++
			h = 0
			mi = 0
			continue
		}
		if !c.hour[h] {
			h++
			mi = 0
			if h >= 24 {
				h = 0
				d++
			}
			continue
		}
		if !c.minute[mi] {
			mi++
			if mi >= 60 {
				mi = 0
				h++
			}
			if h >= 24 {
				h = 0
				d++
			}
			continue
		}

		dateFmt := formatDateParts(y, m, d)
		cand, err := zone.At(dateFmt, h*60+mi)
		if err == nil {
			if zone.Date(cand) != dateFmt || zone.Minutes(cand) != h*60+mi {
				// Skipped DST hour: run at the first existing minute after the jump (next hour :00).
				if h+1 < 24 {
					adj, adjErr := zone.At(dateFmt, (h+1)*60)
					if adjErr == nil && adj > after {
						return adj
					}
				}
			} else if cand > after {
				return cand
			}
		}

		// Repeated DST hour where cand <= after: advance 1 minute.
		mi++
		if mi >= 60 {
			mi = 0
			h++
		}
		if h >= 24 {
			h = 0
			d++
		}
	}
	return 0
}

func parseCron(s string) (cronSchedule, error) {
	var c cronSchedule
	parts, ok := splitFields(s)
	if !ok {
		return c, fmt.Err("must have five fields")
	}
	if _, err := parsePart(parts[0], 0, 59, c.minute[:]); err != nil {
		return c, err
	}
	if _, err := parsePart(parts[1], 0, 23, c.hour[:]); err != nil {
		return c, err
	}
	dayRes, err := parsePart(parts[2], 1, 31, c.day[:])
	if err != nil {
		return c, err
	}
	if _, err := parsePart(parts[3], 1, 12, c.month[:]); err != nil {
		return c, err
	}
	wdRes, err := parsePart(parts[4], 0, 6, c.weekday[:])
	if err != nil {
		return c, err
	}
	c.dayRestricted = dayRes
	c.weekdayRestricted = wdRes
	return c, nil
}

func splitFields(s string) ([5]string, bool) {
	var out [5]string
	count := 0
	i := 0
	n := len(s)
	for i < n {
		for i < n && isSpace(s[i]) {
			i++
		}
		if i >= n {
			break
		}
		start := i
		for i < n && !isSpace(s[i]) {
			i++
		}
		if count >= 5 {
			return out, false
		}
		out[count] = s[start:i]
		count++
	}
	return out, count == 5
}

func isSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func parsePart(s string, min, max int, dst []bool) (bool, error) {
	if s == "*" {
		for i := min; i <= max; i++ {
			dst[i] = true
		}
		return false, nil
	}

	slash := indexByte(s, '/')
	if slash >= 0 {
		left := s[:slash]
		stepStr := s[slash+1:]
		step, ok := parseUint(stepStr)
		if !ok || step <= 0 {
			return false, fmt.Err("invalid step", stepStr)
		}
		localMin := min
		localMax := max
		if left != "*" {
			a, b, ok := parseRange(left, min, max)
			if !ok {
				return false, fmt.Err("invalid range", left)
			}
			localMin = a
			localMax = b
		}
		for i := localMin; i <= localMax; i += step {
			dst[i] = true
		}
		return countTrue(dst, min, max) < (max - min + 1), nil
	}

	// Comma-separated list of numbers or ranges.
	i := 0
	for {
		comma := indexByteFrom(s, ',', i)
		var tok string
		if comma < 0 {
			tok = s[i:]
		} else {
			tok = s[i:comma]
		}
		if tok == "" {
			return false, fmt.Err("empty item in", s)
		}
		if indexByte(tok, '-') >= 0 {
			a, b, ok := parseRange(tok, min, max)
			if !ok {
				return false, fmt.Err("invalid range", tok)
			}
			for v := a; v <= b; v++ {
				dst[v] = true
			}
		} else {
			v, ok := parseUint(tok)
			if !ok || v < min || v > max {
				return false, fmt.Err("out of range", tok)
			}
			dst[v] = true
		}
		if comma < 0 {
			break
		}
		i = comma + 1
	}

	cnt := countTrue(dst, min, max)
	if cnt == 0 {
		return false, fmt.Err("empty field", s)
	}
	return cnt < (max - min + 1), nil
}

func countTrue(dst []bool, min, max int) int {
	cnt := 0
	for i := min; i <= max; i++ {
		if dst[i] {
			cnt++
		}
	}
	return cnt
}

func parseRange(s string, min, max int) (int, int, bool) {
	dash := indexByte(s, '-')
	if dash <= 0 || dash >= len(s)-1 {
		return 0, 0, false
	}
	a, ok1 := parseUint(s[:dash])
	b, ok2 := parseUint(s[dash+1:])
	if !ok1 || !ok2 || a < min || b > max || a > b {
		return 0, 0, false
	}
	return a, b, true
}

func parseUint(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	v := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		v = v*10 + int(c-'0')
	}
	return v, true
}

func indexByte(s string, b byte) int {
	return indexByteFrom(s, b, 0)
}

func indexByteFrom(s string, b byte, start int) int {
	for i := start; i < len(s); i++ {
		if s[i] == b {
			return i
		}
	}
	return -1
}

func parseDateParts(dateStr string) (int, int, int) {
	y, _ := parseUint(dateStr[0:4])
	m, _ := parseUint(dateStr[5:7])
	d, _ := parseUint(dateStr[8:10])
	return y, m, d
}

func formatDateParts(y, m, d int) string {
	return fmt.Sprintf("%04d-%02d-%02d", y, m, d)
}

func nextDay(y, m, d int) (int, int, int) {
	d++
	if d > calendar.DaysInMonth(y, m) {
		d = 1
		m++
		if m > 12 {
			m = 1
			y++
		}
	}
	return y, m, d
}
