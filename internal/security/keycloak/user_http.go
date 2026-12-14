package keycloak

import (
	"net/http"
	"strconv"
	"strings"

	"sambhav-support-chat/internal/core"
	"sambhav-support-chat/internal/security"

	"github.com/gin-gonic/gin"
)

// ListUsers proxies user listing and pagination directly to Keycloak.
func (h *handler) ListUsers(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	search := c.DefaultQuery("search", "")
	statusParam := c.Query("status")

	var statuses []string
	if statusParam != "" {
		for _, s := range strings.Split(statusParam, ",") {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				statuses = append(statuses, trimmed)
			}
		}
	}

	result, err := h.provider.ListUsers(c.Request.Context(), limit, offset, search, statuses)
	if err != nil {
		core.RespondWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, result)
}

// GetUserDetail proxies user detail lookup by ID directly to Keycloak.
func (h *handler) GetUserDetail(c *gin.Context) {
	principal, ok := security.PrincipalFromGin(c)
	if !ok {
		core.RespondWithAppError(c, core.NewUnauthorizedError("Unauthorized"))
		return
	}

	idStr := strings.TrimSpace(c.Param("id"))
	if idStr == "" {
		core.RespondWithAppError(c, core.NewAppError("INVALID_ID", http.StatusBadRequest, "User ID is required"))
		return
	}

	if !principal.IsAdminOrDeveloper() && principal.UserID != idStr {
		core.RespondWithAppError(c, core.NewForbiddenError("You can only view your own user profile"))
		return
	}

	userDetail, err := h.provider.GetUserDetail(c.Request.Context(), idStr)
	if err != nil {
		core.RespondWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, userDetail)
}

// UpdateMe proxies self-profile updates directly to Keycloak for the authenticated user.
func (h *handler) UpdateMe(c *gin.Context) {
	principal, ok := security.PrincipalFromGin(c)
	if !ok {
		core.RespondWithAppError(c, core.NewUnauthorizedError("Unauthorized"))
		return
	}

	var req UpdateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.RespondWithAppError(c, core.NewValidationError("Invalid request body", err.Error()))
		return
	}

	isAdmin := principal.IsAdminOrDeveloper()
	if req.Role != nil && strings.TrimSpace(*req.Role) != "" && isAdmin {
		if !CanAssignRole(principal, *req.Role) {
			core.RespondWithAppError(c, core.NewForbiddenError("Insufficient privilege to assign role "+strings.TrimSpace(*req.Role)))
			return
		}
	}

	ctx := security.ContextWithPrincipal(c.Request.Context(), principal)
	updatedUser, err := h.provider.UpdateUser(ctx, principal.UserID, req, isAdmin)
	if err != nil {
		core.RespondWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, updatedUser)
}

// UpdateUser proxies user updates directly to Keycloak.
func (h *handler) UpdateUser(c *gin.Context) {
	principal, ok := security.PrincipalFromGin(c)
	if !ok {
		core.RespondWithAppError(c, core.NewUnauthorizedError("Unauthorized"))
		return
	}

	idStr := strings.TrimSpace(c.Param("id"))
	if idStr == "" {
		core.RespondWithAppError(c, core.NewAppError("INVALID_ID", http.StatusBadRequest, "User ID is required"))
		return
	}

	isAdmin := principal.IsAdminOrDeveloper()
	if !isAdmin && principal.UserID != idStr {
		core.RespondWithAppError(c, core.NewForbiddenError("You can only update your own user profile"))
		return
	}

	var req UpdateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.RespondWithAppError(c, core.NewValidationError("Invalid request body", err.Error()))
		return
	}

	if req.Role != nil && strings.TrimSpace(*req.Role) != "" && isAdmin {
		if !CanAssignRole(principal, *req.Role) {
			core.RespondWithAppError(c, core.NewForbiddenError("Insufficient privilege to assign role "+strings.TrimSpace(*req.Role)))
			return
		}
	}

	ctx := security.ContextWithPrincipal(c.Request.Context(), principal)
	updatedUser, err := h.provider.UpdateUser(ctx, idStr, req, isAdmin)
	if err != nil {
		core.RespondWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, updatedUser)
}

// UpdateUserRole proxies user realm role updates directly to Keycloak.
func (h *handler) UpdateUserRole(c *gin.Context) {
	principal, ok := security.PrincipalFromGin(c)
	if !ok {
		core.RespondWithAppError(c, core.NewUnauthorizedError("Unauthorized"))
		return
	}

	idStr := strings.TrimSpace(c.Param("id"))
	if idStr == "" {
		core.RespondWithAppError(c, core.NewAppError("INVALID_ID", http.StatusBadRequest, "User ID is required"))
		return
	}

	var req UpdateUserRoleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.RespondWithAppError(c, core.NewValidationError("Invalid request body", err.Error()))
		return
	}

	targetRole := req.EffectiveRole()
	if targetRole == "" {
		core.RespondWithAppError(c, core.NewValidationError("Invalid request body", "role is required"))
		return
	}

	if !CanAssignRole(principal, targetRole) {
		core.RespondWithAppError(c, core.NewForbiddenError("Insufficient privilege to assign role "+targetRole))
		return
	}

	ctx := security.ContextWithPrincipal(c.Request.Context(), principal)
	updatedUser, err := h.provider.UpdateUserRealmRole(ctx, idStr, targetRole)
	if err != nil {
		core.RespondWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, updatedUser)
}

// DeleteUser permanently deletes a user in Keycloak.
func (h *handler) DeleteUser(c *gin.Context) {
	principal, ok := security.PrincipalFromGin(c)
	if !ok {
		core.RespondWithAppError(c, core.NewUnauthorizedError("Unauthorized"))
		return
	}

	idStr := strings.TrimSpace(c.Param("id"))
	if idStr == "" {
		core.RespondWithAppError(c, core.NewAppError("INVALID_ID", http.StatusBadRequest, "User ID is required"))
		return
	}

	if principal.UserID == idStr {
		core.RespondWithAppError(c, core.NewAppError("SELF_DELETION_PROHIBITED", http.StatusBadRequest, "Cannot delete your own active user account"))
		return
	}

	ctx := security.ContextWithPrincipal(c.Request.Context(), principal)
	if err := h.provider.DeleteUser(ctx, idStr); err != nil {
		core.RespondWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, core.SuccessResponseDTO{
		Success: true,
	})
}
