package marketdays

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"Finova/internal/datasource"
)

type Handler struct {
	repo RepositoryInterface
}

func NewHandler(repo RepositoryInterface) *Handler {
	return &Handler{repo: repo}
}

func (h *Handler) RegisterRoutes(rg *gin.RouterGroup) {
	routes := rg.Group("/market-days")
	routes.GET("/clusters", h.clusters)
	routes.GET("/timeline", h.timeline)
	routes.GET("/similar", h.similar)
	routes.GET("/days", h.days)
}

type DateRangeQuery struct {
	Underlying string
	From       *time.Time
	To         *time.Time
}

type SimilarRequest struct {
	Underlying string
	Date       time.Time
	Query      SimilarQuery
}

func ParseDateRangeQuery(values url.Values) (DateRangeQuery, error) {
	query := DateRangeQuery{Underlying: datasource.NormalizeText(values.Get("underlying"))}
	if query.Underlying == "" {
		return query, fmt.Errorf("underlying is required")
	}
	var err error
	if query.From, err = parseOptionalDate(values.Get("from"), "from"); err != nil {
		return query, err
	}
	if query.To, err = parseOptionalDate(values.Get("to"), "to"); err != nil {
		return query, err
	}
	if query.From != nil && query.To != nil && query.From.After(*query.To) {
		return query, fmt.Errorf("from must be on or before to")
	}
	return query, nil
}

func ParseSimilarRequest(values url.Values) (SimilarRequest, error) {
	request := SimilarRequest{Underlying: datasource.NormalizeText(values.Get("underlying"))}
	if request.Underlying == "" {
		return request, fmt.Errorf("underlying is required")
	}
	date, err := parseOptionalDate(values.Get("date"), "date")
	if err != nil {
		return request, err
	}
	if date == nil {
		return request, fmt.Errorf("date is required")
	}
	request.Date = *date

	query := SimilarQuery{
		Mode:  strings.TrimSpace(values.Get("mode")),
		Scope: strings.TrimSpace(values.Get("scope")),
		Limit: 20,
	}
	if query.Mode == "" {
		query.Mode = "nearest"
	}
	if query.Mode != "cluster" && query.Mode != "nearest" {
		return request, fmt.Errorf("mode must be cluster or nearest")
	}
	if query.Scope == "" {
		query.Scope = "stock"
	}
	if query.Scope != "stock" && query.Scope != "all" {
		return request, fmt.Errorf("scope must be stock or all")
	}
	if raw, supplied := values["features"]; supplied {
		if len(raw) != 1 || strings.TrimSpace(raw[0]) == "" {
			return request, fmt.Errorf("features must be a comma-separated list")
		}
		for _, feature := range strings.Split(raw[0], ",") {
			feature = strings.TrimSpace(feature)
			if _, ok := featureNames[feature]; !ok {
				return request, fmt.Errorf("unknown feature %q", feature)
			}
			query.Features = append(query.Features, feature)
		}
	} else {
		for feature := range featureNames {
			query.Features = append(query.Features, feature)
		}
		sort.Strings(query.Features)
	}
	seen := make(map[string]struct{}, len(query.Features))
	for _, feature := range query.Features {
		if _, ok := seen[feature]; ok {
			return request, fmt.Errorf("features must not contain duplicates")
		}
		seen[feature] = struct{}{}
	}
	if raw := strings.TrimSpace(values.Get("k")); raw != "" {
		query.Limit, err = strconv.Atoi(raw)
		if err != nil || query.Limit < 1 || query.Limit > 500 {
			return request, fmt.Errorf("k must be an integer between 1 and 500")
		}
	}
	request.Query = query
	return request, nil
}

func parseOptionalDate(raw, name string) (*time.Time, error) {
	if raw == "" {
		return nil, nil
	}
	date, err := time.Parse(time.DateOnly, raw)
	if err != nil || date.Format(time.DateOnly) != raw {
		return nil, fmt.Errorf("%s must use YYYY-MM-DD", name)
	}
	return &date, nil
}

func (h *Handler) clusters(c *gin.Context) {
	response, err := h.repo.Clusters(c.Request.Context())
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

func (h *Handler) timeline(c *gin.Context) {
	query, err := ParseDateRangeQuery(c.Request.URL.Query())
	if err != nil {
		writeBadRequest(c, err)
		return
	}
	if !h.requireUnderlying(c, query.Underlying) {
		return
	}
	items, err := h.repo.Timeline(c.Request.Context(), query.Underlying, query.From, query.To)
	if err != nil {
		writeError(c, err)
		return
	}
	if items == nil {
		items = []Day{}
	}
	c.JSON(http.StatusOK, TimelineResponse{Items: items, Count: len(items)})
}

func (h *Handler) similar(c *gin.Context) {
	request, err := ParseSimilarRequest(c.Request.URL.Query())
	if err != nil {
		writeBadRequest(c, err)
		return
	}
	if !h.requireUnderlying(c, request.Underlying) {
		return
	}
	reference, err := h.repo.Day(c.Request.Context(), request.Underlying, request.Date)
	if err != nil {
		writeError(c, err)
		return
	}
	if reference == nil {
		writeNotFound(c, "day not found")
		return
	}
	if !reference.IsActive {
		writeAPIError(c, http.StatusUnprocessableEntity, "inactive day cannot be used as a reference")
		return
	}
	items, err := h.repo.Similar(c.Request.Context(), reference, request.Query)
	if err != nil {
		switch {
		case errors.Is(err, ErrMissingCluster):
			writeNotFound(c, err.Error())
		case errors.Is(err, ErrMissingFeatures):
			writeAPIError(c, http.StatusUnprocessableEntity, err.Error())
		default:
			writeError(c, err)
		}
		return
	}
	if items == nil {
		items = []SimilarDay{}
	}
	c.JSON(http.StatusOK, SimilarResponse{Items: items, Count: len(items)})
}

func (h *Handler) days(c *gin.Context) {
	query, err := ParseDateRangeQuery(c.Request.URL.Query())
	if err != nil {
		writeBadRequest(c, err)
		return
	}
	label := strings.TrimSpace(c.Query("label"))
	if label == "" {
		writeBadRequest(c, fmt.Errorf("label is required"))
		return
	}
	if !h.requireUnderlying(c, query.Underlying) {
		return
	}
	items, err := h.repo.DaysByLabel(c.Request.Context(), query.Underlying, label, query.From, query.To)
	if err != nil {
		writeError(c, err)
		return
	}
	if items == nil {
		items = []Day{}
	}
	c.JSON(http.StatusOK, DaysResponse{Items: items, Count: len(items)})
}

func (h *Handler) requireUnderlying(c *gin.Context, symbol string) bool {
	exists, err := h.repo.UnderlyingExists(c.Request.Context(), symbol)
	if err != nil {
		writeError(c, err)
		return false
	}
	if !exists {
		writeNotFound(c, "underlying not found")
		return false
	}
	return true
}

func writeBadRequest(c *gin.Context, err error) {
	writeAPIError(c, http.StatusBadRequest, err.Error())
}

func writeNotFound(c *gin.Context, message string) {
	writeAPIError(c, http.StatusNotFound, message)
}

func writeError(c *gin.Context, err error) {
	writeAPIError(c, http.StatusInternalServerError, err.Error())
}

func writeAPIError(c *gin.Context, status int, message string) {
	c.JSON(status, gin.H{"error": message})
}

var _ RepositoryInterface = (*Repository)(nil)
