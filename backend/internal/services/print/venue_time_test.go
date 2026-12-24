package print

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// 00:30 UTC on the 25th is 21:30 on the 24th in Buenos Aires.
func TestPrintedDocumentsShowVenueTime(t *testing.T) {
	f := newChangeFixture(t, "["+changeItemA+"]")
	f.printer(t)
	requireNoErr(t, f.db.Create(&database.Printer{
		BusinessID: f.business.ID, Name: "b", Role: "bill", Transport: "browser", PaperWidthMM: 80, Enabled: true,
	}).Error)
	requireNoErr(t, f.db.Model(&database.Business{}).Where("id = ?", f.business.ID).
		Update("timezone", "America/Argentina/Buenos_Aires").Error)
	at := time.Date(2026, 12, 25, 0, 30, 0, 0, time.UTC)
	event := f.cancelEvent(t)
	requireNoErr(t, f.db.Model(event).UpdateColumn("created_at", at).Error)
	requireNoErr(t, f.db.Model(f.order).UpdateColumn("created_at", at).Error)
	requireNoErr(t, f.db.Model(&database.Bill{}).Where("id = ?", f.order.BillID).
		UpdateColumns(map[string]interface{}{"created_at": at, "status": database.BillStatusPaid}).Error)

	jobs := []EnqueueParams{
		f.params(database.PrintJobKindVoid, event.ID),
		{BusinessID: f.business.ID, Kind: database.PrintJobKindKitchen, SourceType: "order", SourceID: f.order.ID, OrderID: &f.order.ID},
		{BusinessID: f.business.ID, Kind: database.PrintJobKindBill, SourceType: "bill", SourceID: f.order.BillID},
		{BusinessID: f.business.ID, Kind: database.PrintJobKindReceipt, SourceType: "bill", SourceID: f.order.BillID},
	}
	for _, p := range jobs {
		job, err := f.svc.Enqueue(context.Background(), p)
		requireNoErr(t, err)
		if html := payload(t, job); !strings.Contains(html, "2026-12-24 21:30") {
			t.Errorf("%s does not show venue time:\n%s", p.Kind, html)
		}
	}
}

func TestBuildBillInput_LoyaltyAndPartialPayment(t *testing.T) {
	db := setupTestDB(t)
	business := mustCreateBusiness(t, db)
	bill := mustCreateBill(t, db, business.ID) // 10.00 + 1.00 tax
	update := func(values map[string]interface{}) {
		t.Helper()
		requireNoErr(t, db.Model(bill).Updates(values).Error)
	}
	check := func(discount, paid, due float64) {
		t.Helper()
		in, err := buildBillInputFromBill(context.Background(), db, bill.ID, business.ID, "en")
		requireNoErr(t, err)
		if in.LoyaltyDiscount != discount || in.PaidAmount != paid || in.AmountDue != due {
			t.Errorf("got discount %v paid %v due %v, want %v %v %v",
				in.LoyaltyDiscount, in.PaidAmount, in.AmountDue, discount, paid, due)
		}
	}
	check(0, 0, 11)
	update(map[string]interface{}{"loyalty_discount_cents": 300, "total_amount": 800, "paid_amount": 500})
	check(3, 5, 3)
	// Lines voided since: the stored discount is more than what is left.
	update(map[string]interface{}{"loyalty_discount_cents": 5000, "total_amount": 0})
	check(11, 5, 0)
}

// Bill amounts are stored in the default currency and printed as they are.
func TestBuildBillInput_LabelsTheCurrencyTheAmountIsIn(t *testing.T) {
	db := setupTestDB(t)
	business := mustCreateBusiness(t, db)
	bill := mustCreateBill(t, db, business.ID)
	for _, tc := range []struct{ def, display, want string }{
		{"EUR", "USD", "EUR"},
		{"", "ARS", "ARS"},
		{"", "", "USD"},
	} {
		requireNoErr(t, db.Model(&database.Business{}).Where("id = ?", business.ID).
			Updates(map[string]interface{}{"default_currency": tc.def, "display_currency": tc.display}).Error)
		in, err := buildBillInputFromBill(context.Background(), db, bill.ID, business.ID, "en")
		requireNoErr(t, err)
		if in.Currency != tc.want {
			t.Errorf("default %q display %q printed %q, want %q", tc.def, tc.display, in.Currency, tc.want)
		}
	}
}
