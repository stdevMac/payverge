package formatters

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func pageHeight(t *testing.T, html string) int {
	t.Helper()
	m := regexp.MustCompile(`@page \{ size: \d+mm (\d+)mm`).FindStringSubmatch(html)
	if m == nil {
		t.Fatal("no page height")
	}
	h, _ := strconv.Atoi(m[1])
	return h
}

func manyItems() []BillLineItem {
	items := make([]BillLineItem, 5)
	for i := range items {
		items[i] = BillLineItem{Name: "Dish", Quantity: 1, Subtotal: 10}
	}
	return items
}

func TestBillAndReceipt_ExplainTheLoyaltyDiscount(t *testing.T) {
	plain := BillInput{Items: manyItems(), Subtotal: 50, Total: 50, Currency: "EUR", Language: "es"}
	redeemed := plain
	redeemed.LoyaltyDiscount, redeemed.Total = 10, 40
	render := map[string]func(BillInput) (string, error){
		"bill": func(in BillInput) (string, error) { return Bill(in, 80) },
		"receipt": func(in BillInput) (string, error) {
			return Receipt(ReceiptInput{BillInput: in, TotalPaid: in.Total}, 80)
		},
	}
	for name, f := range render {
		without, err := f(plain)
		if err != nil {
			t.Fatal(err)
		}
		with, err := f(redeemed)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(without, "Descuento de fidelidad") {
			t.Errorf("%s: discount row without a discount", name)
		}
		if !strings.Contains(with, `Descuento de fidelidad</span><span class="amount">-10.00<`) {
			t.Errorf("%s: discount row missing", name)
		}
		if pageHeight(t, with) <= pageHeight(t, without) {
			t.Errorf("%s: page height ignores the extra row", name)
		}
	}
}

func TestBill_PartlyPaidShowsPaidAndDue(t *testing.T) {
	in := BillInput{Items: manyItems(), Subtotal: 100, Total: 100, Currency: "EUR", Language: "en"}
	unpaid, err := Bill(in, 80)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(unpaid, "Amount due") {
		t.Fatal("an unpaid bill needs only its total")
	}
	in.PaidAmount, in.AmountDue = 60, 40
	html, err := Bill(in, 80)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`Paid</span><span class="amount">60.00<`, `Amount due EUR</span><span class="amount">40.00<`} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q", want)
		}
	}
	if pageHeight(t, html) <= pageHeight(t, unpaid) {
		t.Error("page height ignores the extra rows")
	}
	receipt, err := Receipt(ReceiptInput{BillInput: in, TotalPaid: 100}, 80)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(receipt, "Amount due") {
		t.Error("a receipt must not ask for money")
	}
}

func TestFormatMoney_FollowsTheCurrency(t *testing.T) {
	cases := []struct {
		currency string
		amount   float64
		want     string
	}{
		{"JPY", 1500, "1500"},
		{"jpy", -200, "-200"},
		{"JPY", 10.5, "10.50"}, // old rows may hold fractions
		{"EUR", 1500, "1500.00"},
		{"KWD", 1.25, "1.25"},
		{"", 3, "3.00"},
	}
	for _, c := range cases {
		if got := formatMoney(c.currency, c.amount); got != c.want {
			t.Errorf("formatMoney(%q, %v) = %q, want %q", c.currency, c.amount, got, c.want)
		}
	}
	in := BillInput{Items: []BillLineItem{{Name: "Ramen", Quantity: 1, Subtotal: 1500}}, Subtotal: 1500, Total: 1500, Currency: "JPY"}
	bill, err := Bill(in, 80)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := Receipt(ReceiptInput{BillInput: in, TotalPaid: 1500}, 80)
	if err != nil {
		t.Fatal(err)
	}
	for _, html := range []string{bill, receipt} {
		if strings.Contains(html, "1500.00") {
			t.Error("yen printed with decimals")
		}
	}
}
