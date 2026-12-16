package schedule

import (
	"webtyp.com/fmt"
	"webtyp.com/orm"
	"webtyp.com/time"
)

const (
	msgTaskFailed = "schedule: a task failed, it runs again at its next time:"
	lockName      = "schedule"
	maxSleep      = time.Hour
)

// Runner runs tasks at their times and remembers each one's last run in db (table scheduled_task).
type Runner struct {
	DB    *orm.DB
	Zone  time.Zone
	Log   func(...any)
	Lock  Lock                         // nil = always runs here (the server)
	Tasks []Task                       // tasks to run
	Now   func() time.Unix             // nil = time.NowUnix
	After func(int, func()) time.Timer // nil = time.AfterFunc

	timer   time.Timer
	stopped bool
}

// Start checks names, catches up, and schedules the next run; errors only for a wrong setup.
func (r *Runner) Start() error {
	if r.DB == nil {
		return fmt.Err("schedule: DB is required")
	}
	for i := 0; i < len(r.Tasks); i++ {
		t := r.Tasks[i]
		if t.Name == "" {
			return fmt.Err("schedule: task name is required")
		}
		if t.When == nil {
			return fmt.Err("schedule: task", t.Name, "has nil When")
		}
		if t.Run == nil {
			return fmt.Err("schedule: task", t.Name, "has nil Run")
		}
		for j := i + 1; j < len(r.Tasks); j++ {
			if r.Tasks[j].Name == t.Name {
				return fmt.Err("schedule: two tasks are named", t.Name)
			}
		}
	}

	r.stopped = false
	if len(r.Tasks) == 0 {
		return nil
	}
	r.round()
	return nil
}

// Stop cancels the pending timer (e.g. when the page closes the session).
func (r *Runner) Stop() {
	r.stopped = true
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
}

func (r *Runner) now() time.Unix {
	if r.Now != nil {
		return r.Now()
	}
	return time.NowUnix()
}

func (r *Runner) after(ms int, fn func()) time.Timer {
	if r.After != nil {
		return r.After(ms, fn)
	}
	return time.AfterFunc(ms, fn)
}

func (r *Runner) log(args ...any) {
	if r.Log != nil {
		r.Log(args...)
	}
}

func (r *Runner) round() {
	if r.stopped {
		return
	}
	now := r.now()

	if r.Lock != nil {
		ok, err := r.Lock.TryLock(lockName)
		if err != nil {
			r.log(msgTaskFailed, lockName, err)
			r.scheduleAt(now + time.Minute)
			return
		}
		if !ok {
			r.scheduleAt(now + time.Minute)
			return
		}
	}

	var earliest time.Unix
	for i := 0; i < len(r.Tasks); i++ {
		t := r.Tasks[i]
		next := r.runOne(t, now)
		if next > 0 && (earliest == 0 || next < earliest) {
			earliest = next
		}
	}

	if earliest == 0 {
		earliest = now + maxSleep
	}
	r.scheduleAt(earliest)
}

func (r *Runner) runOne(t Task, now time.Unix) time.Unix {
	var rec ScheduledTask
	err := r.DB.Query(&rec).Where(ScheduledTask_.Name).Eq(t.Name).ReadOne()
	if err != nil {
		// Never run before: record now so it waits for Next(now).
		if createErr := r.DB.Create(&ScheduledTask{Name: t.Name, LastRunAt: now}); createErr != nil {
			r.log(msgTaskFailed, t.Name, createErr)
		}
		return t.When.Next(now, r.Zone)
	}

	due := t.When.Next(rec.LastRunAt, r.Zone)
	if due == 0 || due > now {
		return due
	}

	// Record last_run_at before running so two consecutive starts do not duplicate it.
	rec.LastRunAt = now
	if updateErr := r.DB.Update(&rec, orm.Eq(ScheduledTask_.Name, t.Name)); updateErr != nil {
		r.log(msgTaskFailed, t.Name, updateErr)
		return t.When.Next(now, r.Zone)
	}
	if runErr := t.Run(now); runErr != nil {
		r.log(msgTaskFailed, t.Name, runErr)
	}
	return t.When.Next(now, r.Zone)
}

func (r *Runner) scheduleAt(target time.Unix) {
	if r.stopped {
		return
	}
	now := r.now()
	wait := target - now
	if wait < time.Minute {
		// If already due or less than a second, wait at least 1s to avoid tight spin.
		if wait < 1 {
			wait = 1
		}
	}
	if wait > maxSleep {
		wait = maxSleep
	}
	ms := int(wait) * 1000
	r.timer = r.after(ms, r.round)
}
