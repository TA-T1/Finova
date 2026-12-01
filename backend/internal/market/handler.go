package market

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"Finova/internal/datasource"
)

// Handler exposes the market module over HTTP.
type Handler struct {
	col  *Collector
	repo *Repository
}

// NewHandler builds a Handler from a collector and repository.
func NewHandler(col *Collector, repo *Repository) *Handler {
	return &Handler{col: col, repo: repo}
}

// RegisterRoutes mounts the market endpoints under rg (e.g. /api/v1).
func (h *Handler) RegisterRoutes(rg *gin.RouterGroup) {
	m := rg.Group("/market")
	m.GET("/status", h.marketStatus)
	m.POST("/collect/options", h.collectOptions)
	m.POST("/collect/daily/:insCode", h.collectDaily)
	m.GET("/options", h.listOptions)
	m.GET("/expiries", h.listExpiries)
	m.GET("/underlyings", h.listUnderlyings)
	m.GET("/underlyings/:symbol", h.symbolPage)
	m.GET("/chain", h.optionChain)
	// Deprecated alias of /underlyings/:symbol, kept until the frontend has
	// switched (see docs/api-contract.md, section 1.3).
	m.GET("/symbol/:symbol", h.symbolPage)
}

// marketStatus reports the current Tehran trading session state and the last
// quote timestamp persisted by the collector.
func (h *Handler) marketStatus(c *gin.Context) {
	lastUpdate, err := h.repo.LastMarketUpdate(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"marketOpen": MarketOpenAt(time.Now()),
		"lastUpdate": toTehranTimestamp(lastUpdate),
		"timezone":   tehranTimezone,
	})
}

// collectOptions triggers one option-chain collection pass.
func (h *Handler) collectOptions(c *gin.Context) {
	res, err := h.col.CollectOptionChain(c.Request.Context())
	if err != nil {
		if errors.Is(err, ErrMarketClosed) {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	res.TS = res.TS.In(tehranLocation)
	c.JSON(http.StatusOK, res)
}

// collectDaily backfills the daily price history of an underlying instrument.
// Pass ?adjusted=true to request a split/dividend-adjusted series.
func (h *Handler) collectDaily(c *gin.Context) {
	insCode := c.Param("insCode")
	adjusted, _ := strconv.ParseBool(c.DefaultQuery("adjusted", "false"))
	n, err := h.col.BackfillDaily(c.Request.Context(), insCode, adjusted)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"insCode": insCode, "adjusted": adjusted, "days": n})
}

// listOptions returns stored contracts joined with their latest quote.
func (h *Handler) listOptions(c *gin.Context) {
	query, err := ParseOptionListQuery(c.Request.URL.Query())
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	rows, err := h.repo.ListMarketOptions(c.Request.Context(), query)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, rows)
}

func (h *Handler) listExpiries(c *gin.Context) {
	symbol := datasource.NormalizeText(c.Query("underlying"))
	var underlying *string
	if symbol != "" {
		exists, err := h.repo.UnderlyingExists(c.Request.Context(), symbol)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		if !exists {
			c.JSON(http.StatusNotFound, gin.H{"error": "underlying not found"})
			return
		}
		underlying = &symbol
	}
	expiries, err := h.repo.ListExpiries(c.Request.Context(), underlying, time.Now())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, expiries)
}

// listUnderlyings returns known underlyings, optionally filtered by ?kind=.
func (h *Handler) listUnderlyings(c *gin.Context) {
	kind := c.Query("kind")
	if values, supplied := c.Request.URL.Query()["kind"]; supplied {
		if len(values) != 1 || !validUnderlyingKind(kind) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid underlying kind"})
			return
		}
	}
	rows, err := h.repo.ListUnderlyings(c.Request.Context(), kind)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"count": len(rows), "items": rows})
}

// optionChain returns call/put pairs for an underlying and Gregorian expiry.
func (h *Handler) optionChain(c *gin.Context) {
	symbol := datasource.NormalizeText(c.Query("underlying"))
	if symbol == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "underlying is required"})
		return
	}
	expiryText := c.Query("expiry")
	expiry, err := time.Parse("2006-01-02", expiryText)
	if err != nil || expiry.Format("2006-01-02") != expiryText {
		c.JSON(http.StatusBadRequest, gin.H{"error": "expiry must use YYYY-MM-DD"})
		return
	}
	strikes, err := h.repo.ListOptionChainForExpiry(c.Request.Context(), symbol, expiry)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if len(strikes) == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "no active option contracts for underlying and expiry"})
		return
	}
	underlyingPrice, err := h.repo.LatestUnderlyingPrice(c.Request.Context(), symbol)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	daysToExpiry := dateDaysBetween(tehranDate(time.Now()), expiry)
	c.JSON(http.StatusOK, OptionChain{
		UnderlyingSymbol: symbol,
		ExpiryDate:       expiryText,
		DaysToExpiry:     &daysToExpiry,
		UnderlyingPrice:  underlyingPrice,
		Strikes:          strikes,
	})
}

// symbolPage returns the underlying quote and its active options summary.
func (h *Handler) symbolPage(c *gin.Context) {
	symbol := datasource.NormalizeText(c.Param("symbol"))
	if symbol == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "symbol is required"})
		return
	}
	page, err := h.repo.GetSymbolPage(c.Request.Context(), symbol)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if page == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "symbol has no active option contracts"})
		return
	}
	c.JSON(http.StatusOK, page)
}

func validUnderlyingKind(kind string) bool {
	switch kind {
	case "stock", "fund", "index", "other":
		return true
	default:
		return false
	}
}
