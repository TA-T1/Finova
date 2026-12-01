"""Store one ``to_backtest_run`` JSON result in PostgreSQL.

The strategy engine deliberately stays database-write-free. This is its explicit
hand-off to the Go API: generate JSON first, then store it in ``backtest_runs``.
"""
from __future__ import annotations

import argparse
import json
from pathlib import Path


REQUIRED = {
    "model_name", "params", "start_date", "end_date", "win_rate",
    "max_drawdown", "total_return", "equity_curve", "metrics", "trades", "skipped",
}


def load_run(path: Path) -> dict:
    with path.open(encoding="utf-8") as f:
        run = json.load(f)
    if not isinstance(run, dict):
        raise ValueError("run JSON must be an object")
    missing = sorted(REQUIRED - run.keys())
    if missing:
        raise ValueError(f"run JSON is missing required fields: {', '.join(missing)}")
    if not isinstance(run["params"], dict) or not isinstance(run["metrics"], dict):
        raise ValueError("run JSON params and metrics must be objects")
    for name in ("equity_curve", "trades", "skipped"):
        if not isinstance(run[name], list):
            raise ValueError(f"run JSON {name} must be an array")
    return run


def store(database_url: str, run: dict) -> int:
    import psycopg
    from psycopg.types.json import Jsonb

    with psycopg.connect(database_url) as conn:
        with conn.cursor() as cur:
            cur.execute(
                """
                INSERT INTO backtest_runs
                    (model_name, params, start_date, end_date, win_rate,
                     max_drawdown, total_return, equity_curve, metrics, trades, skipped)
                VALUES
                    (%s, %s, %s, %s, %s, %s, %s, %s, %s, %s, %s)
                RETURNING id
                """,
                (
                    run["model_name"], Jsonb(run["params"]), run["start_date"], run["end_date"], run["win_rate"],
                    run["max_drawdown"], run["total_return"], Jsonb(run["equity_curve"]),
                    Jsonb(run["metrics"]), Jsonb(run["trades"]), Jsonb(run["skipped"]),
                ),
            )
            row = cur.fetchone()
    return row[0]


def main() -> int:
    parser = argparse.ArgumentParser(description="Store a Finova strategy-backtest JSON result in PostgreSQL.")
    parser.add_argument("--db", required=True, help="PostgreSQL connection URL")
    parser.add_argument("--input", required=True, type=Path, help="JSON written by finova_backtest run")
    args = parser.parse_args()
    run = load_run(args.input)
    run_id = store(args.db, run)
    print(f"stored backtest id={run_id} model={run['model_name']} underlying={run['params'].get('underlying')} trades={run['metrics'].get('trades')}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
