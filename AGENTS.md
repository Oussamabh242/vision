# AGENTS.md — Vision

> Database visualization tool built with Go, Templ, HTMX, SQLite, and Tailwind CSS v4.

---

## Project Overview

**Vision** is a server-side rendered web application for database visualization. It uses Go's standard library `net/http` for routing (Go 1.22+ pattern matching), [Templ](https://templ.guide/) for type-safe HTML templating, [HTMX](https://htmx.org/) for dynamic frontend interactions, SQLite as the database (via `sqlx` + `go-sqlite3`), and Tailwind CSS v4 for styling.

---

## Tech Stack

| Layer        | Technology                              | Version / Notes                    |
| ------------ | --------------------------------------- | ---------------------------------- |
| Language     | Go                                      | 1.26.3                             |
| HTTP Server  | `net/http` (stdlib)                     | Go 1.22+ pattern-based routing     |
| Templating   | [a-h/templ](https://templ.guide/)      | v0.3.1020 — `.templ` files         |
| Frontend     | [HTMX](https://htmx.org/)              | v1.9.12 (CDN via unpkg)           |
| CSS          | Tailwind CSS v4                         | v4.3.0 via `@tailwindcss/cli`     |
| Database     | SQLite                                  | via `jmoiron/sqlx` + `go-sqlite3` |
| Hot Reload   | [Air](https://github.com/air-verse/air) | Config in `.air.toml`             |
| Process Mgr  | Overmind                                | Config in `Procfile`               |
| Package Mgr  | pnpm (Node deps) / Go modules          |                                    |

---

## Directory Structure

```
vision/
├── cmd/main.go                   # Entry point, graceful shutdown
├── handlers/
│   ├── init.go                   # Registers handler groups
│   ├── web/web.go                # Deps (logger, store, manager, AI), render/toast/JSON helpers
│   ├── shared/                   # DatabaseConn model, form parsing, slugs
│   ├── home/                     # Connections: list, create, edit, delete, test, status
│   └── tables/                   # Connection workspace: overview, grid, rows, export, SQL, AI, ERD
├── internal/
│   ├── config.go                 # Logger, app DB location, http.Server factory
│   ├── env/                      # Environment (AI providers, VISION_ADDR, VISION_DB, timeout)
│   ├── ai/                       # Provider setup, prompts, schema context for prompts
│   ├── datasource/sqlite.go      # Opens the app DB and runs migrations
│   ├── store/                    # Saved connections, query history, saved queries
│   ├── middlewares/              # Logging (with status), CSRF protection, security headers
│   ├── server/                   # Mux, middleware chain, lifecycle
│   └── databases/
│       ├── ports/                # DatabasePort interface (every method takes ctx)
│       ├── types/                # Shared types: ResultSet, Cell (with Null), filters, schema
│       ├── sqlguard/             # Read/write/DDL classifier for SQL text
│       ├── manager/              # Pool per connection (locked, single dial), schema graph cache
│       └── adapters/
│           ├── common/           # Scanning, row caps, read-only and dry-run execution
│           ├── postgres/         # pg_catalog based adapter
│           └── sqlite/           # PRAGMA based adapter
├── views/                        # Templ components (shell, home, tables/*)
├── static/input.css              # Tailwind + daisyUI themes ("vision" dark, "vision-light")
└── assets/
    ├── js/                       # app.js (palette, toasts), grid.js, sql.js, plan.js, erd.js
    ├── favicon.svg
    └── styles.css                # Compiled Tailwind output (gitignored)
```

---

## Architecture & Conventions

### Routing

- Routes are registered using Go 1.22+ pattern syntax on `http.ServeMux` (e.g., `GET /`, `GET /assets/`).
- Route handlers live in `handlers/<group>/` and register themselves in their `Register()` method.
- Static assets are served from `./assets/` via `http.FileServer`, mounted at `/assets/`.

### Server Setup

- The `Server` struct in `internal/server/server.go` wraps `*http.Server`, `*http.ServeMux`, and `*slog.Logger`.
- `NewServer()` creates the mux, registers the static file handler, applies middleware, and builds the HTTP server via `internal.NewServer()`.
- The server factory in `internal/config.go` sets timeouts: `ReadHeaderTimeout: 5s`, `ReadTimeout: 30s`, `WriteTimeout: 10m` (exports), `IdleTimeout: 60s`. Queries have their own `VISION_QUERY_TIMEOUT`.
- Default address is `127.0.0.1:3000` (`VISION_ADDR`). Do not bind to all interfaces by default.

### Graceful Shutdown

- `cmd/main.go` listens for `SIGINT` / `SIGTERM`, then calls `server.Shutdown()` with a 10-second context deadline.

### Templating (Templ)

- `.templ` files live in `views/`.
- The `templ generate` command produces `*_templ.go` files — these are **gitignored** and should never be edited by hand.
- Always edit `.templ` files, never the generated `*_templ.go` files.
- Templates use the `Layout()` component as a base wrapper — all pages should compose inside it.
- Templ components receive typed Go parameters and render with `component.Render(ctx, w)`.

### Styling

- Uses **Tailwind CSS v4** — utility classes are used directly in `.templ` files.
- `static/input.css` is the Tailwind entry point (just `@import "tailwindcss";`).
- Compiled CSS is output to `assets/styles.css` and served at `/assets/styles.css`.
- Build command: `npx @tailwindcss/cli -i ./static/input.css -o ./assets/styles.css`.

### Frontend Interactivity

- HTMX 1.9.12 (pinned, unpkg) swaps server-rendered fragments: the grid region, query results, history.
- Alpine.js 3.14.1 (pinned) holds small client state: popovers, the row drawer store, the SQL workbench.
  Components are registered on `alpine:init` from files in `assets/js/`, which load with `defer` before Alpine.
- Page-specific libraries are loaded only on their page: CodeMirror 5 and Chart.js (SQL), ELK (ER diagram).
- Pass data from templates to JS through `data-*` attributes (templ escapes them), not inline `<script>` interpolation.
- Server responses can raise a toast with the `HX-Trigger` header (`web.Toast`).

### Database

- Vision's own data is SQLite (`sqlx` + `go-sqlite3`) at `VISION_DB`, default `<user config dir>/vision/vision.db`, never inside the repo.
- Schema changes go in `internal/datasource/sqlite.go` as new entries at the end of `migrations` (applied once each, tracked in `schema_migrations`).
- `shared.DatabaseType` is stored as an integer: append new engines, never reorder.
- User databases are reached only through `ports.DatabasePort`. Adapters must quote identifiers, check column and table names against the catalog, whitelist keywords (sort direction, filter joins) and bind every value.
- Ad-hoc SQL goes through `sqlguard.Classify` first. Read-only connections never run writes; destructive or staging/production writes need a dry-run confirmation.

### Logging

- Uses Go's `log/slog` structured logger at `DEBUG` level with `TextHandler` to stdout.
- The logging middleware (`internal/middlewares/logging.go`) logs method, path, remote addr, and duration for every HTTP request.

### Middleware

- Middleware follows the `func(http.Handler) http.Handler` pattern (stdlib-compatible).
- Applied in `server.NewServer()` by wrapping the mux: CSRF protection (`http.CrossOriginProtection`), security headers, then logging.

---

## Development Workflow

### Prerequisites

- Go 1.26+
- [templ CLI](https://templ.guide/quick-start/installation) (`go install github.com/a-h/templ/cmd/templ@latest`)
- [Air](https://github.com/air-verse/air) (`go install github.com/air-verse/air@latest`)
- Node.js + pnpm (for Tailwind CSS)
- [Overmind](https://github.com/DarthSim/overmind) (optional, for Procfile-based process management)

### Running in Development

```bash
# Install Node dependencies (first time)
pnpm install

# Start all dev processes concurrently (templ watch + air + tailwind watch):
make dev

# Or use Overmind:
overmind start
```

This runs three concurrent processes:
1. **templ** — watches `.templ` files, regenerates Go code, proxies to `localhost:3000`
2. **server (Air)** — watches Go files, rebuilds and restarts the binary in `tmp/main`
3. **css** — watches for Tailwind changes and recompiles `assets/styles.css`

### Running Directly

```bash
# Generate templ files, then run:
templ generate
go run ./cmd/main.go
```

### Ports

| Service          | Port  |
| ---------------- | ----- |
| Go HTTP server   | 3000  |
| Air proxy        | 8383 (→ 3000) |
| Templ dev proxy  | 7331 (default) |

---

## Coding Guidelines

1. **No frameworks beyond stdlib for HTTP** — use `net/http` patterns, not third-party routers.
2. **Type-safe templates** — always use Templ (`.templ` files), never `html/template`.
3. **Never edit `*_templ.go` files** — they are auto-generated. Edit the corresponding `.templ` file and run `templ generate`.
4. **Internal packages** — all application logic lives under `internal/`. Do not expose packages outside the module.
5. **Structured logging** — use `slog.Logger` everywhere; do not use `fmt.Println` or `log.Println` for application logs.
6. **Error handling** — log errors with `logger.Error()` and return appropriate HTTP status codes. Use `os.Exit(1)` only for fatal startup failures.
7. **SQLite pragmas** — always configure WAL mode, foreign keys, and synchronous mode when opening a new connection.
8. **Graceful shutdown** — the server must handle SIGINT/SIGTERM and drain connections.
9. **Tailwind v4** — use Tailwind utility classes in templates. Add custom styles to `static/input.css` if needed.
10. **HTMX patterns** — use `hx-get`, `hx-post`, `hx-swap`, etc. for dynamic UI. Return HTML fragments from server endpoints for HTMX requests.

---

## Testing

```bash
go test ./...
# PostgreSQL adapter tests need a disposable database:
VISION_TEST_PG=localhost:5432:user:password:dbname go test ./internal/databases/...
```

- Tests sit next to the code (`sqlguard_test.go`, `sqlite_test.go`, `postgres_test.go`).
- Use Go's standard `testing` package; `net/http/httptest` for handlers.
- Add a hostile-input case for any new code that builds SQL.

---

## Build

```bash
go build -o ./tmp/main cmd/main.go
```

The Air config (`.air.toml`) automates this during development.
