package emails

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func realTemplatesRoot(t *testing.T) string {
	t.Helper()
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve caller for templates root")
	}
	return filepath.Join(filepath.Dir(currentFile), "..", "..", "email", "templates")
}

func TestPaymentReceiptEscapesItemNames(t *testing.T) {
	tm, err := NewTemplateManager(realTemplatesRoot(t))
	if err != nil {
		t.Fatalf("new template manager: %v", err)
	}

	data := map[string]interface{}{
		"business_name":  "Cafe Test",
		"payment_date":   "January 2, 2026 at 3:04 PM",
		"payment_method": "Card",
		"transaction_id": "tx_123",
		"items": []map[string]interface{}{
			{"name": "Fish & <Chips>", "quantity": 2, "line_total": "$24.00"},
		},
		"total_amount": "$24.00",
	}

	// All three locale templates were edited in lockstep; every one must escape
	// item names natively. "en" normalizes to the eng family.
	for _, lang := range []string{"en", "es", "es_ar"} {
		t.Run(lang, func(t *testing.T) {
			body, err := tm.Render(lang, "payment_receipt", data)
			if err != nil {
				t.Fatalf("render: %v", err)
			}

			if !strings.Contains(body, "Fish &amp; &lt;Chips&gt;") {
				t.Fatalf("expected escaped item name in body, got:\n%s", body)
			}
			if strings.Contains(body, "Fish & <Chips>") {
				t.Fatalf("raw unescaped item name leaked into body")
			}
			if !strings.Contains(body, "$24.00") {
				t.Fatalf("expected line total in body")
			}
		})
	}
}

func TestPaymentReceiptEmptyItemsRenders(t *testing.T) {
	tm, err := NewTemplateManager(realTemplatesRoot(t))
	if err != nil {
		t.Fatalf("new template manager: %v", err)
	}
	data := map[string]interface{}{
		"business_name":  "Cafe Test",
		"payment_date":   "January 2, 2026",
		"payment_method": "Cash",
		"transaction_id": "tx_0",
		"items":          []map[string]interface{}{},
		"total_amount":   "$0.00",
	}
	if _, err := tm.Render("en", "payment_receipt", data); err != nil {
		t.Fatalf("render with empty items: %v", err)
	}
}

func TestPaymentReceiptListsEveryCharge(t *testing.T) {
	names := map[string][]string{
		"en":    {"Tax", "Service fee", "Delivery fee", "Driver tip", "Loyalty discount", "Other charges", "Tip"},
		"es":    {"Impuestos", "Cargo por servicio", "Costo de envío", "Propina del repartidor", "Descuento de fidelidad", "Otros cargos", "Propina"},
		"es_ar": {"Impuestos", "Cargo por servicio", "Costo de envío", "Propina del repartidor", "Descuento de fidelidad", "Otros cargos", "Propina"},
	}
	for lang, want := range names {
		provider := &captureProvider{}
		server, err := NewEmailServer(provider, "a@example.org", "b@example.org", realTemplatesRoot(t))
		if err != nil {
			t.Fatal(err)
		}
		rows := []map[string]interface{}{{"name": "Soup", "quantity": 1, "line_total": "USD 5.00"}}
		for i, charge := range []string{"tax", "service_fee", "delivery_fee", "driver_tip", "loyalty_discount", "other", "tip"} {
			rows = append(rows, map[string]interface{}{"charge": charge, "amount": "USD 9" + string(rune('0'+i)) + ".00"})
		}
		if err := server.SendPaymentReceiptEmail([]string{"g@example.com"}, "Cafe", "today", "Card", "tx", rows, "USD 10.00", lang); err != nil {
			t.Fatal(err)
		}
		body := provider.sent[0].HTMLBody
		for i, name := range want {
			if !strings.Contains(body, ">"+name+"</td>") || !strings.Contains(body, "USD 9"+string(rune('0'+i))+".00") {
				t.Errorf("%s receipt misses the row %q", lang, name)
			}
		}
		if strings.Count(body, "Soup") != 1 {
			t.Errorf("%s receipt must list the item once", lang)
		}
	}
}

// The guest of a delivery knows the restaurant, not the platform, and has no
// account to manage preferences in.
func TestDeliveryUpdateComesFromTheVenue(t *testing.T) {
	t.Setenv("PRODUCT_NAME", "TableHost")
	for _, lang := range []string{"en", "es", "es-AR"} {
		provider := &captureProvider{}
		server, err := NewEmailServer(provider, "a@example.org", "b@example.org", realTemplatesRoot(t))
		if err != nil {
			t.Fatal(err)
		}
		if err := server.SendTransactionalEmail([]string{"g@example.com"}, "delivery_update", map[string]interface{}{
			"title": "Order received", "description": "We got it", "business_name": "Trattoria Roma",
			"order_number": "D-77", "tracking_url": "https://example.org/delivery/D-77/track",
		}, lang); err != nil {
			t.Fatal(err)
		}
		msg := provider.sent[0]
		for _, want := range []string{"Trattoria Roma", "D-77", "https://example.org/delivery/D-77/track", "We got it"} {
			if !strings.Contains(msg.HTMLBody, want) {
				t.Errorf("%s: body misses %q", lang, want)
			}
		}
		if !strings.Contains(msg.Subject, "Trattoria Roma") {
			t.Errorf("%s: subject %q does not name the venue", lang, msg.Subject)
		}
		for _, bad := range []string{"Payverge team", "equipo de Payverge", "/account"} {
			if strings.Contains(msg.HTMLBody, bad) {
				t.Errorf("%s: body contains %q", lang, bad)
			}
		}
	}
}

// A bill with several payments has no single method or transaction ID.
func TestPaymentReceiptLeavesOutEmptyPaymentDetails(t *testing.T) {
	tm, err := NewTemplateManager(realTemplatesRoot(t))
	if err != nil {
		t.Fatalf("new template manager: %v", err)
	}
	labels := map[string][]string{
		"en": {"Payment method", "Transaction ID"}, "es": {"Método de pago", "ID de transacción"}, "es_ar": {"Método de pago", "ID de transacción"},
	}
	for lang, words := range labels {
		data := map[string]interface{}{"business_name": "Cafe Test", "payment_method": "", "transaction_id": "", "total_amount": "$1.00"}
		for _, filled := range []bool{false, true} {
			if filled {
				data["payment_method"], data["transaction_id"] = "Card", "tx_1"
			}
			body, err := tm.Render(lang, "payment_receipt", data)
			if err != nil {
				t.Fatal(err)
			}
			for _, word := range words {
				if strings.Contains(body, word) != filled {
					t.Errorf("%s: heading %q shown=%v, want %v", lang, word, !filled, filled)
				}
			}
		}
	}
}
