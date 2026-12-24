package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func recordPaidBillVisits(t *testing.T) *[]uint {
	t.Helper()
	recorded := &[]uint{}
	SetPaidBillVisitRecorder(func(billID uint) error {
		*recorded = append(*recorded, billID)
		return errors.New("a failure must not reach the caller")
	})
	t.Cleanup(func() { SetPaidBillVisitRecorder(nil) })
	return recorded
}

// seedPartlyPaidBill stores a bill of a known customer with an $18.50 line and
// a pending order for a $5 line.
func seedPartlyPaidBill(t *testing.T, paidCents int64) (*database.Business, *database.Table, *database.Bill, *database.Order) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	setupCancelTestDB(t)
	db := database.GetDB()
	business := createOwnedBusiness(t, "0xOwnerVisit", "Visit Biz")
	table := &database.Table{BusinessID: business.ID, Name: "T1", TableCode: "visit-table", IsActive: true}
	require.NoError(t, db.Create(table).Error)
	bill := createCancelTestBill(t, business.ID, table.ID)
	require.NoError(t, db.Model(bill).Updates(map[string]any{
		"subtotal": 2350, "total_amount": 2350, "paid_amount": paidCents,
		"status": database.BillStatusPartial, "crm_customer_id": 9,
	}).Error)
	order := createCancelTestOrder(t, business.ID, bill.ID, database.OrderStatusPending)
	require.NoError(t, db.Exec(`
		INSERT INTO bill_items (id, bill_id, name, price, quantity, order_id, subtotal, created_at)
		VALUES ('item-tea', ?, 'Iced Tea', 5, 1, ?, 5, CURRENT_TIMESTAMP), ('item-bowl', ?, 'Bowl', 18.5, 1, NULL, 18.5, CURRENT_TIMESTAMP)
	`, bill.ID, order.ID, bill.ID).Error)
	return business, table, bill, order
}

func visitTestContext(body string, params gin.Params) (*gin.Context, *httptest.ResponseRecorder) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = params
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	return c, w
}

func TestOrderCancel_RecordsVisitOnlyWhenBillBecomesPaid(t *testing.T) {
	for _, tc := range []struct {
		name string
		paid int64
		want int
	}{{"rest_already_paid", 1850, 1}, {"rest_still_owed", 1000, 0}} {
		t.Run("operator_"+tc.name, func(t *testing.T) {
			business, _, bill, order := seedPartlyPaidBill(t, tc.paid)
			recorded := recordPaidBillVisits(t)
			c, w := visitTestContext(`{"reason":"sold out"}`, gin.Params{
				{Key: "id", Value: fmt.Sprint(business.ID)}, {Key: "orderId", Value: fmt.Sprint(order.ID)},
			})
			c.Set("address", business.OwnerAddress)

			CancelOrder(c)

			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			require.Len(t, *recorded, tc.want)
			if tc.want == 1 {
				require.Equal(t, bill.ID, (*recorded)[0])
			}
		})
		t.Run("guest_"+tc.name, func(t *testing.T) {
			_, table, _, order := seedPartlyPaidBill(t, tc.paid)
			recorded := recordPaidBillVisits(t)
			c, w := visitTestContext(`{}`, gin.Params{
				{Key: "code", Value: table.TableCode}, {Key: "orderId", Value: fmt.Sprint(order.ID)},
			})

			GuestCancelOrder(c)

			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			require.Len(t, *recorded, tc.want)
		})
	}
}

func TestRedeemLoyaltyPoints_RecordsVisitWhenDiscountSettlesBill(t *testing.T) {
	business, table, bill, _ := seedPartlyPaidBill(t, 2250)
	db := database.GetDB()
	require.NoError(t, db.AutoMigrate(
		&database.Customer{}, &database.CustomerBusiness{}, &database.LoyaltyProgram{},
		&database.LoyaltyTier{}, &database.Counter{}, &database.Printer{},
	))
	require.NoError(t, db.Create(&database.LoyaltyProgram{
		BusinessID: business.ID, Enabled: true, PointsPerDollar: 1, RedemptionPointsPerDollar: 100,
	}).Error)
	require.NoError(t, db.Create(&database.CustomerBusiness{
		CustomerID: 9, BusinessID: business.ID, LoyaltyPoints: 500, IsActive: true,
	}).Error)
	recorded := recordPaidBillVisits(t)
	c, w := visitTestContext(`{"points":100}`, gin.Params{{Key: "code", Value: table.TableCode}})
	c.Set("customer_id", uint(9))

	RedeemLoyaltyPoints(c)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, []uint{bill.ID}, *recorded)
}
