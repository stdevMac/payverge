package database

import (
	"fmt"
	"testing"
)

// One bill with six payments in a venue with 5,000 audit rows.
func BenchmarkListCompVoidAuditForBillSQLite(b *testing.B) {
	benchDB, business := setupCashRegisterBenchmarkDB(b, false)
	if err := benchDB.AutoMigrate(&Payment{}, &CompVoidAudit{}); err != nil {
		b.Fatal(err)
	}
	// The production schema has these indexes; the models do not declare them.
	for _, ddl := range []string{
		"CREATE INDEX idx_comp_void_audit_target ON comp_void_audit (target_type, target_id)",
		"CREATE INDEX idx_payments_bill_id ON payments (bill_id)",
		"CREATE INDEX idx_alt_payments_bill_id ON alternative_payments (bill_id)",
	} {
		if err := benchDB.Exec(ddl).Error; err != nil {
			b.Fatal(err)
		}
	}
	bills := seedBenchmarkBills(b, benchDB, business, 500)
	var payments []Payment
	var alternatives []AlternativePayment
	var audits []CompVoidAudit
	for i, bill := range bills {
		for j := 0; j < 3; j++ {
			payments = append(payments, Payment{BillID: bill.ID, PayerAddr: "guest", Amount: 100, TxHash: fmt.Sprintf("bench-%d-%d", i, j)})
			alternatives = append(alternatives, AlternativePayment{
				BillID: bill.ID, ParticipantAddr: "guest", Amount: 100, PaymentMethod: PaymentMethodCash,
				IdempotencyKey: fmt.Sprintf("bench-%d-%d", i, j),
			})
		}
	}
	for i := 0; i < 5000; i++ {
		targetType := []string{"bill", "payment", "alternative_payment"}[i%3]
		audits = append(audits, CompVoidAudit{
			BusinessID: business.ID, TargetType: targetType, TargetID: fmt.Sprint(i/3%1500 + 1), Action: "refund", Reason: "bench",
		})
	}
	for _, rows := range []any{&payments, &alternatives, &audits} {
		if err := benchDB.CreateInBatches(rows, 200).Error; err != nil {
			b.Fatal(err)
		}
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := ListCompVoidAuditForBill(bills[i%len(bills)].ID, 50); err != nil {
			b.Fatal(err)
		}
	}
}
