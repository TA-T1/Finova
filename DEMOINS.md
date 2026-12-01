# Live-data backtest demo

This runbook starts Finova with current TSETMC option history, generates
model-priced strategy backtests, saves them in PostgreSQL, and displays them
through the real Go API in the frontend.

The published backtests use synthetic weekly expiries and Black–Scholes/HV20
prices based on three years of adjusted underlying prices. They are a strategy
simulation, not proof of realised historical option fills.

## Prerequisites

- Docker with Docker Compose
- Go 1.27.1
- Node.js 20.19+ (or 22.12+) and npm
- Python 3.11+
- Network access to `cdn.tsetmc.com`

## 1. Configure the backend

```bash
cd /home/sdrf1445/Projects/Finova
cp backend/.env.example backend/.env
```

The example enables `COLLECT_INTERVAL=60s`, so `make run` collects live market
data every minute during Tehran market hours.

## 2. Start with a clean database and collect history

> `make db-reset` deletes the Docker PostgreSQL volume and all its data.

```bash
cd backend
make db-reset
make migrate
make backfill-history
```

`backfill-history` fetches history for all options currently listed (usually up
to about 60 days). A successful final line looks like:

```text
contracts=... fetched=... failed=0 rows=... inserted=... range=... .. ...
```

To preserve the collected data before a reset, use:

```bash
make data-export DIR=../market-data-YYYY-MM-DD
```

Restore it later into a fresh migrated database with:

```bash
make data-import DIR=../market-data-YYYY-MM-DD
```

## 3. Create and publish backtest results

Create the project-local Python environment once:

```bash
make backtest-setup
```

For a quick presentation dataset, generate all nine strategy templates for
`خودرو`, save their JSON files, and insert their results into `backtest_runs`:

```bash
make backtest-publish-showcase BACKTEST_UNDERLYING=خودرو
```

For the strongest balanced presentation result, publish the long-straddle run:

```bash
make backtest-publish-weekly BACKTEST_TEMPLATE=long-straddle
```

For every known symbol and every template (may take several minutes):

```bash
make backtest-publish-all
```

These commands append database rows. The JSON artifacts from the all-symbol
batch are written to `backtest/published-runs/`.

## 4. Start the real API

In a dedicated terminal:

```bash
cd /home/sdrf1445/Projects/Finova/backend
make run
```

Verify the API and a published run:

```bash
curl http://localhost:8080/api/v1/health
curl 'http://localhost:8080/api/v1/backtests?underlying=خودرو&template=long-straddle'
```

The market collector only writes fresh quotes during Tehran market hours
(Saturday–Wednesday, 09:00–12:30). The Backtests API remains available outside
those hours because it reads persisted results.

## 5. Start the frontend against the real API

Configure the frontend (the example already enables the real Backtests API):

```bash
cd /home/sdrf1445/Projects/Finova
cp frontend/.env.example frontend/.env.local

cd frontend
npm ci
npm run dev
```

Open the URL printed by Vite (commonly `http://localhost:3000` or
`http://localhost:5173`), then visit:

```text
/backtests?underlying=خودرو&template=long-straddle
```

The page should show results from the real Go API and PostgreSQL. The warning
that all trades are model-priced is expected for the current historical setup.

## Optional: capture future real option history

Keep the API process running during market hours. In a second terminal, start
the end-of-day snapshot daemon:

```bash
cd /home/sdrf1445/Projects/Finova/backend
make snapshot
```

Once snapshots have been collected through real expiries, run a snapshot-only
backtest with:

```bash
make backtest-observed
```
