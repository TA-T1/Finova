from __future__ import annotations

import argparse
import json
import os
import sys
from datetime import date, timedelta

from . import data as data_mod
from . import runs as runs_mod
from .engine import Fees, Rule, completed_expiries, expiries_weekly, run_backtest, to_backtest_run
from .templates import TEMPLATES


def _parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(prog="finova_backtest", description="Backtest an option strategy rule over past expiries.")
    sub = p.add_subparsers(dest="cmd", required=True)
    sub.add_parser("templates", help="list the strategy templates")
    r = sub.add_parser("run", help="run one rule on one underlying")
    src = r.add_mutually_exclusive_group(required=True)
    src.add_argument("--data-dir", help="demo dataset directory (backfill export)")
    src.add_argument("--db", help="PostgreSQL URL")
    r.add_argument("--prices-csv", help="adjusted underlying prices (data-pipeline/output/underlyings_daily.csv); "
                                        "recommended: the database's raw prices have capital-increase jumps")
    r.add_argument("--underlying", required=True, help="underlying symbol, e.g. خودرو")
    r.add_argument("--template", required=True, choices=sorted(TEMPLATES))
    r.add_argument("--entry-days", type=int, default=30, help="calendar days before expiry to open (default 30)")
    r.add_argument("--quantity", type=int, default=1)
    r.add_argument("--exit", choices=["expiry", "target_stop"], default="expiry")
    r.add_argument("--target", type=float, help="exit at this profit, as a fraction of capital at risk (0.5 = 50%%)")
    r.add_argument("--stop", type=float, help="exit at this loss, as a fraction of capital at risk")
    r.add_argument("--fill", choices=["last", "mid", "cross"], default="last")
    r.add_argument("--allocation", type=float, default=0.05, help="fraction of the starting equity risked per trade")
    r.add_argument("--no-model", action="store_true", help="snapshot prices only; skip expiries that need Black-Scholes")
    r.add_argument("--expiries", choices=["observed", "weekly"], default="observed",
                   help="observed: expiries seen in quote_snapshots that have passed; "
                        "weekly: a synthetic Wednesday calendar (model-priced)")
    r.add_argument("--from", dest="start", type=date.fromisoformat, help="weekly: first expiry date")
    r.add_argument("--to", dest="end", type=date.fromisoformat, help="weekly: last expiry date")
    r.add_argument("--out", help="write the result JSON here (default: print a summary)")

    s = sub.add_parser("save-runs", help="run the fixed set (task 9) and store it in backtest_runs")
    s.add_argument("--db", default=os.environ.get("DATABASE_URL"),
                   help="PostgreSQL URL to write to, and to read from unless --data-dir (default: DATABASE_URL)")
    s.add_argument("--data-dir", help="read the market data from a demo dataset directory instead")
    s.add_argument("--prices-csv", help="adjusted underlying prices to use instead of the stored ones")
    s.add_argument("--underlyings", nargs="+", default=list(runs_mod.MAIN_UNDERLYINGS))
    s.add_argument("--templates", nargs="+", choices=sorted(TEMPLATES), default=list(TEMPLATES))
    s.add_argument("--entry-days", type=int, default=runs_mod.ENTRY_DAYS)
    s.add_argument("--expiries", choices=["weekly", "observed"], default="weekly")
    s.add_argument("--dry-run", action="store_true", help="compute and print, write nothing")
    return p


def _save_runs(args) -> int:
    if not args.data_dir and not args.db:
        print("give --db (or DATABASE_URL) or --data-dir", file=sys.stderr)
        return 2
    if not args.dry_run and not args.db:
        print("--db (or DATABASE_URL) is required to write; add --dry-run to only look", file=sys.stderr)
        return 2
    if args.data_dir:
        market = data_mod.load_dir(args.data_dir, args.prices_csv)
    else:
        market = data_mod.load_db(args.db)
        if args.prices_csv:
            market = market.with_daily(data_mod.load_prices_csv(args.prices_csv))
    rows, notes = runs_mod.build_runs(market, args.underlyings, args.templates, args.expiries, args.entry_days)
    for note in notes:
        print(note, file=sys.stderr)
    if not rows:
        print("nothing to store", file=sys.stderr)
        return 3
    print(runs_mod.summary_table(rows))
    if args.dry_run:
        print(f"dry run: {len(rows)} runs not written")
        return 0
    import psycopg

    with psycopg.connect(args.db) as conn:
        print(f"wrote {runs_mod.save_runs(conn, rows)} runs to backtest_runs")
    return 0


def main(argv=None) -> int:
    args = _parser().parse_args(argv)
    if args.cmd == "save-runs":
        return _save_runs(args)
    if args.cmd == "templates":
        for t in TEMPLATES.values():
            legs = ", ".join(f"{l.side} {l.type}" + (f" {l.strike.rule}{l.strike.steps or ''}" if l.strike else "") for l in t.legs)
            print(f"{t.id:18} {t.outlook:9} {t.name_fa:14} {legs}")
        return 0

    market = data_mod.load_dir(args.data_dir, args.prices_csv) if args.data_dir else data_mod.load_db(args.db)
    if args.db and args.prices_csv:
        market = market.with_daily(data_mod.load_prices_csv(args.prices_csv))
    u = args.underlying
    if u not in market.underlyings():
        print(f"unknown underlying {u!r}; known: {', '.join(market.underlyings())}", file=sys.stderr)
        return 2
    rule = Rule(args.template, entry_days=args.entry_days, quantity=args.quantity, exit=args.exit,
                target_pct=args.target, stop_pct=args.stop, fill=args.fill, allocation=args.allocation,
                allow_model=not args.no_model, fees=Fees())
    if args.expiries == "weekly":
        first, last = market.first_day(u), market.last_day(u)
        # default: the last three years (the length of the project's price dataset), once HV20 exists
        start = args.start or max(first + timedelta(days=60), last - timedelta(days=3 * 365))
        end = args.end or last
        expiries = expiries_weekly(start, end)
    else:
        expiries = completed_expiries(market, u)
        if not expiries:
            print("no expiry of this underlying has passed within the data yet (quote_snapshots only holds "
                  "contracts that are still listed). Use --expiries weekly for a model-priced backtest.", file=sys.stderr)
            return 3
    res = run_backtest(market, u, rule, expiries)
    out = to_backtest_run(res)
    if args.out:
        with open(args.out, "w", encoding="utf-8") as f:
            json.dump(out, f, ensure_ascii=False, indent=1)
    m = res.metrics
    print(f"{u} {rule.template_id}: {m['trades']} trades, {m['skipped']} skipped, "
          f"win rate {m['win_rate']}, total return {m['total_return']:.3f}, max drawdown {m['max_drawdown']:.3f}")
    return 0
