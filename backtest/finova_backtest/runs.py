"""Task 9: the fixed set of backtest runs for the demo and the report.

Runs every strategy template on the main underlyings and stores one
``backtest_runs`` row per (template, underlying), with the ``metrics``,
``trades`` and ``skipped`` columns of migration 000012.
"""
from __future__ import annotations

import json
import statistics
from datetime import timedelta
from typing import Sequence

from .data import MarketData
from .engine import Rule, completed_expiries, expiries_weekly, run_backtest, to_backtest_run
from .templates import TEMPLATES

# The five underlyings with the largest option traded value in quote_snapshots
# (demo dataset, 2026-07-29 to 2026-11-24), plus شپنا, which the demo and the
# front end's sample data already use.
MAIN_UNDERLYINGS = ("اهرم", "خودرو", "شستا", "وبملت", "فملی", "شپنا")

ENTRY_DAYS = 30
# Size positions by the cash they need, not only by their maximum loss (see Rule.sizing).
SIZING = "outlay"
HISTORY_DAYS = 3 * 365  # the length of the project's price dataset
WARMUP_DAYS = 60        # HV20 and the entry offset need earlier prices

COLUMNS = ("model_name", "params", "start_date", "end_date", "win_rate", "max_drawdown",
           "total_return", "equity_curve", "metrics", "trades", "skipped")
_JSON_COLUMNS = {"params", "equity_curve", "metrics", "trades", "skipped"}


def expiries_for(data: MarketData, underlying: str, calendar: str) -> list:
    """``weekly``: synthetic Wednesdays over the last three years (model prices).
    ``observed``: expiries seen in quote_snapshots that have already passed."""
    if calendar == "observed":
        return completed_expiries(data, underlying)
    first, last = data.first_day(underlying), data.last_day(underlying)
    start = max(first + timedelta(days=WARMUP_DAYS), last - timedelta(days=HISTORY_DAYS))
    return expiries_weekly(start, last)


def robustness(row: dict, best_n: int = 5) -> dict:
    """How much of a run rests on a few trades. Added to the run's ``metrics``.

    ``total_return_without_best_5`` is the total return had the five best trades
    not happened; a strategy that only wins through them is not a finding.
    """
    rule = row["params"]
    returns = []
    for t in row["trades"]:
        base = t["capital_at_risk"]
        if rule["sizing"] == "outlay":
            base = max(base, t["net_premium"])
        returns.append(max(t["pnl"] / base, -1.0))
    rest = sorted(returns)[:-best_n]
    return {"median_return_on_risk": statistics.median(t["return_on_risk"] for t in row["trades"]),
            "total_return_without_best_5": max(rule["allocation"] * sum(rest), -1.0)}  # -100% is all of it


def build_runs(data: MarketData, underlyings: Sequence[str] = MAIN_UNDERLYINGS,
               templates: Sequence[str] = tuple(TEMPLATES), calendar: str = "weekly",
               entry_days: int = ENTRY_DAYS) -> tuple[list[dict], list[str]]:
    """Return (rows to store, human-readable notes about runs that were left out)."""
    rows, notes = [], []
    known = set(data.underlyings())
    for u in underlyings:
        if u not in known or data.first_day(u) is None:
            notes.append(f"{u}: no price history, left out")
            continue
        expiries = expiries_for(data, u, calendar)
        for t in templates:
            row = to_backtest_run(run_backtest(data, u, Rule(t, entry_days=entry_days, sizing=SIZING), expiries))
            if not row["trades"]:
                notes.append(f"{u} {t}: no trade could be made, left out")
                continue
            row["metrics"].update(robustness(row))
            rows.append(row)
    return rows, notes


def _values(row: dict) -> list:
    # allow_nan=False: NaN is not valid JSON and the API could not read the row back
    return [json.dumps(row[c], ensure_ascii=False, allow_nan=False) if c in _JSON_COLUMNS else row[c]
            for c in COLUMNS]


DELETE_SQL = "DELETE FROM backtest_runs WHERE model_name = %s AND params->>'underlying' = %s"
INSERT_SQL = (f"INSERT INTO backtest_runs ({', '.join(COLUMNS)}) VALUES "
              f"({', '.join('%s::jsonb' if c in _JSON_COLUMNS else '%s' for c in COLUMNS)})")


def save_runs(conn, rows: Sequence[dict]) -> int:
    """Store ``rows`` in one transaction; return how many were written.

    There is one stored run per (template, underlying): an earlier one is
    replaced, so running again never duplicates. Rows of signal models are not
    touched.
    """
    with conn.transaction():
        cur = conn.cursor()
        for row in rows:
            cur.execute(DELETE_SQL, (row["model_name"], row["params"]["underlying"]))
            cur.execute(INSERT_SQL, _values(row))
    return len(rows)


def summary_table(rows: Sequence[dict]) -> str:
    lines = [f"{'underlying':<10} {'template':<18} {'trades':>6} {'skipped':>7} {'win':>6} "
             f"{'return':>8} {'no top5':>8} {'max dd':>7} {'model':>6}"]
    for r in rows:
        m = r["metrics"]
        lines.append(f"{r['params']['underlying']:<10} {r['params']['template_id']:<18} {m['trades']:>6} "
                     f"{m['skipped']:>7} {m['win_rate']:>6.1%} {m['total_return']:>8.1%} "
                     f"{m['total_return_without_best_5']:>8.1%} {m['max_drawdown']:>7.1%} "
                     f"{m['model_priced_share']:>6.0%}")
    return "\n".join(lines)
