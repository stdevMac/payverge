package server

import (
	"log"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// paidBillVisitRecorder records the CRM visit and loyalty points of a paid
// bill. The crm package imports this one, so main.go injects it. Unset, the
// CRM settlement job records the visit on its next run.
var paidBillVisitRecorder func(billID uint) error

// SetPaidBillVisitRecorder installs the recorder. Call it once at startup.
func SetPaidBillVisitRecorder(record func(billID uint) error) {
	paidBillVisitRecorder = record
}

// RecordVisitIfBillPaid records the visit of a bill that became paid without a
// new payment: a cancelled order or a loyalty discount lowered its total to
// what was already collected. Call it after the change commits. Failures are
// logged only, because the job retries them.
func RecordVisitIfBillPaid(billID uint) {
	db := database.GetDB()
	if paidBillVisitRecorder == nil || db == nil || billID == 0 {
		return
	}
	var paid int64
	if err := db.Model(&database.Bill{}).
		Where("id = ? AND status = ? AND crm_customer_id IS NOT NULL", billID, database.BillStatusPaid).
		Count(&paid).Error; err != nil {
		log.Printf("check paid bill %d for its CRM visit: %v", billID, err)
		return
	}
	if paid == 0 {
		return
	}
	if err := paidBillVisitRecorder(billID); err != nil {
		log.Printf("CRM settlement visit failed for bill %d: %v", billID, err)
	}
}
