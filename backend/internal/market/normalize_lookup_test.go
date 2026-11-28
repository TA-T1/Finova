package market

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestParseOptionListQueryNormalizesUnderlying(t *testing.T) {
	q, err := ParseOptionListQuery(url.Values{"underlying": {" كاريس "}})
	if err != nil {
		t.Fatal(err)
	}
	if want := "کاریس"; q.UnderlyingSymbol != want {
		t.Fatalf("underlying = %q, want %q", q.UnderlyingSymbol, want)
	}
}

// Every symbol lookup must accept both spellings of a symbol stored in Persian letters.
func TestSymbolLookupsAcceptEitherSpelling(t *testing.T) {
	db := newMarketTestDB(t, true)
	_, today, _ := seedMarketTestData(t, db)
	const persian, arabic = "کاریس", "كاريس"
	if _, err := db.Exec(context.Background(), `UPDATE underlyings SET symbol = $1 WHERE symbol = 'AAA'`, persian); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	NewHandler(nil, NewRepository(db)).RegisterRoutes(router.Group("/api/v1"))
	expiry := today.Format(time.DateOnly)

	for _, symbol := range []string{persian, arabic} {
		for _, path := range []string{
			"/api/v1/market/underlyings/" + url.PathEscape(symbol),
			"/api/v1/market/symbol/" + url.PathEscape(symbol),
			"/api/v1/market/expiries?underlying=" + url.QueryEscape(symbol),
			"/api/v1/market/options?underlying=" + url.QueryEscape(symbol),
			"/api/v1/market/chain?underlying=" + url.QueryEscape(symbol) + "&expiry=" + expiry,
		} {
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
			if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), persian) {
				t.Errorf("%s: status %d, body %s", path, recorder.Code, recorder.Body.String())
			}
		}
	}
}
