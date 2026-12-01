package strategy

import (
	"math"
	"testing"
)

func optionLeg(typ, side string, strike int64, price float64, size int, quantity int) ResolvedLeg {
	return ResolvedLeg{
		Side: side, Quantity: quantity, Price: price, Type: typ,
		StrikePrice: &strike, ContractSize: &size,
	}
}

func underlyingLeg(side string, price float64, quantity int) ResolvedLeg {
	return ResolvedLeg{Side: side, Quantity: quantity, Price: price, Type: "underlying"}
}

func int64Value(value *int64) (int64, bool) {
	if value == nil {
		return 0, false
	}
	return *value, true
}

func TestAnalyzeRequiredFinancialCases(t *testing.T) {
	tests := []struct {
		name          string
		legs          []ResolvedLeg
		wantPremium   int64
		wantMaxProfit *int64
		wantMaxLoss   *int64
		wantBreakEven []float64
	}{
		{
			name:        "bull call spread",
			legs:        []ResolvedLeg{optionLeg("call", "buy", 2000, 150, 1000, 1), optionLeg("call", "sell", 2100, 80, 1000, 1)},
			wantPremium: 70000, wantMaxProfit: int64Ptr(30000), wantMaxLoss: int64Ptr(70000), wantBreakEven: []float64{2070},
		},
		{
			name:        "long call",
			legs:        []ResolvedLeg{optionLeg("call", "buy", 2000, 150, 1000, 1)},
			wantPremium: 150000, wantMaxProfit: nil, wantMaxLoss: int64Ptr(150000), wantBreakEven: []float64{2150},
		},
		{
			name:        "long straddle",
			legs:        []ResolvedLeg{optionLeg("call", "buy", 2000, 100, 1000, 1), optionLeg("put", "buy", 2000, 90, 1000, 1)},
			wantPremium: 190000, wantMaxProfit: nil, wantMaxLoss: int64Ptr(190000), wantBreakEven: []float64{1810, 2190},
		},
		{
			name:        "covered call",
			legs:        []ResolvedLeg{underlyingLeg("buy", 2000, 1000), optionLeg("call", "sell", 2100, 60, 1000, 1)},
			wantPremium: 1940000, wantMaxProfit: int64Ptr(160000), wantMaxLoss: int64Ptr(1940000), wantBreakEven: []float64{1940},
		},
		{
			name:        "short put",
			legs:        []ResolvedLeg{optionLeg("put", "sell", 2000, 100, 1000, 1)},
			wantPremium: -100000, wantMaxProfit: int64Ptr(100000), wantMaxLoss: int64Ptr(1900000), wantBreakEven: []float64{1900},
		},
		{
			name:        "bear put spread",
			legs:        []ResolvedLeg{optionLeg("put", "buy", 2000, 120, 1000, 1), optionLeg("put", "sell", 1900, 60, 1000, 1)},
			wantPremium: 60000, wantMaxProfit: int64Ptr(40000), wantMaxLoss: int64Ptr(60000), wantBreakEven: []float64{1940},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Analyze(tc.legs, 2000)
			if got.NetPremium != tc.wantPremium {
				t.Errorf("netPremium = %d, want %d", got.NetPremium, tc.wantPremium)
			}
			if value, ok := int64Value(got.MaxProfit); !ok || tc.wantMaxProfit == nil {
				if ok || tc.wantMaxProfit != nil {
					t.Errorf("maxProfit = %v, want %v", got.MaxProfit, tc.wantMaxProfit)
				}
			} else if value != *tc.wantMaxProfit {
				t.Errorf("maxProfit = %d, want %d", value, *tc.wantMaxProfit)
			}
			if value, ok := int64Value(got.MaxLoss); !ok || tc.wantMaxLoss == nil {
				if ok || tc.wantMaxLoss != nil {
					t.Errorf("maxLoss = %v, want %v", got.MaxLoss, tc.wantMaxLoss)
				}
			} else if value != *tc.wantMaxLoss {
				t.Errorf("maxLoss = %d, want %d", value, *tc.wantMaxLoss)
			}
			if len(got.BreakEvens) != len(tc.wantBreakEven) {
				t.Fatalf("breakEvens = %v, want %v", got.BreakEvens, tc.wantBreakEven)
			}
			for i := range got.BreakEvens {
				if math.Abs(got.BreakEvens[i]-tc.wantBreakEven[i]) > 0.01 {
					t.Errorf("breakEvens = %v, want %v", got.BreakEvens, tc.wantBreakEven)
				}
			}
		})
	}
}

func TestAnalyzePayoffGridContainsAllStrikesAndIsOrdered(t *testing.T) {
	legs := []ResolvedLeg{
		optionLeg("call", "buy", 1975, 15, 1000, 1),
		optionLeg("put", "buy", 2150, 20, 1000, 1),
	}
	got := Analyze(legs, 2000)
	if len(got.Payoff) != 43 {
		t.Fatalf("payoff grid has %d points, want 43", len(got.Payoff))
	}
	if got.Payoff[0].UnderlyingPrice != 1000 || got.Payoff[len(got.Payoff)-1].UnderlyingPrice != 3000 {
		t.Fatalf("grid endpoints = %d..%d, want 1000..3000", got.Payoff[0].UnderlyingPrice, got.Payoff[len(got.Payoff)-1].UnderlyingPrice)
	}
	found := map[int64]bool{}
	for i, point := range got.Payoff {
		if i > 0 && got.Payoff[i-1].UnderlyingPrice >= point.UnderlyingPrice {
			t.Fatalf("grid is not strictly ascending at %d: %+v", i, got.Payoff)
		}
		found[point.UnderlyingPrice] = true
	}
	if !found[1975] || !found[2150] {
		t.Fatalf("grid does not contain every strike: %v", found)
	}
	for i := 0; i <= 40; i++ {
		want := int64(1000 + 50*i)
		if !found[want] {
			t.Errorf("regular grid point %d missing", want)
		}
	}
}

func TestAnalyzeUnderlyingOnlyAndGreeks(t *testing.T) {
	share := underlyingLeg("buy", 2000, 1000)
	got := Analyze([]ResolvedLeg{share}, 2000)
	if got.NetPremium != 2_000_000 || got.MaxProfit != nil || got.MaxLoss == nil || *got.MaxLoss != 2_000_000 {
		t.Fatalf("underlying-only analysis = %+v", got)
	}
	if len(got.BreakEvens) != 1 || got.BreakEvens[0] != 2000 {
		t.Fatalf("underlying-only breakEvens = %v, want [2000]", got.BreakEvens)
	}
	if got.Greeks == nil || got.Greeks.Delta != 1000 {
		t.Fatalf("underlying-only Greeks = %+v, want delta 1000", got.Greeks)
	}

	values := []float64{0.5, 0.001, 2, -3, 0.04}
	greeks := &LegGreeks{Delta: &values[0], Gamma: &values[1], Vega: &values[2], Theta: &values[3], Rho: &values[4]}
	option := optionLeg("call", "sell", 2000, 10, 1000, 2)
	option.Greeks = greeks
	greekResult := Analyze([]ResolvedLeg{option}, 2000)
	if greekResult.Greeks == nil || math.Abs(greekResult.Greeks.Delta+1000) > 1e-9 ||
		math.Abs(greekResult.Greeks.Gamma+2) > 1e-9 || math.Abs(greekResult.Greeks.Vega+4000) > 1e-9 {
		t.Fatalf("scaled Greeks = %+v", greekResult.Greeks)
	}
	option.Greeks.Gamma = nil
	if missing := Analyze([]ResolvedLeg{option}, 2000); missing.Greeks != nil {
		t.Fatalf("missing Greek must null the whole object, got %+v", missing.Greeks)
	}
}

func TestAnalyzeBreakEvenFlatSegmentsAndLastSegmentRoot(t *testing.T) {
	// A long call K=100 @100 plus a long put K=200 @0 is exactly flat
	// at zero payoff throughout [100, 200]. Both finite endpoints are roots.
	flat := []ResolvedLeg{
		optionLeg("call", "buy", 100, 100, 1, 1),
		optionLeg("put", "buy", 200, 0, 1, 1),
	}
	got := Analyze(flat, 200)
	if len(got.BreakEvens) != 2 {
		t.Fatalf("flat zero-payoff interval breakEvens = %v, want [100 200]", got.BreakEvens)
	}
	for _, root := range []float64{100, 200} {
		found := false
		for _, value := range got.BreakEvens {
			if value == root {
				found = true
			}
		}
		if !found {
			t.Errorf("flat payoff endpoints/root missing %g: %v", root, got.BreakEvens)
		}
	}

	// A final-segment zero exactly at Kmax must not be lost.
	lastRoot := Analyze([]ResolvedLeg{optionLeg("call", "buy", 2000, 0, 1000, 1)}, 2000)
	if len(lastRoot.BreakEvens) != 1 || lastRoot.BreakEvens[0] != 2000 {
		t.Fatalf("strike zero-crossing = %v, want [2000]", lastRoot.BreakEvens)
	}
}

func int64Ptr(value int64) *int64 { return &value }

func BenchmarkAnalyzeThreeLegs(b *testing.B) {
	legs := []ResolvedLeg{
		optionLeg("call", "buy", 2000, 150, 1000, 1),
		optionLeg("call", "sell", 2100, 80, 1000, 1),
		underlyingLeg("buy", 2050, 1000),
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = Analyze(legs, 2050)
	}
}

func TestAnalyzePayoffGridKeepsExactStrikeWhenRoundedGridPointCollides(t *testing.T) {
	leg := optionLeg("call", "buy", 1999, 10, 1000, 1)
	got := Analyze([]ResolvedLeg{leg}, 2050)
	wantPnL := roundRial(payoffAt([]ResolvedLeg{leg}, 1999))
	count := 0
	for _, point := range got.Payoff {
		if point.UnderlyingPrice == 1999 {
			count++
			if point.PnL != wantPnL {
				t.Fatalf("payoff at strike 1999 = %d, want exact-strike PnL %d", point.PnL, wantPnL)
			}
		}
	}
	if count != 1 {
		t.Fatalf("strike 1999 appears %d times in payoff grid, want once", count)
	}
}
