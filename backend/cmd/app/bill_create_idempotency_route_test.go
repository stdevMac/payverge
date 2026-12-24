package main

import (
	"os"
	"strings"
	"testing"
)

// A table or counter holds one open bill, so without replay a retry after a lost
// response is refused as occupied and the client never sends the kitchen order.
// The retry must get the first bill back, and the permission check has to come
// first so a refusal never uses up the key.
func TestBillCreateRouteWiresIdempotencyMiddleware(t *testing.T) {
	source, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("read main.go: %v", err)
	}
	const route = `protectedRoutes.POST("/businesses/:id/bills",`
	_, rest, found := strings.Cut(string(source), route)
	if !found {
		t.Fatalf("bill create route is missing: %s", route)
	}
	line, _, _ := strings.Cut(rest, "\n")
	permission := strings.Index(line, `server.RoleBasedAccessMiddleware("bills:create")`)
	replay := strings.Index(line, `middleware.Idempotency(database.GetDB(), "POST /businesses/:id/bills")`)
	handler := strings.Index(line, "server.CreateBill)")
	if permission < 0 || replay < permission || handler < replay {
		t.Fatalf("bill create must check permission, then replay, then create; got: %s", line)
	}
}
