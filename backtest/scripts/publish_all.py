"""Run and publish weekly model backtests for every underlying known to the DB.

Loads market data once, then writes one JSON result and one ``backtest_runs``
row for every underlying/template pair that produces at least one trade.
"""
from __future__ import annotations

import argparse
import json
import sys
from datetime import timedelta
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

from finova_backtest import Rule, TEMPLATES, expiries_weekly, load_db, run_backtest, to_backtest_run
from finova_backtest.data import load_prices_csv
from store_run import store


def arguments() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Run and persist weekly strategy backtests for all known underlyings.")
    parser.add_argument("--db", required=True, help="PostgreSQL connection URL")
    parser.add_argument("--prices-csv", required=True, help="Adjusted underlying daily-price CSV")
    parser.add_argument("--entry-days", type=int, default=30)
    parser.add_argument("--output-dir", type=Path, default=Path("published-runs"))
    parser.add_argument("--underlying", action="append", dest="underlyings", help="Limit to one or more symbols")
    parser.add_argument("--template", action="append", dest="templates", choices=sorted(TEMPLATES), help="Limit to one or more templates")
    return parser.parse_args()


def main() -> int:
    args = arguments()
    market = load_db(args.db).with_daily(load_prices_csv(args.prices_csv))
    underlyings = args.underlyings or market.underlyings()
    templates = args.templates or sorted(TEMPLATES)
    args.output_dir.mkdir(parents=True, exist_ok=True)

    stored = skipped = failed = 0
    for underlying in underlyings:
        first, last = market.first_day(underlying), market.last_day(underlying)
        if first is None or last is None:
            print(f"skip underlying={underlying}: no price history")
            skipped += len(templates)
            continue
        start = max(first + timedelta(days=60), last - timedelta(days=3 * 365))
        expiries = expiries_weekly(start, last)
        if not expiries:
            print(f"skip underlying={underlying}: no weekly expiry window")
            skipped += len(templates)
            continue

        for template in templates:
            try:
                result = run_backtest(market, underlying, Rule(template, entry_days=args.entry_days), expiries)
                if not result.trades:
                    print(f"skip underlying={underlying} template={template}: no valid trades")
                    skipped += 1
                    continue
                row = to_backtest_run(result)
                directory = args.output_dir / underlying
                directory.mkdir(parents=True, exist_ok=True)
                path = directory / f"{template}.json"
                with path.open("w", encoding="utf-8") as f:
                    json.dump(row, f, ensure_ascii=False, indent=1)
                run_id = store(args.db, row)
                print(
                    f"stored id={run_id} underlying={underlying} template={template} "
                    f"trades={result.metrics['trades']} return={result.metrics['total_return']:.3f} file={path}"
                )
                stored += 1
            except Exception as exc:
                print(f"failed underlying={underlying} template={template}: {exc}")
                failed += 1

    print(f"complete stored={stored} skipped={skipped} failed={failed}")
    return 1 if failed else 0


if __name__ == "__main__":
    raise SystemExit(main())
