package core

import (
	"net/http"

	"sambhav-support-chat/pkg/database"

	"github.com/gin-gonic/gin"
)

// HealthHandler exposes the HTTP liveness/readiness health check endpoint.
type HealthHandler interface {
	HealthCheck(c *gin.Context)
}

type healthHandler struct {
	version string
	db      database.Database
}

// NewHealthHandler creates a HealthHandler reporting application version and database health.
func NewHealthHandler(version string, db database.Database) HealthHandler {
	return &healthHandler{
		version: version,
		db:      db,
	}
}

func (h *healthHandler) HealthCheck(c *gin.Context) {
	if h.db != nil {
		stats := h.db.Health()
		if stats["status"] == "down" {
			c.JSON(http.StatusServiceUnavailable, HealthResponseDTO{
				Status:  "down",
				Version: h.version,
			})
			return
		}
	}
	c.JSON(http.StatusOK, HealthResponseDTO{
		Status:  "ok",
		Version: h.version,
	})
}
