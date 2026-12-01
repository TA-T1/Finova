package strategy

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"Finova/internal/datasource"
)

func TestStrategyRepositoryIntegrationBuildsEveryTemplate(t *testing.T) {
	db := newStrategyTestDB(t)
	ctx := context.Background()
	today := tehranDate(time.Now())
	expiry := today.AddDate(0, 0, 45)

	var underlyingID int
	if err := db.QueryRow(ctx,
		`INSERT INTO underlyings (symbol, kind) VALUES ('یک', 'stock') RETURNING id`).Scan(&underlyingID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO underlying_quotes
		(underlying_id, ts, last_price, close_price)
		VALUES ($1, now(), 2050, 2040)`, underlyingID); err != nil {
		t.Fatal(err)
	}

	strikes := []int64{1800, 1900, 2000, 2100, 2200, 2300, 2400}
	contractCount := 0
	for _, strike := range strikes {
		for _, optionType := range []string{"call", "put"} {
			var contractID int
			symbol := fmt.Sprintf("TEST-%s-%d", optionType, strike)
			if err := db.QueryRow(ctx, `INSERT INTO option_contracts
				(symbol, underlying_id, option_type, strike_price, expiry_date, contract_size)
				VALUES ($1, $2, $3::option_type, $4, $5::date, 1000) RETURNING id`,
				symbol, underlyingID, optionType, strike, expiry.Format("2006-01-02")).Scan(&contractID); err != nil {
				t.Fatal(err)
			}
			marketPrice := float64(100 + strike/100)
			if _, err := db.Exec(ctx, `INSERT INTO option_metrics
				(contract_id, ts, underlying_price, days_to_expiry, risk_free_rate,
				 market_price, price_source, moneyness, intrinsic_value,
				 delta, gamma, vega_per_pct, theta_per_day, rho_per_pct)
				VALUES ($1, now(), 2050, 45, 0.3, $2, 'last', 'ATM', 0,
				 0.5, 0.01, 0.1, -0.1, 0.1)`, contractID, marketPrice); err != nil {
				t.Fatal(err)
			}
			contractCount++
		}
	}

	repo := NewRepository(db)
	underlying, err := repo.UnderlyingBySymbol(ctx, "يك")
	if err != nil || underlying == nil {
		t.Fatalf("Arabic spelling lookup: underlying=%+v err=%v", underlying, err)
	}
	if underlying.ID != underlyingID || underlying.Price == nil || *underlying.Price != 2050 {
		t.Fatalf("resolved underlying = %+v, want id=%d price=2050", underlying, underlyingID)
	}

	var closeOnlyID, dailyOnlyID int
	if err := db.QueryRow(ctx, `INSERT INTO underlyings (symbol, kind) VALUES ('بسته', 'stock') RETURNING id`).Scan(&closeOnlyID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO underlying_quotes (underlying_id, ts, last_price, close_price) VALUES ($1, now(), NULL, 2030)`, closeOnlyID); err != nil {
		t.Fatal(err)
	}
	closeOnly, err := repo.Underlying(ctx, closeOnlyID)
	if err != nil || closeOnly == nil || closeOnly.Price == nil || *closeOnly.Price != 2030 {
		t.Fatalf("close-price fallback = %+v err=%v", closeOnly, err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO underlyings (symbol, kind) VALUES ('روزانه', 'stock') RETURNING id`).Scan(&dailyOnlyID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO underlying_daily_prices (underlying_id, trade_date, close) VALUES ($1, $2::date, 2020)`, dailyOnlyID, today.Format("2006-01-02")); err != nil {
		t.Fatal(err)
	}
	dailyOnly, err := repo.Underlying(ctx, dailyOnlyID)
	if err != nil || dailyOnly == nil || dailyOnly.Price == nil || *dailyOnly.Price != 2020 {
		t.Fatalf("daily close fallback = %+v err=%v", dailyOnly, err)
	}

	contracts, err := repo.OptionContractsForExpiry(ctx, underlyingID, expiry, today)
	if err != nil {
		t.Fatal(err)
	}
	if len(contracts) != contractCount {
		t.Fatalf("OptionContractsForExpiry returned %d rows, want %d", len(contracts), contractCount)
	}
	option, err := repo.OptionContract(ctx, contracts[0].ID)
	if err != nil || option == nil {
		t.Fatalf("OptionContract: option=%+v err=%v", option, err)
	}
	if option.MarketPrice == nil || option.Greeks == nil || option.Greeks.Delta == nil || option.Greeks.Gamma == nil ||
		option.Greeks.Vega == nil || option.Greeks.Theta == nil || option.Greeks.Rho == nil {
		t.Fatalf("latest option metric/Greeks not resolved: %+v", option)
	}

	gin.SetMode(gin.TestMode)
	handler := NewHandler(repo)
	handler.now = func() time.Time {
		return time.Date(today.Year(), today.Month(), today.Day(), 9, 0, 0, 0, datasource.Tehran)
	}
	router := gin.New()
	handler.RegisterRoutes(router.Group("/api/v1"))
	for _, template := range ListTemplates().Items {
		t.Run(template.ID, func(t *testing.T) {
			body := fmt.Sprintf(`{"templateId":%q,"underlying":"يك","expiry":%q}`, template.ID, expiry.Format("2006-01-02"))
			response := request(router, http.MethodPost, "/api/v1/strategies/build", body)
			if response.Code != http.StatusOK {
				t.Fatalf("build returned status %d: %s", response.Code, response.Body.String())
			}
			var built BuildResponse
			if err := json.Unmarshal(response.Body.Bytes(), &built); err != nil {
				t.Fatal(err)
			}
			if built.TemplateID != template.ID || len(built.Legs) != len(template.Legs) {
				t.Fatalf("unexpected build response: %+v", built)
			}
		})
	}
}

func newStrategyTestDB(t *testing.T) *pgxpool.Pool {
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
	schema := fmt.Sprintf("strategy_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		_, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		_, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Close()
		_, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
	})
	migrations, err := filepath.Glob(filepath.Join("..", "..", "migrations", "*.up.sql"))
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(migrations)
	for _, migration := range migrations {
		contents, err := os.ReadFile(migration)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, string(contents)); err != nil {
			t.Fatalf("apply %s: %v", filepath.Base(migration), err)
		}
	}
	return db
}
