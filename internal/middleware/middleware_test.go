package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"sambhav-support-chat/internal/config"

	"github.com/gin-gonic/gin"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func TestLoggingMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(LoggingMiddleware())
	r.GET("/test-log", func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})

	req := httptest.NewRequest(http.MethodGet, "/test-log", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if w.Header().Get("X-Request-ID") == "" {
		t.Fatal("expected X-Request-ID header to be set")
	}
}

func TestLoggingMiddleware_WithTrace(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tp := sdktrace.NewTracerProvider()
	defer func() { _ = tp.Shutdown(context.Background()) }()
	tracer := tp.Tracer("test-tracer")

	r := gin.New()
	r.Use(func(c *gin.Context) {
		ctx, span := tracer.Start(c.Request.Context(), "test-span")
		defer span.End()
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	r.Use(LoggingMiddleware())
	r.GET("/test-traced", func(c *gin.Context) {
		c.String(http.StatusOK, "traced")
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/test-traced", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestRecoveryMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RecoveryMiddleware())
	r.GET("/panic", func(c *gin.Context) {
		panic("boom")
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/panic", nil))

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on panic recovery, got %d", w.Code)
	}
}

func TestCORSMiddleware_RestrictsOrigins(t *testing.T) {
	gin.SetMode(gin.TestMode)

	rProd := gin.New()
	rProd.Use(CORSMiddleware(&config.Config{
		Environment:        "prod",
		FrontendBaseURL:    "https://app.example.com/",
		CORSAllowedOrigins: []string{"https://admin.example.com"},
	}))
	rProd.GET("/ping", func(c *gin.Context) { c.Status(http.StatusOK) })

	reqLocal := httptest.NewRequest(http.MethodGet, "/ping", nil)
	reqLocal.Header.Set("Origin", "http://localhost:3000")
	wLocal := httptest.NewRecorder()
	rProd.ServeHTTP(wLocal, reqLocal)
	if got := wLocal.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("expected prod CORS to reject localhost, got %q", got)
	}

	reqProd := httptest.NewRequest(http.MethodGet, "/ping", nil)
	reqProd.Header.Set("Origin", "https://app.example.com")
	wProd := httptest.NewRecorder()
	rProd.ServeHTTP(wProd, reqProd)
	if got := wProd.Header().Get("Access-Control-Allow-Origin"); got != "https://app.example.com" {
		t.Errorf("expected prod CORS to allow frontend origin, got %q", got)
	}

	reqExtra := httptest.NewRequest(http.MethodGet, "/ping", nil)
	reqExtra.Header.Set("Origin", "https://admin.example.com")
	wExtra := httptest.NewRecorder()
	rProd.ServeHTTP(wExtra, reqExtra)
	if got := wExtra.Header().Get("Access-Control-Allow-Origin"); got != "https://admin.example.com" {
		t.Errorf("expected prod CORS to allow extra configured origin, got %q", got)
	}
}
