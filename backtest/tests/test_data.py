import csv
import gzip
from datetime import date

from finova_backtest.data import load_dir, load_prices_csv


def test_prices_csv_symbols_use_persian_letters(tmp_path):
    path = tmp_path / "prices.csv"
    # Arabic yeh and kaf, as in data-pipeline/output/underlyings_daily.csv
    path.write_text("symbol,date,adj_last,adj_final\nفملي,2026-11-01,10,11\n"
                    "كاريس,2026-11-01,20,21\n", encoding="utf-8-sig")
    assert set(load_prices_csv(path)) == {"فملی", "کاریس"}


def test_halted_days_are_not_trading_days(tmp_path):
    write(tmp_path / "underlyings.csv.gz", [{"id": "1", "symbol": "S"}])
    rows = [("2026-11-01", "100", "5"), ("2026-11-02", "100", "0"), ("2026-11-03", "101", "")]
    write(tmp_path / "underlying_daily_prices.csv.gz", [
        {"underlying_id": "1", "trade_date": d, "close": c, "final_price": c, "volume": v} for d, c, v in rows])
    write(tmp_path / "quote_snapshots.csv.gz", [{
        "trade_date": "2026-11-03", "contract_symbol": "x", "underlying_symbol": "S", "option_type": "call",
        "strike": "100", "expiry": "2026-12-23", "close_price": "5", "last_price": "5", "bid_price": "0",
        "ask_price": "0", "volume": "1", "underlying_price": ""}])
    # zero volume is dropped; unknown (empty) volume is kept
    assert load_dir(tmp_path).trading_days("S") == [date(2026, 11, 1), date(2026, 11, 3)]

    prices = tmp_path / "prices.csv"
    lines = ["symbol,date,adj_last,adj_final,volume", "S,2026-11-01,1,1,9.0", "S,2026-11-02,1,1,0.0"]
    prices.write_text(chr(10).join(lines), encoding="utf-8")
    assert [d for d, _, _ in load_prices_csv(prices)["S"]] == [date(2026, 11, 1)]


def write(path, rows):
    with gzip.open(path, "wt", encoding="utf-8", newline="") as f:
        w = csv.DictWriter(f, fieldnames=list(rows[0]))
        w.writeheader()
        w.writerows(rows)


def test_load_dir_reads_a_backfill_export(tmp_path):
    write(tmp_path / "underlyings.csv.gz", [{"id": "1", "symbol": "خودرو"}])
    write(tmp_path / "underlying_daily_prices.csv.gz", [
        {"underlying_id": "1", "trade_date": "2026-11-22", "close": "2400", "final_price": "2390"},
        {"underlying_id": "1", "trade_date": "2026-11-23", "close": "2450", "final_price": ""},
    ])
    write(tmp_path / "quote_snapshots.csv.gz", [{
        "trade_date": "2026-11-23", "contract_symbol": "ضخود1", "underlying_symbol": "خودرو", "option_type": "call",
        "strike": "2000", "expiry": "2026-12-23", "close_price": "495", "last_price": "500", "bid_price": "0",
        "ask_price": "0", "volume": "7", "value": "0", "trade_count": "0", "open_interest": "0",
        "underlying_price": "", "captured_at": "2026-11-24 10:00:00+00"}])
    m = load_dir(tmp_path)
    assert m.underlyings() == ["خودرو"]
    q = m.quote("خودرو", date(2026, 12, 23), "call", 2000.0, date(2026, 11, 23))
    assert q.last == 500 and q.close == 495 and q.bid == 0 and q.underlying_price is None
    assert m.spot("خودرو", date(2026, 11, 23)) == 2450  # no snapshot price: the daily close
    assert m.finals_until("خودرو", date(2026, 11, 23), 5) == [2390, 2450]  # missing final -> close
    assert m.day_on_or_before("خودرو", date(2026, 11, 25)) == date(2026, 11, 23)
