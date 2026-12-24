package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// BenchmarkMercadoPagoOrderPoll covers the 3-second status poll of the Point and
// QR dialogs, waiting and once the payment is on the bill.
func BenchmarkMercadoPagoOrderPoll(b *testing.B) {
	for _, status := range []string{"created", "processed"} {
		b.Run(status, func(b *testing.B) {
			gin.SetMode(gin.TestMode)
			b.StopTimer()
			business, _, _ := setupMercadoPagoPointHandlerTest(b, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprintf(w, `{"id":"ORDBENCH","status":%q}`, status)
			})
			bill := createPointTestBill(b, business.ID, 1000, 0)
			db := database.GetDB()
			db.Create(&database.AlternativePayment{BillID: bill.ID, ParticipantAddr: "ORDBENCH", ParticipantName: "mercadopago",
				Amount: 1000, PaymentMethod: "mercadopago", Status: database.AltPaymentStatusPending, IdempotencyKey: "plugin:mercadopago:ORDBENCH"})
			db.Create(&database.Payment{BillID: bill.ID, Amount: 1000, TxHash: "plugin_ORDBENCH", Status: database.PaymentStatusConfirmed})
			h := NewPluginHandlers(nil, nil)
			b.ReportAllocs()
			b.StartTimer()
			for b.Loop() {
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(business.ID)}, {Key: "order_id", Value: "ORDBENCH"}}
				c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
				h.GetMercadoPagoOrder(c)
				if w.Code != http.StatusOK {
					b.Fatal(w.Body.String())
				}
			}
		})
	}
}
