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

**Browse and edit**
- Data grid with typed cells, real `NULL`s, sorting, a filter builder (`=`, `≠`, contains, starts/ends with, ranges, `IN`, `IS NULL`) and hideable columns.
- The grid state lives in the URL, so a filtered view can be bookmarked or shared.
- Click a foreign key value to open the referenced row.
- Row drawer to insert, edit, duplicate or delete rows, with explicit `NULL` and `DEFAULT` toggles. Updates only send the columns you changed.
- Export a whole table or the current filter as CSV, JSON or `INSERT` statements (streamed, so large tables work).

**Understand**
- Connection overview: size, tables, views, indexes, cache hit ratio, largest tables, and live sessions with a cancel button (PostgreSQL).
- Structure tab: columns, indexes, incoming references and the reconstructed `CREATE` statement.
- Interactive ER diagram laid out with ELK: column-level foreign key edges, focus a table's neighbourhood, pan/zoom, SVG export.

**Query**
- SQL editor (CodeMirror) with table/column autocomplete, formatting, history and saved queries.
- `EXPLAIN` and `EXPLAIN ANALYZE` rendered as a plan tree that points at the most expensive step and bad row estimates.
- Results as a table or a chart (bar, line, pie, scatter), copy as TSV, export as CSV/JSON.

**AI assistant** (optional, any provider)
- Describe a query in plain English. The AI drafts it into the editor; nothing runs until you press Run.
- "Explain in English", "Fix with AI" on a failed query, and "Ask AI" about the result you are looking at.
- One model call per request with a compact schema summary, instead of an agent loop.

**Safety**
- Listens on `127.0.0.1` by default and rejects cross-site requests (CSRF protection).
- Tag connections as local, development, staging or production. Production shows a banner.
- Read-only connections block every write from the grid, the editor and the AI.
- Destructive statements (`DELETE`/`UPDATE` without `WHERE`, `DROP`, `TRUNCATE`) and any write on staging/production show a dry-run preview with the number of affected rows before they run.
- Every query has a timeout and is cancelled when you leave the page.

## Stack

- **Go** with the standard `net/http` mux
- **Templ** for typed server-side views
- **HTMX** for partial updates
- **SQLite** for local application storage
- **PostgreSQL** and **SQLite** database adapters
- **Tailwind CSS v4** with DaisyUI
- **LangChainGo** for the AI providers (Azure OpenAI, OpenAI, Anthropic, Ollama)
- **Alpine.js**, **CodeMirror 5**, **ELK** and **Chart.js** from CDNs for the interactive parts
- **Air** and **Overmind** for development workflow

## Project layout

```text
.
├── cmd/                    # Application entry point
├── handlers/               # HTTP handlers grouped by feature
├── internal/
│   ├── ai/                 # LLM providers, prompts, schema context
│   ├── databases/          # Adapters, manager, sqlguard (read/write classifier)
│   ├── datasource/         # App database + migrations
│   ├── store/              # Saved connections, history, saved queries
│   ├── env/                # Environment loading
│   ├── middlewares/        # HTTP middleware
│   └── server/             # Server setup and lifecycle
├── views/                  # Templ components
├── static/                 # Tailwind input
├── assets/                 # Compiled CSS and the app JavaScript (assets/js)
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

Everything is optional. Put settings in `.env` (see `.env.example`).

AI assistant, pick one provider. `AI_PROVIDER` can be left empty; Vision picks the provider whose credentials are present.

```env
# Azure OpenAI (the original setup)
BASE_URL="https://<resource>.openai.azure.com/"
API_KEY="..."
VERSION="2024-06-01"
MODEL="<deployment name>"

# or OpenAI / any OpenAI-compatible API
AI_PROVIDER=openai
OPENAI_API_KEY="..."
# OPENAI_BASE_URL="..."
# AI_MODEL="gpt-4.1-mini"

# or Anthropic
AI_PROVIDER=anthropic
ANTHROPIC_API_KEY="..."

# or a local model with Ollama
AI_PROVIDER=ollama
OLLAMA_HOST="http://localhost:11434"
AI_MODEL="llama3.1"
```

Server settings:

| Variable | Default | |
| --- | --- | --- |
| `VISION_ADDR` | `127.0.0.1:3000` | Listen address. Binding to `0.0.0.0` exposes your saved connections to the network. |
| `PORT` | `3000` | Port, when `VISION_ADDR` is not set. |
| `VISION_DB` | `<user config dir>/vision/vision.db` | Vision's own SQLite file (connections, history). |
| `VISION_QUERY_TIMEOUT` | `60s` | Maximum run time of any query sent to your databases. |

On first start Vision copies the old in-repo `internal/datasource/data.db` to `VISION_DB`, so saved connections carry over.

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
- Vision's own database lives in your user config directory (macOS: `~/Library/Application Support/vision/vision.db`), not in the repository. Saved passwords are stored there in plain text, so keep that directory private.
- Static assets are served from `/assets/`.
- The PostgreSQL adapter tests need a disposable database: `VISION_TEST_PG=localhost:5432:user:password:dbname go test ./...`. They create and drop their own `vision_test_*` tables.

## Roadmap

- MySQL / MariaDB and DuckDB adapters.
- Multiple schemas in PostgreSQL (today: the connection's `search_path`).
- SSH tunnels.
- OS keychain for saved passwords.
- Schema diff between two connections.
