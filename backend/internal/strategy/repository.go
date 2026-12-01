package strategy

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"Finova/internal/datasource"
)

type OptionContract struct {
	ID           int
	Symbol       string
	OptionType   string
	StrikePrice  int64
	ExpiryDate   time.Time
	ContractSize int
	UnderlyingID int
	MarketPrice  *float64
	Greeks       *LegGreeks
}

type Underlying struct {
	ID     int
	Symbol string
	Price  *float64
}

// RepositoryInterface is the storage boundary used by the strategy handlers.
type RepositoryInterface interface {
	OptionContract(context.Context, int) (*OptionContract, error)
	Underlying(context.Context, int) (*Underlying, error)
	UnderlyingBySymbol(context.Context, string) (*Underlying, error)
	OptionContractsForExpiry(context.Context, int, time.Time, time.Time) ([]OptionContract, error)
}

type Repository struct {
	db *pgxpool.Pool
}

func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

const optionContractSelect = `
	SELECT c.id, c.symbol, c.option_type::text, c.strike_price, c.expiry_date,
	       c.contract_size, c.underlying_id,
	       m.market_price, m.delta, m.gamma, m.vega_per_pct, m.theta_per_day, m.rho_per_pct
	FROM option_contracts c
	LEFT JOIN option_metrics_latest m ON m.contract_id = c.id`

func (r *Repository) OptionContract(ctx context.Context, id int) (*OptionContract, error) {
	return scanOptionContract(r.db.QueryRow(ctx, optionContractSelect+` WHERE c.id = $1`, id))
}

func (r *Repository) Underlying(ctx context.Context, id int) (*Underlying, error) {
	const query = `
		SELECT u.id, u.symbol,
		       COALESCE(
		         (SELECT NULLIF(q.last_price, 0)::double precision
		          FROM underlying_quotes q WHERE q.underlying_id = u.id AND q.last_price > 0
		          ORDER BY q.ts DESC LIMIT 1),
		         (SELECT NULLIF(q.close_price, 0)::double precision
		          FROM underlying_quotes q WHERE q.underlying_id = u.id AND q.close_price > 0
		          ORDER BY q.ts DESC LIMIT 1),
		         (SELECT p.close::double precision
		          FROM underlying_daily_prices p WHERE p.underlying_id = u.id AND p.close > 0
		          ORDER BY p.trade_date DESC LIMIT 1)
		       )
		FROM underlyings u WHERE u.id = $1`
	var value Underlying
	if err := r.db.QueryRow(ctx, query, id).Scan(&value.ID, &value.Symbol, &value.Price); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &value, nil
}

func (r *Repository) UnderlyingBySymbol(ctx context.Context, symbol string) (*Underlying, error) {
	symbol = datasource.NormalizeText(symbol)
	const query = `
		SELECT id FROM underlyings WHERE symbol = $1`
	var id int
	if err := r.db.QueryRow(ctx, query, symbol).Scan(&id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return r.Underlying(ctx, id)
}

func (r *Repository) OptionContractsForExpiry(ctx context.Context, underlyingID int, expiry, today time.Time) ([]OptionContract, error) {
	query := optionContractSelect + `
		WHERE c.underlying_id = $1 AND c.expiry_date = $2::date AND c.expiry_date >= $3::date
		ORDER BY c.strike_price ASC, c.option_type::text ASC, c.id ASC`
	rows, err := r.db.Query(ctx, query, underlyingID, expiry.Format("2006-01-02"), today.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]OptionContract, 0)
	for rows.Next() {
		item, err := scanOptionContract(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, rows.Err()
}

type rowScanner interface {
	Scan(...any) error
}

func scanOptionContract(row rowScanner) (*OptionContract, error) {
	var item OptionContract
	var delta, gamma, vega, theta, rho *float64
	if err := row.Scan(
		&item.ID, &item.Symbol, &item.OptionType, &item.StrikePrice, &item.ExpiryDate,
		&item.ContractSize, &item.UnderlyingID, &item.MarketPrice,
		&delta, &gamma, &vega, &theta, &rho,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if delta != nil || gamma != nil || vega != nil || theta != nil || rho != nil {
		item.Greeks = &LegGreeks{Delta: delta, Gamma: gamma, Vega: vega, Theta: theta, Rho: rho}
	}
	return &item, nil
}
