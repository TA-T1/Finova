package database

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

const normalizeMigration = "000013_normalize_persian_letters.up.sql"

// schemaBefore applies the migrations older than 000013 to a throw-away schema
// and returns a pool using it, with the text of migration 000013.
func schemaBefore(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping database test")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("migration_test_%d", rand.Int63())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Close()
		admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
	})
	files, err := filepath.Glob("../../migrations/*.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	for _, f := range files {
		if filepath.Base(f) >= normalizeMigration {
			break
		}
		ddl, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, string(ddl)); err != nil {
			t.Fatalf("apply %s: %v", f, err)
		}
	}
	migration, err := os.ReadFile("../../migrations/" + normalizeMigration)
	if err != nil {
		t.Fatal(err)
	}
	return db, string(migration)
}

func exec(t *testing.T, db *pgxpool.Pool, statements ...string) {
	t.Helper()
	for _, s := range statements {
		if _, err := db.Exec(context.Background(), s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

func query(t *testing.T, db *pgxpool.Pool, sql string) string {
	t.Helper()
	var out string
	if err := db.QueryRow(context.Background(), sql).Scan(&out); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return out
}

// Underlying 1 and contract 1 are spelled with Arabic letters, 2 with Persian
// ones: the same instruments twice, with data on both sides.
func TestMigration013MergesBothSpellings(t *testing.T) {
	db, migration := schemaBefore(t)
	exec(t, db,
		`INSERT INTO underlyings (id, symbol, name, isin, ins_code, kind) VALUES
			(1, 'كاريس', 'صندوق كاريس', 'ISIN1', 'U1', 'fund'),
			(2, 'کاریس', NULL, NULL, NULL, 'other')`,
		`INSERT INTO underlying_daily_prices (underlying_id, trade_date, close) VALUES
			(1, '2026-11-01', 10), (1, '2026-11-02', 11), (2, '2026-11-02', 99), (2, '2026-11-03', 12)`,
		`INSERT INTO underlying_quotes (underlying_id, ts, last_price) VALUES
			(1, '2026-11-01', 10), (2, '2026-11-01', 99)`,
		`INSERT INTO option_contracts (id, symbol, underlying_id, option_type, strike_price, expiry_date, ins_code) VALUES
			(1, 'ضكاريس1', 1, 'call', 100, '2026-12-01', 'C1'),
			(2, 'ضکاریس1', 2, 'call', 100, '2026-12-01', NULL)`,
		`INSERT INTO option_quotes (contract_id, ts, last_price) VALUES
			(1, '2026-11-01', 5), (1, '2026-11-02', 6), (2, '2026-11-02', 99), (2, '2026-11-03', 7)`,
		`INSERT INTO option_metrics (contract_id, ts, underlying_price, days_to_expiry, risk_free_rate, moneyness, intrinsic_value)
			VALUES (1, '2026-11-01', 10, 30, 0.3, 'OTM', 0), (2, '2026-11-01', 99, 30, 0.3, 'OTM', 0)`,
		`INSERT INTO users (id, email, password_hash) VALUES (1, 'a@example.com', 'x')`,
		`INSERT INTO strategies (id, user_id, name) VALUES (1, 1, 's')`,
		`INSERT INTO strategy_legs (strategy_id, contract_id, underlying_id, side, quantity, price) VALUES (1, 2, 2, 'buy', 1, 1)`,
		`INSERT INTO signals (underlying_id, contract_id, model_name, action) VALUES (2, 2, 'm', 'enter')`,
		`INSERT INTO portfolio_trades (user_id, contract_id, underlying_id, side, quantity, price, traded_at)
			VALUES (1, 2, 2, 'buy', 1, 1, now())`,
		// 11-01 only backfilled, 11-02 under both spellings (the live row has bid/ask/OI).
		`INSERT INTO quote_snapshots (trade_date, contract_symbol, underlying_symbol, option_type, strike, expiry,
				bid_price, ask_price, open_interest, captured_at) VALUES
			('2026-11-01', 'ضكاريس1', 'كاريس', 'call', 100, '2026-12-01', 0, 0, 0, now()),
			('2026-11-02', 'ضكاريس1', 'كاريس', 'call', 100, '2026-12-01', 0, 0, 0, now()),
			('2026-11-02', 'ضکاریس1', 'کاریس', 'call', 100, '2026-12-01', 4, 6, 50, now() - interval '1 hour')`,
		`INSERT INTO backtest_runs (model_name, params, trades) VALUES
			('m', '{"underlying": "كاريس"}', '[{"symbol": "ضكاريس1", "pnl": 1.5}]')`,
	)

	const state = `SELECT concat_ws(E'\n',
		(SELECT string_agg(t::text, ';' ORDER BY t::text) FROM underlyings t),
		(SELECT string_agg(t::text, ';' ORDER BY t::text) FROM underlying_daily_prices t),
		(SELECT string_agg(t::text, ';' ORDER BY t::text) FROM underlying_quotes t),
		(SELECT string_agg(t::text, ';' ORDER BY t::text) FROM option_contracts t),
		(SELECT string_agg(t::text, ';' ORDER BY t::text) FROM option_quotes t),
		(SELECT string_agg(t::text, ';' ORDER BY t::text) FROM option_metrics t),
		(SELECT string_agg(t::text, ';' ORDER BY t::text) FROM quote_snapshots t),
		(SELECT string_agg(t::text, ';' ORDER BY t::text) FROM backtest_runs t))`

	exec(t, db, migration)
	after := query(t, db, state)
	exec(t, db, migration)
	if again := query(t, db, state); again != after {
		t.Errorf("second run changed data:\n%s\n---\n%s", after, again)
	}
	if strings.ContainsAny(after, "يىك") {
		t.Errorf("Arabic letters remain:\n%s", after)
	}

	for sql, want := range map[string]string{
		// Underlying 1 has more data (equal counts of contracts, then lower id).
		`SELECT string_agg(concat_ws(',', id, symbol, name, isin, ins_code, kind), ';') FROM underlyings`: "1,کاریس,صندوق کاریس,ISIN1,U1,fund",
		// The kept row wins a duplicate date; the other dates move over.
		`SELECT string_agg(concat_ws(',', underlying_id, trade_date, close), ';' ORDER BY trade_date) FROM underlying_daily_prices`:                  "1,2026-11-01,10;1,2026-11-02,11;1,2026-11-03,12",
		`SELECT string_agg(concat_ws(',', underlying_id, last_price), ';') FROM underlying_quotes`:                                                   "1,10",
		`SELECT string_agg(concat_ws(',', id, symbol, underlying_id, ins_code), ';') FROM option_contracts`:                                          "1,ضکاریس1,1,C1",
		`SELECT string_agg(concat_ws(',', contract_id, last_price), ';' ORDER BY ts) FROM option_quotes`:                                             "1,5;1,6;1,7",
		`SELECT string_agg(concat_ws(',', contract_id, underlying_price), ';') FROM option_metrics`:                                                  "1,10",
		`SELECT concat_ws(',', contract_id, underlying_id) FROM strategy_legs`:                                                                       "1,1",
		`SELECT concat_ws(',', contract_id, underlying_id) FROM signals`:                                                                             "1,1",
		`SELECT concat_ws(',', contract_id, underlying_id) FROM portfolio_trades`:                                                                    "1,1",
		`SELECT string_agg(concat_ws(',', trade_date, contract_symbol, underlying_symbol, bid_price), ';' ORDER BY trade_date) FROM quote_snapshots`: "2026-11-01,ضکاریس1,کاریس,0;2026-11-02,ضکاریس1,کاریس,4",
		`SELECT concat_ws(',', params->>'underlying', trades->0->>'symbol', trades->0->>'pnl') FROM backtest_runs`:                                   "کاریس,ضکاریس1,1.5",
	} {
		if got := query(t, db, sql); got != want {
			t.Errorf("%s\n got  %s\n want %s", sql, got, want)
		}
	}
}

// Two contracts that only share a spelling must stop the migration, and nothing
// (including the already merged underlyings) may change.
func TestMigration013RefusesDifferentInstruments(t *testing.T) {
	db, migration := schemaBefore(t)
	exec(t, db,
		`INSERT INTO underlyings (id, symbol, ins_code) VALUES (1, 'كاريس', 'U1'), (2, 'کاریس', NULL)`,
		`INSERT INTO option_contracts (symbol, underlying_id, option_type, strike_price, expiry_date) VALUES
			('ضكاريس1', 1, 'call', 100, '2026-12-01'),
			('ضکاریس1', 1, 'call', 200, '2026-12-01')`,
	)
	conn, err := db.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	_, err = conn.Exec(context.Background(), migration)
	if err == nil || !strings.Contains(err.Error(), "not the same instrument") {
		t.Fatalf("err = %v, want a refusal", err)
	}
	if _, err := conn.Exec(context.Background(), "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	if got := query(t, db, `SELECT count(*)::text FROM underlyings`); got != "2" {
		t.Fatalf("underlyings = %s, want 2 (nothing changed)", got)
	}
}
