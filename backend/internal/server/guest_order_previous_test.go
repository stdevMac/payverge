package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/events"
	"github.com/stdevmac/payverge/backend/internal/middleware"
	"github.com/stdevmac/payverge/backend/internal/services"
)

func postChangedCart(body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "code", Value: "HANGUP1"}}
	c.Request = httptest.NewRequest(http.MethodPost, "/guest/table/HANGUP1/order", strings.NewReader(
		`{"items":[{"menu_item_id":"item1","menu_item_name":"Coffee","quantity":2,"price":3.5}],`+body+`}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("X-Request-Id", "changed-cart")
	CreateGuestOrder(c)
	return w
}

// The answer to the first order was lost. The guest changes the cart and orders
// again: they get the first order, not a second one.
func TestCreateGuestOrderAnswersAChangedCartWithTheEarlierOrder(t *testing.T) {
	order := setupGuestOrderHangUp(t)
	db := database.GetDB()
	require.Equal(t, http.StatusCreated, order.send(context.Background()).Code)
	// The server stopped before it told the staff.
	require.NoError(t, db.Model(&database.Order{}).Where("1 = 1").UpdateColumn("announced_at", nil).Error)
	stream, _, cancel := events.GetHub().SubscribeWithReplayTopic(order.business.ID, 0, "order.created")
	defer cancel()

	w := postChangedCart(`"replaces_request_ids":["hang-up-1"]`)
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	var body struct {
		Code      string `json:"code"`
		RequestID string `json:"request_id"`
		Bill      struct {
			PublicToken string `json:"public_token"`
		} `json:"bill"`
		Order struct {
			ID uint `json:"id"`
		} `json:"order"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Equal(t, "previous_order_placed", body.Code)
	require.Equal(t, "hang-up-1", body.RequestID)
	require.NotEmpty(t, body.Bill.PublicToken)
	require.NotZero(t, body.Order.ID)
	require.Len(t, stream, 1, "the staff hear of the first order now")
	var orders int64
	require.NoError(t, db.Model(&database.Order{}).Count(&orders).Error)
	require.EqualValues(t, 1, orders)

	require.Equal(t, http.StatusCreated, postChangedCart(`"replaces_request_ids":[]`).Code)
}

func TestCreateGuestOrderRefusesALateOrderThatWasReplaced(t *testing.T) {
	order := setupGuestOrderHangUp(t)
	require.Equal(t, http.StatusCreated, postChangedCart(`"replaces_request_ids":["hang-up-1"]`).Code)
	w := order.send(context.Background())
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), `"code":"order_replaced"`)
}

func TestCreateGuestOrderRefusesUnusableEarlierIDs(t *testing.T) {
	setupGuestOrderHangUp(t)
	w := postChangedCart(`"replaces_request_ids":["` + strings.Repeat("x", 65) + `"]`)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), `"code":"request_id_invalid"`)
}

// Server errors lose their code on the way out unless it is allowed: the phone
// would read "temporarily unavailable" and say that nothing was ordered.
func TestAnUnconfirmedGuestOrderKeepsItsCodeOnTheWire(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorSanitizer())
	r.POST("/order", func(c *gin.Context) {
		respondGuestOrderValidationError(c, &services.GuestCheckoutUnconfirmedError{Err: context.DeadlineExceeded})
	})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/order", nil))
	require.Equal(t, http.StatusServiceUnavailable, w.Code)
	require.Contains(t, w.Body.String(), `"code":"order_unconfirmed"`)
}
