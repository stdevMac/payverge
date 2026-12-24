package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services"
)

// An offer saved with a code must keep it and never apply without it.
func TestOfferCode_RoundTripsAndNeverAutoApplies(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupMenuInvalidationDB(t)
	services.ResetPricingCache()
	t.Cleanup(services.ResetPricingCache)

	biz := createMenuInvalidationBusiness(t, "offer-code")
	seedMenuWithItem(t, biz.ID, "item-001", "cat-001", 10.0)
	bizParam := gin.Param{Key: "id", Value: fmt.Sprintf("%d", biz.ID)}
	line := []services.PromotionInputLine{{MenuItemID: "item-001", Quantity: 1}}
	discount := func(code string) float64 {
		t.Helper()
		priced, _, err := services.PriceOrderInputsByBusinessIDWithPromo(biz.ID, line, code)
		require.NoError(t, err)
		return priced.DiscountTotal
	}
	body := func(extra map[string]any) map[string]any {
		out := map[string]any{"name": "VIP", "discount_type": "percentage", "discount_value": 20}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}

	created := doJSON(t, http.MethodPost, "/offers", gin.Params{bizParam}, body(map[string]any{"code": "  VIP20 "}), CreateOffer)
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	var offer database.Offer
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &offer))
	require.NotNil(t, offer.Code)
	require.Equal(t, "VIP20", *offer.Code)
	require.Zero(t, discount(""))
	require.InDelta(t, 2.0, discount("vip20"), 0.001)

	// Staff bills and the AI waiter have no code to match.
	autoApplied, _ := getActivePromotionsForBusiness(biz)
	require.Empty(t, autoApplied)

	update := func(extra map[string]any) *string {
		t.Helper()
		w := doJSON(t, http.MethodPut, "/offers", gin.Params{
			bizParam, {Key: "offerId", Value: fmt.Sprintf("%d", offer.ID)},
		}, body(extra), UpdateOffer)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		stored, err := database.GetOfferByID(offer.ID)
		require.NoError(t, err)
		return stored.Code
	}
	require.Equal(t, "VIP20", *update(nil), "a client that omits the code must not publish the offer")
	require.Equal(t, "VIP30", *update(map[string]any{"code": "VIP30"}))
	require.Zero(t, discount("VIP20"))
	require.Nil(t, update(map[string]any{"code": " "}))
	require.InDelta(t, 2.0, discount(""), 0.001)

	tooLong := doJSON(t, http.MethodPost, "/offers", gin.Params{bizParam}, body(map[string]any{"code": strings.Repeat("A", 51)}), CreateOffer)
	require.Equal(t, http.StatusBadRequest, tooLong.Code, tooLong.Body.String())
}

// The discount line copies the offer name into bill_items.name (varchar(255)).
func TestOfferWrite_RejectsNameTooLongToOrder(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupMenuInvalidationDB(t)
	t.Cleanup(services.ResetPricingCache)
	biz := createMenuInvalidationBusiness(t, "offer-long-name")
	params := gin.Params{{Key: "id", Value: fmt.Sprintf("%d", biz.ID)}}
	body := func(length int) map[string]any {
		return map[string]any{"name": strings.Repeat("é", length), "discount_type": "percentage", "discount_value": 20}
	}

	w := doJSON(t, http.MethodPost, "/offers", params, body(services.MaxMenuItemNameLength+1), CreateOffer)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), "255 characters or fewer")

	w = doJSON(t, http.MethodPost, "/offers", params, body(services.MaxMenuItemNameLength), CreateOffer)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var offer database.Offer
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &offer))

	params = append(params, gin.Param{Key: "offerId", Value: fmt.Sprintf("%d", offer.ID)})
	w = doJSON(t, http.MethodPut, "/offers", params, body(services.MaxMenuItemNameLength+1), UpdateOffer)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
}

// A code belongs to one offer per business, whatever its case or status.
func TestOfferCode_DuplicatesAreRefused(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupMenuInvalidationDB(t)
	t.Cleanup(services.ResetPricingCache)
	biz := createMenuInvalidationBusiness(t, "offer-code-dup")
	other := createMenuInvalidationBusiness(t, "offer-code-dup-other")

	save := func(businessID, offerID uint, code string, active bool) (int, database.Offer, string) {
		t.Helper()
		params := gin.Params{{Key: "id", Value: fmt.Sprintf("%d", businessID)}}
		method, handler := http.MethodPost, CreateOffer
		if offerID != 0 {
			params = append(params, gin.Param{Key: "offerId", Value: fmt.Sprintf("%d", offerID)})
			method, handler = http.MethodPut, UpdateOffer
		}
		w := doJSON(t, method, "/offers", params, map[string]any{
			"name": "VIP", "discount_type": "percentage", "discount_value": 20, "code": code, "is_active": active,
		}, handler)
		var offer database.Offer
		var failure struct {
			Code string `json:"code"`
		}
		if w.Code >= http.StatusBadRequest {
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &failure))
		} else {
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &offer))
		}
		return w.Code, offer, failure.Code
	}

	status, first, _ := save(biz.ID, 0, "VIP20", false)
	require.Equal(t, http.StatusCreated, status)
	status, second, _ := save(biz.ID, 0, "LUNCH", true)
	require.Equal(t, http.StatusCreated, status)

	for _, code := range []string{"VIP20", " vip20 "} {
		status, _, reason := save(biz.ID, 0, code, true)
		require.Equal(t, http.StatusConflict, status, "create %q", code)
		require.Equal(t, "offer_code_taken", reason)
		status, _, reason = save(biz.ID, second.ID, code, true)
		require.Equal(t, http.StatusConflict, status, "update to %q", code)
		require.Equal(t, "offer_code_taken", reason)
	}
	stored, err := database.GetOfferByID(second.ID)
	require.NoError(t, err)
	require.Equal(t, "LUNCH", *stored.Code)

	for _, code := range []string{"VIP20", "Vip20"} {
		status, _, _ = save(biz.ID, first.ID, code, true)
		require.Equal(t, http.StatusOK, status, "an offer keeps its own code")
	}
	status, _, _ = save(other.ID, 0, "VIP20", true)
	require.Equal(t, http.StatusCreated, status, "codes are per business")
	for range 2 {
		status, _, _ = save(biz.ID, 0, "", true)
		require.Equal(t, http.StatusCreated, status, "offers without a code never clash")
	}
}

// Two saves can both pass the check; the loser hits the unique index.
func TestOfferCode_LostRaceIsAConflict(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupMenuInvalidationDB(t)
	t.Cleanup(services.ResetPricingCache)
	biz := createMenuInvalidationBusiness(t, "offer-code-race")
	db := database.GetDB()
	// Same definition as the genesis schema.
	require.NoError(t, db.Exec(
		"CREATE UNIQUE INDEX idx_offers_business_code ON offers (business_id, code) WHERE code IS NOT NULL").Error)
	// Stand in for the other request: its row lands after the check.
	raced := false
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("test:race", func(tx *gorm.DB) {
		if raced || tx.Statement.Table != "offers" {
			return
		}
		raced = true
		_ = tx.AddError(tx.Session(&gorm.Session{NewDB: true}).Exec(
			"INSERT INTO offers (business_id, name, discount_type, discount_value, code) VALUES (?, 'Other', 'fixed', 1, 'VIP20')", biz.ID).Error)
	}))

	w := doJSON(t, http.MethodPost, "/offers", gin.Params{{Key: "id", Value: fmt.Sprintf("%d", biz.ID)}}, map[string]any{
		"name": "VIP", "discount_type": "percentage", "discount_value": 20, "code": "VIP20",
	}, CreateOffer)
	require.True(t, raced)
	require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), "offer_code_taken")
}

func TestBundleWrite_NamesTheItemThatLeftTheMenu(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupMenuInvalidationDB(t)
	t.Cleanup(services.ResetPricingCache)
	biz := createMenuInvalidationBusiness(t, "bundle-missing-item")
	seedMenuWithItem(t, biz.ID, "item-001", "cat-001", 10.0)
	bundle := database.Bundle{BusinessID: biz.ID, Name: "Lunch", Price: 5, Currency: "USD", Items: "[]", IsActive: true}
	require.NoError(t, database.GetDB().Create(&bundle).Error)

	params := gin.Params{
		{Key: "id", Value: fmt.Sprintf("%d", biz.ID)}, {Key: "bundleId", Value: fmt.Sprintf("%d", bundle.ID)},
	}
	body := map[string]any{"name": "Lunch", "price": 5, "items": []map[string]any{
		{"menu_item_id": "gone", "name": "Old Soup", "quantity": 1},
	}}
	for _, handler := range []gin.HandlerFunc{CreateBundle, UpdateBundle} {
		w := doJSON(t, http.MethodPost, "/bundles", params, body, handler)
		require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		var got map[string]string
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		require.Equal(t, "bundle_item_invalid", got["code"])
		require.Equal(t, "Old Soup", got["item_name"])
	}
}
