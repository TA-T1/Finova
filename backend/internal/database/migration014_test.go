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

const marketDaysMigration = "000014_market_days.up.sql"

func schemaBeforeMarketDays(t *testing.T) (*pgxpool.Pool, string, string) {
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
	schema := fmt.Sprintf("market_days_migration_test_%d", time.Now().UnixNano())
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
		if filepath.Base(file) >= marketDaysMigration {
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

	up, err := os.ReadFile(filepath.Join("../../migrations", marketDaysMigration))
	if err != nil {
		t.Fatal(err)
	}
	down, err := os.ReadFile("../../migrations/000014_market_days.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	return db, string(up), string(down)
}

func TestMigration014IsRepeatableAndRollsBack(t *testing.T) {
	db, up, down := schemaBeforeMarketDays(t)
	ctx := context.Background()

	if _, err := db.Exec(ctx, up); err != nil {
		t.Fatalf("apply migration: %v", err)
	}
	if _, err := db.Exec(ctx, up); err != nil {
		t.Fatalf("apply migration twice: %v", err)
	}
	for _, table := range []string{
		"underlying_daily_spreads",
		"market_day_features",
		"clustering_runs",
		"market_day_clusters",
		"clusters",
	} {
		var exists bool
		if err := db.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		if !exists {
			t.Errorf("table %s was not created", table)
		}
	}

	if _, err := db.Exec(ctx, down); err != nil {
		t.Fatalf("rollback migration: %v", err)
	}
	if _, err := db.Exec(ctx, down); err != nil {
		t.Fatalf("rollback migration twice: %v", err)
	}
	for _, table := range []string{
		"underlying_daily_spreads",
		"market_day_features",
		"clustering_runs",
		"market_day_clusters",
		"clusters",
	} {
		var exists bool
		if err := db.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		if exists {
			t.Errorf("table %s remains after rollback", table)
		}
	}
}
