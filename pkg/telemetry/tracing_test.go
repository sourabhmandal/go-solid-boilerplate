package telemetry

import (
	"context"
	"testing"
	"time"

	"sambhav-support-chat/internal/config"

	"go.opentelemetry.io/otel"
)

func TestInitTracer_Disabled(t *testing.T) {
	shutdown, err := InitTracer(context.Background(), &config.Config{OtelSDKDisabled: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := shutdown(context.Background()); err != nil {
		t.Fatalf("unexpected shutdown error: %v", err)
	}
}

func TestInitTracer_Enabled(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	shutdown, err := InitTracer(ctx, &config.Config{
		OtelSDKDisabled:          false,
		OtelServiceName:          "test-template-service",
		OtelExporterOTLPEndpoint: "http://localhost:4318",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if otel.Tracer("test") == nil || otel.GetTextMapPropagator() == nil {
		t.Fatal("expected tracer and propagator to be configured")
	}
	_ = shutdown(ctx)
}
