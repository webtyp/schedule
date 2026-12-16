<!-- webtyp:base — copied from devskills skill agents-md; do not edit here -->
## Ecosystem rules — read before any change

`docs/PLAN.md` is the spec: no design judgment; anything unclear is a question in the PR, not a guess.

- Public API: typed (no `any`/`interface{}`), explicit, sequential, minimal; no generics (`[T any]`) or `reflect` without benchmarked allocation/performance justification and owner approval; never export a symbol only a test uses.
- One intent, one path: the old path is deleted in the same change. No silent fallback, `TODO`, commented code or stub.
- Fail at compile time, else a loud diagnostic — never silently. Zero values deny.
- A defect in a dependency is reported, never wrapped or patched here.
- No string literals in logic: named constants. The same logic never lives in two repos: import the package the plan names; if you find an existing one the plan does not name that already does what you are about to write, say so in the PR instead of writing it.
- `cmd/*/main.go`: parse flags, inject, print/exit only. stdout = data, stderr = logs, exit codes are the contract.
- WASM code: `webtyp/fmt`, `webtyp/time`, `webtyp/json` instead of stdlib (imported without alias as `fmt`, `time`, `json` — never `tinytime`); no `map`; `dom.Element` embedded by value.
- Sides by folder and imports: the root is shared, `frontend/` is browser code, `backend/` server and edge, `buildassets/` code that only runs while `sitec` builds (asset producers `css.go`, `svg.go`, `image.go`, `js.go`, `html.go`, as package functions; a whole build-time library such as `css` or `widgetstyle` imports `webtyp.com/buildassets` instead). `//go:build wasm` only on a Web Worker `main.go`; no other file carries `wasm`/`!wasm`. No `ssr.go`, no `front.go`.
- What differs by platform is passed in by the main (`NewDocument(tf, disk.Files{})`), never chosen by a tag. One main per folder: `web/browser/main.go` → `web/public/script.js` (goesm), `web/server/main.go` → `web/server/server`, `web/edge/main.go` → `web/edge/app.js` + `edge.js` (goesm); WebAssembly only in Web Workers.
- Code and keys in English; UI text is `lang.Text`, translations live in `lang.json`. Comments and docs: English in `webtyp/*`; in `veltylabs/*` **every README, `docs/*` file, diagram and code comment is in Spanish**, written for a reader with little technical background, and each exported symbol's comment shows a short usage example.
- A translation key is reused, never duplicated as a near-identical phrase (`"not a valid integer"` + `"not a valid decimal number"` repeats `"not a valid"` three ways instead of composing it once) — every library ships to WASM/TinyGo, so each unreused phrase is dictionary rows AND binary bytes, in every consumer, forever. A token that doesn't need translating (a kind/type name like `int`) is passed as data (a variable), never as a string literal — a literal becomes a dictionary key whether or not it needed one.
- Tests cover behaviour and domain rules, never the look (CSS, colours, markup order, class strings). In `tests/` (external package), real stack with fakes only at the edge; only Go stdlib and own `webtyp` ecosystem libraries (never third-party test libraries like `testify` or `gomega`); run `gotest`.
- Docs (`README.md`, `docs/*`) updated with the API; permanent docs never link `docs/PLAN.md`.
- Before the PR: `git diff --stat main` lists every file of the plan's stages, and nothing the plan did not order is deleted.
<!-- /webtyp:base -->

## This repo

- Isomorphic library: the same code runs on the server (SQL through `orm`) and in the browser (`indexdb` through `orm`). No goroutines, `time.Ticker` or stdlib `time`/`strings`/`strconv`/`regexp`/`sync`; the only timer is `webtyp/time.AfterFunc`, inside `Runner`.
- `Cron` only computes instants; it never runs anything. A malformed or never-matching expression panics in `Cron` with the expression in the message.
- Modules never start a `Runner`: appkit does (server and page). Keep that sentence in the README.
