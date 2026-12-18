package database

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const cointegrationMigration = "000015_cointegration.up.sql"

func schemaBeforeCointegration(t *testing.T) (*pgxpool.Pool, string, string) {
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
	schema := fmt.Sprintf("cointegration_migration_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Close()
		_, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
	})

	files, err := filepath.Glob("../../migrations/*.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	for _, file := range files {
		if filepath.Base(file) >= cointegrationMigration {
			break
		}
		sql, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("apply %s: %v", file, err)
		}
	}

	up, err := os.ReadFile(filepath.Join("../../migrations", cointegrationMigration))
	if err != nil {
		t.Fatal(err)
	}
	down, err := os.ReadFile("../../migrations/000015_cointegration.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	return db, string(up), string(down)
}

func TestMigration015IsRepeatableAndRollsBack(t *testing.T) {
	db, up, down := schemaBeforeCointegration(t)
	ctx := context.Background()

	if _, err := db.Exec(ctx, up); err != nil {
		t.Fatalf("apply migration: %v", err)
	}
	if _, err := db.Exec(ctx, up); err != nil {
		t.Fatalf("apply migration twice: %v", err)
	}

	var firstID, secondID int
	if err := db.QueryRow(ctx, `INSERT INTO underlyings (symbol) VALUES ('AAA') RETURNING id`).Scan(&firstID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO underlyings (symbol) VALUES ('BBB') RETURNING id`).Scan(&secondID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `
		INSERT INTO underlying_iv_daily
			(underlying_id, trade_date, atm_iv, expiry_used, contracts_used)
		VALUES ($1, '2026-11-24', 0.35, '2026-12-24', 4)`, firstID); err != nil {
		t.Fatalf("insert IV observation: %v", err)
	}
	if _, err := db.Exec(ctx, `
		INSERT INTO cointegration_results
			(series, a_id, b_id, window, as_of, n_obs, status,
			 eg_pvalue_ab, eg_pvalue_ba, johansen_trace, hedge_ratio,
			 half_life_days, stability_share, correlation, spread_series, recommendation)
		VALUES ('price', $1, $2, '1y', '2026-11-24', 120, 'ok',
		        0.02, 0.03, 12.5, 1.2, 20, 0.8, 0.7,
		        '[{"date":"2026-11-24","spread":0.1,"z":1.2}]', '{}')`,
		firstID, secondID); err != nil {
		t.Fatalf("insert cointegration result: %v", err)
	}

	if _, err := db.Exec(ctx, down); err != nil {
		t.Fatalf("rollback migration: %v", err)
	}
	if _, err := db.Exec(ctx, down); err != nil {
		t.Fatalf("rollback migration twice: %v", err)
	}
	for _, table := range []string{"underlying_iv_daily", "cointegration_results"} {
		var exists bool
		if err := db.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		if exists {
			t.Errorf("table %s remains after rollback", table)
		}
	}
}
