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
├── cmd/
│   └── main.go              # Application entry point, route registration, graceful shutdown
├── internal/
│   ├── config.go             # Config struct (Logger, DB), logger & http.Server factory
│   ├── datasource/
│   │   ├── sqlite.go         # SQLite connection factory (WAL, FK, sync pragmas)
│   │   └── data.db           # SQLite database file (gitignored: no)
│   ├── middlewares/
│   │   └── logging.go        # HTTP request logging middleware
│   └── server/
│       └── server.go         # Server struct, NewServer(), Run(), Shutdown()
├── views/
│   ├── layout.templ          # Base HTML layout (head, body, CSS/HTMX script imports)
│   ├── hello.templ           # Example page template
│   ├── *_templ.go            # Generated Go code from .templ files (gitignored)
├── static/
│   └── input.css             # Tailwind CSS v4 entry point (@import "tailwindcss")
├── assets/
│   └── styles.css            # Compiled Tailwind output (served at /assets/)
├── .air.toml                 # Air hot-reload configuration
├── Makefile                  # Dev commands (dev, run, templ, server, css)
├── Procfile                  # Overmind process definitions
├── go.mod / go.sum           # Go module files
├── package.json              # Node dependencies (tailwindcss, @tailwindcss/cli)
└── pnpm-lock.yaml            # pnpm lock file
```

---

## Architecture & Conventions

### Routing

- Routes are registered using Go 1.22+ pattern syntax on `http.ServeMux` (e.g., `GET /`, `GET /assets/`).
- Route handlers are defined in `cmd/main.go`, directly on the server's `Mux` field.
- Static assets are served from `./assets/` via `http.FileServer`, mounted at `/assets/`.

### Server Setup

- The `Server` struct in `internal/server/server.go` wraps `*http.Server`, `*http.ServeMux`, and `*slog.Logger`.
- `NewServer()` creates the mux, registers the static file handler, applies middleware, and builds the HTTP server via `internal.NewServer()`.
- The server factory in `internal/config.go` sets sane timeouts: `ReadHeaderTimeout: 5s`, `ReadTimeout: 10s`, `WriteTimeout: 10s`, `IdleTimeout: 60s`.
- Default port is `:3000`.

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

- HTMX v1.9.12 is loaded from CDN in the layout template.
- HTMX loading-states extension is also loaded.
- Use `hx-*` attributes in `.templ` files for dynamic behavior — no custom JS framework.

### Database

- SQLite via `jmoiron/sqlx` with `mattn/go-sqlite3` driver.
- Connection setup in `internal/datasource/sqlite.go` applies production-ready PRAGMAs:
  - `journal_mode=WAL` — concurrent reads with writes.
  - `foreign_keys=ON` — enforce referential integrity.
  - `synchronous=NORMAL` — balance durability and performance.
- The DB file is at `internal/datasource/data.db`.
- The `Config` struct holds the `*sqlx.DB` instance.

### Logging

- Uses Go's `log/slog` structured logger at `DEBUG` level with `TextHandler` to stdout.
- The logging middleware (`internal/middlewares/logging.go`) logs method, path, remote addr, and duration for every HTTP request.

### Middleware

- Middleware follows the `func(http.Handler) http.Handler` pattern (stdlib-compatible).
- Applied in `server.NewServer()` by wrapping the mux.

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
| Air proxy        | 8383  |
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
```

No test files exist yet. When adding tests:
- Place test files next to the code they test (e.g., `server_test.go` in `internal/server/`).
- Use Go's standard `testing` package.
- For HTTP handler tests, use `net/http/httptest`.

---

## Build

```bash
go build -o ./tmp/main cmd/main.go
```

The Air config (`.air.toml`) automates this during development.
