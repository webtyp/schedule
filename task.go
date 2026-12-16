package schedule

import "webtyp.com/time"

// Task is periodic work a module declares; appkit runs it (server or page), never the module itself.
type Task struct {
	Name string                    // unique in the module: its last run is remembered as "<module>.<Name>"
	When When                      // how often: schedule.Cron("0 3 * * *"), or a When of the module's own
	Run  func(now time.Unix) error // the work; an error is logged and the task runs again at its next time
}

// Scheduled is what a built server module implements to have tasks (capability by type assertion, like
// crud.Module in appkit/backend/build.go).
type Scheduled interface {
	Tasks() []Task
}

// Lock lets one place run the tasks: in the browser, the tab that owns the device (same shape as dbsync.TabLock).
type Lock interface {
	TryLock(name string) (bool, error)
}
