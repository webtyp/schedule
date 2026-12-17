package tests

import (
	"testing"

	indexdb "webtyp.com/indexdb/frontend"
	"webtyp.com/orm"
	"webtyp.com/schedule"
	"webtyp.com/time"
)

type wasmTimer struct{}

func (wasmTimer) Stop() bool { return true }

func TestRunner_WasmIndexDB(t *testing.T) {
	z := santiago(t)
	conn, err := indexdb.New("schedule_wasm_test_db", &schedule.ScheduledTask{})
	if err != nil {
		t.Fatal(err)
	}
	db := orm.New(conn)
	now := mustAt(t, z, "2026-06-15", 10, 0)

	if err := db.Create(&schedule.ScheduledTask{
		Name:      "wasm_overdue",
		LastRunAt: now - 2*time.Hour,
	}); err != nil {
		t.Fatal(err)
	}

	var runs int
	r := &schedule.Runner{
		DB:    db,
		Zone:  z,
		Now:   func() time.Unix { return now },
		After: func(ms int, fn func()) time.Timer { return wasmTimer{} },
		Tasks: []schedule.Task{
			{
				Name: "wasm_overdue",
				When: schedule.Cron("0 * * * *"),
				Run: func(u time.Unix) error {
					runs++
					return nil
				},
			},
		},
	}
	if err := r.Start(); err != nil {
		t.Fatal(err)
	}
	defer r.Stop()

	if runs != 1 {
		t.Errorf("wasm runs = %d, want 1", runs)
	}
}
