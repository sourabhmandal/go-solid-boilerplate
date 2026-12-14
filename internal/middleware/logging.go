package middleware

import (
	"log"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"
)

const RequestIDKey = "request_id"

// LoggingMiddleware logs request metadata, assigns a UUID request_id (or preserves incoming X-Request-ID),
// correlates OpenTelemetry trace/span IDs when active, and measures latency.
func LoggingMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		requestID := c.GetHeader("X-Request-ID")
		if requestID == "" {
			requestID = uuid.New().String()
		}
		c.Set(RequestIDKey, requestID)
		c.Header("X-Request-ID", requestID)

		start := time.Now()
		c.Next()
		duration := time.Since(start)

		span := trace.SpanFromContext(c.Request.Context())
		if span.SpanContext().IsValid() {
			log.Printf("[HTTP] id=%s trace_id=%s span_id=%s method=%s path=%s status=%d duration=%.2fms ip=%s",
				requestID,
				span.SpanContext().TraceID().String(),
				span.SpanContext().SpanID().String(),
				c.Request.Method,
				c.Request.URL.Path,
				c.Writer.Status(),
				float64(duration.Microseconds())/1000.0,
				c.ClientIP(),
			)
			return
		}

		log.Printf("[HTTP] id=%s method=%s path=%s status=%d duration=%.2fms ip=%s",
			requestID,
			c.Request.Method,
			c.Request.URL.Path,
			c.Writer.Status(),
			float64(duration.Microseconds())/1000.0,
			c.ClientIP(),
		)
	}
}
