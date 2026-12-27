package core

import (
	"errors"
	"fmt"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
)

// AppError represents a structured application error that maps directly to an HTTP response.
type AppError struct {
	Code       string  `json:"code"`
	StatusCode int     `json:"status_code"`
	Message    string  `json:"message"`
	Details    *string `json:"details,omitempty"`
}

func (e *AppError) Error() string {
	if e.Details != nil && *e.Details != "" {
		return fmt.Sprintf("[%s] %s: %s", e.Code, e.Message, *e.Details)
	}
	return fmt.Sprintf("[%s] %s", e.Code, e.Message)
}

// NewAppError creates an AppError with the given code, HTTP status, message, and optional detail string.
func NewAppError(code string, statusCode int, message string, details ...string) *AppError {
	var detailPtr *string
	if len(details) > 0 && details[0] != "" {
		detailPtr = &details[0]
	}
	return &AppError{
		Code:       code,
		StatusCode: statusCode,
		Message:    message,
		Details:    detailPtr,
	}
}

func NewBadRequestError(message string, details ...string) *AppError {
	return NewAppError("BAD_REQUEST", http.StatusBadRequest, message, details...)
}

func NewValidationError(message string, details ...string) *AppError {
	return NewAppError("VALIDATION_ERROR", http.StatusBadRequest, message, details...)
}

func NewUnauthorizedError(message string, details ...string) *AppError {
	return NewAppError("UNAUTHORIZED", http.StatusUnauthorized, message, details...)
}

func NewForbiddenError(message string, details ...string) *AppError {
	return NewAppError("FORBIDDEN", http.StatusForbidden, message, details...)
}

func NewNotFoundError(message string, details ...string) *AppError {
	return NewAppError("NOT_FOUND", http.StatusNotFound, message, details...)
}

func NewConflictError(message string, details ...string) *AppError {
	return NewAppError("CONFLICT", http.StatusConflict, message, details...)
}

func NewGoneError(message string, details ...string) *AppError {
	return NewAppError("GONE", http.StatusGone, message, details...)
}

// NewInternalError creates a 500 Internal Server Error AppError.
func NewInternalError(message string, details ...string) *AppError {
	return NewAppError("INTERNAL_SERVER_ERROR", http.StatusInternalServerError, message, details...)
}

// NewServiceUnavailableError creates a 503 Service Unavailable AppError.
func NewServiceUnavailableError(message string, details ...string) *AppError {
	return NewAppError("SERVICE_UNAVAILABLE", http.StatusServiceUnavailable, message, details...)
}

// LogError handles centralized logging of application and HTTP errors with request context.
func LogError(c *gin.Context, statusCode int, code, message string, details *string) {
	requestID := ""
	method := ""
	path := ""
	clientIP := ""

	if c != nil {
		if reqIDVal, exists := c.Get("request_id"); exists {
			if strVal, ok := reqIDVal.(string); ok {
				requestID = strVal
			}
		}
		if requestID == "" && c.Request != nil {
			requestID = c.Request.Header.Get("X-Request-ID")
		}

		if c.Request != nil {
			method = c.Request.Method
			path = c.Request.URL.Path
		}
		clientIP = c.ClientIP()
	}

	detailStr := ""
	if details != nil && *details != "" {
		detailStr = fmt.Sprintf(" | details=%s", *details)
	}

	if statusCode >= 500 {
		log.Printf("[ERROR] req_id=%s method=%s path=%s ip=%s status=%d code=%s msg=%q%s",
			requestID, method, path, clientIP, statusCode, code, message, detailStr)
	} else {
		log.Printf("[WARN] req_id=%s method=%s path=%s ip=%s status=%d code=%s msg=%q%s",
			requestID, method, path, clientIP, statusCode, code, message, detailStr)
	}
}

// RespondWithError logs and writes a standardized ErrorDetailsResponseDTO, aborting the Gin handler chain.
func RespondWithError(c *gin.Context, err error) {
	if err == nil {
		return
	}

	var appErr *AppError
	if errors.As(err, &appErr) {
		LogError(c, appErr.StatusCode, appErr.Code, appErr.Message, appErr.Details)
		details := appErr.Details
		if appErr.StatusCode >= http.StatusInternalServerError {
			details = nil
		}
		c.AbortWithStatusJSON(appErr.StatusCode, ErrorDetailsResponseDTO{
			Code:       appErr.Code,
			StatusCode: appErr.StatusCode,
			Message:    appErr.Message,
			Details:    details,
		})
		return
	}

	detail := err.Error()
	LogError(c, http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", "An unexpected internal error occurred", &detail)
	c.AbortWithStatusJSON(http.StatusInternalServerError, ErrorDetailsResponseDTO{
		Code:       "INTERNAL_SERVER_ERROR",
		StatusCode: http.StatusInternalServerError,
		Message:    "An unexpected internal error occurred",
	})
}

// RespondWithAppError logs and writes an AppError, aborting the Gin handler chain.
func RespondWithAppError(c *gin.Context, appErr *AppError) {
	RespondWithError(c, appErr)
}
