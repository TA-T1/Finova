# Frontend and the API: what the pages use, and what is missing

The pages follow `docs/api-contract.md`; backtests follow `docs/strategy-backtest.md` (a proposal from the backtest engine).

**Real API (checked 2026-11-26 against `main` and the demo dataset):** the market watch, option chain and symbol pages work with `VITE_USE_MOCK=false`.
**Strategy API:** the backend now implements `/strategies/templates`, `/strategies/build` and `/strategies/analyze`. The real database/demo-chain path still needs verification in an environment with PostgreSQL and `TEST_DATABASE_URL`.
**Backtest page:** it continues to use the existing `/backtests` read API and its configured mock/real switch.

### Running against the real backend
```bash
docker compose up -d db
for f in backend/migrations/*.up.sql; do docker compose exec -T db psql -U Finova -d Finova -v ON_ERROR_STOP=1 -q < "$f"; done
cd backend && cp -n .env.example .env && go run ./cmd/backfill import testdata/demo && go run ./cmd/api
cd frontend && cp -n .env.example .env.local && npm run dev       # .env.example sets VITE_USE_MOCK=false
```
Without an env file the app still starts on mock data. The demo dataset includes calculated metrics for the contracts that were active on
2026-11-29; expired contracts show a dash for IV, Greeks, theoretical price, break-even, leverage and moneyness. It has no previous close for
option quotes, so the "% change" column shows a dash.

| Page | Route | Endpoints |
|---|---|---|
| Market watch | `/market-watch` | `GET /market/options`, `/market/underlyings`, `/market/expiries`, `/market/status` |
| Option chain | `/chain?symbol=&expiry=` | `GET /market/chain`, `/market/underlyings/:symbol`, `/market/underlyings` |
| Symbol page | `/symbol/:symbol` | `GET /market/underlyings/:symbol` |
| Strategy builder | `/strategy?symbol=&expiry=` | `GET /strategies/templates`, `POST /strategies/build`, `POST /strategies/analyze` |
| Backtest results | `/backtests?underlying=&template=` | `GET /backtests`, `GET /backtests/:id` |

## Resolved gaps

- **Strategy API (B1):** `GET /strategies/templates`, `POST /strategies/build` and `POST /strategies/analyze` are implemented against the nine B3-signed-off templates. Database/demo verification remains environment-dependent.
- **Empty collections and underlying kind (B2-4):** Market and Backtest list responses emit empty arrays (`[]`), and an explicitly supplied unknown or empty `kind` returns `400`.
- **Expired options (B2-2):** `/market/options` excludes expired contracts by default; `includeExpired=true` is the explicit opt-in.
- **Dynamic days left (B2-3):** `/market/options.daysToExpiry` uses the contract expiry and current Tehran date, not the age of metrics.
- **Tiny theoretical prices (B2-1):** both `priceGap` and `priceGapPercent` are `null` when the theoretical-price denominator is below the minimum threshold.
- **Timestamp timezone (B2-5):** API timestamps are serialized in `Asia/Tehran`; the represented instant is unchanged.
- **`limit` alias (B2-6):** the alias remains accepted because the signed-off `docs/api-contract.md` explicitly documents it; `pageSize` takes precedence. This is a documentation/contract resolution, not alias removal.
- **Existing quote fields:** the backend also sends `prevClose` and `value` (watch rows and chain sides), includes `contractId` on chain sides, and sorts by `bestBid`, `value`, `moneyness` and `breakEven`.
- **Symbol spelling:** Arabic/Persian `ي`/`ك` variants normalize to the canonical Persian form; the existing migration fixes stored rows as well.

## Open points
1. **Underlying leg id.** An underlying leg needs `underlyingId`; the symbol page has none, so the builder takes it from `/market/underlyings`.
2. **Strategy fees.** Contract 2 ignores fees and taxes, while the sprint plan (task 12) includes them. The page says "without fees". The "today" curve is not drawn.
3. **Backtests.** `docs/api-contract.md` section 3 says there is no strategy backtest. The page uses the shape in `docs/strategy-backtest.md`.
4. **Chain with no contracts** is a `404`, so the chain page shows its error state, not the empty state.

