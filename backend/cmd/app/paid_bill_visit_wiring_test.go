package main

import (
	"os"
	"strings"
	"testing"
)

// Without the recorder, a bill settled by a cancelled order or a loyalty
// discount waits for the CRM settlement job to get its visit and points.
func TestPaidBillVisitRecorderIsWired(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("read main.go: %v", err)
	}
	if !strings.Contains(string(src), "server.SetPaidBillVisitRecorder(") {
		t.Error("main.go does not install the paid bill visit recorder")
	}
}
