package cashregister_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services/cashregister"
)

// BenchmarkCreateManualMovement records cash in one open session. Each new
// movement sums the session again, so compare runs with the same -benchtime=Nx.
func BenchmarkCreateManualMovement(b *testing.B) {
	for _, name := range []string{"no_key", "new_key", "repeated_key"} {
		b.Run(name, func(b *testing.B) {
			db := openCashRegisterServiceTestDB(b)
			svc := cashregister.NewServiceWithClock(db, fixedCashRegisterNow)
			business := createCashRegisterBusiness(b, db, "biz-bench-movement")
			session, err := svc.OpenSession(context.Background(), cashregister.OpenSessionInput{
				BusinessID: business.ID, OpeningFloatCents: 10000, Actor: database.CashRegisterActor{Label: "manager"},
			})
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				input := cashregister.ManualMovementInput{
					BusinessID: business.ID, SessionID: session.ID, MovementType: database.CashRegisterMovementTypeCashIn,
					AmountCents: 500, Reason: "change", Actor: database.CashRegisterActor{Label: "manager"},
				}
				switch name {
				case "new_key":
					input.IdempotencyKey = fmt.Sprintf("key-%d", i)
				case "repeated_key":
					input.IdempotencyKey = "key"
				}
				if _, _, err := svc.CreateManualMovement(context.Background(), input); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
