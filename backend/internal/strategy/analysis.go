package strategy

import (
	"math"
	"sort"
)

// LegInput is a position submitted by the frontend. Pointer IDs preserve the
// distinction between a missing id and an id whose numeric value is zero.
type LegInput struct {
	ContractID   *int     `json:"contractId,omitempty"`
	UnderlyingID *int     `json:"underlyingId,omitempty"`
	Side         string   `json:"side"`
	Quantity     int      `json:"quantity"`
	Price        *float64 `json:"price,omitempty"`
}

// LegGreeks contains the latest per-share option Greeks.
type LegGreeks struct {
	Delta *float64
	Gamma *float64
	Vega  *float64
	Theta *float64
	Rho   *float64
}

// ResolvedLeg is a request leg enriched with data from the database.
type ResolvedLeg struct {
	ContractID   *int       `json:"contractId,omitempty"`
	UnderlyingID *int       `json:"underlyingId,omitempty"`
	Side         string     `json:"side"`
	Quantity     int        `json:"quantity"`
	Price        float64    `json:"price"`
	Type         string     `json:"type"`
	Symbol       string     `json:"symbol"`
	StrikePrice  *int64     `json:"strikePrice"`
	ExpiryDate   *string    `json:"expiryDate"`
	ContractSize *int       `json:"contractSize"`
	Greeks       *LegGreeks `json:"-"`
}

type PayoffPoint struct {
	UnderlyingPrice int64 `json:"underlyingPrice"`
	PnL             int64 `json:"pnl"`
}

type PositionGreeks struct {
	Delta float64 `json:"delta"`
	Gamma float64 `json:"gamma"`
	Vega  float64 `json:"vega"`
	Theta float64 `json:"theta"`
	Rho   float64 `json:"rho"`
}

type Analysis struct {
	NetPremium int64           `json:"netPremium"`
	MaxProfit  *int64          `json:"maxProfit"`
	MaxLoss    *int64          `json:"maxLoss"`
	BreakEvens []float64       `json:"breakEvens"`
	Payoff     []PayoffPoint   `json:"payoff"`
	Greeks     *PositionGreeks `json:"greeks"`
}

type AnalyzeResponse struct {
	Legs     []ResolvedLeg `json:"legs"`
	Analysis Analysis      `json:"analysis"`
}

func sideSign(side string) float64 {
	if side == "sell" {
		return -1
	}
	return 1
}

func legUnits(leg ResolvedLeg) float64 {
	if leg.Type == "underlying" {
		return float64(leg.Quantity)
	}
	if leg.ContractSize == nil {
		return 0
	}
	return float64(leg.Quantity) * float64(*leg.ContractSize)
}

func payoffAt(legs []ResolvedLeg, x float64) float64 {
	var total float64
	for _, leg := range legs {
		units := legUnits(leg)
		var intrinsic float64
		switch leg.Type {
		case "call":
			if leg.StrikePrice != nil {
				intrinsic = math.Max(x-float64(*leg.StrikePrice), 0)
			}
		case "put":
			if leg.StrikePrice != nil {
				intrinsic = math.Max(float64(*leg.StrikePrice)-x, 0)
			}
		case "underlying":
			intrinsic = x
		}
		total += sideSign(leg.Side) * units * (intrinsic - leg.Price)
	}
	return total
}

func slopeRight(legs []ResolvedLeg) float64 {
	var slope float64
	for _, leg := range legs {
		if leg.Type == "put" {
			continue
		}
		slope += sideSign(leg.Side) * legUnits(leg)
	}
	return slope
}

// Analyze is a pure, deterministic payoff analysis. It performs no I/O and has
// no dependency on Gin, request contexts, configuration, or repositories.
func Analyze(legs []ResolvedLeg, spot float64) Analysis {
	result := Analysis{
		BreakEvens: []float64{},
		Payoff:     []PayoffPoint{},
	}
	if len(legs) == 0 {
		return result
	}

	var netPremium float64
	allGreeksKnown := true
	greeks := PositionGreeks{}
	strikes := make([]float64, 0, len(legs))
	strikeSet := make(map[int64]struct{})
	for _, leg := range legs {
		units := legUnits(leg)
		sign := sideSign(leg.Side)
		netPremium += sign * leg.Price * units
		if leg.Type == "underlying" {
			greeks.Delta += sign * float64(leg.Quantity)
			continue
		}
		if leg.StrikePrice != nil {
			if _, ok := strikeSet[*leg.StrikePrice]; !ok {
				strikeSet[*leg.StrikePrice] = struct{}{}
				strikes = append(strikes, float64(*leg.StrikePrice))
			}
		}
		if leg.Greeks == nil || leg.Greeks.Delta == nil || leg.Greeks.Gamma == nil ||
			leg.Greeks.Vega == nil || leg.Greeks.Theta == nil || leg.Greeks.Rho == nil {
			allGreeksKnown = false
			continue
		}
		multiplier := sign * units
		greeks.Delta += multiplier * *leg.Greeks.Delta
		greeks.Gamma += multiplier * *leg.Greeks.Gamma
		greeks.Vega += multiplier * *leg.Greeks.Vega
		greeks.Theta += multiplier * *leg.Greeks.Theta
		greeks.Rho += multiplier * *leg.Greeks.Rho
	}
	result.NetPremium = roundRial(netPremium)
	if allGreeksKnown {
		result.Greeks = &greeks
	}

	sort.Float64s(strikes)
	knots := make([]float64, 0, len(strikes)+1)
	knots = append(knots, 0)
	for _, strike := range strikes {
		if strike > 0 && (len(knots) == 0 || strike != knots[len(knots)-1]) {
			knots = append(knots, strike)
		}
	}
	values := make([]float64, len(knots))
	minPayoff, maxPayoff := math.Inf(1), math.Inf(-1)
	for i, x := range knots {
		values[i] = payoffAt(legs, x)
		if values[i] < minPayoff {
			minPayoff = values[i]
		}
		if values[i] > maxPayoff {
			maxPayoff = values[i]
		}
	}

	rightSlope := slopeRight(legs)
	if rightSlope > 0 {
		result.MaxProfit = nil
	} else {
		v := roundRial(maxPayoff)
		result.MaxProfit = &v
	}
	if rightSlope < 0 {
		result.MaxLoss = nil
	} else {
		v := roundRial(math.Max(0, -minPayoff))
		result.MaxLoss = &v
	}

	result.BreakEvens = calculateBreakEvens(knots, values, rightSlope)
	result.Payoff = calculatePayoffGrid(legs, spot, strikes)
	return result
}

func calculateBreakEvens(knots, values []float64, finalSlope float64) []float64 {
	const eps = 1e-8
	roots := make([]float64, 0)
	add := func(x float64) {
		if x < -eps || math.IsNaN(x) || math.IsInf(x, 0) {
			return
		}
		if math.Abs(x) < eps {
			x = 0
		}
		roots = append(roots, math.Round(x*100)/100)
	}

	for i := 0; i+1 < len(knots); i++ {
		x0, x1 := knots[i], knots[i+1]
		y0, y1 := values[i], values[i+1]
		z0, z1 := math.Abs(y0) <= eps, math.Abs(y1) <= eps
		if z0 {
			add(x0)
		}
		if z1 {
			add(x1)
		}
		if !z0 && !z1 && ((y0 < 0 && y1 > 0) || (y0 > 0 && y1 < 0)) {
			add(x0 + (-y0)*(x1-x0)/(y1-y0))
		}
	}

	if len(knots) > 0 {
		lastX, lastY := knots[len(knots)-1], values[len(values)-1]
		if math.Abs(lastY) <= eps {
			add(lastX)
		} else if math.Abs(finalSlope) > eps {
			root := lastX - lastY/finalSlope
			if root >= lastX-eps {
				add(root)
			}
		}
	}

	sort.Float64s(roots)
	unique := roots[:0]
	for _, root := range roots {
		if len(unique) == 0 || math.Abs(root-unique[len(unique)-1]) > 0.005 {
			unique = append(unique, root)
		}
	}
	if unique == nil {
		return []float64{}
	}
	return unique
}

func calculatePayoffGrid(legs []ResolvedLeg, spot float64, strikes []float64) []PayoffPoint {
	// The API reports whole-Rial underlying prices. Deduplicate on that
	// representation, but let a listed strike replace a nearby rounded grid
	// point so the payoff at the exact strike is always evaluated.
	prices := make(map[int64]float64, 41+len(strikes))
	for i := 0; i <= 40; i++ {
		price := spot*0.5 + (spot/40)*float64(i)
		key := roundRial(price)
		if _, exists := prices[key]; !exists {
			prices[key] = price
		}
	}
	for _, strike := range strikes {
		prices[roundRial(strike)] = strike
	}
	keys := make([]int64, 0, len(prices))
	for price := range prices {
		keys = append(keys, price)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	out := make([]PayoffPoint, 0, len(keys))
	for _, key := range keys {
		out = append(out, PayoffPoint{UnderlyingPrice: key, PnL: roundRial(payoffAt(legs, prices[key]))})
	}
	return out
}

func roundRial(value float64) int64 {
	return int64(math.Round(value))
}
