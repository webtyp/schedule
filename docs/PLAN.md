---
PLAN: "fix: un módulo nunca arranca trabajo en segundo plano al construirse — declara tareas programadas (webtyp.com/schedule, isomórfico) y appkit las corre en el servidor y en el navegador (bug-fix-flow §2)"
EXECUTOR: local
REVIEWER: none
---

> Leer AGENTS.md en la raíz de cada repo antes de cambiar algo.
> **Ejecución local** (todos los repos están en `~/Dev/Project/webtyp/` y `~/Dev/Project/veltylabs/`; usar `replace`
> locales en `go.mod` hacia `../schedule` mientras no esté publicado). Al empezar, poner
> `[<Agente> · AAAA-MM-DD HH:MM] 🟡` al inicio del estado del paso 65 en `webtyp/docs/EXECUTION_ORDER_MASTER_PLAN.md`;
> al pasar la verificación final, cambiarlo a `✅ local · <verificación en una línea>` y detenerse. En ese archivo
> cambiar **solo** la fila 65 (volver a leerlo del disco antes de guardar: otro agente lo edita a la vez).
> Nunca push, tag ni publicar. Respetar el trabajo local de otras olas: nunca `git stash`, `git reset`,
> `git restore` ni `git checkout -- <archivo>`; nunca escribir hashes a mano en `go.mod`/`go.sum`. No preguntar a
> mitad de camino: lo que falle va a «Bloqueos» del master.

# Tareas programadas: el módulo las declara, appkit decide dónde y cuándo correrlas

Repos, en este orden: `webtyp/schedule` (este repo, ya creado con `gonew`: `go.mod`, `LICENSE`, `README.md`, `schedule.go`), `webtyp/appkitc`, `webtyp/appkit`,
`veltylabs/modules/business_calendar`, el barrido, `webtyp/devskills`, `veltylabs/mjosefa-cms`.

## Por qué

Medido (pasos 56, 61, 63, 2026-12-16): `pastdb` se corta al azar con `driver: bad connection`. El error anterior
en la misma conexión es `pq: unexpected DataRow in simple query execution` en
`SELECT "id", "enabled", "interval", "sync_day", "sync_months", "last_sync_at", "updated_at" FROM "ho…`, la lectura
de `HolidaySyncConfig`.

Causa: `business_calendar.New` (`module.go:33`) llama a `startAutoSync` (`sync_timer.go`), que a los **2 s** corre
`RunScheduledSyncIfDue` en otra goroutine con el `*orm.DB` que recibió. `dataimport.Run` construye todos los módulos
**dentro de una transacción** (`dataimport/run.go:209`, `p.Build(tx)`), así que el temporizador lee por la misma
conexión mientras la importación también la usa; `lib/pq` mezcla las dos respuestas y la conexión queda inservible.
Lo mismo pasa en cada prueba o herramienta que construye el módulo, y el temporizador descarta sus errores.

El hueco: el framework no tiene dónde declarar trabajo periódico, ni en el servidor ni en el navegador, así que cada
módulo inventa su temporizador. `appkit/backend` ya lo hace bien para sí mismo (`housekeeping`), pero no lo ofrece y
solo sabe «cada 24 h».

## Decisión de diseño (revisión del dueño)

Una sola firma para los dos lados, como toda librería webtyp (skill **isomorphic-libraries**):

- **`webtyp.com/schedule` (este repo, isomórfico):** la declaración (`Task`, `When`, frecuencias) **y** el corredor
  (`Runner`). El corredor usa solo piezas que ya corren en los dos lados: `*orm.DB` (SQL en el servidor, `indexdb`
  en el navegador) para recordar la última corrida, y `webtyp/time.AfterFunc` para despertar. Nada de etiquetas de
  compilación: el mismo código en ambos lados.
- **`appkit` (raíz de composición):** el único que sabe que el servidor está arrancando de verdad, o que la página
  abrió con una sesión. Junta las tareas de los módulos y arranca **un** `Runner` por lado, con su base y su candado.
  Un módulo **nunca** arranca su propio `Runner` ni temporizador.

### Contrato

```go
package schedule

// Task is periodic work a module declares; appkit runs it (server or page), never the module itself.
type Task struct {
	Name string                    // unique in the module: its last run is remembered as "<module>.<Name>"
	When When                      // how often: schedule.Cron("0 3 * * *"), or a When of the module's own
	Run  func(now time.Unix) error // the work; an error is logged and the task runs again at its next time
}

// When says the first instant after `after` at which the task runs, in the installation's zone (App.Timezone).
// Cron covers the usual cadences; a module with a cadence cron cannot say implements When.
type When interface {
	Next(after time.Unix, zone time.Zone) time.Unix
}

// Cron is the When of a five-field crontab expression in the installation's zone:
// minute (0–59) hour (0–23) day of month (1–31) month (1–12) day of week (0–6, Sunday = 0).
// Each field: *, a number, a range a-b, a list a,b,c and a step */n or a-b/n. As in every cron, when both
// day fields are restricted the task runs on either; when one is *, only the other counts.
// It panics on a malformed expression, naming it: a wrong literal fails when the app starts, not at 3 a.m.
//
//	schedule.Cron("0 3 * * *")      // every day at 03:00
//	schedule.Cron("30 7 * * 1,4")   // Monday and Thursday at 07:30
//	schedule.Cron("0 6 1 * *")      // the 1st of every month at 06:00
//	schedule.Cron("0 4 2 1 *")      // January 2nd at 04:00
//	schedule.Cron("*/15 8-18 * * 1-5") // every 15 minutes, 8:00–18:45, Monday to Friday
func Cron(expr string) When

// Scheduled is what a built server module implements to have tasks (capability by type assertion, like
// crud.Module in appkit/backend/build.go:331).
type Scheduled interface {
	Tasks() []Task
}

// Lock lets one place run the tasks: in the browser, the tab that owns the device (same shape as dbsync.TabLock).
type Lock interface {
	TryLock(name string) (bool, error)
}

// Runner runs tasks at their times and remembers each one's last run in db (table scheduled_task).
type Runner struct {
	DB    *orm.DB
	Zone  time.Zone
	Log   func(...any)
	Lock  Lock // nil = always runs here (the server)
	Tasks []Task
}

func (r *Runner) Start() error // checks names, catches up, schedules; errors only for a wrong setup
func (r *Runner) Stop()        // the page closes the session
```

### Dónde declara cada lado

```go
// servidor: el módulo construido (business_calendar)
func (m *Module) Tasks() []schedule.Task {
	return []schedule.Task{{Name: "holidays", When: schedule.Cron("0 3 * * *"), Run: m.syncHolidaysIfDue}}
}

// navegador: campo nuevo de appkit/browser.Module, junto a Screens
browser.Module{Name: reminders.Definition.Name, Screens: remindersui.Screens, Tasks: remindersui.Tasks}
// remindersui.Tasks(d view.BrowserDeps) []schedule.Task
```

El tipo es el mismo; cambia solo por dónde `appkit` lo encuentra, igual que las pantallas (`Screens`) y las
operaciones (`crud.Module`) ya se encuentran distinto en cada lado.

### Reglas del `Runner` (iguales en los dos lados)

- **Al arrancar:** si `When.Next(last_run_at, zone) <= now`, corre la tarea **una vez** (se pone al día tras un
  apagado o tras días con la página cerrada, D10), sin repetir las perdidas. Una tarea que nunca corrió espera a
  `Next(now)` (una tarea anual no corre el día que se instala).
- **Después:** un solo `time.AfterFunc` hasta la tarea más próxima, con tope de 1 h (se recalcula; así un cambio de
  reloj, de horario de verano o un portátil que despierta no lo desfasa).
- Anota `last_run_at` **antes** de correr (dos arranques seguidos no la duplican). Corre las tareas una tras otra.
- Si `Run` falla: `r.Log(msgTaskFailed, name, err)`, `msgTaskFailed = "schedule: a task failed, it runs again at its next time:"`.
- Con `Lock`: antes de cada ronda, `TryLock("schedule")`; si otra pestaña lo tiene, esta no corre nada y reintenta
  en la próxima ronda (si esa pestaña se cierra, otra toma el relevo).

### Lo que distingue al navegador (documentarlo en el README de `schedule`)

- Corre **solo con la página abierta** y con sesión; lo que no puede esperar a que alguien abra la app va en el
  servidor.
- La última corrida queda en la base del dispositivo: si la persona borra los datos del sitio, la tarea espera a su
  próxima hora.
- Base: la del dispositivo cuando la app trabaja sin conexión (`withDevice`, `appkit/browser/offline.go:132`); si
  no, una base `indexdb` propia `"<app>-schedule"` (solo la tabla `scheduled_task`).

## Etapa 1 — `webtyp/schedule` (este repo)

1. Borrar `schedule.go` (lo genera `gonew`, vacío). Archivos: `task.go` (`Task`, `Scheduled`, `Lock`), `when.go` (`When`), `cron.go`
   (`Cron`, ver «Copiar el intérprete de cron»), `runner.go`, `model.go` (`ScheduledTask{Name, LastRunAt}` con `definitionc`)
   y `migrate/` (tabla `scheduled_task`, patrón de `idempotency/migrate`), `lang.json`, `README.md`.
2. Pruebas primero (`tests/`, skill **testing**), con `time.LoadZone("America/Santiago")`:
   - Los casos de `TestSchedule` y `TestScheduleError` de `crontask` (ver abajo), pasados a `Cron(…).Next`.
   - `Cron("0 3 * * *").Next` antes y después de las 3:00, y en el día que empieza y el que termina el horario de
     verano de Santiago (una hora que el reloj salta corre en el minuto siguiente que existe; una hora repetida,
     una sola vez).
   - `Cron("30 7 * * 1,4")` un lunes antes/después de la hora y un domingo.
   - `Cron("0 6 31 * *")` desde febrero → 31 de marzo (cron salta los meses sin día 31: escribirlo en el comentario
     de `Cron`). `Cron("0 4 29 2 *")` desde un año no bisiesto → 29 de febrero del próximo bisiesto.
   - `Cron("0 0 15 * 1")` (los dos campos de día restringidos) → el próximo día 15 **o** lunes.
   - `Cron("61 * * * *")`, `Cron("* * *")`, `Cron("a * * * *")`, `Cron("5-1 * * * *")` → pánico con la expresión
     en el mensaje.
   - `Runner` sobre `mem.New()` con reloj falso: tarea atrasada corre una vez al arrancar; nunca corrida no corre al
     arrancar; un error se anota y no detiene las otras; nombre repetido → `Start` devuelve error
     (`"schedule: two tasks are named"`); con un `Lock` que responde `false`, no corre nada.
   - La misma prueba del `Runner` en el navegador (`wasmbrowsertest`, como las demás librerías isomórficas) sobre
     `indexdb`.
3. `gotest` verde (servidor y wasm).

### Copiar el intérprete de cron (de `cdvelop/crontask`, commit `6e802ea`)

Fuente local: `/home/cesar/Dev/Project/cdvelop/crontask` (https://github.com/cdvelop/crontask). Copiar y adaptar
**solo** esto; el resto del repo (YAML, comandos del sistema, adaptadores, `log.txt`) no entra:

- [crontab.go:217-265](../../../cdvelop/crontask/crontab.go#L217-L265) `parseSchedule`: los 5 campos y la regla
  día del mes / día de la semana (`:253-262`).
- [crontab.go:268-331](../../../cdvelop/crontask/crontab.go#L268-L331) `parsePart`: `*`, `n`, `a-b`, `a,b`, `*/n`,
  `a-b/n`.
- [crontab.go:184-210](../../../cdvelop/crontask/crontab.go#L184-L210) `job.tick`: si un minuto coincide.
- [crontab_test.go:9-74](../../../cdvelop/crontask/crontab_test.go#L9-L74) `TestSchedule`, `TestScheduleError`:
  los casos de prueba.

Adaptación obligatoria (skills **wasm**, **zero-debt**; sin biblioteca estándar):
- **Sin mapas:** cada campo es un arreglo de booleanos (`minute [60]bool`, `hour [24]bool`, `day [32]bool`,
  `month [13]bool`, `weekday [7]bool`) más dos `bool` que dicen si el campo de día del mes / de la semana fue `*`.
- **Sin `regexp`, `strings`, `strconv`, `time`, `sync`, `fmt` de Go:** partir y leer números a mano (recorrer la
  cadena) o con `webtyp/fmt`; instantes y zona con `webtyp/time` (`Zone.At`, `Zone.Minutes`, `Zone.Weekday`,
  `Zone.Date`) y fechas civiles con `webtyp/calendar` (`DaysInMonth`, `Weekday`).
- **No descartar errores:** el original ignora los de `strconv.Atoi` (`localMin, _ =`); aquí todo número inválido o
  fuera de rango hace fallar `Cron` con la expresión en el mensaje.
- **Sin goroutines ni `Ticker`:** `Cron` solo calcula. `Next(after, zone)`: empezar en el minuto siguiente a
  `after` en la hora local y avanzar saltando lo que no coincide (mes que no coincide → día 1 del mes siguiente a
  las 00:00; día → día siguiente a las 00:00; hora → hora siguiente; minuto → minuto siguiente), con tope de 5 años
  (si no hay coincidencia, como `0 0 30 2 *`, `Cron` falla al construirse: comprobarlo ahí buscando desde una
  fecha fija).
- En el commit, una línea: `cron parser adapted from github.com/cdvelop/crontask@6e802ea (MIT)`.

## Etapa 2 — `webtyp/appkitc`

Agregar `schedule` a las migraciones que toda app recibe (`migrations.go`, junto a `idempotency`:
`scheduleMigrationName = "schedule"`, `scheduleMigrationPath = "webtyp.com/schedule/migrate"`). Prueba de que el
`migrate/main.go` generado la incluye. `gotest` verde.

## Etapa 3 — `webtyp/appkit`

1. **Servidor** (`backend/build.go`): tras `buildModules`, juntar `Tasks()` de cada módulo construido que cumpla
   `schedule.Scheduled` (nombre `<módulo>.<Name>`), más `{Name: "appkit.housekeeping", When:
   schedule.Cron("30 3 * * *"), Run: keep.run}`; `schedule.Runner{DB: d.DB, Zone: d.Zone, Log: app.Log,
   Tasks: …}.Start()`. Borrar `housekeeping.daily` y su `time.AfterFunc` (el `keep.run()` al arrancar se queda).
2. **Navegador** (`browser/browser.go`): campo `Tasks func(d view.BrowserDeps) []schedule.Task` en `Module`, con
   comentario («periodic work of this module while the page is open; runs in the tab that owns the device»). Al
   abrir la sesión, si algún módulo tiene `Tasks`, un `Runner` con la base descrita arriba, `Lock: b.Device` y
   `Stop()` al cerrar la sesión (junto a `destroyLocal`, `offline.go:~283`).
3. Pruebas (`appkit/tests/`): módulo de servidor con una tarea `Cron("* * * * *")` y reloj falso → corre; módulo de
   navegador con `Tasks` → corre una vez con sesión y no corre sin ella. `gotest` verde.

## Etapa 4 — `veltylabs/modules/business_calendar`

1. Prueba roja (`tests/`): construir con `New` sobre `mem.New()` y un `HolidaySource` de prueba que cuenta
   llamadas; esperar 2,5 s; la cuenta debe ser 0 (hoy es 1).
2. Borrar `sync_timer.go` y la línea `m.startAutoSync()` de `module.go:33`.
3. `sync_schedule.go`: `Tasks()` con la tarea `holidays` del ejemplo; `syncHolidaysIfDue(now time.Unix) error`
   devuelve `nil` si `m.holidays == nil`, si no llama a `RunScheduledSyncIfDue`. En `RunScheduledSyncIfDue`, dejar de
   descartar errores (skill **zero-debt**): devolver el de `m.SyncYear(y + 1)` y el de `m.store.UpdateFields(…)`.
4. Actualizar comentarios y `docs/` que hablen del temporizador (`grep -rn "startAutoSync\|temporizador" .`).

## Etapa 5 — barrido

```bash
cd ~/Dev/Project/veltylabs/modules && grep -rn "time.AfterFunc\|NewTicker\|go func" --include=*.go . | grep -v "_test.go\|/tests/"
cd ~/Dev/Project/webtyp && grep -rn "time.AfterFunc" --include=*.go appkit
```

Cada resultado que sea trabajo **periódico** (no una espera de la interfaz, como cerrar un aviso a los 3 s) es la
misma clase: pasarlo a `Tasks()` (servidor) o a `browser.Module.Tasks` (navegador). Anotar en el master cuántos hubo
y cuáles se quedaron por ser esperas de la interfaz.

## Etapa 6 — `webtyp/devskills`

En `skills/app-modules/SKILL.md`, una línea: «Un módulo nunca arranca temporizadores ni goroutines para trabajo
periódico: lo declara como `schedule.Task` (`Tasks()` en el servidor, `browser.Module.Tasks` en el navegador) y lo
corre appkit.» `schedule` ya está en **framework-map** y en **events-queues-and-alerts** (lo agregó el planificador): solo quitar la línea `STATUS` de esta última al terminar. Correr el sync de la skill **devskills**.

## Verificación final

| # | Repo | Comprobación |
|---|---|---|
| 1 | `schedule` | `gotest` verde (servidor y wasm); todas las pruebas de la Etapa 1 |
| 2 | `appkitc` | `gotest` verde |
| 3 | `appkit` | `gotest` verde; `housekeeping` ya no usa `time.AfterFunc` propio |
| 4 | `business_calendar` | `gotest` verde; la prueba de 2,5 s verde; `sync_timer.go` ya no existe |
| 5 | barrido | anotado en el master |
| 6 | `mjosefa-cms` | `migrate` crea `scheduled_task`; `gotest -no-stories` verde; `go run ./migrate/pastdb` **3 veces seguidas** sin `driver: bad connection` (anotar las 3 líneas `patient imported …`) |
| 7 | `mjosefa-cms` en vivo | `start_development`; `db_query` `SELECT name, last_run_at FROM scheduled_task` muestra `business_calendar.holidays` y `appkit.housekeeping`; `app_get_logs` sin `msgTaskFailed` (o su error literal en Bloqueos) |
