# Vision

Vision is a local web app for exploring databases from the browser. It is built around a small Go server, server-rendered Templ views, HTMX interactions, and Tailwind/Daisy ui.

The current build focuses on connecting to SQLite and PostgreSQL databases, browsing tables, inspecting schema details, editing rows, and running SQL. It also includes an LLM-assisted SQL workflow for turning plain-language requests into queries.

## Preview

<p align="center">
  <img src="images/2026-05-30_01-07-24.png" alt="Vision connection screen" width="900">
</p>

<p align="center">
  <img src="images/2026-05-30_01-08-09.png" alt="Vision table browser" width="900">
</p>

<p align="center">
  <img src="images/2026-05-30_01-09-04.png" alt="Vision schema view" width="900">
</p>

<p align="center">
  <img src="images/2026-05-30_01-10-40.png" alt="Vision SQL workbench" width="900">
</p>

<p align="center">
  <img src="images/2026-05-30_01-16-28.png" alt="Vision row editor" width="900">
</p>

## Features

- Save and reuse database connections.
- Test a connection before adding it.
- Browse database tables with pagination and sorting.
- Filter table data without a full page reload.
- Inspect table schema, columns, primary keys, and metadata.
- Create, update, and delete rows from the UI.
- Run custom SQL and view the result set in the browser.
- Generate SQL from natural language prompts through an LLM-backed assistant.
- Server-rendered HTML with HTMX fragments for interactive parts of the UI.

## Stack

- **Go** with the standard `net/http` mux
- **Templ** for typed server-side views
- **HTMX** for partial updates
- **SQLite** for local application storage
- **PostgreSQL** and **SQLite** database adapters
- **Tailwind CSS v4** with DaisyUI
- **LangChainGo** for the SQL assistant tools
- **Air** and **Overmind** for development workflow

## Project layout

```text
.
├── cmd/                    # Application entry point
├── handlers/               # HTTP handlers grouped by feature
├── internal/
│   ├── ai/                 # LLM connection, prompts, and tools
│   ├── databases/          # Database adapters and manager
│   ├── datasource/         # Local SQLite datasource
│   ├── env/                # Environment loading
│   ├── middlewares/        # HTTP middleware
│   └── server/             # Server setup and lifecycle
├── views/                  # Templ components
├── static/                 # Tailwind input
├── assets/                 # Compiled CSS served by the app
└── images/                 # README screenshots
```

## Requirements

- Go 1.26+
- Node.js and pnpm
- `templ` CLI
- Optional: Air and Overmind for the full development setup

Install the Go tools if needed:

```bash
go install github.com/a-h/templ/cmd/templ@latest
go install github.com/air-verse/air@latest
```

Install frontend dependencies:

```bash
pnpm install
```

## Environment

Vision expects LLM configuration in a `.env` file. Start from the example file:

```bash
cp .env.example .env
```

Then fill in:

```env
BASE_URL="AzurePortalEndpoint"
API_KEY="AzurePortalKey"
VERSION="ApiVersion"
MODEL="ModelDeploymentName"
```

These values are used by the SQL assistant. The server currently initializes the LLM client on startup, so valid values are required when running the app.

## Running locally

Generate Templ files and build CSS first:

```bash
make build-templ
make build-css
```

Run the server:

```bash
make run
```

The app listens on:

```text
http://localhost:3000
```

## Development

For the usual development loop:

```bash
make dev
```

This starts three processes in parallel:

- Templ watch mode
- Air for Go rebuilds
- Tailwind watch mode

You can also run each part separately:

```bash
make templ      # templ generate --watch
make server     # air
make css        # tailwind watch
```

## Build

```bash
make build
```

This generates Templ files, compiles CSS, and builds the Go server binary.

## Tests

```bash
go test ./...
```

## Notes

- Generated `*_templ.go` files are produced by Templ and should not be edited by hand.
- The local application database lives under `internal/datasource/`.
- Static assets are served from `/assets/`.

## Roadmap

- More database adapters.
- Saved query history.
- Better connection management.
- Export query results.
- Schema graph visualization.
- More guardrails around generated SQL.
