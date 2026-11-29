# Task 9: Backtest runs for the demo and report

Owner role: Data. Depends on: task 7 (demo dataset), task 8 (engine). Unblocks: task 10 (report), and the data behind tasks 11 and 18.

## What the task was
Run the engine for a fixed set of templates on the main underlyings and write the results to `backtest_runs`.

## How to run
```bash
cd backend
make migrate demo-load          # empty database; needs migration 000012
cd ../backtest
pip install -r requirements.txt
python -m finova_backtest save-runs --db "$DATABASE_URL"            # 54 rows
python -m finova_backtest save-runs --data-dir ../backend/testdata/demo --dry-run   # no database
```
Running again replaces the earlier run of the same (template, underlying), so there are no duplicates. Rows of signal models are not touched. No new table or migration was needed: `metrics`, `trades` and `skipped` of migration 000012 hold the details.

## The fixed set
- **Templates:** all 9.
- **Underlyings:** اهرم, خودرو, شستا, وبملت, فملی (the five with the largest option traded value in `quote_snapshots` of the demo dataset), plus شپنا (already used by the demo and the front end's sample data).
- **Rule:** enter 30 calendar days before expiry, hold to expiry, engine default fees, allocation 5%.
- **Expiries:** synthetic weekly (Wednesday) calendar over the last three years, because no real expiry has passed in the data yet. **Every price is a model price** (`modelPricedShare = 1`).

Code: `backtest/finova_backtest/runs.py`, subcommand `save-runs` in `cli.py`, tests `backtest/tests/test_runs.py`.

## Changes to the engine (task 8) — please review
1. **Halted days are no longer trading days** (`data.py`). Days with zero volume carried the price forward. They were 8–19% of days for the main underlyings, which pulled HV20 down to a few percent (near-free model options) and allowed entries on closed days.
2. **Symbols of the adjusted price CSV are converted to Persian letters.** With `--prices-csv`, فملی and four others had no price history.
3. **New `Rule.sizing`**, default `"risk"` (unchanged behaviour). The task 9 runs use `"outlay"`: the allocation is applied to `max(capital at risk, cash paid to open)`. It matters only for strategies holding shares. A protective put can have a maximum loss of 0.01% of the position's cost, and sizing on that assumed unlimited borrowed money: total return was 21,593% for فملی, 40% with `outlay`. Win rate and per-trade P&L are the same in both.

## Two metrics added to each run
- `median_return_on_risk`
- `total_return_without_best_5`: total return if the five best trades had not happened (floored at -100%; it ignores the order of trades).

## Read before quoting any number (for task 10 and the demo)
- **These are not market results.** Prices are Black-Scholes at HV20: no volatility smile, spreads, liquidity or option price limits. Far out-of-the-money options are very cheap in the model and sometimes pay tens of times their cost, which drives the large returns of the option-buying strategies (long strangle: several hundred to over 2000%). Compare `total_return` with `total_return_without_best_5`; the gap is often large and some runs turn negative.
- `total_return` is a sum of `allocation × return` on a fixed starting equity, with overlapping weekly trades. It is not the growth of one account.
- A drawdown of 100% (some bull call spreads) means the curve hit zero; the engine floors it there.
- Per trade, `return_on_risk` can be below -100% (fees are not part of the maximum loss) and very large for protective puts (tiny maximum loss). `avg_return_on_risk` is distorted the same way; prefer the median.
- The model's strike grid takes its relative step from today's listed strikes, a mild use of later information.
- Fees are placeholders; settlement uses the close.
- Stored underlying prices in the demo dataset are adjusted up to 2026-11-07 and raw after it. On a live database they are raw; pass `--prices-csv` there.
- The results page says each trade "puts 5% of equity at risk". With `outlay` sizing, for share strategies it is 5% of equity invested.

## Verification
- `python -m pytest` in `backtest/`: 43 tests pass, no database needed.
- Throwaway PostgreSQL 16: all migrations applied, demo dataset imported, `save-runs` run twice: 54 rows, 54 distinct (template, underlying), none without metrics or trades.
- Go API on that database: `GET /api/v1/backtests` returns 54, 9 per underlying; filtering and `GET /backtests/:id` return metrics, trades and equity curve.
- Three stored trades (protective put, long call, long put) recomputed from the database with separate code: entry price and P&L match.
- Not checked: the results page in the browser; results on real (non-model) option prices.
