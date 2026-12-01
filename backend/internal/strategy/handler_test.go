package strategy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"Finova/internal/datasource"
)

type fakeRepository struct {
	contracts  map[int]*OptionContract
	underlying map[int]*Underlying
	bySymbol   map[string]int
	chain      []OptionContract
}

func (f *fakeRepository) OptionContract(_ context.Context, id int) (*OptionContract, error) {
	return f.contracts[id], nil
}

func (f *fakeRepository) Underlying(_ context.Context, id int) (*Underlying, error) {
	return f.underlying[id], nil
}

func (f *fakeRepository) UnderlyingBySymbol(_ context.Context, symbol string) (*Underlying, error) {
	id, ok := f.bySymbol[datasource.NormalizeText(symbol)]
	if !ok {
		return nil, nil
	}
	return f.underlying[id], nil
}

func (f *fakeRepository) OptionContractsForExpiry(_ context.Context, underlyingID int, expiry, today time.Time) ([]OptionContract, error) {
	if expiry.Before(today) {
		return []OptionContract{}, nil
	}
	out := make([]OptionContract, 0)
	for _, item := range f.chain {
		if item.UnderlyingID == underlyingID && sameDate(item.ExpiryDate, expiry) {
			out = append(out, item)
		}
	}
	return out, nil
}

func newFakeRepository() *fakeRepository {
	underlyingPrice := 2050.0
	underlying := &Underlying{ID: 3, Symbol: "خودرو", Price: &underlyingPrice}
	repo := &fakeRepository{
		contracts:  make(map[int]*OptionContract),
		underlying: map[int]*Underlying{3: underlying},
		bySymbol:   map[string]int{"خودرو": 3},
	}
	expiry := time.Date(2026, time.December, 23, 0, 0, 0, 0, time.UTC)
	id := 100
	for _, strike := range []int64{1800, 1900, 2000, 2100, 2200, 2300, 2400} {
		for _, typ := range []string{"call", "put"} {
			price := float64(100 + strike/100)
			item := OptionContract{
				ID: id, Symbol: fmt.Sprintf("%s-%d", strings.ToUpper(typ), strike),
				OptionType: typ, StrikePrice: strike, ExpiryDate: expiry,
				ContractSize: 1000, UnderlyingID: 3, MarketPrice: &price,
			}
			repo.contracts[id] = &item
			repo.chain = append(repo.chain, item)
			id++
		}
	}
	return repo
}

func newTestRouter(repo RepositoryInterface) (*gin.Engine, *Handler) {
	gin.SetMode(gin.TestMode)
	handler := NewHandler(repo)
	handler.now = func() time.Time { return time.Date(2026, time.December, 1, 9, 0, 0, 0, datasource.Tehran) }
	router := gin.New()
	handler.RegisterRoutes(router.Group("/api/v1"))
	return router, handler
}

func request(router http.Handler, method, path, body string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	var content *bytes.Buffer
	if body == "" {
		content = bytes.NewBuffer(nil)
	} else {
		content = bytes.NewBufferString(body)
	}
	router.ServeHTTP(recorder, httptest.NewRequest(method, path, content))
	return recorder
}

func TestTemplatesMatchPythonReference(t *testing.T) {
	response := ListTemplates()
	wantIDs := []string{
		"long-call", "long-put", "covered-call", "protective-put", "collar",
		"bull-call-spread", "bear-put-spread", "long-straddle", "long-strangle",
	}
	if response.Count != 9 || len(response.Items) != 9 {
		t.Fatalf("template count = %d / %d, want 9", response.Count, len(response.Items))
	}
	wantNames := []string{"Long call", "Long put", "Covered call", "Protective put", "Collar", "Bull call spread", "Bear put spread", "Long straddle", "Long strangle"}
	wantNamesFa := []string{"خرید کال", "خرید پوت", "کاورد کال", "پوت محافظ", "کولار", "بول کال اسپرد", "بیر پوت اسپرد", "استرادل", "استرانگل"}
	wantOutlook := []string{"bullish", "bearish", "neutral", "bullish", "neutral", "bullish", "bearish", "volatile", "volatile"}
	type expectedLeg struct {
		typ, side, rule string
		steps           int
	}
	wantLegs := [][]expectedLeg{
		{{"call", "buy", "atm", 0}},
		{{"put", "buy", "atm", 0}},
		{{"underlying", "buy", "", 0}, {"call", "sell", "otm", 1}},
		{{"underlying", "buy", "", 0}, {"put", "buy", "atm", 0}},
		{{"underlying", "buy", "", 0}, {"put", "buy", "otm", 1}, {"call", "sell", "otm", 1}},
		{{"call", "buy", "atm", 0}, {"call", "sell", "otm", 1}},
		{{"put", "buy", "atm", 0}, {"put", "sell", "otm", 1}},
		{{"call", "buy", "atm", 0}, {"put", "buy", "atm", 0}},
		{{"call", "buy", "otm", 1}, {"put", "buy", "otm", 1}},
	}
	for i, item := range response.Items {
		if item.ID != wantIDs[i] || item.Name != wantNames[i] || item.NameFa != wantNamesFa[i] || item.Outlook != wantOutlook[i] {
			t.Errorf("template[%d] = %+v", i, item)
		}
		if len(item.Legs) != len(wantLegs[i]) {
			t.Fatalf("template %s has %d legs, want %d", item.ID, len(item.Legs), len(wantLegs[i]))
		}
		for j, leg := range item.Legs {
			expected := wantLegs[i][j]
			if leg.Type != expected.typ || leg.Side != expected.side {
				t.Errorf("template %s leg %d = %s/%s, want %s/%s", item.ID, j, leg.Type, leg.Side, expected.typ, expected.side)
			}
			if expected.rule == "" {
				if leg.Strike != nil {
					t.Errorf("template %s leg %d strike = %+v, want null", item.ID, j, leg.Strike)
				}
			} else if leg.Strike == nil || leg.Strike.Rule != expected.rule || leg.Strike.Steps != expected.steps {
				t.Errorf("template %s leg %d strike = %+v, want %s/%d", item.ID, j, leg.Strike, expected.rule, expected.steps)
			}
		}
		for _, leg := range item.Legs {
			if leg.Type != "call" && leg.Type != "put" && leg.Type != "underlying" {
				t.Errorf("template %s invalid type %q", item.ID, leg.Type)
			}
			if leg.Side != "buy" && leg.Side != "sell" {
				t.Errorf("template %s invalid side %q", item.ID, leg.Side)
			}
			if leg.Ratio != 1 {
				t.Errorf("template %s ratio = %d, want 1", item.ID, leg.Ratio)
			}
			if leg.Type == "underlying" && leg.Strike != nil {
				t.Errorf("underlying leg in %s must have null strike", item.ID)
			}
			if leg.Type != "underlying" && (leg.Strike == nil || (leg.Strike.Rule != "atm" && leg.Strike.Rule != "otm" && leg.Strike.Rule != "itm")) {
				t.Errorf("option leg in %s has invalid strike %+v", item.ID, leg.Strike)
			}
		}
	}

	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatal(err)
	}
	items := payload["items"].([]any)
	legs := items[2].(map[string]any)["legs"].([]any)
	underlyingLegJSON := legs[0].(map[string]any)
	if strike, exists := underlyingLegJSON["strike"]; !exists || strike != nil {
		t.Fatalf("underlying strike JSON = %v (exists %t), want explicit null", strike, exists)
	}
}

func TestTemplateStrikeSelectionMatchesPythonTieAndOTM(t *testing.T) {
	strikes := []int64{2400, 1800, 2100, 2000, 1900, 2200, 2300}
	for _, tc := range []struct {
		rule StrikeRule
		typ  string
		want int64
	}{
		{StrikeRule{Rule: "atm"}, "call", 2000},
		{StrikeRule{Rule: "otm", Steps: 1}, "call", 2100},
		{StrikeRule{Rule: "otm", Steps: 1}, "put", 1900},
		{StrikeRule{Rule: "itm", Steps: 1}, "call", 1900},
		{StrikeRule{Rule: "itm", Steps: 1}, "put", 2100},
	} {
		got, ok := PickStrike(tc.rule, tc.typ, strikes, 2050)
		if !ok || got != tc.want {
			t.Errorf("PickStrike(%+v, %s) = %d/%t, want %d", tc.rule, tc.typ, got, ok, tc.want)
		}
	}
	if _, ok := PickStrike(StrikeRule{Rule: "otm", Steps: 1}, "call", []int64{1800, 1900, 2000}, 2000); ok {
		t.Fatal("expected an out-of-grid OTM strike to fail")
	}
}

func TestStrategyHTTPValidationAndResolution(t *testing.T) {
	repo := newFakeRepository()
	router, _ := newTestRouter(repo)
	cases := []struct {
		name string
		body string
		code int
	}{
		{"malformed JSON", `{"legs":`, http.StatusBadRequest},
		{"empty legs", `{"legs":[]}`, http.StatusBadRequest},
		{"both ids", `{"legs":[{"contractId":100,"underlyingId":3,"side":"buy","quantity":1}]}`, http.StatusBadRequest},
		{"neither id", `{"legs":[{"side":"buy","quantity":1}]}`, http.StatusBadRequest},
		{"bad side", `{"legs":[{"contractId":100,"side":"hold","quantity":1}]}`, http.StatusBadRequest},
		{"quantity zero", `{"legs":[{"contractId":100,"side":"buy","quantity":0}]}`, http.StatusBadRequest},
		{"negative price", `{"legs":[{"contractId":100,"side":"buy","quantity":1,"price":-1}]}`, http.StatusBadRequest},
		{"unknown contract", `{"legs":[{"contractId":9999,"side":"buy","quantity":1}]}`, http.StatusNotFound},
		{"unknown underlying", `{"legs":[{"underlyingId":9999,"side":"buy","quantity":1}]}`, http.StatusNotFound},
		{"same underlying and expiry", `{"legs":[{"contractId":100,"side":"buy","quantity":1},{"contractId":101,"side":"sell","quantity":1}]}`, http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			response := request(router, http.MethodPost, "/api/v1/strategies/analyze", tc.body)
			if response.Code != tc.code {
				t.Fatalf("status=%d body=%s, want %d", response.Code, response.Body.String(), tc.code)
			}
			if tc.code != http.StatusOK {
				var body map[string]any
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || len(body) != 1 || body["error"] == nil {
					t.Fatalf("error body must be exactly {error: string}: %s", response.Body.String())
				}
			}
		})
	}

	// An explicit zero must override a non-zero market price.
	zero := request(router, http.MethodPost, "/api/v1/strategies/analyze", `{"legs":[{"contractId":100,"side":"buy","quantity":1,"price":0}]}`)
	if zero.Code != http.StatusOK {
		t.Fatalf("explicit zero status=%d body=%s", zero.Code, zero.Body.String())
	}
	var zeroResponse AnalyzeResponse
	if err := json.Unmarshal(zero.Body.Bytes(), &zeroResponse); err != nil {
		t.Fatal(err)
	}
	if zeroResponse.Legs[0].Price != 0 || zeroResponse.Analysis.NetPremium != 0 {
		t.Fatalf("explicit zero was replaced: %+v", zeroResponse)
	}

	// An omitted price is loaded from option_metrics_latest and rounded to whole Rials.
	marketPrice := 100.6
	repo.contracts[100].MarketPrice = &marketPrice
	missing := request(router, http.MethodPost, "/api/v1/strategies/analyze", `{"legs":[{"contractId":100,"side":"buy","quantity":1}]}`)
	if missing.Code != http.StatusOK {
		t.Fatalf("market price resolution status=%d body=%s", missing.Code, missing.Body.String())
	}
	var resolved AnalyzeResponse
	if err := json.Unmarshal(missing.Body.Bytes(), &resolved); err != nil {
		t.Fatal(err)
	}
	if resolved.Legs[0].Price != 101 {
		t.Fatalf("resolved market price = %g, want 101", resolved.Legs[0].Price)
	}

	// Underlying fields must be present as null and a supplied share price is preserved.
	underlyingResponse := request(router, http.MethodPost, "/api/v1/strategies/analyze", `{"legs":[{"underlyingId":3,"side":"buy","quantity":1000,"price":0}]}`)
	if underlyingResponse.Code != http.StatusOK {
		t.Fatalf("underlying analysis status=%d body=%s", underlyingResponse.Code, underlyingResponse.Body.String())
	}
	var row map[string]any
	if err := json.Unmarshal(underlyingResponse.Body.Bytes(), &row); err != nil {
		t.Fatal(err)
	}
	leg := row["legs"].([]any)[0].(map[string]any)
	for _, field := range []string{"strikePrice", "expiryDate", "contractSize"} {
		if value, exists := leg[field]; !exists || value != nil {
			t.Errorf("underlying %s = %v (exists %t), want null", field, value, exists)
		}
	}
}

func TestStrategyConsistencyAndUnavailablePriceStatuses(t *testing.T) {
	repo := newFakeRepository()
	// Separate underlying, and one contract with a distinct expiry.
	otherPrice := 2050.0
	repo.underlying[4] = &Underlying{ID: 4, Symbol: "فولاد", Price: &otherPrice}
	second := *repo.contracts[101]
	second.ID = 500
	second.UnderlyingID = 4
	repo.contracts[500] = &second
	third := *repo.contracts[101]
	third.ID = 501
	third.ExpiryDate = third.ExpiryDate.AddDate(0, 1, 0)
	repo.contracts[501] = &third
	noPrice := *repo.contracts[102]
	noPrice.ID = 502
	noPrice.MarketPrice = nil
	repo.contracts[502] = &noPrice
	badSize := *repo.contracts[102]
	badSize.ID = 503
	badSize.ContractSize = 0
	repo.contracts[503] = &badSize
	router, _ := newTestRouter(repo)

	for _, tc := range []struct {
		name string
		body string
	}{
		{"mixed underlyings", `{"legs":[{"contractId":100,"side":"buy","quantity":1},{"contractId":500,"side":"sell","quantity":1}]}`},
		{"underlying does not match options", `{"legs":[{"contractId":100,"side":"buy","quantity":1},{"underlyingId":4,"side":"buy","quantity":1000}]}`},
		{"mixed expiries", `{"legs":[{"contractId":100,"side":"buy","quantity":1},{"contractId":501,"side":"sell","quantity":1}]}`},
		{"unavailable price", `{"legs":[{"contractId":502,"side":"buy","quantity":1}]}`},
		{"invalid contract size", `{"legs":[{"contractId":503,"side":"buy","quantity":1}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := request(router, http.MethodPost, "/api/v1/strategies/analyze", tc.body)
			if response.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status=%d body=%s, want 422", response.Code, response.Body.String())
			}
			if tc.name == "unavailable price" && !strings.Contains(response.Body.String(), "no price for leg "+noPrice.Symbol) {
				t.Fatalf("missing price error does not identify symbol: %s", response.Body.String())
			}
		})
	}
}

func TestStrategyBuildAllTemplatesAndFixedChainSelections(t *testing.T) {
	repo := newFakeRepository()
	router, _ := newTestRouter(repo)
	for _, templateID := range []string{
		"long-call", "long-put", "covered-call", "protective-put", "collar",
		"bull-call-spread", "bear-put-spread", "long-straddle", "long-strangle",
	} {
		t.Run(templateID, func(t *testing.T) {
			response := request(router, http.MethodPost, "/api/v1/strategies/build",
				fmt.Sprintf(`{"templateId":%q,"underlying":"خودرو","expiry":"2026-12-23"}`, templateID))
			if response.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
			var built BuildResponse
			if err := json.Unmarshal(response.Body.Bytes(), &built); err != nil {
				t.Fatal(err)
			}
			if built.TemplateID != templateID || len(built.Legs) == 0 || built.Analysis.Payoff == nil || built.Analysis.BreakEvens == nil {
				t.Fatalf("unexpected build response: %+v", built)
			}
		})
	}

	for _, tc := range []struct {
		template string
		want     []string
	}{
		{"bull-call-spread", []string{"call:2000", "call:2100"}},
		{"long-strangle", []string{"call:2100", "put:1900"}},
		{"collar", []string{"underlying:0", "put:1900", "call:2100"}},
	} {
		response := request(router, http.MethodPost, "/api/v1/strategies/build",
			fmt.Sprintf(`{"templateId":%q,"underlying":"خودرو","expiry":"2026-12-23"}`, tc.template))
		var built BuildResponse
		if err := json.Unmarshal(response.Body.Bytes(), &built); err != nil {
			t.Fatal(err)
		}
		got := make([]string, 0, len(built.Legs))
		for _, leg := range built.Legs {
			strike := int64(0)
			if leg.StrikePrice != nil {
				strike = *leg.StrikePrice
			}
			got = append(got, fmt.Sprintf("%s:%d", leg.Type, strike))
		}
		if fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("%s selections = %v, want %v", tc.template, got, tc.want)
		}
	}

	// The underlying quantity is request quantity x option contract size.
	covered := request(router, http.MethodPost, "/api/v1/strategies/build",
		`{"templateId":"covered-call","underlying":"خودرو","expiry":"2026-12-23","quantity":2}`)
	var coveredResponse BuildResponse
	if err := json.Unmarshal(covered.Body.Bytes(), &coveredResponse); err != nil {
		t.Fatal(err)
	}
	if covered.Code != http.StatusOK || coveredResponse.Legs[0].Type != "underlying" || coveredResponse.Legs[0].Quantity != 2000 {
		t.Fatalf("covered-call share quantity = %+v status %d", coveredResponse.Legs, covered.Code)
	}

	// The response can be submitted to analyze unchanged and must retain identical calculations.
	built := request(router, http.MethodPost, "/api/v1/strategies/build",
		`{"templateId":"bull-call-spread","underlying":"خودرو","expiry":"2026-12-23"}`)
	var buildResponse BuildResponse
	if err := json.Unmarshal(built.Body.Bytes(), &buildResponse); err != nil {
		t.Fatal(err)
	}
	legsJSON, err := json.Marshal(buildResponse.Legs)
	if err != nil {
		t.Fatal(err)
	}
	manual := request(router, http.MethodPost, "/api/v1/strategies/analyze", `{"legs":`+string(legsJSON)+`}`)
	var manualResponse AnalyzeResponse
	if err := json.Unmarshal(manual.Body.Bytes(), &manualResponse); err != nil {
		t.Fatal(err)
	}
	if manualResponse.Analysis.NetPremium != buildResponse.Analysis.NetPremium ||
		fmt.Sprint(manualResponse.Analysis.BreakEvens) != fmt.Sprint(buildResponse.Analysis.BreakEvens) {
		t.Fatalf("build and analyze mismatch: build=%+v manual=%+v", buildResponse.Analysis, manualResponse.Analysis)
	}
}

func TestStrategyBuildErrorsAndPersianArabicSymbolNormalization(t *testing.T) {
	repo := newFakeRepository()
	router, _ := newTestRouter(repo)
	cases := []struct {
		name string
		body string
		code int
	}{
		{"malformed JSON", `{"templateId":`, http.StatusBadRequest},
		{"invalid date", `{"templateId":"long-call","underlying":"خودرو","expiry":"2026-2-03"}`, http.StatusBadRequest},
		{"quantity zero", `{"templateId":"long-call","underlying":"خودرو","expiry":"2026-12-23","quantity":0}`, http.StatusBadRequest},
		{"unknown template", `{"templateId":"nope","underlying":"خودرو","expiry":"2026-12-23"}`, http.StatusNotFound},
		{"unknown underlying", `{"templateId":"long-call","underlying":"ناموجود","expiry":"2026-12-23"}`, http.StatusNotFound},
		{"no contracts for expiry", `{"templateId":"long-call","underlying":"خودرو","expiry":"2027-12-23"}`, http.StatusNotFound},
		{"OTM available in chain", `{"templateId":"long-strangle","underlying":"خودرو","expiry":"2026-12-23"}`, http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			response := request(router, http.MethodPost, "/api/v1/strategies/build", tc.body)
			if response.Code != tc.code {
				t.Fatalf("status=%d body=%s, want %d", response.Code, response.Body.String(), tc.code)
			}
		})
	}

	// Arabic yeh/kaf in the request must resolve the Persian-listed symbol.
	price := 2050.0
	underlying := &Underlying{ID: 8, Symbol: "یک", Price: &price}
	repo.underlying[8] = underlying
	repo.bySymbol["یک"] = 8
	expiry := time.Date(2026, time.December, 23, 0, 0, 0, 0, time.UTC)
	contractPrice := 100.0
	contract := OptionContract{ID: 800, Symbol: "یک-کال-2000", OptionType: "call", StrikePrice: 2000,
		ExpiryDate: expiry, ContractSize: 1000, UnderlyingID: 8, MarketPrice: &contractPrice}
	repo.contracts[800] = &contract
	repo.chain = append(repo.chain, contract)
	arabic := request(router, http.MethodPost, "/api/v1/strategies/build",
		`{"templateId":"long-call","underlying":"يك","expiry":"2026-12-23"}`)
	if arabic.Code != http.StatusOK {
		t.Fatalf("normalized symbol build status=%d body=%s", arabic.Code, arabic.Body.String())
	}
	if datasource.NormalizeText("يك") != "یک" {
		t.Fatal("shared symbol normalization contract changed")
	}

	limited := newFakeRepository()
	limited.chain = nil
	for id, contract := range limited.contracts {
		if contract.StrikePrice > 2000 {
			delete(limited.contracts, id)
			continue
		}
		limited.chain = append(limited.chain, *contract)
	}
	limitedRouter, _ := newTestRouter(limited)
	outside := request(limitedRouter, http.MethodPost, "/api/v1/strategies/build",
		`{"templateId":"long-strangle","underlying":"خودرو","expiry":"2026-12-23"}`)
	if outside.Code != http.StatusUnprocessableEntity || !strings.Contains(outside.Body.String(), "template long-strangle: no call at otm") {
		t.Fatalf("out-of-grid OTM status=%d body=%s", outside.Code, outside.Body.String())
	}
}

func TestBuildRejectsMissingRequiredOptionTypeAtSelectedStrike(t *testing.T) {
	repo := newFakeRepository()
	// Remove the call contract at the next OTM strike. The grid still contains
	// the strike through its put contract, so no silent strike substitution is valid.
	for id, contract := range repo.contracts {
		if contract.OptionType == "call" && contract.StrikePrice == 2100 {
			delete(repo.contracts, id)
		}
	}
	chain := repo.chain[:0]
	for _, contract := range repo.chain {
		if !(contract.OptionType == "call" && contract.StrikePrice == 2100) {
			chain = append(chain, contract)
		}
	}
	repo.chain = chain
	router, _ := newTestRouter(repo)
	response := request(router, http.MethodPost, "/api/v1/strategies/build",
		`{"templateId":"bull-call-spread","underlying":"خودرو","expiry":"2026-12-23"}`)
	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), "template bull-call-spread: no call at otm") {
		t.Fatalf("missing option type status=%d body=%s", response.Code, response.Body.String())
	}
}

func BenchmarkAnalyzeHTTPThreeLegs(b *testing.B) {
	router, _ := newTestRouter(newFakeRepository())
	body := `{"legs":[{"contractId":100,"side":"buy","quantity":1},{"contractId":102,"side":"sell","quantity":1},{"underlyingId":3,"side":"buy","quantity":1000}]}`
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		response := request(router, http.MethodPost, "/api/v1/strategies/analyze", body)
		if response.Code != http.StatusOK {
			b.Fatalf("analysis status=%d body=%s", response.Code, response.Body.String())
		}
	}
}
