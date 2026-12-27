package server

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/database/dbtest"
	"github.com/stdevmac/payverge/backend/internal/reporting"
)

// TestLoadPaymentHistoryItemsFilteredPaginates asserts the paginated path bounds
// the returned rows at page_size and reports the true total for the window.
func TestLoadPaymentHistoryItemsFilteredPaginates(t *testing.T) {
	business, start, end := setupPaymentHistoryPerfDB(t, nil)

	// Page 1 of 20 out of 500.
	page1, total, err := loadPaymentHistoryItemsFiltered(business.ID, start, end, PaymentHistoryFilter{Page: 1, PageSize: 20})
	require.NoError(t, err)
	assert.Equal(t, int64(500), total, "total must reflect the whole window, not the page")
	assert.Len(t, page1, 20, "page must be bounded at page_size")

	// Page 2 returns a disjoint set (newest-first ordering is stable).
	page2, _, err := loadPaymentHistoryItemsFiltered(business.ID, start, end, PaymentHistoryFilter{Page: 2, PageSize: 20})
	require.NoError(t, err)
	require.Len(t, page2, 20)
	assert.NotEqual(t, page1[0].ID, page2[0].ID, "page 2 must not repeat page 1's first row")
}

// TestLoadPaymentHistoryItemsFilteredClampsPageSize asserts page_size can't
// exceed the server cap even if a caller passes a huge value.
func TestLoadPaymentHistoryItemsFilteredClampsPageSize(t *testing.T) {
	business, start, end := setupPaymentHistoryPerfDB(t, nil)

	items, total, err := loadPaymentHistoryItemsFiltered(business.ID, start, end, PaymentHistoryFilter{Page: 1, PageSize: 100000})
	require.NoError(t, err)
	assert.Equal(t, int64(500), total)
	assert.LessOrEqual(t, len(items), paymentHistoryMaxPageSize, "page_size must be clamped to the server cap")
	assert.Len(t, items, paymentHistoryMaxPageSize)
}

// TestLoadPaymentHistoryItemsFilteredSearch asserts server-side search narrows
// the result set so the client no longer needs the full window.
func TestLoadPaymentHistoryItemsFilteredSearch(t *testing.T) {
	business, start, end := setupPaymentHistoryPerfDB(t, nil)

	// Bill numbers are PAY-HIST-BILL-000..499. "BILL-001" matches exactly one.
	items, total, err := loadPaymentHistoryItemsFiltered(business.ID, start, end, PaymentHistoryFilter{Search: "BILL-001"})
	require.NoError(t, err)
	assert.Equal(t, int64(1), total)
	require.Len(t, items, 1)
	assert.Equal(t, "PAY-HIST-BILL-001", items[0].BillNumber)
}

// TestLoadPaymentHistoryItemsFilteredMethod asserts the method filter reaches SQL
// via the canonical vocabulary (Task 7). method=crypto expands to raw aliases;
// non-canonical keys like "stripe" match zero rows (FE must send "card").
func TestLoadPaymentHistoryItemsFilteredMethod(t *testing.T) {
	business, start, end := setupPaymentHistoryPerfDB(t, nil)

	// All seeded payments use payment_method "crypto".
	crypto, _, err := loadPaymentHistoryItemsFiltered(business.ID, start, end, PaymentHistoryFilter{Method: "crypto"})
	require.NoError(t, err)
	assert.Len(t, crypto, 500)
	for _, item := range crypto {
		assert.Equal(t, "crypto", item.Method, "row Method must be canonical")
	}

	// Legacy FE key "stripe" is rejected — canonical key is "card".
	none, _, err := loadPaymentHistoryItemsFiltered(business.ID, start, end, PaymentHistoryFilter{Method: "stripe"})
	require.NoError(t, err)
	assert.Len(t, none, 0, "non-canonical method filter must match zero rows")

	// card has no rows in the crypto-only seed.
	card, _, err := loadPaymentHistoryItemsFiltered(business.ID, start, end, PaymentHistoryFilter{Method: "card"})
	require.NoError(t, err)
	assert.Len(t, card, 0)
}

// TestLoadPaymentHistoryAvailableMethodsAndCanonicalFilter is the Task 7 gate:
// available_methods is generated from rows present for the business+window, and
// filtering by the canonical key "card" matches both raw "card" and "stripe"
// settlements (plugin settlement type → card).
func TestLoadPaymentHistoryAvailableMethodsAndCanonicalFilter(t *testing.T) {
	gormDB := setupStaffHandlerTestDBForTB(t)
	database.SetTestDB(gormDB)
	require.NoError(t, gormDB.AutoMigrate(
		&database.Business{},
		&database.Table{},
		&database.Bill{},
		&database.Payment{},
		&database.AlternativePayment{},
	))
	require.NoError(t, dbtest.EnsurePaymentEventsView(gormDB))

	business := &database.Business{
		BusinessId:     "payment-method-vocab",
		Name:           "Method Vocab",
		OwnerAddress:   "0xMethodVocabOwner",
		SettlementAddr: "0x1111111111111111111111111111111111111111",
		TippingAddr:    "0x2222222222222222222222222222222222222222",
	}
	require.NoError(t, gormDB.Create(business).Error)

	start := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
	end := start.Add(4 * time.Hour)
	mid := start.Add(time.Hour)

	table := &database.Table{BusinessID: business.ID, TableCode: "MV-1", Name: "Bar", IsActive: true}
	require.NoError(t, gormDB.Create(table).Error)

	// crypto payment
	billCrypto := &database.Bill{
		BusinessID: business.ID, TableID: table.ID, BillNumber: "MV-CRYPTO",
		TotalAmount: 1000, Status: database.BillStatusPaid,
		SettlementAddr: business.SettlementAddr, TippingAddr: business.TippingAddr,
		CreatedAt: mid, UpdatedAt: mid,
	}
	require.NoError(t, gormDB.Create(billCrypto).Error)
	confirmed := mid
	require.NoError(t, gormDB.Create(&database.Payment{
		BillID: billCrypto.ID, PayerAddr: "0xcrypto", Amount: 1000, TipAmount: 0,
		TxHash: "0xmv_crypto", Status: database.PaymentStatusConfirmed,
		PaymentMethod: "crypto", ConfirmedAt: &confirmed, CreatedAt: mid, UpdatedAt: mid,
	}).Error)

	// stripe plugin settlement on payments table (raw method = "stripe")
	billStripe := &database.Bill{
		BusinessID: business.ID, TableID: table.ID, BillNumber: "MV-STRIPE",
		TotalAmount: 2000, Status: database.BillStatusPaid,
		SettlementAddr: business.SettlementAddr, TippingAddr: business.TippingAddr,
		CreatedAt: mid, UpdatedAt: mid,
	}
	require.NoError(t, gormDB.Create(billStripe).Error)
	require.NoError(t, gormDB.Create(&database.Payment{
		BillID: billStripe.ID, PayerAddr: "plugin", Amount: 2000, TipAmount: 0,
		TxHash: "plugin_mv_1", Status: database.PaymentStatusConfirmed,
		PaymentMethod: "stripe", ConfirmedAt: &confirmed, CreatedAt: mid, UpdatedAt: mid,
	}).Error)

	// cash alternative payment
	billCash := &database.Bill{
		BusinessID: business.ID, TableID: table.ID, BillNumber: "MV-CASH",
		TotalAmount: 500, Status: database.BillStatusPaid,
		SettlementAddr: business.SettlementAddr, TippingAddr: business.TippingAddr,
		CreatedAt: mid, UpdatedAt: mid,
	}
	require.NoError(t, gormDB.Create(billCash).Error)
	require.NoError(t, gormDB.Create(&database.AlternativePayment{
		BillID: billCash.ID, ParticipantAddr: "walk-in", Amount: 500,
		BillAmountCents: 500, PaymentMethod: database.PaymentMethodCash,
		Status: database.AltPaymentStatusConfirmed, ConfirmedAt: &confirmed,
		CreatedAt: mid, UpdatedAt: mid,
	}).Error)

	available, err := loadPaymentHistoryAvailableMethods(business.ID, start, end)
	require.NoError(t, err)
	// Only methods with rows: crypto, card (from stripe), cash. No wallet/cross_chain/other.
	assert.Equal(t, []string{"crypto", "card", "cash"}, available,
		"available_methods must be the canonical Methods present, ordered, no zero-row options")

	// Filtering by canonical "card" must hit the stripe row.
	cardItems, cardTotal, err := loadPaymentHistoryItemsFiltered(business.ID, start, end, PaymentHistoryFilter{Method: "card"})
	require.NoError(t, err)
	assert.Equal(t, int64(1), cardTotal)
	require.Len(t, cardItems, 1)
	assert.Equal(t, "card", cardItems[0].Method)
	assert.Equal(t, "plugin_mv_1", cardItems[0].TxHash)
	assert.Equal(t, "payments", cardItems[0].Source)

	// Filtering by "cash" hits the alt payment.
	cashItems, cashTotal, err := loadPaymentHistoryItemsFiltered(business.ID, start, end, PaymentHistoryFilter{Method: "cash"})
	require.NoError(t, err)
	assert.Equal(t, int64(1), cashTotal)
	require.Len(t, cashItems, 1)
	assert.Equal(t, "cash", cashItems[0].Method)
	// Ids of the two kinds overlap, so a list needs the source to tell rows apart.
	assert.Equal(t, "alternative_payments", cashItems[0].Source)

	// wallet has zero rows for this business → filter returns empty (and is not in available).
	walletItems, walletTotal, err := loadPaymentHistoryItemsFiltered(business.ID, start, end, PaymentHistoryFilter{Method: "wallet"})
	require.NoError(t, err)
	assert.Equal(t, int64(0), walletTotal)
	assert.Len(t, walletItems, 0)
	assert.NotContains(t, available, "wallet")
}

// TestLoadPaymentHistoryItemsFilteredSearchEscapesWildcards asserts the LIKE
// wildcards are escaped so a "%" in the search string matches literally rather
// than acting as a SQL wildcard.
func TestLoadPaymentHistoryItemsFilteredSearchEscapesWildcards(t *testing.T) {
	business, start, end := setupPaymentHistoryPerfDB(t, nil)

	items, total, err := loadPaymentHistoryItemsFiltered(business.ID, start, end, PaymentHistoryFilter{Search: "%"})
	require.NoError(t, err)
	// No bill number literally contains "%", so an escaped LIKE returns nothing.
	assert.Equal(t, int64(0), total)
	assert.Len(t, items, 0)
}

// TestLoadPaymentHistoryItemsFilteredAccessShape asserts the paginated path keeps
// the projected-join shape (no SELECT *, no per-row bill/table query).
func TestLoadPaymentHistoryItemsFilteredAccessShape(t *testing.T) {
	recorder := &publicGuestSQLRecorder{Interface: logger.Default.LogMode(logger.Silent)}
	business, start, end := setupPaymentHistoryPerfDB(t, recorder)

	_, _, err := loadPaymentHistoryItemsFiltered(business.ID, start, end, PaymentHistoryFilter{Page: 1, PageSize: 20})
	require.NoError(t, err)
	assert.Zero(t, recorder.selectStarCount("bills"), "paginated payment history must not hydrate full bill rows")
	assert.Zero(t, recorder.selectStarCount("tables"), "paginated payment history must not hydrate full table rows")
}

// TestLoadPaymentHistoryUnionsBothPaymentTables is the Task 6 access-shape guard:
// Payment History must surface crypto rows from `payments` AND card/cash rows
// from `alternative_payments` so the ledger matches analytics revenue.
// Seeds 5 crypto + 3 card in one window; expects 8 rows, amount sum ==
// recognized revenue, and no SELECT * / unused Preload on the path.
func TestLoadPaymentHistoryUnionsBothPaymentTables(t *testing.T) {
	recorder := &publicGuestSQLRecorder{Interface: logger.Default.LogMode(logger.Silent)}
	gormDB := setupStaffHandlerTestDBForTB(t)
	gormDB = gormDB.Session(&gorm.Session{Logger: recorder})
	database.SetTestDB(gormDB)
	require.NoError(t, gormDB.AutoMigrate(
		&database.Business{},
		&database.Staff{},
		&database.Table{},
		&database.Bill{},
		&database.Payment{},
		&database.PaymentAdjustment{},
		&database.AlternativePayment{},
	))
	require.NoError(t, dbtest.EnsurePaymentEventsView(gormDB))

	business := &database.Business{
		BusinessId:     "payment-events-union",
		Name:           "Payment Events Union",
		OwnerAddress:   "0xPaymentEventsOwner",
		SettlementAddr: "0x1111111111111111111111111111111111111111",
		TippingAddr:    "0x2222222222222222222222222222222222222222",
	}
	require.NoError(t, gormDB.Create(business).Error)

	start := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
	end := start.Add(4 * time.Hour)
	mid := start.Add(time.Hour)

	table := &database.Table{
		BusinessID: business.ID,
		TableCode:  "PE-1",
		Name:       "Patio Events",
		IsActive:   true,
	}
	require.NoError(t, gormDB.Create(table).Error)

	// 5 crypto payments (payments table).
	var cryptoCents int64
	for i := 0; i < 5; i++ {
		amount := 1000 + int64(i*100)
		bill := &database.Bill{
			BusinessID:     business.ID,
			TableID:        table.ID,
			BillNumber:     fmt.Sprintf("CRYPTO-%d", i),
			TotalAmount:    amount,
			TipAmount:      100,
			Status:         database.BillStatusPaid,
			SettlementAddr: "0x1111111111111111111111111111111111111111",
			TippingAddr:    "0x2222222222222222222222222222222222222222",
			CreatedAt:      mid,
			UpdatedAt:      mid,
		}
		require.NoError(t, gormDB.Create(bill).Error)
		cryptoCents += amount
		confirmed := mid
		require.NoError(t, gormDB.Create(&database.Payment{
			BillID:        bill.ID,
			PayerAddr:     fmt.Sprintf("0xcrypto%d", i),
			Amount:        amount,
			TipAmount:     100,
			TxHash:        fmt.Sprintf("0xcrypto_tx_%d", i),
			Status:        database.PaymentStatusConfirmed,
			PaymentMethod: "crypto",
			ConfirmedAt:   &confirmed,
			CreatedAt:     mid,
			UpdatedAt:     mid,
		}).Error)
	}

	// 3 card alternative_payments (the gap Payment History currently hides).
	var cardCents int64
	for i := 0; i < 3; i++ {
		amount := 2000 + int64(i*50)
		bill := &database.Bill{
			BusinessID:     business.ID,
			TableID:        table.ID,
			BillNumber:     fmt.Sprintf("CARD-%d", i),
			TotalAmount:    amount,
			TipAmount:      200,
			Status:         database.BillStatusPaid,
			SettlementAddr: "0x1111111111111111111111111111111111111111",
			TippingAddr:    "0x2222222222222222222222222222222222222222",
			CreatedAt:      mid,
			UpdatedAt:      mid,
		}
		require.NoError(t, gormDB.Create(bill).Error)
		cardCents += amount
		confirmed := mid
		require.NoError(t, gormDB.Create(&database.AlternativePayment{
			BillID:          bill.ID,
			ParticipantAddr: fmt.Sprintf("card-guest-%d", i),
			ParticipantName: "Card Guest",
			Amount:          amount,
			BillAmountCents: amount,
			TipAmountCents:  200,
			PaymentMethod:   database.PaymentMethodCard,
			Status:          database.AltPaymentStatusConfirmed,
			IdempotencyKey:  fmt.Sprintf("auth_code_CARD%d", i),
			ConfirmedAt:     &confirmed,
			CreatedAt:       mid,
			UpdatedAt:       mid,
		}).Error)
	}

	items, total, err := loadPaymentHistoryItemsFiltered(business.ID, start, end, PaymentHistoryFilter{})
	require.NoError(t, err)
	require.Equal(t, int64(8), total, "payment history must union payments + alternative_payments")
	require.Len(t, items, 8, "expected 5 crypto + 3 card rows")

	var historyCents int64
	for _, item := range items {
		historyCents += int64(item.Amount*100 + 0.5)
	}
	expectedCents := cryptoCents + cardCents
	assert.Equal(t, expectedCents, historyCents, "history amount sum must match seeded totals")

	// Analytics revenue for the same window must agree (both tables recognized).
	summary, err := database.GetRecognizedPaymentSummary(business.ID, start, end)
	require.NoError(t, err)
	assert.Equal(t, expectedCents, summary.TotalRevenueCents,
		"payment history sum must equal analytics recognized revenue for the window")

	// Access shape: projected selects only — no SELECT * on bills/tables, no Preload fan-out.
	assert.Zero(t, recorder.selectStarCount("bills"), "must not SELECT * from bills")
	assert.Zero(t, recorder.selectStarCount("tables"), "must not SELECT * from tables")
	assert.Zero(t, recorder.selectStarCount("payments"), "must not SELECT * from payments")
	assert.Zero(t, recorder.selectStarCount("alternative_payments"), "must not SELECT * from alternative_payments")
	for _, stmt := range recorder.statements {
		lower := strings.ToLower(stmt)
		assert.NotContains(t, lower, "preload", "payment history path must not use Preload")
	}

	// Card auth codes on alternative_payments must be searchable via external_ref.
	found, foundTotal, err := loadPaymentHistoryItemsFiltered(business.ID, start, end, PaymentHistoryFilter{Search: "auth_code_CARD1"})
	require.NoError(t, err)
	assert.Equal(t, int64(1), foundTotal)
	require.Len(t, found, 1)
	assert.Equal(t, "auth_code_CARD1", found[0].TxHash)
}

// TestResolvePaymentHistoryRangeClampsTo366Days asserts an explicit range wider
// than a year is capped (mirrors the analytics timeseries clamp).
func TestResolvePaymentHistoryRangeClampsTo366Days(t *testing.T) {
	now := time.Date(2026, 7, 21, 12, 0, 0, 0, time.UTC)
	start, end, err := resolvePaymentHistoryRange("", "2020-01-01", "2026-07-21", now, time.UTC, 0)
	require.NoError(t, err)

	span := end.Sub(start)
	assert.LessOrEqual(t, span, time.Duration(paymentHistoryMaxRangeDays+1)*24*time.Hour,
		"a multi-year explicit range must be clamped to ~366 days")
}

// L6-2: period=yesterday must resolve to the previous local calendar day
// (start inclusive, end exclusive at today's midnight) — not error or
// silently fall through to today/month.
func TestResolvePaymentHistoryRangeYesterday(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 8, 6, 15, 30, 0, 0, loc)
	start, end, err := resolvePaymentHistoryRange("yesterday", "", "", now, loc, 0)
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 8, 5, 0, 0, 0, 0, loc), start)
	assert.Equal(t, time.Date(2026, 8, 6, 0, 0, 0, 0, loc), end)
	assert.True(t, end.After(start))
	// A row at yesterday 12:00 is inside; a row at today 00:00 is not.
	midYesterday := time.Date(2026, 8, 5, 12, 0, 0, 0, loc)
	assert.False(t, midYesterday.Before(start))
	assert.True(t, midYesterday.Before(end))
	assert.False(t, end.Before(end)) // end exclusive boundary is end itself
}

// TestResolvePaymentHistoryRangeInterpretsDatesInBusinessTimezone asserts the
// window boundary is the business-local midnight, not the server clock. A row at
// business-local 00:30 must fall inside a range whose end is that same day.
func TestResolvePaymentHistoryRangeInterpretsDatesInBusinessTimezone(t *testing.T) {
	// America/New_York is UTC-4/-5. Local midnight is 04:00/05:00 UTC.
	loc, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)

	now := time.Date(2026, 7, 21, 12, 0, 0, 0, time.UTC)
	start, end, err := resolvePaymentHistoryRange("", "2026-07-20", "2026-07-20", now, loc, 0)
	require.NoError(t, err)

	// A payment at 2026-07-20 00:30 New-York-local (= 04:30 UTC) must be in range.
	localMidnightPlus := time.Date(2026, 7, 20, 0, 30, 0, 0, loc)
	assert.False(t, localMidnightPlus.Before(start), "start must be at business-local midnight")
	assert.True(t, localMidnightPlus.Before(end), "a same-day business-local row must fall inside the window")

	// Verify the start really is anchored at NY-local midnight (04:00 or 05:00 UTC).
	assert.Equal(t, 0, start.In(loc).Hour(), "range start must be business-local midnight")
}

// Payments and Revenue share one period tab, so each preset must cover the
// same dates in both. 2026-08-05 is a Wednesday; 01:00 UTC is still the 4th in
// New York.
func TestResolvePaymentHistoryRangeMatchesAnalyticsPresets(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	now := time.Date(2026, 8, 5, 1, 0, 0, 0, time.UTC)

	wantStart := map[string]time.Time{
		"week":    time.Date(2026, 8, 3, 0, 0, 0, 0, loc),
		"month":   time.Date(2026, 8, 1, 0, 0, 0, 0, loc),
		"quarter": time.Date(2026, 7, 1, 0, 0, 0, 0, loc),
		"year":    time.Date(2026, 1, 1, 0, 0, 0, 0, loc),
	}
	for period, want := range wantStart {
		start, end, err := resolvePaymentHistoryRange(period, "", "", now, loc, 0)
		require.NoError(t, err, period)
		assert.True(t, want.Equal(start), "%s starts at %s, want %s", period, start, want)
		assert.True(t, now.Equal(end), "%s ends at %s", period, end)

		window, err := reporting.ResolveWindowAt(period, nil, nil, loc, now)
		require.NoError(t, err, period)
		assert.True(t, window.Start.Equal(start), period)
		assert.True(t, window.End.Equal(end), period)
	}
}

var _ = database.ResolveBusinessLocation

// Payments uses the venue's service day, like Revenue: at 01:30 "today" is still
// the evening before, and a picked date runs from cutoff to cutoff.
func TestResolvePaymentHistoryRangeFollowsServiceDay(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	require.NoError(t, err)
	now := time.Date(2026, 8, 5, 1, 30, 0, 0, loc)
	at := func(day int) time.Time { return time.Date(2026, 8, day, 4, 0, 0, 0, loc) }

	for _, tc := range []struct {
		period, from, to   string
		wantStart, wantEnd time.Time
	}{
		{period: "today", wantStart: at(4), wantEnd: now},
		{period: "", wantStart: at(4), wantEnd: now},
		{period: "yesterday", wantStart: at(3), wantEnd: at(4)},
		{period: "week", wantStart: at(3), wantEnd: now},
		{from: "2026-08-02", to: "2026-08-03", wantStart: at(2), wantEnd: at(4)},
		{to: "2026-08-03", wantStart: at(3), wantEnd: at(4)},
		{from: "2026-08-03", wantStart: at(3), wantEnd: now},
	} {
		start, end, err := resolvePaymentHistoryRange(tc.period, tc.from, tc.to, now, loc, 240)
		require.NoError(t, err)
		assert.True(t, tc.wantStart.Equal(start), "%+v starts at %s", tc, start)
		assert.True(t, tc.wantEnd.Equal(end), "%+v ends at %s", tc, end)
	}
}

// A payment refunded in part at the provider is still confirmed. "Refunded"
// finds it all the same, and says how much went back.
func TestPaymentHistoryRefundedFindsPartialProviderRefunds(t *testing.T) {
	business, start, end := setupPaymentHistoryPerfDB(t, nil)
	set := func(hash string, updates map[string]any) {
		require.NoError(t, database.GetDB().Model(&database.Payment{}).Where("tx_hash = ?", hash).Updates(updates).Error)
	}
	set("pay_hist_007", map[string]any{"amount": 3000, "provider_refunded_cents": 2000})
	set("pay_hist_008", map[string]any{"status": database.PaymentStatusRefunded, "amount": 5000, "tip_amount": 700})
	// 10.00 at the provider, then the rest by staff.
	set("pay_hist_009", map[string]any{"status": database.PaymentStatusRefunded, "amount": 4000, "tip_amount": 0, "provider_refunded_cents": 1000})
	set("pay_hist_010", map[string]any{"amount": 3500, "provider_disputed_cents": 1500})
	set("pay_hist_011", map[string]any{"status": database.PaymentStatusReversed, "amount": 0, "provider_disputed_cents": 5500})

	items, total, err := loadPaymentHistoryItemsFiltered(business.ID, start, end, PaymentHistoryFilter{Status: "refunded", Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.EqualValues(t, 4, total)
	byHash := map[string]PaymentHistoryItem{}
	for _, item := range items {
		byHash[item.TxHash] = item
	}
	require.InDelta(t, 30, byHash["pay_hist_007"].Amount, 0.001)
	require.InDelta(t, 20, byHash["pay_hist_007"].RefundedAmount, 0.001)
	require.InDelta(t, 57, byHash["pay_hist_008"].RefundedAmount, 0.001)
	require.InDelta(t, 50, byHash["pay_hist_009"].RefundedAmount, 0.001)
	require.InDelta(t, 15, byHash["pay_hist_010"].RefundedAmount, 0.001)
}

// The refunded column of the export adds up to everything that went back.
func TestPaymentHistoryExportSumsEveryRefund(t *testing.T) {
	business, start, end := setupPaymentHistoryPerfDB(t, nil)
	db := database.GetDB()
	require.NoError(t, db.Where("1 = 1").Delete(&database.AlternativePayment{}).Error)
	require.NoError(t, db.Where("tx_hash NOT IN ?", []string{"pay_hist_003", "pay_hist_004", "pay_hist_005", "pay_hist_006", "pay_hist_007", "pay_hist_008"}).Delete(&database.Payment{}).Error)
	require.NoError(t, db.Model(&database.Payment{}).Where("1 = 1").Updates(map[string]any{"amount": 5000, "tip_amount": 0}).Error)
	set := func(hash string, updates map[string]any) {
		require.NoError(t, db.Model(&database.Payment{}).Where("tx_hash = ?", hash).Updates(updates).Error)
	}
	// A dispute lowers the amount. One in part leaves the payment confirmed.
	set("pay_hist_003", map[string]any{"status": database.PaymentStatusReversed, "amount": 0, "provider_disputed_cents": 5000})
	set("pay_hist_004", map[string]any{"amount": 3500, "provider_disputed_cents": 1500})
	set("pay_hist_006", map[string]any{"status": database.PaymentStatusReversed})
	set("pay_hist_007", map[string]any{"status": database.PaymentStatusRefunded})
	set("pay_hist_008", map[string]any{"amount": 3000, "provider_refunded_cents": 2000})
	var kept database.Payment
	require.NoError(t, db.Where("tx_hash = ?", "pay_hist_005").First(&kept).Error)
	for _, status := range []database.AlternativePaymentStatus{database.AltPaymentStatusRefunded, database.AltPaymentStatusConfirmed} {
		require.NoError(t, db.Create(&database.AlternativePayment{BillID: kept.BillID, Amount: 1000, TipAmountCents: 100,
			PaymentMethod: database.PaymentMethodCash, Status: status, CreatedAt: kept.CreatedAt}).Error)
	}

	items, _, err := loadPaymentHistoryItemsFiltered(business.ID, start, end, PaymentHistoryFilter{})
	require.NoError(t, err)
	require.Len(t, items, 8)
	data, err := exportPaymentHistoryCSV(items, "en", time.UTC)
	require.NoError(t, err)
	rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\ufeff")))).ReadAll()
	require.NoError(t, err)
	column, sum := slices.Index(rows[0], "Refunded Amount"), 0.0
	require.Positive(t, column)
	for _, row := range rows[1:] {
		value, err := strconv.ParseFloat(row[column], 64)
		require.NoError(t, err)
		sum += value
	}
	require.InDelta(t, 50+15+50+50+20+11, sum, 0.001)
}

// A provider checkout is kept as an attempt and, once paid, as a payment. The
// list, its count, its methods and the export show each one once. An attempt
// that is open or was never paid has no payment and stays.
func TestPaymentHistoryShowsEachProviderPaymentOnce(t *testing.T) {
	business, start, end := setupPaymentHistoryPerfDB(t, nil)
	db := database.GetDB()
	var bill database.Payment
	require.NoError(t, db.Order("id").First(&bill).Error)
	require.NoError(t, db.Where("1 = 1").Delete(&database.AlternativePayment{}).Error)
	require.NoError(t, db.Where("1 = 1").Delete(&database.Payment{}).Error)
	at := start.Add(time.Hour)
	attempt := func(provider, id string, status database.AlternativePaymentStatus) {
		require.NoError(t, db.Create(&database.AlternativePayment{BillID: bill.BillID, ParticipantAddr: id, ParticipantName: provider,
			Amount: 2961, BillAmountCents: 2661, TipAmountCents: 300, PaymentMethod: database.AlternativePaymentMethod(provider),
			Status: status, IdempotencyKey: "plugin:" + provider + ":" + id, CreatedAt: at}).Error)
	}
	paid := func(method, hash string, status database.PaymentStatus) {
		require.NoError(t, db.Create(&database.Payment{BillID: bill.BillID, PayerAddr: "plugin", Amount: 2661, TipAmount: 300,
			TxHash: hash, Status: status, PaymentMethod: method, CreatedAt: at}).Error)
	}
	for _, provider := range []string{"stripe", "paypal", "mercadopago"} {
		attempt(provider, provider+"_paid", database.AltPaymentStatusConfirmed)
		paid(provider, "plugin_"+provider+"_paid", database.PaymentStatusConfirmed)
		attempt(provider, provider+"_refunded", database.AltPaymentStatusConfirmed)
		paid(provider, "plugin_"+provider+"_refunded", database.PaymentStatusRefunded)
		// Its share could not be settled yet, or it was a double payment.
		attempt(provider, provider+"_settling", database.AltPaymentStatusPending)
		paid(provider, "plugin_"+provider+"_settling", database.PaymentStatusConfirmed)
		attempt(provider, provider+"_double", database.AltPaymentStatusFailed)
		paid(provider, "plugin_"+provider+"_double", database.PaymentStatusReversed)
		attempt(provider, provider+"_open", database.AltPaymentStatusPending)
		attempt(provider, provider+"_failed", database.AltPaymentStatusFailed)
		attempt(provider, provider+"_expired", database.AltPaymentStatusExpired)
	}
	paid("crypto", "0x"+strings.Repeat("a", 64), database.PaymentStatusConfirmed)

	sources := func(filter PaymentHistoryFilter) map[string]int {
		t.Helper()
		items, total, err := loadPaymentHistoryItemsFiltered(business.ID, start, end, filter)
		require.NoError(t, err)
		filter.Page, filter.PageSize = 1, 100
		paged, pagedTotal, err := loadPaymentHistoryItemsFiltered(business.ID, start, end, filter)
		require.NoError(t, err)
		require.Equal(t, items, paged)
		require.Equal(t, total, pagedTotal)
		got := map[string]int{}
		for _, item := range items {
			got[item.Source+" "+item.Status]++
		}
		return got
	}
	require.Equal(t, map[string]int{
		"payments confirmed": 7, "payments refunded": 3, "payments reversed": 3,
		"alternative_payments pending": 3, "alternative_payments failed": 3, "alternative_payments expired": 3,
	}, sources(PaymentHistoryFilter{}))
	require.Equal(t, map[string]int{"payments confirmed": 7}, sources(PaymentHistoryFilter{Status: "confirmed"}))
	require.Equal(t, map[string]int{"alternative_payments pending": 3}, sources(PaymentHistoryFilter{Status: "pending"}))
	require.Equal(t, map[string]int{"payments confirmed": 1}, sources(PaymentHistoryFilter{Method: "crypto"}))
	require.Equal(t, map[string]int{"payments confirmed": 1}, sources(PaymentHistoryFilter{Search: "stripe_paid"}))
}

// The methods offered as filters come from the rows of the list.
func TestPaymentHistoryMethodsLeaveOutHiddenAttempts(t *testing.T) {
	business, start, end := setupPaymentHistoryPerfDB(t, nil)
	db := database.GetDB()
	var kept database.Payment
	require.NoError(t, db.Order("id").First(&kept).Error)
	require.NoError(t, db.Where("1 = 1").Delete(&database.AlternativePayment{}).Error)
	require.NoError(t, db.Where("id <> ?", kept.ID).Delete(&database.Payment{}).Error)
	// The attempt is inside the period, the payment is from the day after.
	require.NoError(t, db.Model(&kept).Updates(map[string]any{"tx_hash": "plugin_pi_9", "payment_method": "stripe", "created_at": end.Add(time.Hour)}).Error)
	require.NoError(t, db.Create(&database.AlternativePayment{BillID: kept.BillID, ParticipantAddr: "pi_9", Amount: 1000,
		PaymentMethod: "stripe", Status: database.AltPaymentStatusConfirmed, CreatedAt: end.Add(-time.Minute)}).Error)

	methods, err := loadPaymentHistoryAvailableMethods(business.ID, start, end)
	require.NoError(t, err)
	require.Empty(t, methods)
	items, _, err := loadPaymentHistoryItemsFiltered(business.ID, start, end, PaymentHistoryFilter{})
	require.NoError(t, err)
	require.Empty(t, items)
}
