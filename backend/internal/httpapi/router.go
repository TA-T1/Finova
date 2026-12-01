package httpapi

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"Finova/internal/market"
)

// RouteRegistrar is implemented by feature handlers that mount their routes
// under the shared /api/v1 group.
type RouteRegistrar interface {
	RegisterRoutes(*gin.RouterGroup)
}

// NewRouter builds the HTTP router. Module handlers are mounted under /api/v1
// through their existing RegisterRoutes boundary.
func NewRouter(db *pgxpool.Pool, marketH *market.Handler, allowedOrigins []string, handlers ...RouteRegistrar) *gin.Engine {
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())
	r.Use(corsMiddleware(allowedOrigins))

	api := r.Group("/api/v1")
	api.GET("/health", func(c *gin.Context) {
		if err := db.Ping(c.Request.Context()); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "db down"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	if marketH != nil {
		marketH.RegisterRoutes(api)
	}
	for _, handler := range handlers {
		if handler != nil {
			handler.RegisterRoutes(api)
		}
	}
	return r
}

func corsMiddleware(allowedOrigins []string) gin.HandlerFunc {
	allowed := make(map[string]struct{}, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		allowed[strings.TrimSpace(origin)] = struct{}{}
	}
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if _, ok := allowed[origin]; ok && origin != "" {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Vary", "Origin")
			c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			c.Header("Access-Control-Allow-Headers", "Origin, Content-Type, Accept, Authorization")
			c.Header("Access-Control-Max-Age", "43200")
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}
