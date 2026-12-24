package plugins

import "testing"

func TestCheckoutIdempotencyKeySeparatesDifferentPayments(t *testing.T) {
	base := func() map[string]interface{} {
		return map[string]interface{}{
			CheckoutAttemptMetadataKey: 0, "split_share_id": uint(1),
			"bill_amount_cents": int64(1000), "tip_amount_cents": int64(0),
		}
	}
	request := map[string]interface{}{"amount": 1000}
	key := CheckoutIdempotencyKey("stripe", 1, 2, base(), request)
	if again := CheckoutIdempotencyKey("stripe", 1, 2, base(), request); again != key {
		t.Fatalf("a retried request must replay the same checkout: %q != %q", again, key)
	}
	for field, value := range map[string]interface{}{
		CheckoutAttemptMetadataKey: 1, "split_share_id": uint(2),
		"bill_amount_cents": int64(900), "tip_amount_cents": int64(100),
	} {
		changed := base()
		changed[field] = value
		if CheckoutIdempotencyKey("stripe", 1, 2, changed, request) == key {
			t.Errorf("changing %s must change the key", field)
		}
	}
	if CheckoutIdempotencyKey("stripe", 1, 2, base(), map[string]interface{}{"amount": 1100}) == key {
		t.Error("changing the provider request must change the key")
	}
}
