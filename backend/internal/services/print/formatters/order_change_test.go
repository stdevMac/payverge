package formatters

import (
	"fmt"
	"strings"
	"testing"
)

func orderChangeFixture(lang string) OrderChangeTicketInput {
	return OrderChangeTicketInput{
		BusinessName: "Test Bistro", TableName: "Table 4", BillNumber: "B-1", OrderNumber: "77",
		ChangedAt: "12:30", Reason: "guest <changed> mind", Language: lang,
		Cancelled: []KitchenLineItem{{
			Name: "Milanesa", Quantity: 2, Modifiers: []string{"Sin sal"}, Notes: "bien cocida", Allergens: []string{"gluten"},
		}},
		Remaining: []KitchenLineItem{{Name: "Ensalada", Quantity: 1}},
	}
}

func assertInOrder(t *testing.T, html string, parts ...string) {
	t.Helper()
	at := 0
	for _, part := range parts {
		i := strings.Index(html[at:], part)
		if i < 0 {
			t.Fatalf("missing or out of order %q in:\n%s", part, html)
		}
		at += i + len(part)
	}
}

func TestOrderChangeTickets_WidthsAndLanguages(t *testing.T) {
	type words struct{ void, modify, cancelled, remaining, reason, end string }
	spanish := words{"ANULACIÓN", "MODIFICACIÓN", "CANCELADO: NO PREPARAR", "SIGUE EN EL PEDIDO", "Motivo", "-- fin del ticket --"}
	want := map[string]words{
		"en":    {"VOID", "ORDER CHANGE", "CANCELLED: DO NOT PREPARE", "STILL ON THE ORDER", "Reason", "-- end of ticket --"},
		"es":    spanish,
		"es-AR": spanish,
	}
	for lang, w := range want {
		for _, width := range []int{80, 58} {
			t.Run(fmt.Sprintf("%s_%d", lang, width), func(t *testing.T) {
				in := orderChangeFixture(lang)
				size := fmt.Sprintf("size: %dmm auto", width)

				modify, err := ModifyTicket(in, width)
				if err != nil {
					t.Fatal(err)
				}
				assertInOrder(t, modify, `lang="`+lang+`"`, size, "<h1>"+w.modify+"</h1>", "77", "B-1", "12:30",
					w.reason+": guest &lt;changed&gt; mind",
					w.cancelled, "2x Milanesa", "+ Sin sal", "bien cocida", "gluten",
					w.remaining, "1x Ensalada", w.end)

				in.Remaining = nil
				void, err := VoidTicket(in, width)
				if err != nil {
					t.Fatal(err)
				}
				assertInOrder(t, void, `lang="`+lang+`"`, size, "<h1>"+w.void+"</h1>", w.reason, w.cancelled, "2x Milanesa", w.end)
				if strings.Contains(void, w.remaining) {
					t.Fatal("a void ticket must not show a remaining section")
				}
			})
		}
	}
}

func TestOrderChangeTickets_OmitEmptyReason(t *testing.T) {
	in := orderChangeFixture("en")
	in.Reason = ""
	html, err := VoidTicket(in, 80)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html, "Reason") {
		t.Fatal("no reason, no reason line")
	}
}

func TestOrderChangeTickets_RejectUnsupportedWidth(t *testing.T) {
	for _, render := range []func(OrderChangeTicketInput, int) (string, error){VoidTicket, ModifyTicket} {
		if _, err := render(orderChangeFixture("en"), 72); err == nil {
			t.Fatal("expected an unsupported width error")
		}
	}
}
