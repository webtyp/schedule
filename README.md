# webtyp.com/schedule
<img src="docs/img/badges.svg">

Isomorphic periodic task declarations (`Task`, `When`, `Cron`) and `Runner` for server (SQL via `orm`) and browser (`indexdb` via `orm`).

Modules never start a `Runner`: `appkit` does (server and page). A module only declares its tasks via `schedule.Scheduled` (`Tasks() []schedule.Task`) on the server or `browser.Module.Tasks` in the browser.

## Browser behaviour

- **Runs only while the page is open** with an active session; work that cannot wait for someone to open the app belongs on the server.
- **Last run storage:** persisted in the device database (`scheduled_task` table). When the app works offline (`withDevice`), it shares that database; otherwise it uses a dedicated `indexdb` database `"<app>-schedule"`. If the user clears site data, the task waits for its next scheduled time.
- **Single-tab ownership:** `Runner` checks `Lock.TryLock("schedule")` before each round so only the tab that owns the device runs browser tasks; if that tab closes, another tab takes over on the next round.
