package marketdays

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

type fakeRepository struct {
	exists     bool
	day        *Day
	days       []Day
	timeline   []Day
	clusters   ClustersResponse
	dayErr     error
	repoErr    error
	lastSymbol string
	lastQuery  SimilarQuery
}

func (f *fakeRepository) Clusters(context.Context) (ClustersResponse, error) {
	return f.clusters, f.repoErr
}

func (f *fakeRepository) UnderlyingExists(_ context.Context, symbol string) (bool, error) {
	f.lastSymbol = symbol
	return f.exists && symbol != "missing", f.repoErr
}

func (f *fakeRepository) Timeline(_ context.Context, symbol string, _, _ *time.Time) ([]Day, error) {
	f.lastSymbol = symbol
	return f.timeline, f.repoErr
}

func (f *fakeRepository) Day(_ context.Context, symbol string, _ time.Time) (*Day, error) {
	f.lastSymbol = symbol
	return f.day, f.dayErr
}

func (f *fakeRepository) Similar(_ context.Context, reference *Day, query SimilarQuery) ([]SimilarDay, error) {
	f.lastQuery = query
	if query.Mode == "cluster" && reference.ClusterID == nil {
		return nil, ErrMissingCluster
	}
	if f.repoErr != nil {
		return nil, f.repoErr
	}
	return rankSimilarDays(reference, nil, query)
}

func (f *fakeRepository) DaysByLabel(_ context.Context, symbol, _ string, _, _ *time.Time) ([]Day, error) {
	f.lastSymbol = symbol
	return f.days, f.repoErr
}

func TestParseSimilarRequest(t *testing.T) {
	query, err := ParseSimilarRequest(url.Values{
		"underlying": {"كاريس"},
		"date":       {"2026-11-24"},
		"mode":       {"cluster"},
		"features":   {"daily_return, intraday_range"},
		"scope":      {"all"},
		"k":          {"5"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if query.Underlying != "کاریس" || query.Date.Format(time.DateOnly) != "2026-11-24" ||
		query.Query.Mode != "cluster" || query.Query.Scope != "all" ||
		query.Query.Limit != 5 || len(query.Query.Features) != 2 ||
		query.Query.Features[1] != "intraday_range" {
		t.Fatalf("parsed request = %+v", query)
	}

	for _, values := range []url.Values{
		{"underlying": {"x"}, "date": {"2026-11-24"}, "mode": {"unknown"}},
		{"underlying": {"x"}, "date": {"2026-11-24"}, "features": {"not_a_feature"}},
		{"underlying": {"x"}, "date": {"2026-11-24"}, "scope": {"global"}},
		{"underlying": {"x"}, "date": {"2026-11-24"}, "k": {"0"}},
		{"underlying": {"x"}, "date": {"2026-11-24"}, "features": {""}},
		{"underlying": {"x"}, "date": {"2026-11-24"}, "features": {"gap,gap"}},
		{"underlying": {"x"}, "date": {"2026-02-30"}},
		{"date": {"2026-11-24"}},
	} {
		if _, err := ParseSimilarRequest(values); err == nil {
			t.Errorf("ParseSimilarRequest(%v) succeeded, want error", values)
		}
	}
}

func TestParseDateRangeQuery(t *testing.T) {
	query, err := ParseDateRangeQuery(url.Values{
		"underlying": {" كارس "},
		"from":       {"2026-01-01"},
		"to":         {"2026-02-01"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if query.Underlying != "کارس" || query.From.Format(time.DateOnly) != "2026-01-01" ||
		query.To.Format(time.DateOnly) != "2026-02-01" {
		t.Fatalf("query = %+v", query)
	}
	for _, values := range []url.Values{
		{"underlying": {"x"}, "from": {"not-a-date"}},
		{"underlying": {"x"}, "from": {"2026-02-01"}, "to": {"2026-01-01"}},
		{"underlying": {""}},
	} {
		if _, err := ParseDateRangeQuery(values); err == nil {
			t.Errorf("ParseDateRangeQuery(%v) succeeded, want error", values)
		}
	}
}

func TestHandlerRoutesAndErrors(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &fakeRepository{exists: true, day: &Day{
		Underlying: "AAA",
		Date:       "2026-11-24",
		IsActive:   true,
	}}
	router := gin.New()
	NewHandler(repo).RegisterRoutes(router.Group("/api/v1"))

	tests := []struct {
		path   string
		status int
	}{
		{"/api/v1/market-days/clusters", http.StatusOK},
		{"/api/v1/market-days/timeline", http.StatusBadRequest},
		{"/api/v1/market-days/timeline?underlying=AAA&from=bad", http.StatusBadRequest},
		{"/api/v1/market-days/timeline?underlying=AAA&from=2026-02-01&to=2026-01-01", http.StatusBadRequest},
		{"/api/v1/market-days/similar?underlying=AAA&date=2026-11-24&mode=nope", http.StatusBadRequest},
		{"/api/v1/market-days/similar?underlying=AAA&date=2026-11-24&features=unknown", http.StatusBadRequest},
		{"/api/v1/market-days/days?underlying=AAA", http.StatusBadRequest},
		{"/api/v1/market-days/timeline?underlying=missing", http.StatusNotFound},
		{"/api/v1/market-days/similar?underlying=missing&date=2026-11-24", http.StatusNotFound},
	}
	for _, test := range tests {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, test.path, nil))
		if recorder.Code != test.status {
			t.Errorf("%s: status=%d body=%s, want %d", test.path, recorder.Code, recorder.Body.String(), test.status)
		}
	}

	repo.exists = true
	repo.day = nil
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet,
		"/api/v1/market-days/similar?underlying=AAA&date=2026-11-24", nil))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("missing day status=%d body=%s", recorder.Code, recorder.Body.String())
	}

	repo.day = &Day{Underlying: "AAA", IsActive: false}
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet,
		"/api/v1/market-days/similar?underlying=AAA&date=2026-11-24", nil))
	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("inactive day status=%d body=%s", recorder.Code, recorder.Body.String())
	}

	repo.day = &Day{Underlying: "AAA", IsActive: true}
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet,
		"/api/v1/market-days/similar?underlying=AAA&date=2026-11-24&mode=cluster", nil))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("unclustered reference status=%d body=%s", recorder.Code, recorder.Body.String())
	}

	repo.repoErr = errors.New("database unavailable")
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet,
		"/api/v1/market-days/clusters", nil))
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("repository failure status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestHandlerNormalizesUnderlyingAndUsesSelectedFeatures(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &fakeRepository{
		exists: true,
		day: &Day{
			Underlying: "کاریس", IsActive: true, ClusterID: intPointer(3),
			StandardizedGlobal: map[string]*float64{"daily_return": floatPointer(0)},
		},
	}
	router := gin.New()
	NewHandler(repo).RegisterRoutes(router.Group("/api/v1"))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet,
		"/api/v1/market-days/similar?underlying=%D9%83%D8%A7%D8%B1%D9%8A%D8%B3&date=2026-11-24&features=daily_return&scope=all&k=7",
		nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if repo.lastSymbol != "کاریس" || repo.lastQuery.Limit != 7 ||
		repo.lastQuery.Scope != "all" || len(repo.lastQuery.Features) != 1 ||
		repo.lastQuery.Features[0] != "daily_return" {
		t.Fatalf("normalized symbol/query: %q %+v", repo.lastSymbol, repo.lastQuery)
	}
}

func TestHandlerRejectsMissingReferenceFeature(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &fakeRepository{
		exists: true,
		day:    &Day{Underlying: "AAA", IsActive: true},
	}
	router := gin.New()
	NewHandler(repo).RegisterRoutes(router.Group("/api/v1"))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet,
		"/api/v1/market-days/similar?underlying=AAA&date=2026-11-24&features=daily_return", nil))
	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestRankSimilarDaysOrdersBySelectedFeatures(t *testing.T) {
	reference := &Day{
		Underlying: "AAA",
		Date:       "2026-11-24",
		StandardizedPerStock: map[string]*float64{
			"daily_return": floatPointer(0),
			"gap":          floatPointer(0),
		},
	}
	candidates := []Day{
		{Underlying: "AAA", Date: "2026-11-27", StandardizedPerStock: map[string]*float64{
			"daily_return": floatPointer(1), "gap": floatPointer(0),
		}},
		{Underlying: "AAA", Date: "2026-11-26", StandardizedPerStock: map[string]*float64{
			"daily_return": floatPointer(-0.5), "gap": floatPointer(0.5),
		}},
		{Underlying: "AAA", Date: "2026-11-25", StandardizedPerStock: map[string]*float64{
			"daily_return": floatPointer(0.1),
		}},
	}
	items, err := rankSimilarDays(reference, candidates, SimilarQuery{
		Mode: "nearest", Features: []string{"daily_return", "gap"}, Scope: "stock", Limit: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Date != "2026-11-26" || items[1].Date != "2026-11-27" {
		t.Fatalf("nearest items = %+v", items)
	}
	if items[0].FeatureValues["gap"] == nil || *items[0].FeatureValues["gap"] != 0.5 {
		t.Fatalf("selected feature values = %+v", items[0].FeatureValues)
	}
}

func floatPointer(value float64) *float64 { return &value }

func intPointer(value int) *int { return &value }
