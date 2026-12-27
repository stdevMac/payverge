package print

import (
	"context"
	"strings"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func TestBusinessPrintLanguage_ResolvesAndNormalizes(t *testing.T) {
	db := setupTestDB(t)
	business := mustCreateBusiness(t, db)

	// Empty default_language → en.
	if got := BusinessPrintLanguage(db, business.ID); got != "en" {
		t.Fatalf("empty default_language: want en, got %q", got)
	}

	// Business default es-AR → canonical es-AR.
	if err := db.Model(&database.Business{}).Where("id = ?", business.ID).
		Update("default_language", "es-AR").Error; err != nil {
		t.Fatal(err)
	}
	if got := BusinessPrintLanguage(db, business.ID); got != "es-AR" {
		t.Fatalf("es-AR default: want es-AR, got %q", got)
	}

	// A guest locale with no label bundle collapses to en.
	if err := db.Model(&database.Business{}).Where("id = ?", business.ID).
		Update("default_language", "pt").Error; err != nil {
		t.Fatal(err)
	}
	if got := BusinessPrintLanguage(db, business.ID); got != "en" {
		t.Fatalf("pt default: want en, got %q", got)
	}

	// Missing business / nil db fall back to en.
	if got := BusinessPrintLanguage(db, 999999); got != "en" {
		t.Fatalf("missing business: want en, got %q", got)
	}
	if got := BusinessPrintLanguage(nil, business.ID); got != "en" {
		t.Fatalf("nil db: want en, got %q", got)
	}
}

// The language chosen for the venue's prints wins over the guest menu's, and
// Spanish in Argentina is Rioplatense when nobody chose one.
func TestBusinessPrintLanguage_ChosenAndCountry(t *testing.T) {
	db := setupTestDB(t)
	business := mustCreateBusiness(t, db)
	bill := mustCreateBill(t, db, business.ID)
	svc := NewService(db)
	for _, tc := range []struct {
		chosen           any
		menu, country    string
		want, wantFiscal string
	}{
		{"es-AR", "en", "US", "es-AR", "es-AR"},
		{"en", "es", "AR", "en", "en"},
		{nil, "es", "AR", "es-AR", "es"},
		{nil, "es", "Argentina", "es-AR", "es"},
		{nil, "es", "ES", "es", "es"},
		{nil, "fr", "AR", "en", "es"},
		{"", "es", "ES", "es", "es"},
	} {
		if err := db.Model(&database.Business{}).Where("id = ?", business.ID).Updates(map[string]any{
			"print_language": tc.chosen, "default_language": tc.menu, "country": tc.country,
		}).Error; err != nil {
			t.Fatal(err)
		}
		if got := BusinessPrintLanguage(db, business.ID); got != tc.want {
			t.Errorf("%+v: got %q", tc, got)
		}
		if got := svc.ChosenPrintLanguage(context.Background(), business.ID, "es"); got != tc.wantFiscal {
			t.Errorf("%+v: fiscal ticket in %q", tc, got)
		}
	}

	if err := db.Model(&database.Business{}).Where("id = ?", business.ID).
		Updates(map[string]any{"print_language": "es-AR", "default_language": "en"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(bill).Updates(map[string]any{"status": database.BillStatusPaid, "paid_amount": 1100}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&database.Printer{BusinessID: business.ID, Name: "front", Role: "bill",
		Transport: "browser", PaperWidthMM: 80, Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	job, err := svc.Enqueue(context.Background(), EnqueueParams{BusinessID: business.ID,
		Kind: database.PrintJobKindReceipt, SourceType: "bill", SourceID: bill.ID,
		Language: BusinessPrintLanguage(db, business.ID)})
	if err != nil {
		t.Fatal(err)
	}
	if job.PayloadHTML == nil || !strings.Contains(*job.PayloadHTML, "RECIBO") {
		t.Fatal("an English menu still prints an English receipt")
	}
}

func TestEnqueue_NormalizesJobLanguage(t *testing.T) {
	db := setupTestDB(t)
	business := mustCreateBusiness(t, db)
	bill := mustCreateBill(t, db, business.ID)

	svc := NewService(db)
	// Operator tier spells Rioplatense "es-ar"; the stored job language must be
	// the canonical label-bundle tag "es-AR".
	job, err := svc.Enqueue(context.Background(), EnqueueParams{
		BusinessID: business.ID,
		Kind:       database.PrintJobKindBill,
		SourceType: "bill",
		SourceID:   bill.ID,
		Language:   "es-ar",
		CreatedBy:  "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if job.Language != "es-AR" {
		t.Fatalf("want canonical es-AR, got %q", job.Language)
	}
}
