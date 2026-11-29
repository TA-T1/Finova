"""Task 9: the fixed set of runs and how they are stored."""
import json
from datetime import date, timedelta

import pytest

from finova_backtest import runs
from finova_backtest.data import MarketData
from finova_backtest.engine import Rule, run_backtest
from finova_backtest.templates import TEMPLATES

U = "X"


def market(days=500):
    start = date(2025, 1, 1)
    # a gently oscillating price, so HV20 is positive and both directions occur
    rows = [(start + timedelta(days=i), p, p) for i in range(days)
            for p in [2000 * (1 + 0.02 * ((i % 7) - 3) / 3 + 0.0002 * i)]]
    return MarketData([], {U: rows})


class FakeCursor:
    def __init__(self, log):
        self.log = log

    def execute(self, sql, params=()):
        self.log.append((sql, params))


class FakeConn:
    def __init__(self):
        self.log, self.transactions = [], 0

    def transaction(self):
        conn = self

        class Tx:
            def __enter__(self):
                conn.transactions += 1

            def __exit__(self, *exc):
                return False

        return Tx()

    def cursor(self):
        return FakeCursor(self.log)


def test_builds_one_row_per_underlying_and_template():
    rows, notes = runs.build_runs(market(), [U], ["long-call", "covered-call"])
    assert [r["model_name"] for r in rows] == ["strategy:long-call", "strategy:covered-call"]
    assert notes == []
    for r in rows:
        assert r["params"]["underlying"] == U and r["params"]["sizing"] == "outlay"
        assert r["equity_curve"][0]["equity"] == 1.0
        assert {"median_return_on_risk", "total_return_without_best_5"} <= set(r["metrics"])


def test_unknown_underlying_is_reported_not_stored():
    rows, notes = runs.build_runs(market(), ["nope"], ["long-call"])
    assert rows == [] and notes == ["nope: no price history, left out"]


def test_default_set_is_the_documented_one():
    assert len(runs.MAIN_UNDERLYINGS) == 6 and len(TEMPLATES) == 9


def test_every_row_is_valid_json():
    rows, _ = runs.build_runs(market(), [U])
    for r in rows:
        for value in runs._values(r):
            if isinstance(value, str) and value[:1] in "{[":
                json.loads(value)


def test_saving_replaces_the_previous_run_in_one_transaction():
    rows, _ = runs.build_runs(market(), [U], ["long-call", "long-put"])
    conn = FakeConn()
    assert runs.save_runs(conn, rows) == 2
    assert conn.transactions == 1
    kinds = [sql.split()[0] for sql, _ in conn.log]
    assert kinds == ["DELETE", "INSERT", "DELETE", "INSERT"]
    assert conn.log[0][1] == ("strategy:long-call", U)
    assert len(conn.log[1][1]) == len(runs.COLUMNS) == conn.log[1][0].count("%s")


def test_outlay_sizing_only_differs_when_shares_are_held():
    m = market()
    expiries = runs.expiries_for(m, U, "weekly")
    for template, same in [("long-call", True), ("bull-call-spread", True), ("protective-put", False)]:
        risk = run_backtest(m, U, Rule(template), expiries)
        outlay = run_backtest(m, U, Rule(template, sizing="outlay"), expiries)
        assert risk.trades and [t.pnl for t in risk.trades] == [t.pnl for t in outlay.trades]
        equal = risk.metrics["total_return"] == pytest.approx(outlay.metrics["total_return"])
        assert equal is same, template


def test_unknown_sizing_is_rejected():
    with pytest.raises(ValueError):
        Rule("long-call", sizing="margin")


def test_return_without_best_trades():
    row = {"params": {"sizing": "risk", "allocation": 0.1},
           "trades": [{"pnl": p, "capital_at_risk": 100, "net_premium": 100, "return_on_risk": p / 100}
                      for p in (-100, -50, 10, 20, 30, 40, 50, 5000)]}
    out = runs.robustness(row)
    assert out["total_return_without_best_5"] == pytest.approx(0.1 * (-1.0 - 0.5 + 0.1))
    assert out["median_return_on_risk"] == pytest.approx(0.25)
