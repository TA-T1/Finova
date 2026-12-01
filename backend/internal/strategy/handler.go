package strategy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"time"

	"github.com/gin-gonic/gin"

	"Finova/internal/datasource"
)

type Handler struct {
	repo RepositoryInterface
	now  func() time.Time
}

func NewHandler(repo RepositoryInterface) *Handler {
	return &Handler{repo: repo, now: time.Now}
}

func (h *Handler) RegisterRoutes(rg *gin.RouterGroup) {
	routes := rg.Group("/strategies")
	routes.GET("/templates", h.listTemplates)
	routes.POST("/analyze", h.analyze)
	routes.POST("/build", h.build)
}

func (h *Handler) listTemplates(c *gin.Context) {
	c.JSON(http.StatusOK, ListTemplates())
}

type apiError struct {
	status  int
	message string
}

func (e *apiError) Error() string { return e.message }

func badRequest(message string) *apiError { return &apiError{http.StatusBadRequest, message} }
func notFound(message string) *apiError   { return &apiError{http.StatusNotFound, message} }
func unprocessable(message string) *apiError {
	return &apiError{http.StatusUnprocessableEntity, message}
}

func writeAPIError(c *gin.Context, err error) {
	var apiErr *apiError
	if errors.As(err, &apiErr) {
		c.JSON(apiErr.status, gin.H{"error": apiErr.message})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
}

func decodeJSON(c *gin.Context, target any) error {
	decoder := json.NewDecoder(c.Request.Body)
	if err := decoder.Decode(target); err != nil {
		return badRequest("invalid JSON body")
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return badRequest("request body must contain one JSON value")
	}
	return nil
}

func (h *Handler) analyze(c *gin.Context) {
	var request struct {
		Legs []LegInput `json:"legs"`
	}
	if err := decodeJSON(c, &request); err != nil {
		writeAPIError(c, err)
		return
	}
	if err := validateLegInputs(request.Legs); err != nil {
		writeAPIError(c, err)
		return
	}
	response, err := h.resolveAndAnalyze(c.Request.Context(), request.Legs)
	if err != nil {
		writeAPIError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

func validateLegInputs(legs []LegInput) error {
	if len(legs) == 0 {
		return badRequest("legs must contain at least one position")
	}
	for i, leg := range legs {
		hasContract := leg.ContractID != nil
		hasUnderlying := leg.UnderlyingID != nil
		if hasContract == hasUnderlying {
			return badRequest(fmt.Sprintf("leg %d must contain exactly one of contractId or underlyingId", i+1))
		}
		if leg.Side != "buy" && leg.Side != "sell" {
			return badRequest(fmt.Sprintf("leg %d side must be buy or sell", i+1))
		}
		if leg.Quantity < 1 {
			return badRequest(fmt.Sprintf("leg %d quantity must be at least 1", i+1))
		}
		if leg.Price != nil && *leg.Price < 0 {
			return badRequest(fmt.Sprintf("leg %d price cannot be negative", i+1))
		}
	}
	return nil
}

func (h *Handler) resolveAndAnalyze(ctx context.Context, inputs []LegInput) (AnalyzeResponse, error) {
	resolved := make([]ResolvedLeg, 0, len(inputs))
	contracts := make(map[int]*OptionContract)
	underlyings := make(map[int]*Underlying)
	var strategyUnderlyingID *int
	var strategyExpiry *time.Time

	for _, input := range inputs {
		if input.ContractID != nil {
			contract, ok := contracts[*input.ContractID]
			if !ok {
				var err error
				contract, err = h.repo.OptionContract(ctx, *input.ContractID)
				if err != nil {
					return AnalyzeResponse{}, err
				}
				if contract == nil {
					return AnalyzeResponse{}, notFound(fmt.Sprintf("option contract %d not found", *input.ContractID))
				}
				contracts[*input.ContractID] = contract
			}
			if contract.ContractSize < 1 {
				return AnalyzeResponse{}, unprocessable(fmt.Sprintf("invalid contract size for leg %s", contract.Symbol))
			}
			if strategyUnderlyingID == nil {
				id := contract.UnderlyingID
				strategyUnderlyingID = &id
			} else if *strategyUnderlyingID != contract.UnderlyingID {
				return AnalyzeResponse{}, unprocessable("option legs must reference the same underlying")
			}
			if strategyExpiry == nil {
				expiry := contract.ExpiryDate
				strategyExpiry = &expiry
			} else if !sameDate(*strategyExpiry, contract.ExpiryDate) {
				return AnalyzeResponse{}, unprocessable("option legs must have the same expiry")
			}
			price, err := optionLegPrice(input, contract)
			if err != nil {
				return AnalyzeResponse{}, unprocessable(err.Error())
			}
			strike, expiry, size := contract.StrikePrice, contract.ExpiryDate.Format("2006-01-02"), contract.ContractSize
			resolved = append(resolved, ResolvedLeg{
				ContractID: input.ContractID, Side: input.Side, Quantity: input.Quantity,
				Price: price, Type: contract.OptionType, Symbol: contract.Symbol,
				StrikePrice: &strike, ExpiryDate: &expiry, ContractSize: &size, Greeks: contract.Greeks,
			})
			continue
		}

		id := *input.UnderlyingID
		underlying, ok := underlyings[id]
		if !ok {
			var err error
			underlying, err = h.repo.Underlying(ctx, id)
			if err != nil {
				return AnalyzeResponse{}, err
			}
			if underlying == nil {
				return AnalyzeResponse{}, notFound(fmt.Sprintf("underlying %d not found", id))
			}
			underlyings[id] = underlying
		}
		if strategyUnderlyingID != nil && *strategyUnderlyingID != id {
			return AnalyzeResponse{}, unprocessable("underlying leg must reference the same underlying as the option legs")
		}
		if strategyUnderlyingID == nil {
			strategyID := id
			strategyUnderlyingID = &strategyID
		}
		price, err := underlyingLegPrice(input, underlying)
		if err != nil {
			return AnalyzeResponse{}, unprocessable(err.Error())
		}
		resolved = append(resolved, ResolvedLeg{
			UnderlyingID: input.UnderlyingID, Side: input.Side, Quantity: input.Quantity,
			Price: price, Type: "underlying", Symbol: underlying.Symbol,
			StrikePrice: nil, ExpiryDate: nil, ContractSize: nil,
		})
	}

	// All option legs and any share legs are required to share the same
	// underlying; retrieve that spot once for the payoff grid.
	if strategyUnderlyingID == nil {
		return AnalyzeResponse{}, badRequest("legs must contain at least one position")
	}
	underlying, ok := underlyings[*strategyUnderlyingID]
	if !ok {
		var err error
		underlying, err = h.repo.Underlying(ctx, *strategyUnderlyingID)
		if err != nil {
			return AnalyzeResponse{}, err
		}
		if underlying == nil {
			return AnalyzeResponse{}, notFound(fmt.Sprintf("underlying %d not found", *strategyUnderlyingID))
		}
	}
	if underlying.Price == nil || !isFinite(*underlying.Price) || *underlying.Price <= 0 {
		return AnalyzeResponse{}, unprocessable(fmt.Sprintf("no price for underlying %s", underlying.Symbol))
	}
	return AnalyzeResponse{Legs: resolved, Analysis: Analyze(resolved, *underlying.Price)}, nil
}

func optionLegPrice(input LegInput, contract *OptionContract) (float64, error) {
	if input.Price != nil {
		return *input.Price, nil
	}
	if contract.MarketPrice == nil || !isFinite(*contract.MarketPrice) || *contract.MarketPrice <= 0 {
		return 0, fmt.Errorf("no price for leg %s", contract.Symbol)
	}
	return math.Round(*contract.MarketPrice), nil
}

func underlyingLegPrice(input LegInput, underlying *Underlying) (float64, error) {
	if input.Price != nil {
		return *input.Price, nil
	}
	if underlying.Price == nil || !isFinite(*underlying.Price) || *underlying.Price <= 0 {
		return 0, fmt.Errorf("no price for underlying %s", underlying.Symbol)
	}
	return math.Round(*underlying.Price), nil
}

func isFinite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }

func sameDate(a, b time.Time) bool {
	y1, m1, d1 := a.Date()
	y2, m2, d2 := b.Date()
	return y1 == y2 && m1 == m2 && d1 == d2
}

type BuildRequest struct {
	TemplateID string `json:"templateId"`
	Underlying string `json:"underlying"`
	Expiry     string `json:"expiry"`
	Quantity   *int   `json:"quantity,omitempty"`
}

type BuildResponse struct {
	TemplateID string        `json:"templateId"`
	Name       string        `json:"name"`
	Legs       []ResolvedLeg `json:"legs"`
	Analysis   Analysis      `json:"analysis"`
}

func (h *Handler) build(c *gin.Context) {
	var request BuildRequest
	if err := decodeJSON(c, &request); err != nil {
		writeAPIError(c, err)
		return
	}
	template, ok := FindTemplate(request.TemplateID)
	if !ok {
		writeAPIError(c, notFound("strategy template not found"))
		return
	}
	expiry, err := time.Parse("2006-01-02", request.Expiry)
	if err != nil || expiry.Format("2006-01-02") != request.Expiry {
		writeAPIError(c, badRequest("expiry must use YYYY-MM-DD"))
		return
	}
	quantity := 1
	if request.Quantity != nil {
		quantity = *request.Quantity
	}
	if quantity < 1 {
		writeAPIError(c, badRequest("quantity must be at least 1"))
		return
	}
	underlyingSymbol := datasource.NormalizeText(request.Underlying)
	if underlyingSymbol == "" {
		writeAPIError(c, badRequest("underlying is required"))
		return
	}

	underlying, err := h.repo.UnderlyingBySymbol(c.Request.Context(), underlyingSymbol)
	if err != nil {
		writeAPIError(c, err)
		return
	}
	if underlying == nil {
		writeAPIError(c, notFound("underlying not found"))
		return
	}
	if underlying.Price == nil || !isFinite(*underlying.Price) || *underlying.Price <= 0 {
		writeAPIError(c, unprocessable(fmt.Sprintf("no price for underlying %s", underlying.Symbol)))
		return
	}

	contracts, err := h.repo.OptionContractsForExpiry(
		c.Request.Context(), underlying.ID, expiry, tehranDate(h.now()),
	)
	if err != nil {
		writeAPIError(c, err)
		return
	}
	if len(contracts) == 0 {
		writeAPIError(c, notFound("no active option contracts for underlying and expiry"))
		return
	}

	strikeSet := make(map[int64]struct{}, len(contracts))
	byTypeAndStrike := make(map[string]*OptionContract, len(contracts))
	strikes := make([]int64, 0, len(contracts))
	for i := range contracts {
		contract := &contracts[i]
		if _, ok := strikeSet[contract.StrikePrice]; !ok {
			strikeSet[contract.StrikePrice] = struct{}{}
			strikes = append(strikes, contract.StrikePrice)
		}
		key := fmt.Sprintf("%s:%d", contract.OptionType, contract.StrikePrice)
		if byTypeAndStrike[key] == nil {
			byTypeAndStrike[key] = contract
		}
	}
	sort.Slice(strikes, func(i, j int) bool { return strikes[i] < strikes[j] })

	inputs := make([]LegInput, 0, len(template.Legs))
	var contractSize int
	for _, specification := range template.Legs {
		if specification.Type == "underlying" {
			continue
		}
		selected, found := PickStrike(*specification.Strike, specification.Type, strikes, *underlying.Price)
		if !found {
			writeAPIError(c, unprocessable(fmt.Sprintf("template %s: no %s at %s", template.ID, specification.Type, specification.Strike.Rule)))
			return
		}
		contract := byTypeAndStrike[fmt.Sprintf("%s:%d", specification.Type, selected)]
		if contract == nil {
			writeAPIError(c, unprocessable(fmt.Sprintf("template %s: no %s at %s", template.ID, specification.Type, specification.Strike.Rule)))
			return
		}
		if contract.ContractSize < 1 || (contractSize != 0 && contractSize != contract.ContractSize) {
			writeAPIError(c, unprocessable(fmt.Sprintf("template %s: option contracts have incompatible contract sizes", template.ID)))
			return
		}
		contractSize = contract.ContractSize
		optionQuantity, ok := checkedPositiveProduct(specification.Ratio, quantity)
		if !ok {
			writeAPIError(c, badRequest("quantity is too large"))
			return
		}
		id := contract.ID
		inputs = append(inputs, LegInput{ContractID: &id, Side: specification.Side, Quantity: optionQuantity})
	}
	if contractSize < 1 {
		writeAPIError(c, unprocessable(fmt.Sprintf("template %s: no usable option contract size", template.ID)))
		return
	}
	for _, specification := range template.Legs {
		if specification.Type != "underlying" {
			continue
		}
		shareQuantity, ok := checkedPositiveProduct(specification.Ratio, quantity, contractSize)
		if !ok {
			writeAPIError(c, badRequest("quantity is too large"))
			return
		}
		id := underlying.ID
		inputs = append([]LegInput{{
			UnderlyingID: &id, Side: specification.Side,
			Quantity: shareQuantity,
		}}, inputs...)
	}

	response, err := h.resolveAndAnalyze(c.Request.Context(), inputs)
	if err != nil {
		writeAPIError(c, err)
		return
	}
	c.JSON(http.StatusOK, BuildResponse{
		TemplateID: template.ID, Name: template.Name,
		Legs: response.Legs, Analysis: response.Analysis,
	})
}

func checkedPositiveProduct(values ...int) (int, bool) {
	maxInt := int(^uint(0) >> 1)
	result := 1
	for _, value := range values {
		if value < 1 || result > maxInt/value {
			return 0, false
		}
		result *= value
	}
	return result, true
}

func tehranDate(now time.Time) time.Time {
	local := now.In(datasource.Tehran)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, datasource.Tehran)
}

// Keep this compile-time assertion close to the handler so a fake and the real
// pgx repository must implement the same contract.
var _ RepositoryInterface = (*Repository)(nil)
