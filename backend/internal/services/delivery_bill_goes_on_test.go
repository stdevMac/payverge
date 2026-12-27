package services

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// sharedDeliveryBill is the own bill of a guest's delivery (food 1000, fee 500,
// driver tip 200) with a second order of 400 that the kitchen accepted.
type sharedDeliveryBill struct {
	svc      *DeliveryService
	business database.Business
	bill     database.Bill
	delivery database.DeliveryOrder
	other    database.Order
	kept     []database.BillItem // the lines of the second order
}

func newSharedDeliveryBill(t *testing.T, linked bool, discount int64) *sharedDeliveryBill {
	t.Helper()
	svc, businessID := newDeliveryTestService(t)
	return newSharedDeliveryBillIn(t, svc, businessID, linked, discount)
}

func newSharedDeliveryBillIn(t *testing.T, svc *DeliveryService, businessID uint, linked bool, discount int64) *sharedDeliveryBill {
	t.Helper()
	s := &sharedDeliveryBill{svc: svc}
	require.NoError(t, svc.db.First(&s.business, businessID).Error)
	s.bill = database.Bill{BusinessID: businessID, BillNumber: "B-S-1", Status: database.BillStatusOpen}
	if discount > 0 {
		guest := database.Customer{Name: "G", Email: "g@example.com"}
		require.NoError(t, svc.db.Create(&guest).Error)
		require.NoError(t, svc.db.Create(&database.CustomerBusiness{CustomerID: guest.ID, BusinessID: businessID, IsActive: true}).Error)
		s.bill.LoyaltyDiscountCents, s.bill.LoyaltyPointsRedeemed, s.bill.LoyaltyRedeemedByCustomerID = discount, int(discount), &guest.ID
	}
	require.NoError(t, svc.db.Omit("table_id").Create(&s.bill).Error)
	addOrder := func(number, by string, status database.OrderStatus, price float64, link bool) (database.Order, database.BillItem) {
		line := database.BillItem{ID: uuid.NewString(), BillID: s.bill.ID, MenuItemID: "dish", Name: "Dish", Quantity: 1, Price: price, Subtotal: price}
		// Both have the same id, also in versions that did not link them.
		items, err := json.Marshal([]database.OrderItem{{ID: line.ID, MenuItemID: "dish", MenuItemName: "Dish", Quantity: 1, Price: price, Subtotal: price}})
		require.NoError(t, err)
		order := database.Order{BillID: s.bill.ID, BusinessID: businessID, OrderNumber: number, Status: status, CreatedBy: by, Items: string(items)}
		require.NoError(t, svc.db.Create(&order).Error)
		if link {
			line.OrderID = &order.ID
		}
		require.NoError(t, svc.db.Create(&line).Error)
		return order, line
	}
	food, foodLine := addOrder("O-S-1", "guest_delivery", database.OrderStatusPending, 10, linked)
	other, otherLine := addOrder("O-S-2", "staff:1", database.OrderStatusApproved, 4, true)
	s.other, s.kept = other, []database.BillItem{otherLine}
	raw, err := json.Marshal([]database.BillItem{foodLine, otherLine})
	require.NoError(t, err)
	s.bill.Items = string(raw)
	require.NoError(t, database.ApplyBillTotals(svc.db, &s.bill, []database.BillItem{foodLine, otherLine}, &s.business))
	s.bill.TotalAmount += 700
	require.NoError(t, svc.db.Save(&s.bill).Error)
	s.delivery = database.DeliveryOrder{BusinessID: businessID, BillID: s.bill.ID, OrderID: &food.ID, DeliveryNumber: "DEL-S1",
		DeliveryType: database.DeliveryTypeInHouse, Status: database.DeliveryStatusPending, CustomerName: "g", CustomerPhone: "1",
		DeliveryFee: 500, DriverTip: 200}
	require.NoError(t, svc.db.Create(&s.delivery).Error)
	return s
}

// withoutDelivery is the bill as it would be with the second order alone.
func (s *sharedDeliveryBill) withoutDelivery(t *testing.T, discount int64) database.Bill {
	t.Helper()
	bill := database.Bill{BusinessID: s.business.ID, LoyaltyDiscountCents: discount}
	require.NoError(t, database.ApplyBillTotals(s.svc.db, &bill, s.kept, &s.business))
	return bill
}

// A bill that stays open for another order no longer charges the delivery that
// was called off, whichever way that happened.
func TestBillThatOutlivesItsDeliveryChargesOnlyTheRest(t *testing.T) {
	ways := map[string]func(s *sharedDeliveryBill) error{
		"cancel": func(s *sharedDeliveryBill) error { return s.svc.CancelDeliveryOrder(s.delivery.ID, "closed", "owner") },
		"reject": func(s *sharedDeliveryBill) error {
			return s.svc.RejectDeliveryByOrder(s.business.ID, *s.delivery.OrderID, "owner", "closed")
		},
		"failed": func(s *sharedDeliveryBill) error {
			return s.svc.UpdateDeliveryStatus(s.delivery.ID, database.DeliveryStatusFailed, nil, "driver:1")
		},
		"payment window over": func(s *sharedDeliveryBill) error {
			if err := s.svc.db.Model(&s.delivery).Updates(map[string]any{"status": database.DeliveryStatusConfirmed,
				"payment_expires_at": time.Now().UTC().Add(-time.Minute)}).Error; err != nil {
				return err
			}
			return s.svc.ExpireUnpaidDeliveries()
		},
	}
	for name, callOff := range ways {
		for _, linked := range []bool{true, false} { // guest checkout up to 1.3.1 did not link its lines
			for _, discount := range []int64{0, 100, 900} { // 900 is more than the 472 that are left
				t.Run(name, func(t *testing.T) {
					s := newSharedDeliveryBill(t, linked, discount)
					require.NoError(t, callOff(s))

					left := min(discount, s.withoutDelivery(t, 0).TotalAmount)
					want := s.withoutDelivery(t, left)
					got := loadTestBill(t, s.svc.db, s.bill.ID)
					require.Equal(t, database.BillStatusOpen, got.Status)
					require.Equal(t, []int64{want.Subtotal, want.TaxAmount, want.ServiceFeeAmount, left, want.TotalAmount},
						[]int64{got.Subtotal, got.TaxAmount, got.ServiceFeeAmount, got.LoyaltyDiscountCents, got.TotalAmount})
					var lines []database.BillItem
					require.NoError(t, s.svc.db.Where("bill_id = ?", s.bill.ID).Find(&lines).Error)
					require.Len(t, lines, 1)
					require.Equal(t, s.other.ID, *lines[0].OrderID)
					require.NotContains(t, got.Items, `"price":10`)
					if discount > 0 {
						var member database.CustomerBusiness
						require.NoError(t, s.svc.db.First(&member).Error)
						require.EqualValues(t, discount-left, member.LoyaltyPoints, "points of the discount that no longer fits")
					}
					var order database.Order
					require.NoError(t, s.svc.db.First(&order, s.other.ID).Error)
					require.Equal(t, database.OrderStatusApproved, order.Status)

					// Paying the rest is an ordinary payment: nobody has to refund it.
					require.NoError(t, s.svc.db.Model(&got).Updates(map[string]any{"status": database.BillStatusPaid, "paid_amount": got.TotalAmount}).Error)
					require.NoError(t, s.svc.HandleDeliveryBillPaid(got.ID))
					require.Empty(t, findRefundReviewAlerts(t, s.svc, s.business.ID))
				})
			}
		}
	}
}

// Money on the bill of a called-off delivery still asks for a refund when it is
// more than the other orders cost.
func TestBillThatOutlivesItsDeliveryAsksForWhatIsTooMuch(t *testing.T) {
	s := newSharedDeliveryBill(t, true, 0)
	require.NoError(t, s.svc.db.Model(&s.bill).Updates(map[string]any{"paid_amount": 1500, "status": database.BillStatusPartial}).Error)
	require.NoError(t, s.svc.CancelDeliveryOrder(s.delivery.ID, "closed", "owner"))
	got := loadTestBill(t, s.svc.db, s.bill.ID)
	due, err := database.BillRefundDueCents(s.svc.db, &got)
	require.NoError(t, err)
	require.Equal(t, 1500-s.withoutDelivery(t, 0).TotalAmount, due)
	require.Len(t, findRefundReviewAlerts(t, s.svc, s.business.ID), 1)
}

// A delivery that staff made from an order of their own leaves no fee behind on
// a partly paid bill either.
func TestPartPaidBillLosesTheFeeOfAStaffDelivery(t *testing.T) {
	s := newSharedDeliveryBill(t, true, 0)
	require.NoError(t, s.svc.db.Model(&database.Order{}).Where("id = ?", *s.delivery.OrderID).Update("created_by", "staff:1").Error)
	require.NoError(t, s.svc.db.Model(&s.bill).Updates(map[string]any{"paid_amount": 100, "status": database.BillStatusPartial}).Error)
	require.NoError(t, s.svc.CancelDeliveryOrder(s.delivery.ID, "closed", "owner"))
	got := loadTestBill(t, s.svc.db, s.bill.ID)
	require.Equal(t, s.withoutDelivery(t, 0).TotalAmount, got.TotalAmount)
	require.Equal(t, database.BillStatusPartial, got.Status)
}

// addByHand puts a dish of 100 on the bill that no kitchen order knows.
func (s *sharedDeliveryBill) addByHand(t *testing.T) database.BillItem {
	t.Helper()
	line := database.BillItem{ID: uuid.NewString(), BillID: s.bill.ID, MenuItemID: "dish", Name: "Dish", Quantity: 1, Price: 1, Subtotal: 1}
	require.NoError(t, s.svc.db.Create(&line).Error)
	bill := loadTestBill(t, s.svc.db, s.bill.ID)
	var lines []database.BillItem
	require.NoError(t, json.Unmarshal([]byte(bill.Items), &lines))
	lines = append(lines, line)
	raw, err := json.Marshal(lines)
	require.NoError(t, err)
	bill.Items = string(raw)
	require.NoError(t, database.ApplyBillTotals(s.svc.db, &bill, lines, &s.business))
	require.NoError(t, s.svc.db.Save(&bill).Error)
	s.bill = bill
	return line
}

// A dish that staff added by hand stays on the bill, whatever was paid and
// however often the bill is settled again.
func TestDishAddedByHandOutlivesTheDelivery(t *testing.T) {
	for _, linked := range []bool{true, false} {
		for _, paid := range []int64{0, 100} {
			s := newSharedDeliveryBill(t, linked, 0)
			s.kept = append(s.kept, s.addByHand(t))
			if paid > 0 {
				require.NoError(t, s.svc.db.Model(&s.bill).Updates(map[string]any{"paid_amount": paid, "status": database.BillStatusPartial}).Error)
			}
			require.NoError(t, s.svc.CancelDeliveryOrder(s.delivery.ID, "closed", "owner"))
			want := s.withoutDelivery(t, 0)
			require.Equal(t, want.TotalAmount, loadTestBill(t, s.svc.db, s.bill.ID).TotalAmount, "linked %v, paid %d", linked, paid)

			require.NoError(t, s.svc.db.Model(&s.bill).Updates(map[string]any{"paid_amount": 200, "status": database.BillStatusPartial}).Error)
			require.NoError(t, database.SettleBillAfterCancel(s.bill.ID))
			got := loadTestBill(t, s.svc.db, s.bill.ID)
			require.Equal(t, want.TotalAmount, got.TotalAmount, "settled again: linked %v, paid %d", linked, paid)
			var lines int64
			require.NoError(t, s.svc.db.Model(&database.BillItem{}).Where("bill_id = ?", s.bill.ID).Count(&lines).Error)
			require.EqualValues(t, 2, lines)
		}
	}
}

// What the guests still owe keeps an unpaid bill open: food that was served, an
// order that waits for approval, a dish that staff added by hand.
func TestUnpaidBillStaysOpenForWhatIsStillOwed(t *testing.T) {
	arrived := func(status database.DeliveryStatus) func(*testing.T, *sharedDeliveryBill) {
		return func(t *testing.T, s *sharedDeliveryBill) {
			require.NoError(t, s.svc.db.Model(&s.other).Update("status", database.OrderStatusOrderDelivered).Error)
			require.NoError(t, s.svc.db.Create(&database.DeliveryOrder{BusinessID: s.business.ID, BillID: s.bill.ID, OrderID: &s.other.ID,
				DeliveryNumber: "DEL-S3", DeliveryType: database.DeliveryTypeInHouse, Status: status, CustomerName: "h", CustomerPhone: "2"}).Error)
		}
	}
	cases := []struct {
		name string
		prep func(*testing.T, *sharedDeliveryBill)
		want database.BillStatus
	}{
		{"served", func(t *testing.T, s *sharedDeliveryBill) {
			require.NoError(t, s.svc.db.Model(&s.other).Update("status", database.OrderStatusOrderDelivered).Error)
		}, database.BillStatusOpen},
		{"waits for approval", func(t *testing.T, s *sharedDeliveryBill) {
			require.NoError(t, s.svc.db.Model(&s.other).Update("status", database.OrderStatusPending).Error)
		}, database.BillStatusOpen},
		{"another delivery that arrived", arrived(database.DeliveryStatusDelivered), database.BillStatusOpen},
		{"another delivery that failed", arrived(database.DeliveryStatusFailed), database.BillStatusAbandoned},
		{"cancelled", func(t *testing.T, s *sharedDeliveryBill) {
			require.NoError(t, database.UpdateOrderStatus(s.other.ID, database.OrderStatusOrderCancelled, "owner", ""))
		}, database.BillStatusAbandoned},
		{"added by hand", func(t *testing.T, s *sharedDeliveryBill) {
			require.NoError(t, database.UpdateOrderStatus(s.other.ID, database.OrderStatusOrderCancelled, "owner", ""))
			s.kept = []database.BillItem{s.addByHand(t)}
		}, database.BillStatusOpen},
	}
	for _, linked := range []bool{true, false} {
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				s := newSharedDeliveryBill(t, linked, 0)
				c.prep(t, s)
				require.NoError(t, s.svc.CancelDeliveryOrder(s.delivery.ID, "closed", "owner"))
				got := loadTestBill(t, s.svc.db, s.bill.ID)
				require.Equal(t, c.want, got.Status)
				if c.want == database.BillStatusOpen {
					require.Equal(t, s.withoutDelivery(t, 0).TotalAmount, got.TotalAmount)
				}
			})
		}
	}
}

// Part of the bill is paid, and what is left to pay is more than that: there is
// nothing to refund.
func TestPartPaidBillThatGoesOnAsksForNoRefund(t *testing.T) {
	for _, paid := range []int64{100, 401, 500} { // 400 is left
		for _, by := range []string{"guest_delivery", "staff:1"} {
			s := newSharedDeliveryBill(t, true, 0)
			require.NoError(t, s.svc.db.Model(&database.Order{}).Where("id = ?", *s.delivery.OrderID).Update("created_by", by).Error)
			require.NoError(t, s.svc.db.Model(&s.bill).Updates(map[string]any{"paid_amount": paid, "status": database.BillStatusPartial}).Error)
			require.NoError(t, s.svc.CancelDeliveryOrder(s.delivery.ID, "closed", "owner"))
			left := loadTestBill(t, s.svc.db, s.bill.ID).TotalAmount
			require.EqualValues(t, 400, left)
			want := 0
			if paid > left {
				want = 1
			}
			require.Len(t, findRefundReviewAlerts(t, s.svc, s.business.ID), want, "paid %d", paid)
		}
	}
}

// A table merge can move a delivery to another bill while it is being called
// off. The call-off then follows it to that bill.
func TestCallingOffADeliveryThatMovesToAnotherBill(t *testing.T) {
	for _, times := range []int{1, 2, 100} {
		svc, businessID := newDeliveryTestService(t)
		bill, order, delivery := seedDeliveryTriple(t, svc, businessID)
		moves := times
		require.NoError(t, svc.db.Callback().Query().After("gorm:query").Register("test:merge", func(tx *gorm.DB) {
			// The look-up without a lock reads the bill the delivery had before.
			if read, ok := tx.Statement.Dest.(*database.DeliveryOrder); ok && moves > 0 && len(tx.Statement.Selects) == 2 {
				moves--
				read.BillID += 100
			}
		}))
		err := svc.CancelDeliveryOrder(delivery.ID, "closed", "owner")
		require.NoError(t, svc.db.First(&delivery, delivery.ID).Error)
		require.NoError(t, svc.db.First(&order, order.ID).Error)
		if times > 2 {
			require.ErrorContains(t, err, "moved to another check")
			require.NotErrorIs(t, err, ErrDeliveryInvalidState, "trying again helps, so it is not a wrong request")
			require.Equal(t, database.DeliveryStatusPending, delivery.Status)
			require.Equal(t, database.OrderStatusPending, order.Status)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, database.DeliveryStatusCancelled, delivery.Status)
		require.Equal(t, database.OrderStatusOrderCancelled, order.Status)
		require.Equal(t, database.BillStatusAbandoned, loadTestBill(t, svc.db, bill.ID).Status)
	}
}

// Two deliveries on one bill: calling off one leaves the other and its order,
// which still waits, alone.
func TestCallingOffOneOfTwoDeliveriesOfABill(t *testing.T) {
	s := newSharedDeliveryBill(t, true, 0)
	require.NoError(t, s.svc.db.Model(&s.other).Update("status", database.OrderStatusPending).Error)
	second := database.DeliveryOrder{BusinessID: s.business.ID, BillID: s.bill.ID, OrderID: &s.other.ID, DeliveryNumber: "DEL-S2",
		DeliveryType: database.DeliveryTypeInHouse, Status: database.DeliveryStatusPending, CustomerName: "h", CustomerPhone: "2", DeliveryFee: 300}
	require.NoError(t, s.svc.db.Create(&second).Error)
	require.NoError(t, s.svc.db.Model(&s.bill).UpdateColumn("total_amount", s.bill.TotalAmount+300).Error)
	require.NoError(t, s.svc.CancelDeliveryOrder(s.delivery.ID, "closed", "owner"))
	got := loadTestBill(t, s.svc.db, s.bill.ID)
	require.Equal(t, database.BillStatusOpen, got.Status)
	require.Equal(t, s.withoutDelivery(t, 0).TotalAmount+300, got.TotalAmount)
	require.NoError(t, s.svc.db.First(&second, second.ID).Error)
	require.Equal(t, database.DeliveryStatusPending, second.Status)
	require.NoError(t, s.svc.db.First(&s.other, s.other.ID).Error)
	require.Equal(t, database.OrderStatusPending, s.other.Status)
}
