package marketdays

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"Finova/internal/datasource"
)

var (
	ErrMissingCluster  = errors.New("day has no current cluster")
	ErrMissingFeatures = errors.New("day is missing selected standardized features")
)

type RepositoryInterface interface {
	Clusters(context.Context) (ClustersResponse, error)
	UnderlyingExists(context.Context, string) (bool, error)
	Timeline(context.Context, string, *time.Time, *time.Time) ([]Day, error)
	Day(context.Context, string, time.Time) (*Day, error)
	Similar(context.Context, *Day, SimilarQuery) ([]SimilarDay, error)
	DaysByLabel(context.Context, string, string, *time.Time, *time.Time) ([]Day, error)
}

type Repository struct {
	db *pgxpool.Pool
}

func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

func (r *Repository) Clusters(ctx context.Context) (ClustersResponse, error) {
	response := ClustersResponse{Clusters: []Cluster{}}
	var run ClusteringRun
	if err := r.db.QueryRow(ctx, `
		SELECT id, created_at, algorithm, k, features, params, quality
		FROM clustering_runs
		WHERE is_current
		ORDER BY created_at DESC, id DESC
		LIMIT 1`).Scan(
		&run.ID, &run.CreatedAt, &run.Algorithm, &run.K,
		&run.Features, &run.Params, &run.Quality,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return response, nil
		}
		return ClustersResponse{}, err
	}
	response.Run = &run

	rows, err := r.db.Query(ctx, `
		SELECT cluster_id, label, label_fa, description, centroid, stats, example_days
		FROM clusters
		WHERE run_id = $1
		ORDER BY cluster_id`, run.ID)
	if err != nil {
		return ClustersResponse{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var cluster Cluster
		if err := rows.Scan(
			&cluster.ID, &cluster.Label, &cluster.LabelFa, &cluster.Description,
			&cluster.Centroid, &cluster.Stats, &cluster.ExampleDays,
		); err != nil {
			return ClustersResponse{}, err
		}
		response.Clusters = append(response.Clusters, cluster)
	}
	if err := rows.Err(); err != nil {
		return ClustersResponse{}, err
	}
	return response, nil
}

func (r *Repository) UnderlyingExists(ctx context.Context, symbol string) (bool, error) {
	var exists bool
	err := r.db.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM underlyings WHERE symbol = $1)`,
		datasource.NormalizeText(symbol),
	).Scan(&exists)
	return exists, err
}

func (r *Repository) Timeline(ctx context.Context, symbol string, from, to *time.Time) ([]Day, error) {
	return r.queryDays(ctx, symbol, from, to, "")
}

func (r *Repository) Day(ctx context.Context, symbol string, date time.Time) (*Day, error) {
	days, err := r.queryDays(ctx, symbol, &date, &date, "")
	if err != nil {
		return nil, err
	}
	if len(days) == 0 {
		return nil, nil
	}
	return &days[0], nil
}

func (r *Repository) DaysByLabel(ctx context.Context, symbol, label string, from, to *time.Time) ([]Day, error) {
	return r.queryDays(ctx, symbol, from, to, label)
}

func (r *Repository) queryDays(ctx context.Context, symbol string, from, to *time.Time, label string) ([]Day, error) {
	rows, err := r.db.Query(ctx, `
		SELECT u.id, u.symbol, f.trade_date,
		       p.open, p.high, p.low, p.close,
		       f.daily_return, f.abs_return, f.intraday_range, f.gap, f.close_location,
		       f.relative_volume, f.spread_pct, f.spread_source, f.queue_side,
		       f.standardized_per_stock, f.standardized_global, f.is_active,
		       mdc.cluster_id, cl.label, cl.label_fa, cl.description,
		       cl.stats, cl.centroid
		FROM underlyings u
		JOIN market_day_features f ON f.underlying_id = u.id
		LEFT JOIN underlying_daily_prices p
		       ON p.underlying_id = f.underlying_id AND p.trade_date = f.trade_date
		LEFT JOIN market_day_clusters mdc
		       ON mdc.underlying_id = f.underlying_id
		      AND mdc.trade_date = f.trade_date
		      AND mdc.run_id = (SELECT id FROM clustering_runs WHERE is_current LIMIT 1)
		LEFT JOIN clusters cl
		       ON cl.run_id = mdc.run_id AND cl.cluster_id = mdc.cluster_id
		WHERE u.symbol = $1
		  AND ($2::date IS NULL OR f.trade_date >= $2)
		  AND ($3::date IS NULL OR f.trade_date <= $3)
		  AND ($4::text = '' OR cl.label = $4 OR cl.label_fa = $4)
		ORDER BY f.trade_date`, datasource.NormalizeText(symbol), from, to, label)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	days := make([]Day, 0)
	for rows.Next() {
		day, err := scanDay(rows)
		if err != nil {
			return nil, err
		}
		days = append(days, day)
	}
	return days, rows.Err()
}

func (r *Repository) Similar(ctx context.Context, reference *Day, query SimilarQuery) ([]SimilarDay, error) {
	if query.Mode == "cluster" && reference.ClusterID == nil {
		return nil, ErrMissingCluster
	}
	referenceValues := standardizedValues(reference, query.Scope)
	if _, ok := selectedFeatureValues(referenceValues, query.Features); !ok {
		return nil, ErrMissingFeatures
	}

	var clusterID *int
	if query.Mode == "cluster" {
		clusterID = reference.ClusterID
	}
	symbolFilter := ""
	if query.Scope == "stock" {
		symbolFilter = reference.Underlying
	}
	rows, err := r.db.Query(ctx, `
		SELECT u.id, u.symbol, f.trade_date,
		       p.open, p.high, p.low, p.close,
		       f.daily_return, f.abs_return, f.intraday_range, f.gap, f.close_location,
		       f.relative_volume, f.spread_pct, f.spread_source, f.queue_side,
		       f.standardized_per_stock, f.standardized_global, f.is_active,
		       mdc.cluster_id, cl.label, cl.label_fa, cl.description,
		       cl.stats, cl.centroid
		FROM underlyings u
		JOIN market_day_features f ON f.underlying_id = u.id
		LEFT JOIN underlying_daily_prices p
		       ON p.underlying_id = f.underlying_id AND p.trade_date = f.trade_date
		LEFT JOIN market_day_clusters mdc
		       ON mdc.underlying_id = f.underlying_id
		      AND mdc.trade_date = f.trade_date
		      AND mdc.run_id = (SELECT id FROM clustering_runs WHERE is_current LIMIT 1)
		LEFT JOIN clusters cl
		       ON cl.run_id = mdc.run_id AND cl.cluster_id = mdc.cluster_id
		WHERE f.is_active
		  AND NOT (f.underlying_id = $1 AND f.trade_date = $2)
		  AND ($3::text = '' OR u.symbol = $3)
		  AND ($4::integer IS NULL OR mdc.cluster_id = $4)
		ORDER BY f.trade_date, u.symbol`,
		reference.UnderlyingID, reference.tradeDate, symbolFilter, clusterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	candidates := make([]Day, 0)
	for rows.Next() {
		day, err := scanDay(rows)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, day)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return rankSimilarDays(reference, candidates, query)
}

func scanDay(rows pgx.Rows) (Day, error) {
	var day Day
	var date time.Time
	var perStock, global []byte
	var stats, centroid []byte
	if err := rows.Scan(
		&day.UnderlyingID, &day.Underlying, &date,
		&day.Open, &day.High, &day.Low, &day.Close,
		&day.DailyReturn, &day.AbsReturn, &day.IntradayRange, &day.Gap, &day.CloseLocation,
		&day.RelativeVolume, &day.SpreadPct, &day.SpreadSource, &day.QueueSide,
		&perStock, &global, &day.IsActive,
		&day.ClusterID, &day.Label, &day.LabelFa, &day.Description, &stats, &centroid,
	); err != nil {
		return Day{}, err
	}
	day.tradeDate = date
	day.Date = date.Format(time.DateOnly)
	var err error
	day.StandardizedPerStock, err = decodeFeatureMap(perStock)
	if err != nil {
		return Day{}, fmt.Errorf("decode per-stock standardized features for %s: %w", day.Date, err)
	}
	day.StandardizedGlobal, err = decodeFeatureMap(global)
	if err != nil {
		return Day{}, fmt.Errorf("decode global standardized features for %s: %w", day.Date, err)
	}
	day.ClusterStats = rawJSON(stats)
	day.ClusterCentroid = rawJSON(centroid)
	return day, nil
}

func decodeFeatureMap(raw []byte) (map[string]*float64, error) {
	values := make(map[string]*float64)
	if len(raw) == 0 {
		return values, nil
	}
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil, err
	}
	if values == nil {
		return map[string]*float64{}, nil
	}
	return values, nil
}

func rawJSON(raw []byte) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage("null")
	}
	return append(json.RawMessage(nil), raw...)
}

func standardizedValues(day *Day, scope string) map[string]*float64 {
	if scope == "all" {
		return day.StandardizedGlobal
	}
	return day.StandardizedPerStock
}

func selectedFeatureValues(values map[string]*float64, features []string) (map[string]*float64, bool) {
	selected := make(map[string]*float64, len(features))
	for _, feature := range features {
		value := values[feature]
		if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) {
			return nil, false
		}
		selected[feature] = value
	}
	return selected, true
}

func rankSimilarDays(reference *Day, candidates []Day, query SimilarQuery) ([]SimilarDay, error) {
	referenceValues, ok := selectedFeatureValues(
		standardizedValues(reference, query.Scope), query.Features,
	)
	if !ok {
		return nil, ErrMissingFeatures
	}
	ranked := make([]SimilarDay, 0, len(candidates))
	for _, candidate := range candidates {
		values, ok := selectedFeatureValues(
			standardizedValues(&candidate, query.Scope), query.Features,
		)
		if !ok {
			continue
		}
		var squaredDistance float64
		for _, feature := range query.Features {
			delta := *referenceValues[feature] - *values[feature]
			squaredDistance += delta * delta
		}
		ranked = append(ranked, SimilarDay{
			Underlying:    candidate.Underlying,
			Date:          candidate.Date,
			Distance:      math.Sqrt(squaredDistance),
			Label:         candidate.Label,
			FeatureValues: values,
		})
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].Distance != ranked[j].Distance {
			return ranked[i].Distance < ranked[j].Distance
		}
		if ranked[i].Date != ranked[j].Date {
			return ranked[i].Date < ranked[j].Date
		}
		return ranked[i].Underlying < ranked[j].Underlying
	})
	if len(ranked) > query.Limit {
		ranked = ranked[:query.Limit]
	}
	return ranked, nil
}

var _ RepositoryInterface = (*Repository)(nil)
