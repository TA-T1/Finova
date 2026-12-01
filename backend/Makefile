.PHONY: db db-reset migrate migrate-one demo-load backfill-history data-export data-import backtest-setup backtest-templates backtest-weekly backtest-observed backtest-store backtest-publish-weekly backtest-publish-showcase backtest-publish-all run test snapshot

PYTHON ?= .venv/bin/python
BACKTEST_UNDERLYING ?= خودرو
BACKTEST_TEMPLATE ?= bull-call-spread
BACKTEST_ENTRY_DAYS ?= 30
BACKTEST_WEEKLY_OUT ?= run-weekly.json
BACKTEST_OBSERVED_OUT ?= run-observed.json
BACKTEST_INPUT ?= $(BACKTEST_WEEKLY_OUT)
BACKTEST_ALL_OUT ?= published-runs

SHELL_APP_PORT := $(APP_PORT)
SHELL_DATABASE_URL := $(DATABASE_URL)
SHELL_CORS_ALLOWED_ORIGINS := $(CORS_ALLOWED_ORIGINS)
SHELL_COLLECT_INTERVAL := $(COLLECT_INTERVAL)
SHELL_RISK_FREE_RATE := $(RISK_FREE_RATE)
SHELL_TSETMC_BASE_URL := $(TSETMC_BASE_URL)
SHELL_TSETMC_USER_AGENT := $(TSETMC_USER_AGENT)
SHELL_TSETMC_TIMEOUT := $(TSETMC_TIMEOUT)
SHELL_TSETMC_MAX_ATTEMPTS := $(TSETMC_MAX_ATTEMPTS)
SHELL_TSETMC_RATE_LIMIT := $(TSETMC_RATE_LIMIT)
SHELL_SNAPSHOT_TIME := $(SNAPSHOT_TIME)
SHELL_SNAPSHOT_TRIES := $(SNAPSHOT_TRIES)
SHELL_SNAPSHOT_RETRY_DELAY := $(SNAPSHOT_RETRY_DELAY)

-include .env

DATABASE_URL ?= postgres://Finova:Finova@localhost:5432/Finova?sslmode=disable
ifneq ($(SHELL_DATABASE_URL),)
DATABASE_URL := $(SHELL_DATABASE_URL)
endif
ifneq ($(SHELL_APP_PORT),)
APP_PORT := $(SHELL_APP_PORT)
endif
ifneq ($(SHELL_CORS_ALLOWED_ORIGINS),)
CORS_ALLOWED_ORIGINS := $(SHELL_CORS_ALLOWED_ORIGINS)
endif
ifneq ($(SHELL_COLLECT_INTERVAL),)
COLLECT_INTERVAL := $(SHELL_COLLECT_INTERVAL)
endif
ifneq ($(SHELL_RISK_FREE_RATE),)
RISK_FREE_RATE := $(SHELL_RISK_FREE_RATE)
endif
ifneq ($(SHELL_TSETMC_BASE_URL),)
TSETMC_BASE_URL := $(SHELL_TSETMC_BASE_URL)
endif
ifneq ($(SHELL_TSETMC_USER_AGENT),)
TSETMC_USER_AGENT := $(SHELL_TSETMC_USER_AGENT)
endif
ifneq ($(SHELL_TSETMC_TIMEOUT),)
TSETMC_TIMEOUT := $(SHELL_TSETMC_TIMEOUT)
endif
ifneq ($(SHELL_TSETMC_MAX_ATTEMPTS),)
TSETMC_MAX_ATTEMPTS := $(SHELL_TSETMC_MAX_ATTEMPTS)
endif
ifneq ($(SHELL_TSETMC_RATE_LIMIT),)
TSETMC_RATE_LIMIT := $(SHELL_TSETMC_RATE_LIMIT)
endif
ifneq ($(SHELL_SNAPSHOT_TIME),)
SNAPSHOT_TIME := $(SHELL_SNAPSHOT_TIME)
endif
ifneq ($(SHELL_SNAPSHOT_TRIES),)
SNAPSHOT_TRIES := $(SHELL_SNAPSHOT_TRIES)
endif
ifneq ($(SHELL_SNAPSHOT_RETRY_DELAY),)
SNAPSHOT_RETRY_DELAY := $(SHELL_SNAPSHOT_RETRY_DELAY)
endif

export APP_PORT DATABASE_URL CORS_ALLOWED_ORIGINS COLLECT_INTERVAL RISK_FREE_RATE
export TSETMC_BASE_URL TSETMC_USER_AGENT TSETMC_TIMEOUT TSETMC_MAX_ATTEMPTS TSETMC_RATE_LIMIT
export SNAPSHOT_TIME SNAPSHOT_TRIES SNAPSHOT_RETRY_DELAY

db:
	docker compose -f ../docker-compose.yml up -d db

# Destructive: deletes the Docker PostgreSQL volume (and all of its data), then
# starts a brand-new empty database. It does not affect a separately configured
# external PostgreSQL instance.
db-reset:
	docker compose -f ../docker-compose.yml down -v
	docker compose -f ../docker-compose.yml up -d db

migrate:
ifeq ($(OS),Windows_NT)
	@powershell -NoProfile -ExecutionPolicy Bypass -Command "$$files=Get-ChildItem 'migrations' -Filter '*.up.sql' | Sort-Object Name; if ([string]::IsNullOrWhiteSpace('$(DATABASE_URL)')) { Write-Error 'DATABASE_URL is required. Copy .env.example to .env or set DATABASE_URL in your shell.'; exit 2 }; foreach ($$file in $$files) { Write-Host \"Applying $$($$file.Name)\"; psql '$(DATABASE_URL)' -v ON_ERROR_STOP=1 -f $$file.FullName; if ($$LASTEXITCODE -ne 0) { Write-Error 'Migration failed. For a database with earlier migrations, use migrate-one FILE=migrations/<migration>.up.sql.'; exit 1 } }"
else
	@if [ -z "$(DATABASE_URL)" ]; then \
		echo "DATABASE_URL is required. Copy .env.example to .env or set DATABASE_URL in your shell." >&2; \
		exit 2; \
	fi
	@set -e; \
	for file in migrations/*.up.sql; do \
		echo "Applying $$file"; \
		psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f "$$file" || { \
			echo "Migration failed." >&2; \
			echo "For migrations on a database that already has the market tables, use 'make migrate-one FILE=migrations/<migration>.up.sql'." >&2; \
			echo "Apply migrations only once; rerunning migration 000001 on an existing schema may report that tables already exist." >&2; \
			exit 1; \
		}; \
	done
endif

migrate-one:
ifeq ($(OS),Windows_NT)
	@powershell -NoProfile -ExecutionPolicy Bypass -Command "if ('$(FILE)' -eq '') { Write-Error 'FILE is required, for example: make migrate-one FILE=migrations/000012_backtest_run_details.up.sql'; exit 2 }; if ([string]::IsNullOrWhiteSpace('$(DATABASE_URL)')) { Write-Error 'DATABASE_URL is required. Copy .env.example to .env or set DATABASE_URL in your shell.'; exit 2 }; psql '$(DATABASE_URL)' -v ON_ERROR_STOP=1 -f '$(FILE)'"
else
	@if [ -z "$(FILE)" ]; then \
		echo "FILE is required, for example: make migrate-one FILE=migrations/000012_backtest_run_details.up.sql" >&2; \
		exit 2; \
	fi
	@if [ -z "$(DATABASE_URL)" ]; then \
		echo "DATABASE_URL is required. Copy .env.example to .env or set DATABASE_URL in your shell." >&2; \
		exit 2; \
	fi
	psql "$(DATABASE_URL)" -v ON_ERROR_STOP=1 -f "$(FILE)"
endif

demo-load:
	go run ./cmd/backfill import testdata/demo
	go run ./cmd/metrics recompute

# Fetch daily history for every option currently listed by TSETMC (typically
# up to about 60 days), plus the matching underlying prices. Requires a
# migrated database and network access; it can take roughly 15 minutes.
backfill-history:
	go run ./cmd/backfill history

# Write a portable gzip-CSV copy of the market tables. Usage:
#   make data-export DIR=../market-data-2026-11-30
data-export:
	@if [ -z "$(DIR)" ]; then \
		echo "DIR is required, for example: make data-export DIR=../market-data-YYYY-MM-DD" >&2; \
		exit 2; \
	fi
	go run ./cmd/backfill export "$(DIR)"

# Load a gzip-CSV copy into an empty, migrated database. Usage:
#   make data-import DIR=../market-data-2026-11-30
# It deliberately does not pass --replace, so a non-empty database is safe.
data-import:
	@if [ -z "$(DIR)" ]; then \
		echo "DIR is required, for example: make data-import DIR=../market-data-YYYY-MM-DD" >&2; \
		exit 2; \
	fi
	go run ./cmd/backfill import "$(DIR)"

# Create the project-local Python environment required by database-backed runs.
backtest-setup:
	cd ../backtest && python -m venv .venv && .venv/bin/python -m pip install -r requirements.txt

# List the strategy templates understood by the Python backtest engine.
backtest-templates:
	cd ../backtest && $(PYTHON) -m finova_backtest templates

# Recommended presentation run: three years of adjusted underlying data with
# synthetic weekly expiries and Black-Scholes/HV20 option prices. This writes
# JSON only; it does not persist a run to the API database.
backtest-weekly:
	cd ../backtest && $(PYTHON) -m finova_backtest run \
		--db "$(DATABASE_URL)" \
		--prices-csv ../data-pipeline/output/underlyings_daily.csv \
		--underlying "$(BACKTEST_UNDERLYING)" \
		--template "$(BACKTEST_TEMPLATE)" \
		--entry-days "$(BACKTEST_ENTRY_DAYS)" \
		--expiries weekly \
		--out "$(BACKTEST_WEEKLY_OUT)"

# Later, after recorded option expiries exist: run using snapshot prices only.
# It exits with a clear message until a completed observed expiry is available.
backtest-observed:
	cd ../backtest && $(PYTHON) -m finova_backtest run \
		--db "$(DATABASE_URL)" \
		--underlying "$(BACKTEST_UNDERLYING)" \
		--template "$(BACKTEST_TEMPLATE)" \
		--entry-days "$(BACKTEST_ENTRY_DAYS)" \
		--expiries observed \
		--no-model \
		--out "$(BACKTEST_OBSERVED_OUT)"

# Store a JSON result written by the Python engine. The Go API reads this row
# from backtest_runs; no API-server restart is needed after it succeeds.
backtest-store:
	cd ../backtest && $(PYTHON) scripts/store_run.py --db "$(DATABASE_URL)" --input "$(BACKTEST_INPUT)"

# Generate the weekly model run, then publish it to PostgreSQL for GET /backtests.
backtest-publish-weekly: backtest-weekly backtest-store

# Populate the Backtests page with a weekly model run for every template of the
# selected underlying. This creates nine result JSON files and database rows.
backtest-publish-showcase:
	@for template in long-call long-put covered-call protective-put collar bull-call-spread bear-put-spread long-straddle long-strangle; do \
		$(MAKE) --no-print-directory backtest-publish-weekly BACKTEST_TEMPLATE=$$template BACKTEST_WEEKLY_OUT=showcase-$$template.json || exit $$?; \
	done

# Run every template on every symbol known to the database, then write both the
# JSON artifacts and the corresponding backtest_runs rows. This can take time.
backtest-publish-all:
	cd ../backtest && $(PYTHON) scripts/publish_all.py \
		--db "$(DATABASE_URL)" \
		--prices-csv ../data-pipeline/output/underlyings_daily.csv \
		--entry-days "$(BACKTEST_ENTRY_DAYS)" \
		--output-dir "$(BACKTEST_ALL_OUT)"

run:
	go run ./cmd/api

test:
	go test ./...

snapshot:
	go run ./cmd/snapshot daemon
