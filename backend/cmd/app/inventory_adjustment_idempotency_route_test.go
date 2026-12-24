package main

import (
	"os"
	"strings"
	"testing"
)

// Receiving and wasting stock send a relative amount, so a retry after a lost
// response must replay the first movement instead of booking it again. The
// permission check comes first so a refusal never uses up the key.
func TestInventoryAdjustmentRouteWiresIdempotencyMiddleware(t *testing.T) {
	source, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("read main.go: %v", err)
	}
	const route = `protectedRoutes.POST("/businesses/:id/inventory/adjustments",`
	_, rest, found := strings.Cut(string(source), route)
	if !found {
		t.Fatalf("inventory adjustment route is missing: %s", route)
	}
	line, _, _ := strings.Cut(rest, "\n")
	permission := strings.Index(line, `server.RoleBasedAccessMiddleware("inventory:adjust")`)
	replay := strings.Index(line, `middleware.Idempotency(database.GetDB(), "POST /businesses/:id/inventory/adjustments")`)
	handler := strings.Index(line, "server.CreateInventoryAdjustment)")
	if permission < 0 || replay < permission || handler < replay {
		t.Fatalf("stock adjustment must check permission, then replay, then write; got: %s", line)
	}
}
