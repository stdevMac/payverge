package print

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services/print/formatters"
)

// placeFixture has a printer for every kind and an order whose bill can be
// moved to a counter, to a delivery or to nowhere.
func placeFixture(t *testing.T) changeFixture {
	t.Helper()
	f := newChangeFixture(t, "["+changeItemA+"]")
	f.printer(t)
	requireNoErr(t, f.db.Create(&database.Printer{
		BusinessID: f.business.ID, Name: "b", Role: "bill", Transport: "browser", PaperWidthMM: 80, Enabled: true,
	}).Error)
	requireNoErr(t, f.db.AutoMigrate(&database.Counter{}, &database.DeliveryOrder{}))
	return f
}

func (f changeFixture) updateBill(t *testing.T, values map[string]interface{}) {
	t.Helper()
	requireNoErr(t, f.db.Model(&database.Bill{}).Where("id = ?", f.order.BillID).UpdateColumns(values).Error)
}

func (f changeFixture) delivery(t *testing.T) *database.DeliveryOrder {
	t.Helper()
	d := &database.DeliveryOrder{
		BusinessID: f.business.ID, BillID: f.order.BillID, OrderID: &f.order.ID,
		DeliveryNumber: "DEL-9", DeliveryType: database.DeliveryTypeInHouse, Status: database.DeliveryStatusConfirmed,
		CustomerName: "Ana <b>", CustomerPhone: "600 100 200",
		DeliveryAddress:      database.DeliveryAddress{FormattedAddress: "Calle Mayor 5, Madrid", Apartment: "3B"},
		DeliveryInstructions: "Ring twice", LeaveAtDoor: true,
		DeliveryFee: 500, DriverTip: 300,
	}
	requireNoErr(t, f.db.Create(d).Error)
	f.updateBill(t, map[string]interface{}{"table_id": 0, "total_amount": 1900}) // 10.00 + 1.00 tax + 8.00
	return d
}

// print returns the ticket of each kind for the fixture's order.
func (f changeFixture) print(t *testing.T, lang string) map[database.PrintJobKind]string {
	t.Helper()
	event := f.cancelEvent(t)
	f.updateBill(t, map[string]interface{}{"status": database.BillStatusPaid}) // or there is no receipt
	out := map[database.PrintJobKind]string{}
	for _, p := range []EnqueueParams{
		f.params(database.PrintJobKindVoid, event.ID),
		{BusinessID: f.business.ID, Kind: database.PrintJobKindKitchen, SourceType: "order", SourceID: f.order.ID, OrderID: &f.order.ID},
		{BusinessID: f.business.ID, Kind: database.PrintJobKindBill, SourceType: "bill", SourceID: f.order.BillID},
		{BusinessID: f.business.ID, Kind: database.PrintJobKindReceipt, SourceType: "bill", SourceID: f.order.BillID},
	} {
		p.Language = lang
		job, err := f.svc.Enqueue(context.Background(), p)
		requireNoErr(t, err)
		out[p.Kind] = payload(t, job)
	}
	return out
}

func expectText(t *testing.T, kind database.PrintJobKind, html string, want, unwanted []string) {
	t.Helper()
	for _, s := range want {
		if !strings.Contains(html, s) {
			t.Errorf("%s: missing %q in\n%s", kind, s, html)
		}
	}
	for _, s := range unwanted {
		if strings.Contains(html, s) {
			t.Errorf("%s: must not print %q", kind, s)
		}
	}
}

func TestTicketsNameTheCounter(t *testing.T) {
	f := placeFixture(t)
	counter := &database.Counter{BusinessID: f.business.ID, CounterNumber: 2, Name: "C2"}
	requireNoErr(t, f.db.Create(counter).Error)
	f.updateBill(t, map[string]interface{}{"table_id": 0, "counter_id": counter.ID})
	for kind, html := range f.print(t, "en") {
		want := "Counter C2 &middot; "
		if kind == database.PrintJobKindBill || kind == database.PrintJobKindReceipt {
			want = `Counter</span><span class="value">C2<`
		}
		expectText(t, kind, html, []string{want}, []string{"Table"})
	}
}

func TestTicketsWithoutAPlacePrintNoLabel(t *testing.T) {
	f := placeFixture(t)
	// A counter of another venue must not leak its name.
	counter := &database.Counter{BusinessID: f.business.ID + 1, CounterNumber: 2, Name: "Other venue"}
	requireNoErr(t, f.db.Create(counter).Error)
	f.updateBill(t, map[string]interface{}{"table_id": 0, "counter_id": counter.ID})
	for kind, html := range f.print(t, "en") {
		expectText(t, kind, html, nil, []string{"Table", "Counter", "Other venue"})
	}
}

func TestTicketsMarkADelivery(t *testing.T) {
	f := placeFixture(t)
	f.delivery(t)
	private := []string{"600 100 200", "Calle Mayor"}
	for kind, html := range f.print(t, "en") {
		switch kind {
		case database.PrintJobKindBill, database.PrintJobKindReceipt:
			expectText(t, kind, html, append(private,
				`Delivery</span><span class="value">DEL-9<`, "Ana &lt;b&gt;", "Madrid, 3B", "Ring twice", "Leave at door",
				`Delivery fee</span><span class="amount">5.00<`, `Driver tip</span><span class="amount">3.00<`,
			), []string{"Table", "Loyalty"})
		default:
			expectText(t, kind, html, []string{"Delivery DEL-9 &middot; ", "Ana &lt;b&gt;"}, append(private, "Table", "Ring twice"))
		}
	}
}

// The delivery API links a delivery to any open bill and adds its fee to the
// total, so a table or counter bill can be one as well.
func TestTicketsMarkADelivery_OnATableOrCounterBill(t *testing.T) {
	for _, place := range []string{"Table", "Counter"} {
		t.Run(place, func(t *testing.T) {
			f := placeFixture(t)
			f.delivery(t)
			if place == "Table" {
				table := &database.Table{BusinessID: f.business.ID, TableCode: "with-delivery", Name: "P7"}
				requireNoErr(t, f.db.Create(table).Error)
				f.updateBill(t, map[string]interface{}{"table_id": table.ID})
			} else {
				counter := &database.Counter{BusinessID: f.business.ID, CounterNumber: 7, Name: "P7"}
				requireNoErr(t, f.db.Create(counter).Error)
				f.updateBill(t, map[string]interface{}{"counter_id": counter.ID})
			}
			for kind, html := range f.print(t, "en") {
				want := []string{place + " P7 · Delivery DEL-9 &middot; ", "Ana &lt;b&gt;"}
				if kind == database.PrintJobKindBill || kind == database.PrintJobKindReceipt {
					want = []string{
						place + `</span><span class="value">P7<`, `Delivery</span><span class="value">DEL-9<`, "600 100 200", "Madrid, 3B",
						`Delivery fee</span><span class="amount">5.00<`, `Driver tip</span><span class="amount">3.00<`,
					}
				}
				expectText(t, kind, html, want, nil)
			}
		})
	}
}

// A merged check can hold two deliveries. Its total has both fees and tips, and
// the paper lists them in full.
func TestBillsOfAMergedCheckListEveryDeliveryCharge(t *testing.T) {
	f := placeFixture(t)
	d := *f.delivery(t)
	d.ID, d.OrderID, d.DeliveryNumber, d.DeliveryFee, d.DriverTip = 0, nil, "DEL-10", 200, 100
	requireNoErr(t, f.db.Create(&d).Error)
	f.updateBill(t, map[string]interface{}{"total_amount": 2200})
	for kind, html := range f.print(t, "en") {
		if kind == database.PrintJobKindBill || kind == database.PrintJobKindReceipt {
			expectText(t, kind, html, []string{
				`Delivery fee</span><span class="amount">7.00<`, `Driver tip</span><span class="amount">4.00<`,
			}, nil)
		}
	}
}

// Food of a delivery that was called off stays at the counter.
func TestTicketsForgetACalledOffDeliveryAtTheCounter(t *testing.T) {
	f := placeFixture(t)
	d := f.delivery(t)
	requireNoErr(t, f.db.Model(d).UpdateColumn("status", database.DeliveryStatusCancelled).Error)
	counter := &database.Counter{BusinessID: f.business.ID, CounterNumber: 7, Name: "P7"}
	requireNoErr(t, f.db.Create(counter).Error)
	f.updateBill(t, map[string]interface{}{"counter_id": counter.ID, "total_amount": 1100})
	for kind, html := range f.print(t, "en") {
		expectText(t, kind, html, []string{"Counter", "P7"}, []string{"DEL-9", "Ana"})
	}
}

func TestTicketsMarkADelivery_Spanish(t *testing.T) {
	f := placeFixture(t)
	f.delivery(t)
	for kind, html := range f.print(t, "es") {
		want := []string{"Entrega"}
		if kind == database.PrintJobKindReceipt {
			want = append(want, "Gastos de envío", "Propina del repartidor", "Dejar en la puerta")
		}
		expectText(t, kind, html, want, []string{"Mesa", "Delivery DEL-9", ">Delivery<"})
	}
}

// The fee is printed when it is part of the total, next to the points that were
// taken off, and not when the bill was settled without it.
func TestBillInput_DeliveryChargesFollowTheTotal(t *testing.T) {
	f := placeFixture(t)
	f.delivery(t)
	for _, tc := range []struct {
		name                string
		total, discount     int64
		fee, tip, discount2 float64
	}{
		{"charged", 1900, 0, 5, 3, 0},
		{"charged with points", 1500, 400, 5, 3, 4},
		{"called off", 1100, 0, 0, 0, 0},
		{"called off with points", 700, 400, 0, 0, 4},
	} {
		f.updateBill(t, map[string]interface{}{"total_amount": tc.total, "loyalty_discount_cents": tc.discount})
		in, err := buildBillInputFromBill(context.Background(), f.db, f.order.BillID, f.business.ID, "en")
		requireNoErr(t, err)
		if in.DeliveryFee != tc.fee || in.DriverTip != tc.tip || in.LoyaltyDiscount != tc.discount2 {
			t.Errorf("%s: fee %v tip %v discount %v", tc.name, in.DeliveryFee, in.DriverTip, in.LoyaltyDiscount)
		}
		if sum := in.Subtotal + in.TaxAmount + in.DeliveryFee + in.DriverTip - in.LoyaltyDiscount; sum != in.Total {
			t.Errorf("%s: lines add up to %v, total is %v", tc.name, sum, in.Total)
		}
	}
}

// A long address needs more paper, or a thermal printer cuts it off.
func TestBill_DeliveryRowsNeedPaper(t *testing.T) {
	heightOf := func(in formatters.BillInput) int {
		html, err := formatters.Bill(in, 58)
		requireNoErr(t, err)
		height, err := strconv.Atoi(regexp.MustCompile(`@page \{ size: 58mm (\d+)mm`).FindStringSubmatch(html)[1])
		requireNoErr(t, err)
		return height
	}
	in := formatters.BillInput{Items: make([]formatters.BillLineItem, 5)}
	plain := heightOf(in)
	in.Delivery = &formatters.DeliveryInfo{Number: "DEL-9", CustomerName: "Ana", Phone: "600", Address: "Calle Mayor 5"}
	short := heightOf(in)
	in.Delivery.Address = strings.Repeat("Calle Mayor 5, ", 10)
	long := heightOf(in)
	if plain >= short || short >= long {
		t.Errorf("heights %d, %d, %d must grow", plain, short, long)
	}
}

func TestDeliveryAddressLine(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   database.DeliveryAddress
		want string
	}{
		{"no country code, and the apartment staff corrected", database.DeliveryAddress{
			Street: "Calle Mayor 5", Apartment: "4C", City: "Madrid", PostalCode: "28013", Country: "ES",
			FormattedAddress: "Calle Mayor 5, 3B, Madrid, 28013, ES",
		}, "Calle Mayor 5, 4C, 28013 Madrid"},
		{"only a formatted address", database.DeliveryAddress{
			FormattedAddress: "Calle Mayor 5, Madrid", Apartment: "3B",
		}, "Calle Mayor 5, Madrid, 3B"},
	} {
		if got := deliveryAddressLine(tc.in); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
