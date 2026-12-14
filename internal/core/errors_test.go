package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestAppErrorFormatting(t *testing.T) {
	errWithDetail := NewAppError("VALIDATION_ERROR", http.StatusBadRequest, "Validation failed", "Invalid email format")
	if got := errWithDetail.Error(); got != "[VALIDATION_ERROR] Validation failed: Invalid email format" {
		t.Errorf("unexpected error string: %q", got)
	}

	errWithoutDetail := NewUnauthorizedError("Authentication required")
	if got := errWithoutDetail.Error(); got != "[UNAUTHORIZED] Authentication required" {
		t.Errorf("unexpected error string: %q", got)
	}
}

func TestRespondWithError_AppError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var logBuf bytes.Buffer
	log.SetOutput(&logBuf)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest(http.MethodGet, "/api/test", nil)
	req.Header.Set("X-Request-ID", "test-req-123")
	c.Request = req

	RespondWithError(c, NewBadRequestError("Invalid input parameters", "field 'name' is required"))

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}

	var resp ErrorDetailsResponseDTO
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}
	if resp.Code != "BAD_REQUEST" || resp.Details == nil || *resp.Details != "field 'name' is required" {
		t.Errorf("unexpected response: %+v", resp)
	}
	if !strings.Contains(logBuf.String(), "req_id=test-req-123") {
		t.Errorf("expected request ID in logs, got %s", logBuf.String())
	}
}

func TestRespondWithError_HidesInternalDetails(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var logBuf bytes.Buffer
	log.SetOutput(&logBuf)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/database", nil)
	c.Set("request_id", "ctx-req-456")

	RespondWithError(c, errors.New("connection reset by peer"))

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", w.Code)
	}

	var resp ErrorDetailsResponseDTO
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}
	if resp.Details != nil {
		t.Errorf("expected 500 details to be omitted from HTTP response, got %q", *resp.Details)
	}
	if !strings.Contains(logBuf.String(), "connection reset by peer") {
		t.Errorf("expected internal error detail to be logged, got %s", logBuf.String())
	}
}
