package tests

import (
	"errors"
	"strings"
	"testing"

	"webtyp.com/ddl"
	"webtyp.com/orm"
	"webtyp.com/schedule"
	"webtyp.com/schedule/migrate"
	"webtyp.com/storage/mem"
	"webtyp.com/time"
)

type fakeTimer struct {
	fn      func()
	stopped bool
}

func (f *fakeTimer) Stop() bool {
	was := !f.stopped
	f.stopped = true
	return was
}

type stubLock struct {
	allow bool
}

func (l stubLock) TryLock(string) (bool, error) {
	return l.allow, nil
}

func newTestDB(t *testing.T) *orm.DB {
	t.Helper()
	return orm.New(mem.New())
}

func TestMigrate_CreatesTables(t *testing.T) {
	tables, err := ddl.Capture([]ddl.Step{{Name: "schedule", Run: migrate.Migrate}})
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if len(tables) != 1 || tables[0].Model.ModelName() != (&schedule.ScheduledTask{}).ModelName() {
		t.Fatalf("got tables %+v, want [scheduled_task]", tables)
	}
}

func TestRunner_CatchUpNeverRunErrorDuplicateAndLock(t *testing.T) {
	z := santiago(t)
	db := newTestDB(t)
	now := mustAt(t, z, "2026-06-15", 10, 0)

	// Seed overdue task ("overdue") with last_run_at 2 hours ago
	if err := db.Create(&schedule.ScheduledTask{
		Name:      "overdue",
		LastRunAt: now - 2*time.Hour,
	}); err != nil {
		t.Fatal(err)
	}

	var overdueRuns, neverRuns, failRuns, afterFailRuns int
	var logged []string
	var lastTimer *fakeTimer

	r := &schedule.Runner{
		DB:   db,
		Zone: z,
		Log: func(args ...any) {
			var parts []string
			for _, a := range args {
				switch v := a.(type) {
				case string:
					parts = append(parts, v)
				case error:
					parts = append(parts, v.Error())
				}
			}
			logged = append(logged, strings.Join(parts, " "))
		},
		Now: func() time.Unix { return now },
		After: func(ms int, fn func()) time.Timer {
			lastTimer = &fakeTimer{fn: fn}
			return lastTimer
		},
		Tasks: []schedule.Task{
			{
				Name: "overdue",
				When: schedule.Cron("0 * * * *"),
				Run: func(u time.Unix) error {
					overdueRuns++
					return nil
				},
			},
			{
				Name: "never",
				When: schedule.Cron("0 3 * * *"),
				Run: func(u time.Unix) error {
					neverRuns++
					return nil
				},
			},
			{
				Name: "failing",
				When: schedule.Cron("* * * * *"),
				Run: func(u time.Unix) error {
					failRuns++
					return errors.New("boom")
				},
			},
			{
				Name: "afterfail",
				When: schedule.Cron("* * * * *"),
				Run: func(u time.Unix) error {
					afterFailRuns++
					return nil
				},
			},
		},
	}

	// Seed failing and afterfail as overdue too
	if err := db.Create(&schedule.ScheduledTask{Name: "failing", LastRunAt: now - 2*time.Minute}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&schedule.ScheduledTask{Name: "afterfail", LastRunAt: now - 2*time.Minute}); err != nil {
		t.Fatal(err)
	}

	if err := r.Start(); err != nil {
		t.Fatal(err)
	}
	defer r.Stop()

	if overdueRuns != 1 {
		t.Errorf("overdueRuns = %d, want 1", overdueRuns)
	}
	if neverRuns != 0 {
		t.Errorf("neverRuns = %d, want 0 (never-run task must wait for Next(now))", neverRuns)
	}
	if failRuns != 1 || afterFailRuns != 1 {
		t.Errorf("failRuns=%d afterFailRuns=%d, want 1 and 1", failRuns, afterFailRuns)
	}
	if len(logged) != 1 || !strings.Contains(logged[0], "failing") || !strings.Contains(logged[0], "boom") {
		t.Errorf("logged = %v, want error log for failing", logged)
	}
	if lastTimer == nil {
		t.Fatal("expected timer to be scheduled")
	}

	// Advance fake clock 1 minute and fire timer -> failing and afterfail run again
	now += time.Minute
	lastTimer.fn()
	if failRuns != 2 || afterFailRuns != 2 {
		t.Errorf("after timer: failRuns=%d afterFailRuns=%d, want 2 and 2", failRuns, afterFailRuns)
	}

	// Duplicate name returns error
	dup := &schedule.Runner{
		DB:   db,
		Zone: z,
		Tasks: []schedule.Task{
			{Name: "dup", When: schedule.Cron("* * * * *"), Run: func(time.Unix) error { return nil }},
			{Name: "dup", When: schedule.Cron("* * * * *"), Run: func(time.Unix) error { return nil }},
		},
	}
	if err := dup.Start(); err == nil || !strings.Contains(err.Error(), "schedule: two tasks are named") {
		t.Errorf("duplicate Start err = %v, want 'schedule: two tasks are named'", err)
	}

	// Lock returning false -> nothing runs
	var lockedRuns int
	db2 := newTestDB(t)
	if err := db2.Create(&schedule.ScheduledTask{Name: "locked", LastRunAt: now - 2*time.Hour}); err != nil {
		t.Fatal(err)
	}
	locked := &schedule.Runner{
		DB:    db2,
		Zone:  z,
		Lock:  stubLock{allow: false},
		Now:   func() time.Unix { return now },
		After: func(ms int, fn func()) time.Timer { return &fakeTimer{fn: fn} },
		Tasks: []schedule.Task{
			{Name: "locked", When: schedule.Cron("* * * * *"), Run: func(time.Unix) error { lockedRuns++; return nil }},
		},
	}
	if err := locked.Start(); err != nil {
		t.Fatal(err)
	}
	defer locked.Stop()
	if lockedRuns != 0 {
		t.Errorf("lockedRuns = %d, want 0", lockedRuns)
	}
}
