package tests

import (
	"strings"
	"testing"

	"webtyp.com/schedule"
	"webtyp.com/time"
)

func santiago(t *testing.T) time.Zone {
	t.Helper()
	z, err := time.LoadZone("America/Santiago")
	if err != nil {
		t.Fatal(err)
	}
	return z
}

func mustAt(t *testing.T, z time.Zone, date string, hour, min int) time.Unix {
	t.Helper()
	u, err := z.At(date, hour*60+min)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestCron_CrontaskCases(t *testing.T) {
	z := santiago(t)
	base := mustAt(t, z, "2026-06-15", 10, 0) // Monday 2026-06-15 10:00

	cases := []struct {
		expr string
		want string
	}{
		{"* * * * *", "2026-06-15 10:01"},
		{"*/2 * * * *", "2026-06-15 10:02"},
		{"*/10 * * * *", "2026-06-15 10:10"},
		{"* * * * */2", "2026-06-15 10:01"}, // Monday=1, */2 is 0,2,4,6 -> Tuesday 2026-06-16 00:00? Wait: */2 on 0..6 is 0,2,4,6!
		{"5,8,9 */2 2,3 * */2", "2026-06-16 00:05"},
		{"* 5-11 2-30/2 * *", "2026-06-16 05:00"},
		{"1,2,5-8 * * */3 *", "2026-07-01 00:01"},
	}

	// Fix expectation for "* * * * */2" (0=Sun, 2=Tue, 4=Thu, 6=Sat): from Monday 2026-06-15 10:00 -> Tuesday 2026-06-16 00:00.
	cases[3].want = "2026-06-16 00:00"

	for _, tc := range cases {
		w := schedule.Cron(tc.expr)
		got := z.DateTime(w.Next(base, z))
		if got != tc.want {
			t.Errorf("Cron(%q).Next(%s) = %s, want %s", tc.expr, z.DateTime(base), got, tc.want)
		}
	}
}

func TestCron_InvalidExpressionsPanicWithExpr(t *testing.T) {
	bad := []string{
		"* * * * * *",
		"0-70 * * * *",
		"* 0-30 * * *",
		"* * 0-10 * *",
		"* * 0,1,2 * *",
		"* * 1-40/2 * *",
		"* * ab/2 * *",
		"* * * 1-15 *",
		"* * * * 7,8,9",
		"1 2 3 4 5 6",
		"* 1,2/10 * * *",
		"* * 1,2,3,1-15/10 * *",
		"a b c d e",
		"61 * * * *",
		"* * *",
		"a * * * *",
		"5-1 * * * *",
		"0 0 30 2 *",
	}

	for _, expr := range bad {
		func(e string) {
			defer func() {
				r := recover()
				if r == nil {
					t.Errorf("Cron(%q) did not panic", e)
					return
				}
				msg, ok := r.(string)
				if !ok {
					if err, isErr := r.(error); isErr {
						msg = err.Error()
					}
				}
				if !strings.Contains(msg, e) {
					t.Errorf("Cron(%q) panic = %q, want expression in message", e, msg)
				}
			}()
			schedule.Cron(expr)
		}(expr)
	}
}

func TestCron_SantiagoDailyAndDST(t *testing.T) {
	z := santiago(t)
	daily := schedule.Cron("0 3 * * *")

	// Before 03:00 -> same day 03:00
	before := mustAt(t, z, "2026-06-15", 2, 59)
	if got := z.DateTime(daily.Next(before, z)); got != "2026-06-15 03:00" {
		t.Errorf("before 03:00: got %s, want 2026-06-15 03:00", got)
	}

	// At/after 03:00 -> next day 03:00
	at := mustAt(t, z, "2026-06-15", 3, 0)
	if got := z.DateTime(daily.Next(at, z)); got != "2026-06-16 03:00" {
		t.Errorf("at 03:00: got %s, want 2026-06-16 03:00", got)
	}

	// DST start in Santiago: 2026-09-06 (00:00 jumps to 01:00)
	dstStartBefore := mustAt(t, z, "2026-09-06", 2, 0)
	if got := z.DateTime(daily.Next(dstStartBefore, z)); got != "2026-09-06 03:00" {
		t.Errorf("DST start 03:00: got %s, want 2026-09-06 03:00", got)
	}
	// Skipped hour (00:30 on 2026-09-06 does not exist -> runs at 01:00, first existing minute)
	midnightCron := schedule.Cron("30 0 * * *")
	dstStartEve := mustAt(t, z, "2026-09-05", 23, 59)
	if got := z.DateTime(midnightCron.Next(dstStartEve, z)); got != "2026-09-06 01:00" {
		t.Errorf("DST start skipped hour: got %s, want 2026-09-06 01:00", got)
	}

	// DST end in Santiago: 2026-04-04 23:00..23:59 repeats (clocks fall back at 00:00 -> 23:00)
	dstEndBefore := mustAt(t, z, "2026-04-05", 2, 0)
	if got := z.DateTime(daily.Next(dstEndBefore, z)); got != "2026-04-05 03:00" {
		t.Errorf("DST end 03:00: got %s, want 2026-04-05 03:00", got)
	}
	// Repeated hour: 23:00 on 2026-04-04 must run only once
	lateCron := schedule.Cron("0 23 * * *")
	first2300 := mustAt(t, z, "2026-04-04", 23, 0)
	nextAfterFirst := lateCron.Next(first2300, z)
	if got := z.DateTime(nextAfterFirst); got != "2026-04-05 23:00" {
		t.Errorf("DST end repeated hour: got %s, want 2026-04-05 23:00", got)
	}
}

func TestCron_WeekdaysAndCalendarEdgeCases(t *testing.T) {
	z := santiago(t)

	// Monday and Thursday at 07:30
	monThu := schedule.Cron("30 7 * * 1,4")
	monBefore := mustAt(t, z, "2026-06-15", 7, 0) // Monday
	if got := z.DateTime(monThu.Next(monBefore, z)); got != "2026-06-15 07:30" {
		t.Errorf("Mon before: got %s, want 2026-06-15 07:30", got)
	}
	monAfter := mustAt(t, z, "2026-06-15", 8, 0) // Monday
	if got := z.DateTime(monThu.Next(monAfter, z)); got != "2026-06-18 07:30" {
		t.Errorf("Mon after: got %s, want 2026-06-18 07:30", got)
	}
	sun := mustAt(t, z, "2026-06-14", 12, 0) // Sunday
	if got := z.DateTime(monThu.Next(sun, z)); got != "2026-06-15 07:30" {
		t.Errorf("Sun: got %s, want 2026-06-15 07:30", got)
	}

	// 31st of month from February -> March 31
	day31 := schedule.Cron("0 6 31 * *")
	feb := mustAt(t, z, "2026-02-10", 0, 0)
	if got := z.DateTime(day31.Next(feb, z)); got != "2026-03-31 06:00" {
		t.Errorf("day 31 from Feb: got %s, want 2026-03-31 06:00", got)
	}

	// Feb 29 from non-leap year 2026 -> 2028-02-29
	leap := schedule.Cron("0 4 29 2 *")
	jan2026 := mustAt(t, z, "2026-01-01", 0, 0)
	if got := z.DateTime(leap.Next(jan2026, z)); got != "2028-02-29 04:00" {
		t.Errorf("Feb 29 from 2026: got %s, want 2028-02-29 04:00", got)
	}

	// Both day-of-month (15) and day-of-week (1=Monday) restricted: runs on either
	either := schedule.Cron("0 0 15 * 1")
	// 2026-06-10 is Wednesday: next Monday is 2026-06-15 (also 15th); from 2026-06-16 (Tue) -> next Monday 2026-06-22
	tue := mustAt(t, z, "2026-06-16", 10, 0)
	if got := z.DateTime(either.Next(tue, z)); got != "2026-06-22 00:00" {
		t.Errorf("either (Mon): got %s, want 2026-06-22 00:00", got)
	}
	// From 2026-07-13 (Monday 10:00) -> Wednesday 2026-07-15 00:00
	monJul := mustAt(t, z, "2026-07-13", 10, 0)
	if got := z.DateTime(either.Next(monJul, z)); got != "2026-07-15 00:00" {
		t.Errorf("either (15th): got %s, want 2026-07-15 00:00", got)
	}
}
