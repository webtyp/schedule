package migrate

import (
	"webtyp.com/ddl"
	"webtyp.com/schedule"
)

// Migrate creates or updates the scheduled_task table.
func Migrate(conn ddl.Execer, compiler ddl.Compiler) error {
	return ddl.New(conn, compiler).Sync(
		&schedule.ScheduledTask{},
	)
}
