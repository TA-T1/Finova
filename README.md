# Finova

Finova is an algorithmic-trading application for Iranian stock options. It tracks
and analyzes market data, builds and evaluates option strategies, and provides
entry/exit signals in a web interface.

## Repository layout

| Directory | Purpose |
|---|---|
| `backend/` | Go 1.27 API, PostgreSQL repositories, market crawler, metrics, snapshot and demo commands |
| `frontend/` | React/Vite web application |
| `backtest/` | Pure-Python strategy backtest engine |
| `data-pipeline/` | Python market and signal data pipeline |
| `EDA/` | Exploratory data analysis and the underlying-stock features table |
| `analytical-report/` | Backtest analytical report: scripts, tables and charts |
| `docs/` | API contracts and project write-ups |

## Requirements

- Go **1.27.1**
- Node.js **20.19+ or 22.12+** and npm (Vite 7's runtime requirement)
- Python **3.11 or newer**
- PostgreSQL **16** or a compatible reachable instance
- `psql`
- `make`
- Docker is optional; `docker-compose.yml` starts only PostgreSQL 16. The API,
  frontend and Python tools run directly on the host.

## Setup

From the repository root:

```bash
cp backend/.env.example backend/.env
cd backend
make db          # optional; starts Docker PostgreSQL
make migrate
make demo-load
make run
```

`backend/Makefile` loads `backend/.env` when it exists and exports it to child
commands. If `DATABASE_URL` is set in your shell, that value takes precedence
over the Makefile default. The Docker database uses
`postgres://Finova:Finova@localhost:5432/Finova?sslmode=disable`.

### Environment variables

| Key | Default | Purpose |
|---|---|---|
| `APP_PORT` | `8080` | HTTP port for `go run ./cmd/api` |
| `DATABASE_URL` | `postgres://Finova:Finova@localhost:5432/Finova?sslmode=disable` | PostgreSQL connection string |
| `CORS_ALLOWED_ORIGINS` | `http://localhost:3000,http://localhost:5173` | Comma-separated browser origins allowed by the API |
| `COLLECT_INTERVAL` | empty/disabled | Background option-chain collection interval, for example `60s` or `2m` |
| `RISK_FREE_RATE` | `0.30` | Annual risk-free rate as a decimal fraction for metrics |
| `TSETMC_BASE_URL` | `https://cdn.tsetmc.com/api` | TSETMC API base URL |
| `TSETMC_USER_AGENT` | built-in desktop user agent | HTTP User-Agent for TSETMC requests |
| `TSETMC_TIMEOUT` | `10s` | Per-request timeout |
| `TSETMC_MAX_ATTEMPTS` | `3` | Total TSETMC attempts, including the first |
| `TSETMC_RATE_LIMIT` | `2` | Requests per second; `0` disables the limit |
| `SNAPSHOT_TIME` | `13:00` | Daily snapshot time in Asia/Tehran |
| `SNAPSHOT_TRIES` | `3` | Attempts per scheduled snapshot |
| `SNAPSHOT_RETRY_DELAY` | `5m` | Delay between snapshot attempts |

Copying the example is enough for Docker. Replace `DATABASE_URL` when using a
local PostgreSQL server. `backend/.env` is ignored by git.

To discard the Docker database and all of its data, then start an empty one:

```bash
cd backend
make db-reset
make migrate
```

`make db-reset` is destructive and applies only to the Docker Compose database;
it does not delete an external PostgreSQL database named by `DATABASE_URL`.

For a new live database, fetch the available daily history of every option that
is listed now (typically up to about 60 days, so it covers a 30-day setup):

```bash
cd backend
make backfill-history
```

This contacts TSETMC and can take about 15 minutes. It can only retrieve
history for contracts that are currently listed; it cannot recreate quotes for
already expired contracts. Keep the daily snapshot daemon running afterwards to
build genuine expiry-to-expiry history.

To keep a reusable local copy of collected market data, export the database to
gzip-compressed CSVs in a directory you choose:

```bash
cd backend
make data-export DIR=../market-data-2026-11-30
```

After resetting or moving to another machine, create/migrate an empty database
and restore that copy:

```bash
cd backend
make db-reset
make migrate
make data-import DIR=../market-data-2026-11-30
```

`data-import` refuses to run when its market tables are non-empty, so it cannot
silently overwrite collected data.

### Strategy backtest commands

The backend Makefile wraps the Python engine with sensible defaults. First
create its project-local Python environment (one time):

```bash
cd backend
make backtest-setup
```

List the available templates:

```bash
cd backend
make backtest-templates
```

For the recommended presentation run, simulate a strategy using three years of
adjusted underlying prices, synthetic weekly expiries, and Black-Scholes/HV20
option pricing:

```bash
cd backend
make backtest-weekly
```

It writes `backtest/run-weekly.json`. Override its defaults as needed:

```bash
make backtest-weekly BACKTEST_UNDERLYING=وبملت BACKTEST_TEMPLATE=long-straddle BACKTEST_ENTRY_DAYS=21
```

To make one generated run available through the Go API and frontend, generate
and persist it together:

```bash
make backtest-publish-weekly BACKTEST_TEMPLATE=long-straddle
```

For a presentation, publish all nine templates for the selected underlying:

```bash
make backtest-publish-showcase BACKTEST_UNDERLYING=خودرو
```

To generate and publish every template for every underlying known to the
database, use the batch command. It can take several minutes and writes its
JSON artifacts under `backtest/published-runs/`:

```bash
make backtest-publish-all
```

These commands write each engine result to JSON, insert it into
`backtest_runs`, and the existing `GET /api/v1/backtests` API serves it. Set
`VITE_USE_MOCK=false` and `VITE_BACKTEST_API=true` in `frontend/.env.local`,
then restart Vite to show the stored results on `/backtests`.

After the application has captured options through an actual expiry, use
snapshot-only observed-expiry pricing:

```bash
make backtest-observed
```

`backtest-weekly` and `backtest-observed` write JSON only. The
`backtest-publish-*` commands explicitly persist the generated result.

## Offline demo

Start the Docker database only if needed:

```bash
cd backend
make db
make migrate demo-load run
```

The targets require an empty database for the full migration loop. `make migrate`
applies `backend/migrations/*.up.sql` in name order with
`psql -v ON_ERROR_STOP=1`. For a database that already has earlier migrations,
apply a single missing migration with:

```bash
cd backend
make migrate-one FILE=migrations/000012_backtest_run_details.up.sql
```

A database filled before migration `000013` still holds two spellings of some
symbols. Fix it with
`make migrate-one FILE=migrations/000013_normalize_persian_letters.up.sql`
(safe to run more than once).

`make demo-load` imports `testdata/demo` and recomputes offline option metrics.
The API is then available at `http://localhost:8080` (or `APP_PORT`).

To load a strategy backtest run, follow the backtest engine's run/output section:
[backtest/README.md](backtest/README.md). It writes JSON with `--out`; apply the
Python writer's database step after migration `000012`.

## Live mode

Set `COLLECT_INTERVAL`, for example `30s`, in `backend/.env` and run `make run`.
The option-chain collector only executes during Tehran market hours:
Saturday through Wednesday, approximately 09:00 to 12:30 Asia/Tehran.

Manual option-chain collection returns HTTP `409` outside market hours. Daily
snapshot collection can run independently:

```bash
cd backend
make snapshot
```

The snapshot target runs `go run ./cmd/snapshot daemon`.

## Frontend

```bash
cd frontend
npm ci
npm run dev
```

To use the API instead of mocks, set the frontend environment:

```dotenv
VITE_USE_MOCK=false
VITE_API_BASE_URL=http://localhost:8080
```

## Backtest engine

The strategy engine is documented in [backtest/README.md](backtest/README.md).

## API

Endpoint shapes and conventions are in [docs/api-contract.md](docs/api-contract.md).
Operational notes and command examples are in [docs/api.md](docs/api.md).
