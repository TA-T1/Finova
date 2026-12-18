BEGIN;

CREATE TABLE IF NOT EXISTS underlying_daily_spreads (
    underlying_id  INT NOT NULL REFERENCES underlyings(id) ON DELETE CASCADE,
    trade_date     DATE NOT NULL,
    best_bid       BIGINT,
    best_ask       BIGINT,
    spread_pct     DOUBLE PRECISION CHECK (spread_pct IS NULL OR spread_pct >= 0),
    queue_side     TEXT CHECK (queue_side IS NULL OR queue_side IN ('buy', 'sell')),
    source         TEXT NOT NULL CHECK (source IN ('tsetmc_history', 'snapshot')),
    PRIMARY KEY (underlying_id, trade_date),
    CHECK (best_bid IS NULL OR best_bid > 0),
    CHECK (best_ask IS NULL OR best_ask > 0)
);

CREATE TABLE IF NOT EXISTS market_day_features (
    underlying_id       INT NOT NULL,
    trade_date          DATE NOT NULL,
    is_active           BOOLEAN NOT NULL DEFAULT true,
    daily_return        DOUBLE PRECISION,
    abs_return          DOUBLE PRECISION,
    intraday_range      DOUBLE PRECISION,
    gap                 DOUBLE PRECISION,
    close_location      DOUBLE PRECISION,
    relative_volume     DOUBLE PRECISION,
    spread_pct          DOUBLE PRECISION,
    spread_source       TEXT CHECK (spread_source IS NULL OR spread_source IN ('real', 'proxy')),
    queue_side          TEXT CHECK (queue_side IS NULL OR queue_side IN ('buy', 'sell')),
    standardized_per_stock JSONB NOT NULL DEFAULT '{}'::jsonb
        CHECK (jsonb_typeof(standardized_per_stock) = 'object'),
    standardized_global JSONB NOT NULL DEFAULT '{}'::jsonb
        CHECK (jsonb_typeof(standardized_global) = 'object'),
    feature_version     TEXT NOT NULL,
    PRIMARY KEY (underlying_id, trade_date),
    FOREIGN KEY (underlying_id, trade_date)
        REFERENCES underlying_daily_prices(underlying_id, trade_date) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_market_day_features_trade_date
    ON market_day_features (trade_date, underlying_id);

CREATE TABLE IF NOT EXISTS clustering_runs (
    id          BIGSERIAL PRIMARY KEY,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    algorithm   TEXT NOT NULL,
    k           INT NOT NULL CHECK (k > 0),
    features    JSONB NOT NULL DEFAULT '[]'::jsonb
        CHECK (jsonb_typeof(features) = 'array'),
    params      JSONB NOT NULL DEFAULT '{}'::jsonb
        CHECK (jsonb_typeof(params) = 'object'),
    quality     JSONB NOT NULL DEFAULT '{}'::jsonb
        CHECK (jsonb_typeof(quality) = 'object'),
    is_current  BOOLEAN NOT NULL DEFAULT false
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_clustering_runs_one_current
    ON clustering_runs (is_current) WHERE is_current;

CREATE TABLE IF NOT EXISTS clusters (
    run_id        BIGINT NOT NULL REFERENCES clustering_runs(id) ON DELETE CASCADE,
    cluster_id    INT NOT NULL CHECK (cluster_id >= 0),
    label         TEXT,
    label_fa      TEXT,
    description   TEXT,
    centroid      JSONB NOT NULL DEFAULT '{}'::jsonb
        CHECK (jsonb_typeof(centroid) = 'object'),
    stats         JSONB NOT NULL DEFAULT '{}'::jsonb
        CHECK (jsonb_typeof(stats) = 'object'),
    example_days  JSONB NOT NULL DEFAULT '[]'::jsonb
        CHECK (jsonb_typeof(example_days) = 'array'),
    PRIMARY KEY (run_id, cluster_id)
);

CREATE TABLE IF NOT EXISTS market_day_clusters (
    run_id                BIGINT NOT NULL REFERENCES clustering_runs(id) ON DELETE CASCADE,
    underlying_id         INT NOT NULL,
    trade_date            DATE NOT NULL,
    cluster_id            INT NOT NULL CHECK (cluster_id >= 0),
    distance_to_centroid  DOUBLE PRECISION CHECK (
        distance_to_centroid IS NULL OR distance_to_centroid >= 0
    ),
    PRIMARY KEY (run_id, underlying_id, trade_date),
    FOREIGN KEY (run_id, cluster_id)
        REFERENCES clusters(run_id, cluster_id) ON DELETE CASCADE,
    FOREIGN KEY (underlying_id, trade_date)
        REFERENCES market_day_features(underlying_id, trade_date) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_market_day_clusters_lookup
    ON market_day_clusters (run_id, cluster_id, underlying_id, trade_date);

COMMIT;
