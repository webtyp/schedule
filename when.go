package schedule

import "webtyp.com/time"

// When says the first instant after `after` at which the task runs, in the installation's zone (App.Timezone).
// Cron covers the usual cadences; a module with a cadence cron cannot say implements When.
type When interface {
	Next(after time.Unix, zone time.Zone) time.Unix
}
