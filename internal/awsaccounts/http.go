package awsaccounts

import (
	"errors"
	"io"
	"net/http"

	"go-backend-template/internal/core"
	"go-backend-template/internal/security"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// Handler defines HTTP endpoints for AWS onboarding, connections, and coverage.
type Handler interface {
	GetOnboarding(c *gin.Context)
	ListAccounts(c *gin.Context)
	CreateConnection(c *gin.Context)
	Recheck(c *gin.Context)
	DeleteConnection(c *gin.Context)
}

type handler struct {
	svc *Service
}

// NewHandler creates a Gin Handler backed by the given Service.
func NewHandler(svc *Service) Handler {
	return &handler{svc: svc}
}

func requireRealm(c *gin.Context) (string, bool) {
	principal, ok := security.PrincipalFromGin(c)
	if !ok || principal.Realm == "" {
		core.RespondWithAppError(c, core.NewUnauthorizedError("Authentication required"))
		return "", false
	}
	return principal.Realm, true
}

// GetOnboarding returns the CloudFormation onboarding parameters and commands for the caller's realm.
func (h *handler) GetOnboarding(c *gin.Context) {
	realm, ok := requireRealm(c)
	if !ok {
		return
	}
	resp, appErr := h.svc.GetOnboarding(c.Request.Context(), realm)
	if appErr != nil {
		core.RespondWithAppError(c, appErr)
		return
	}
	c.JSON(http.StatusOK, resp)
}

// ListAccounts returns all AWS connections and discovered accounts for the caller's realm.
func (h *handler) ListAccounts(c *gin.Context) {
	realm, ok := requireRealm(c)
	if !ok {
		return
	}
	resp, appErr := h.svc.ListAccounts(c.Request.Context(), realm)
	if appErr != nil {
		core.RespondWithAppError(c, appErr)
		return
	}
	c.JSON(http.StatusOK, resp)
}

// CreateConnection creates a new AWS single-account or Organization connection and starts a background check.
func (h *handler) CreateConnection(c *gin.Context) {
	realm, ok := requireRealm(c)
	if !ok {
		return
	}
	var req CreateConnectionRequestDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		core.RespondWithAppError(c, core.NewBadRequestError("Invalid request body"))
		return
	}
	resp, appErr := h.svc.CreateConnection(c.Request.Context(), realm, req)
	if appErr != nil {
		core.RespondWithAppError(c, appErr)
		return
	}
	c.JSON(http.StatusCreated, resp)
}

// Recheck triggers a background recheck for all connections or a specific account in the caller's realm.
func (h *handler) Recheck(c *gin.Context) {
	realm, ok := requireRealm(c)
	if !ok {
		return
	}
	var req RecheckRequestDTO
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		core.RespondWithAppError(c, core.NewBadRequestError("Invalid request body"))
		return
	}
	if appErr := h.svc.Recheck(c.Request.Context(), realm, req); appErr != nil {
		core.RespondWithAppError(c, appErr)
		return
	}
	c.JSON(http.StatusAccepted, RecheckAcceptedDTO{Status: "accepted"})
}

// DeleteConnection removes an AWS connection and its discovered accounts for the caller's realm.
func (h *handler) DeleteConnection(c *gin.Context) {
	realm, ok := requireRealm(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		core.RespondWithAppError(c, core.NewNotFoundError("AWS connection not found"))
		return
	}
	if appErr := h.svc.DeleteConnection(c.Request.Context(), realm, id); appErr != nil {
		core.RespondWithAppError(c, appErr)
		return
	}
	c.Status(http.StatusNoContent)
}
