package schedule

import "webtyp.com/model"

// ScheduledTaskModel persists the last run instant of each scheduled task so restarts and page reloads
// can catch up without repeating missed runs.
var ScheduledTaskModel = model.Definition{
	Name: "scheduled_task",
	Fields: model.Fields{
		{Name: "name", Type: model.Text(), DB: &model.FieldDB{PK: true}},
		{Name: "last_run_at", Type: model.UnixTime(), NotNull: true},
	},
}
