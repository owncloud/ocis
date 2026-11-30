package tracing

import (
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func TestInitProcessDefaultKeepsProvider(t *testing.T) {
	if err := InitProcessDefault(Config{}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		defaultMu.Lock()
		defaultOwned = false
		defaultMu.Unlock()
	}()
	want := otel.GetTracerProvider()

	other := sdktrace.NewTracerProvider()
	setDefaultProvider(other)

	if got := otel.GetTracerProvider(); got != want {
		t.Fatal("a service replaced the default provider of the process")
	}
}

func TestSetDefaultProviderWithoutInit(t *testing.T) {
	other := sdktrace.NewTracerProvider()
	setDefaultProvider(other)
	if got := otel.GetTracerProvider(); got != other {
		t.Fatal("the default provider was not set")
	}
}
