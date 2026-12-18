package marketdays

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

func TestRepositoryReadsMarketDayData(t *testing.T) {
	db := newMarketDaysTestDB(t)
	ctx := context.Background()
	seedMarketDays(t, db)
	repo := NewRepository(db)

	clusters, err := repo.Clusters(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if clusters.Run == nil || clusters.Run.K != 2 || len(clusters.Clusters) != 2 ||
		clusters.Clusters[0].Label == nil || *clusters.Clusters[0].Label != "Calm" {
		t.Fatalf("clusters = %+v", clusters)
	}

	timeline, err := repo.Timeline(ctx, "كاريس", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(timeline) != 3 || timeline[0].Underlying != "کاریس" ||
		timeline[0].ClusterID == nil || *timeline[0].ClusterID != 0 ||
		timeline[0].Open == nil || *timeline[0].Open != 100 ||
		timeline[0].Label == nil || *timeline[0].Label != "Calm" ||
		timeline[0].StandardizedPerStock["daily_return"] == nil {
		t.Fatalf("timeline = %+v", timeline)
	}

	from, _ := time.Parse(time.DateOnly, "2026-11-25")
	to, _ := time.Parse(time.DateOnly, "2026-11-26")
	filtered, err := repo.DaysByLabel(ctx, "کاریس", "Calm", &from, &to)
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 1 || filtered[0].Date != "2026-11-25" {
		t.Fatalf("filtered days = %+v", filtered)
	}

	reference, err := repo.Day(ctx, "کاریس", mustDate(t, "2026-11-24"))
	if err != nil || reference == nil {
		t.Fatalf("reference = %+v, err=%v", reference, err)
	}
	nearest, err := repo.Similar(ctx, reference, SimilarQuery{
		Mode: "nearest", Features: []string{"daily_return", "gap"}, Scope: "all", Limit: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(nearest) != 3 || nearest[0].Underlying != "BBB" ||
		nearest[1].Date != "2026-11-25" || nearest[2].Date != "2026-11-26" {
		t.Fatalf("nearest days = %+v", nearest)
	}

	clusterDays, err := repo.Similar(ctx, reference, SimilarQuery{
		Mode: "cluster", Features: []string{"daily_return", "gap"}, Scope: "all", Limit: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(clusterDays) != 2 || clusterDays[0].Underlying != "BBB" ||
		clusterDays[1].Date != "2026-11-25" {
		t.Fatalf("same-cluster days = %+v", clusterDays)
	}
}

func newMarketDaysTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping database integration test")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("market_days_repo_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	config, err := pgxpool.ParseConfig(databaseURL)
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

	migrations, err := filepath.Glob("../../migrations/*.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(migrations)
	for _, migration := range migrations {
		sql, err := os.ReadFile(migration)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("apply migration %s: %v", filepath.Base(migration), err)
		}
	}
	return db
}

func seedMarketDays(t *testing.T, db *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	_, err := db.Exec(ctx, `
		INSERT INTO underlyings (id, symbol, ins_code, kind) VALUES
			(1, 'کاریس', 'U1', 'stock'),
			(2, 'BBB', 'U2', 'stock');
		INSERT INTO underlying_daily_prices (underlying_id, trade_date, open, high, low, close) VALUES
			(1, '2026-11-24', 100, 110, 90, 100),
			(1, '2026-11-25', 101, 111, 91, 101),
			(1, '2026-11-26', 102, 112, 92, 102),
			(2, '2026-11-27', 103, 113, 93, 103);
		INSERT INTO market_day_features
			(underlying_id, trade_date, daily_return, gap, spread_source,
			 standardized_per_stock, standardized_global, feature_version) VALUES
			(1, '2026-11-24', 0, 0, 'real', '{"daily_return":0,"gap":0}', '{"daily_return":0,"gap":0}', 'v1'),
			(1, '2026-11-25', -0.5, 0.5, 'proxy', '{"daily_return":-0.5,"gap":0.5}', '{"daily_return":-0.5,"gap":0.5}', 'v1'),
			(1, '2026-11-26', 1, 0, 'real', '{"daily_return":1,"gap":0}', '{"daily_return":1,"gap":0}', 'v1'),
			(2, '2026-11-27', 0.1, 0, 'real', '{"daily_return":0.1,"gap":0}', '{"daily_return":0.1,"gap":0}', 'v1');
		INSERT INTO clustering_runs (algorithm, k, features, params, quality, is_current)
			VALUES ('kmeans', 2, '["daily_return","gap"]', '{}', '{"silhouette":0.4}', true);
		INSERT INTO clusters (run_id, cluster_id, label, label_fa, description, centroid, stats, example_days)
			SELECT id, 0, 'Calm', 'آرام', 'Low movement', '{"daily_return":0}', '{"share":0.5}', '[]'
			FROM clustering_runs WHERE is_current;
		INSERT INTO clusters (run_id, cluster_id, label, label_fa, description, centroid, stats, example_days)
			SELECT id, 1, 'Volatile', 'پرتلاطم', 'Large movement', '{"daily_return":1}', '{"share":0.5}', '[]'
			FROM clustering_runs WHERE is_current;
		INSERT INTO market_day_clusters (run_id, underlying_id, trade_date, cluster_id) VALUES
			((SELECT id FROM clustering_runs WHERE is_current), 1, '2026-11-24', 0),
			((SELECT id FROM clustering_runs WHERE is_current), 1, '2026-11-25', 0),
			((SELECT id FROM clustering_runs WHERE is_current), 1, '2026-11-26', 1),
			((SELECT id FROM clustering_runs WHERE is_current), 2, '2026-11-27', 0)`)
	if err != nil {
		t.Fatal(err)
	}
}

func mustDate(t *testing.T, value string) time.Time {
	t.Helper()
	date, err := time.Parse(time.DateOnly, value)
	if err != nil {
		t.Fatal(err)
	}
	return date
}
