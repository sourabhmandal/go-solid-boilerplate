package uiconfig

import (
	"net/http"

	"sambhav-support-chat/internal/security"

	"github.com/gin-gonic/gin"
)

// Handler handles centralized UI config endpoints.
type Handler interface {
	GetConfig(c *gin.Context)
}

type handler struct {
	registry Registry
}

// NewHandler creates a new Handler with the provided Registry.
func NewHandler(registry Registry) Handler {
	return &handler{registry: registry}
}

// GetConfig returns the evaluated map of component permission flags for the current caller.
func (h *handler) GetConfig(c *gin.Context) {
	principal, _ := security.PrincipalFromGin(c)
	components := h.registry.EvaluateAll(c.Request.Context(), principal)

	c.JSON(http.StatusOK, components)
}
