package main

import (
	"os"
	"strings"
	"testing"
)

// TestShutdownStopsBackgroundWorkers asserts graceful shutdown drains the
// workers that own goroutines with in-flight DB or object-store work, rather
// than only cancelling their context and racing the process exit.
func TestShutdownStopsBackgroundWorkers(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("read main.go: %v", err)
	}
	body := string(src)
	shutdown := strings.Index(body, "signal.Notify(quit")
	if shutdown < 0 {
		t.Fatal("main.go has no signal.Notify(quit, ...) shutdown block")
	}
	tail := body[shutdown:]
	for _, call := range []string{
		"spaceScanWorker.Stop()",
		"menuExtractionWorker.Stop()",
	} {
		if !strings.Contains(tail, call) {
			t.Errorf("graceful shutdown does not call %s", call)
		}
	}
	for _, discarded := range []string{
		"_ = services.StartSpaceScanWorker(",
		"menuExtractionWorker := services.NewMenuExtractionWorker(",
	} {
		if strings.Contains(body, discarded) {
			t.Errorf("main.go discards or shadows the worker handle: %s", discarded)
		}
	}
}

// Every long-lived SSE loop must end when shutdown starts, or http.Server.
// Shutdown waits for it until the deadline.
func TestShutdownClosesSSEStreams(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("read main.go: %v", err)
	}
	if !strings.Contains(string(src), "srv.RegisterOnShutdown(events.CloseStreams)") {
		t.Error("main.go does not end SSE streams on shutdown")
	}
	for file, call := range map[string]string{
		"../../internal/events/sse_handler.go":              "StreamsClosing()",
		"../../internal/server/guest_table_events.go":       "events.StreamsClosing()",
		"../../internal/server/ai_waiter_stream_handler.go": "events.StreamsClosing()",
		"../../internal/handlers/splitting.go":              "events.StreamsClosing()",
	} {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		if !strings.Contains(string(body), call) {
			t.Errorf("%s holds a stream open during shutdown", file)
		}
	}
}
