# Task 7: Option history backfill and demo dataset

Owner role: Crawl. PR: #11 (`feat/crawl-history-backfill`), **stacked on #8**: its base is `feat/crawl-snapshot-rebased`; retarget to `main` once #8 is merged.
Depends on: task 2 (hard). Unblocks: task 9 (backtest runs), the offline demo (task 19).

## What the task was
Use TSETMC `GetClosingPriceDailyList` to fill `quote_snapshots` for the current contracts (history has no bid/ask or open interest, about 60 days per contract), and save a full market snapshot that can be loaded into a database for an offline demo.

## What was built

### `backend/internal/backfill/` (history backfill)
`Run(ctx, src, write, opts...)`:
1. Reads today's option chain (`OptionMarketWatch`) and lists every call and put once, sorted by symbol.
2. Fetches each underlying's daily history once (for `underlying_price`), then each contract's history (`GetClosingPriceDailyList/{insCode}/0`, raw).
3. Builds `snapshot.Row` values: `close_price` = settlement price (`pClosing`), `last_price` = last trade (`pDrCotVal`), `volume`, `value`, `trade_count` (`zTotTran`), `underlying_price` = the underlying's last price (else settlement) on the same date, NULL if that day is missing.
4. Drops days from today on (Tehran), days after the contract's expiry, and days with no volume and no price.
5. Writes in batches of 20,000 rows, so an interrupted run keeps its progress.
A failed contract or underlying is logged and counted (`failed`), and the run continues. Options: `WithLimit(n)`, `WithClock`, `WithLogger`.

Bid, ask and open interest are not in history, so they stay `0`, which in this table means "unknown". A backtest must not use a backfilled row for bid/ask pricing.

### Never overwrites live data
`snapshot.InsertMissing` (new, in `internal/snapshot/store.go`) uses `ON CONFLICT (trade_date, contract_symbol) DO NOTHING`. The existing upsert was refactored (`mergeHead` + `mergeUpdate`/`mergeSkip`, shared `write`) so the live path behaves exactly as before. A live snapshot with bid/ask/open interest always wins, and the backfill can be rerun safely.

### `backend/internal/demodata/` (export / import)
Tables, in load order: `underlyings`, `underlying_daily_prices`, `option_contracts`, `option_quotes` (newest row per contract only), `option_metrics` (newest per contract, from `option_metrics_latest`; **optional**), `underlying_quotes` (newest per underlying), `quote_snapshots`. Each becomes `<table>.csv.gz` with a header row.
- `Export` uses `COPY (query) TO STDOUT` per table.
- `Import` loads all tables in one transaction, takes the column list from each file's header, resets the id sequences past the loaded ids, and refuses a database whose market tables are not empty unless `replace` is set (`TRUNCATE ... RESTART IDENTITY CASCADE`). It checks the files exist before touching the database. `option_metrics.csv.gz` is optional: a dataset without it (made before it was added) imports, with a log line, and leaves the table empty.

### `backend/cmd/backfill`
```
backfill history [-limit N]         fill quote_snapshots from TSETMC (about 15 min at 2 req/s)
backfill export <dir>               save the market tables to <dir>/*.csv.gz
backfill import [-replace] <dir>    load them
backfill save-market <file.json>    save one live MarketSnapshot (loadable with source.NewFake)
```
`history` and `save-market` reach TSETMC; `export` and `import` need only `DATABASE_URL`.

### Other changes
- `datasource.DailyPrice` gained `TradeCount`; the TSETMC client reads `zTotTran` into it.
- `docs/api.md`: new section "History backfill and demo dataset".

### The committed demo dataset: `backend/testdata/demo/` (1.3 MB)
Market data taken **2026-11-24** after the close; regenerated **2026-11-29** (Tehran) with metrics and one spelling. The market was closed then, so the quotes were not refreshed.

| Table | Rows |
|---|---|
| `underlyings` | 30 |
| `underlying_daily_prices` | 19,009 (2023-11-08 to 2026-11-24) |
| `option_contracts` | 1,818 |
| `option_quotes` | 1,818 (newest per contract) |
| `option_metrics` | 1,694 (newest per contract; the 124 contracts that had expired by 2026-11-29 have none) |
| `underlying_quotes` | 30 (newest per underlying) |
| `quote_snapshots` | 59,642 (2026-07-29 to 2026-11-24: 57,824 history rows and the 1,818 live rows of 2026-11-24) |

- **Spelling:** every symbol and name uses Persian `ی`/`ک`, and every snapshot row matches a row of `option_contracts` and `underlyings`.
- **Metrics:** calculated by `go run ./cmd/metrics recompute` from the stored quotes (`ts` = the quote's time). Of the 559 active contracts that traded, all have `marketPrice` and `delta`, and 528 have `impliedVolatility` (the rest are priced outside the no-arbitrage bounds). 46 implied volatilities fall outside 0.05 to 3 (36 on contracts that did not trade, priced near 1 rial; 10 high ones, 5 of them on traded contracts).
- `underlying_daily_prices` is the **back-adjusted** three-year series from `data-pipeline/output/underlyings_daily.csv` (rounded to whole rials), with raw prices only after that file's last date (2026-11-07). Three underlyings that are not in that file (`سامان`, `دوایکس`, `اتکاسا`) have **raw** prices throughout (728, 386 and 185 rows). Reason below.
- `option_quotes.prev_close` is empty: these quotes were stored before that column existed.

Load into an empty database:
```bash
cd backend
make db migrate demo-load run
```
`demo-load` imports the files and runs `recompute` again. That rewrites the metric rows of the contracts that are still active on the day it runs; the others keep the imported ones.

To regenerate it: import it into an empty migrated database, collect new data if the market is open (`POST /api/v1/market/collect/options`, then `go run ./cmd/snapshot run`), run `go run ./cmd/metrics recompute`, then `rm -rf testdata/demo && go run ./cmd/backfill export testdata/demo`.

## Tests
- `internal/backfill`: rows from history by hand (prices, identity, bid/ask/OI zero, underlying price), today and after-expiry rows dropped, underlying falls back to settlement price, missing underlying history gives NULL price, a failed contract is counted and skipped, `WithLimit`, underlying history fetched once, empty chain is an error.
- `internal/snapshot` (DB): `InsertMissing` leaves existing rows untouched.
- `internal/demodata` (DB): export then import round trip (row counts, newest quote only, sequences usable after import, non-empty database refused, `replace` works), import with missing files fails before touching the database, metrics round-trip (newest per contract only, NULLs kept), a dataset without the metrics file imports, and the committed dataset imports.
- DB tests need `TEST_DATABASE_URL`; they run against a throw-away schema and skip otherwise.

## Findings other people need
1. **`adjusted=1` returns one row** for these instruments. So `POST /market/collect/daily/:insCode?adjusted=true` (recommended by `docs/calculation-layer.md`) stores a single day. Raw (`adjusted=false`) has the full history but contains jumps at capital increases (for example 3862 to 611). Those jumps read as volatility in HV20 for the next 20 trading days. The demo dataset uses the adjusted CSV instead. The calculation layer needs a real source of adjusted prices.
2. **No past expiry exists in `quote_snapshots`.** Only contracts listed today are in the chain; expired contracts are not listed, so their `insCode`s are unknown and cannot be backfilled. The backtest (task 8/9) is therefore model-priced until the daily snapshot has run past some expiries.
3. History does not include today; today comes from the live snapshot.
4. The collector refuses to collect outside market hours (409). Seeding the dev database off-hours required bypassing that guard locally; this was not committed.
5. Underlying names from the market watch carry Arabic letters (for example `اتكاسا`). Fixed since: see finding 6.

6. **Symbols were spelled two ways in `quote_snapshots` (found 2026-11-26, fixed 2026-11-28).** The backfill (and the collector) kept TSETMC's
   Arabic `ي`/`ك`; the live snapshot normalized to Persian letters, so 7 underlyings appeared under two spellings and 214 contract symbols of the
   2026-11-24 live snapshot matched no row of `option_contracts`. The fix:
   - Persian `ی`/`ک` is the canonical form. The TSETMC client applies `datasource.NormalizeText` to every symbol and name while parsing, so the
     collector, backfill and snapshot receive the same strings. Instrument codes and ISINs are not changed.
   - Migration `000013_normalize_persian_letters` converts stored rows (idempotent, one transaction). Rows that collapse to one spelling are merged,
     keeping the one with more data; it stops with an error, changing nothing, if they are not the same instrument. On this dataset:

     | | before | after |
     |---|---|---|
     | distinct underlyings in `quote_snapshots` | 37 | 30 |
     | distinct contracts in `quote_snapshots` | 2,010 | 1,818 |
     | live rows of 2026-11-24 without an `option_contracts` row | 214 | 0 |
     | `quote_snapshots` rows | 59,642 | 59,642 |

     No two rows collided, so nothing was merged or deleted.

## Limits
- Only contracts in today's chain, about 60 trading days each; illiquid or new contracts have few rows (1,746 of 1,818 contracts have any history).
- A full run is about 1,800 requests, around 15 minutes at the default 2 requests per second.

## For task 9 and other consumers
Treat `bid_price = ask_price = open_interest = 0` as unknown, not as real zeros. Rows from the live snapshot (`trade_date` 2026-11-24 in the demo set) are the only ones with those fields.
