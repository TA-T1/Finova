package strategy

import (
	"math"
	"sort"
)

// StrikeRule describes how an option strike is selected from the listed chain.
type StrikeRule struct {
	Rule  string `json:"rule"`
	Steps int    `json:"steps,omitempty"`
}

// TemplateLeg is one proportional leg of a static strategy template. Strike is
// deliberately serialized as null for an underlying leg.
type TemplateLeg struct {
	Type   string      `json:"type"`
	Side   string      `json:"side"`
	Strike *StrikeRule `json:"strike"`
	Ratio  int         `json:"ratio"`
}

type Template struct {
	ID      string        `json:"id"`
	Name    string        `json:"name"`
	NameFa  string        `json:"nameFa"`
	Outlook string        `json:"outlook"`
	Legs    []TemplateLeg `json:"legs"`
}

type TemplatesResponse struct {
	Count int        `json:"count"`
	Items []Template `json:"items"`
}

func strike(rule string, steps int) *StrikeRule {
	return &StrikeRule{Rule: rule, Steps: steps}
}

func templateLeg(typ, side string, rule *StrikeRule) TemplateLeg {
	return TemplateLeg{Type: typ, Side: side, Strike: rule, Ratio: 1}
}

var templates = []Template{
	{ID: "long-call", Name: "Long call", NameFa: "خرید کال", Outlook: "bullish", Legs: []TemplateLeg{templateLeg("call", "buy", strike("atm", 0))}},
	{ID: "long-put", Name: "Long put", NameFa: "خرید پوت", Outlook: "bearish", Legs: []TemplateLeg{templateLeg("put", "buy", strike("atm", 0))}},
	{ID: "covered-call", Name: "Covered call", NameFa: "کاورد کال", Outlook: "neutral", Legs: []TemplateLeg{templateLeg("underlying", "buy", nil), templateLeg("call", "sell", strike("otm", 1))}},
	{ID: "protective-put", Name: "Protective put", NameFa: "پوت محافظ", Outlook: "bullish", Legs: []TemplateLeg{templateLeg("underlying", "buy", nil), templateLeg("put", "buy", strike("atm", 0))}},
	{ID: "collar", Name: "Collar", NameFa: "کولار", Outlook: "neutral", Legs: []TemplateLeg{templateLeg("underlying", "buy", nil), templateLeg("put", "buy", strike("otm", 1)), templateLeg("call", "sell", strike("otm", 1))}},
	{ID: "bull-call-spread", Name: "Bull call spread", NameFa: "بول کال اسپرد", Outlook: "bullish", Legs: []TemplateLeg{templateLeg("call", "buy", strike("atm", 0)), templateLeg("call", "sell", strike("otm", 1))}},
	{ID: "bear-put-spread", Name: "Bear put spread", NameFa: "بیر پوت اسپرد", Outlook: "bearish", Legs: []TemplateLeg{templateLeg("put", "buy", strike("atm", 0)), templateLeg("put", "sell", strike("otm", 1))}},
	{ID: "long-straddle", Name: "Long straddle", NameFa: "استرادل", Outlook: "volatile", Legs: []TemplateLeg{templateLeg("call", "buy", strike("atm", 0)), templateLeg("put", "buy", strike("atm", 0))}},
	{ID: "long-strangle", Name: "Long strangle", NameFa: "استرانگل", Outlook: "volatile", Legs: []TemplateLeg{templateLeg("call", "buy", strike("otm", 1)), templateLeg("put", "buy", strike("otm", 1))}},
}

var templatesByID = func() map[string]Template {
	out := make(map[string]Template, len(templates))
	for _, item := range templates {
		out[item.ID] = item
	}
	return out
}()

func ListTemplates() TemplatesResponse {
	items := make([]Template, len(templates))
	for i, item := range templates {
		items[i] = item
		items[i].Legs = make([]TemplateLeg, len(item.Legs))
		for j, leg := range item.Legs {
			items[i].Legs[j] = leg
			if leg.Strike != nil {
				strikeCopy := *leg.Strike
				items[i].Legs[j].Strike = &strikeCopy
			}
		}
	}
	return TemplatesResponse{Count: len(items), Items: items}
}

func FindTemplate(id string) (Template, bool) {
	item, ok := templatesByID[id]
	return item, ok
}

// PickStrike mirrors backtest/finova_backtest/templates.py: ATM ties select the
// lower strike; OTM/ITM steps move along the sorted listed-strike grid.
func PickStrike(rule StrikeRule, optionType string, strikes []int64, spot float64) (int64, bool) {
	if len(strikes) == 0 {
		return 0, false
	}
	grid := append([]int64(nil), strikes...)
	sort.Slice(grid, func(i, j int) bool { return grid[i] < grid[j] })
	unique := grid[:0]
	for _, value := range grid {
		if len(unique) == 0 || unique[len(unique)-1] != value {
			unique = append(unique, value)
		}
	}
	atm := 0
	best := math.Abs(float64(unique[0]) - spot)
	for i := 1; i < len(unique); i++ {
		distance := math.Abs(float64(unique[i]) - spot)
		if distance < best || (distance == best && unique[i] < unique[atm]) {
			atm, best = i, distance
		}
	}
	if rule.Rule == "atm" {
		return unique[atm], true
	}
	up := (optionType == "call") == (rule.Rule == "otm")
	index := atm + rule.Steps
	if !up {
		index = atm - rule.Steps
	}
	if index < 0 || index >= len(unique) {
		return 0, false
	}
	return unique[index], true
}
