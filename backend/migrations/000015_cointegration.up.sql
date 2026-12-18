BEGIN;

CREATE TABLE IF NOT EXISTS underlying_iv_daily (
    underlying_id  INT NOT NULL REFERENCES underlyings(id) ON DELETE CASCADE,
    trade_date     DATE NOT NULL,
    atm_iv         DOUBLE PRECISION NOT NULL CHECK (atm_iv >= 0),
    expiry_used    DATE NOT NULL,
    contracts_used INT NOT NULL CHECK (contracts_used > 0),
    PRIMARY KEY (underlying_id, trade_date)
);

CREATE INDEX IF NOT EXISTS idx_underlying_iv_daily_trade_date
    ON underlying_iv_daily (trade_date, underlying_id);

CREATE TABLE IF NOT EXISTS cointegration_results (
    series          TEXT NOT NULL CHECK (series IN ('price', 'iv')),
    a_id            INT NOT NULL REFERENCES underlyings(id) ON DELETE CASCADE,
    b_id            INT NOT NULL REFERENCES underlyings(id) ON DELETE CASCADE,
    window          TEXT NOT NULL CHECK (window IN ('6m', '1y', '2y')),
    as_of           DATE NOT NULL,
    n_obs           INT NOT NULL CHECK (n_obs >= 0),
    status          TEXT NOT NULL CHECK (status IN ('ok', 'insufficient_data')),
    eg_pvalue_ab    DOUBLE PRECISION CHECK (eg_pvalue_ab IS NULL OR eg_pvalue_ab BETWEEN 0 AND 1),
    eg_pvalue_ba    DOUBLE PRECISION CHECK (eg_pvalue_ba IS NULL OR eg_pvalue_ba BETWEEN 0 AND 1),
    johansen_trace  DOUBLE PRECISION,
    hedge_ratio     DOUBLE PRECISION,
    half_life_days  DOUBLE PRECISION CHECK (half_life_days IS NULL OR half_life_days > 0),
    stability_share DOUBLE PRECISION CHECK (
        stability_share IS NULL OR stability_share BETWEEN 0 AND 1
    ),
    correlation     DOUBLE PRECISION CHECK (correlation IS NULL OR correlation BETWEEN -1 AND 1),
    spread_series   JSONB CHECK (
        spread_series IS NULL OR jsonb_typeof(spread_series) = 'array'
    ),
    recommendation  JSONB CHECK (
        recommendation IS NULL OR jsonb_typeof(recommendation) = 'object'
    ),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (series, a_id, b_id, window, as_of),
    CHECK (a_id <> b_id),
    CHECK (
        status <> 'ok'
        OR n_obs >= CASE WHEN series = 'price' THEN 120 ELSE 60 END
    )
);

CREATE INDEX IF NOT EXISTS idx_cointegration_results_lookup
    ON cointegration_results (series, window, as_of DESC, a_id, b_id);

COMMIT;
