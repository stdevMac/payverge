package loyalty

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// A 100.00 bill and a member who can take 20.00 off it.
func setupRedeemWhilePaying(t *testing.T) (*gorm.DB, *database.Bill) {
	t.Helper()
	db := setupLoyaltyTestDB(t)
	require.NoError(t, db.AutoMigrate(
		&database.AlternativePayment{}, &database.BillSplitShare{}, &database.CryptoPaymentQuote{},
	))
	require.NoError(t, db.Create(&database.LoyaltyProgram{
		BusinessID: 1, Enabled: true, PointsPerDollar: 100, RedemptionPointsPerDollar: 100,
	}).Error)
	require.NoError(t, db.Create(&database.CustomerBusiness{
		CustomerID: 1, BusinessID: 1, LoyaltyPoints: 2000, IsActive: true,
	}).Error)
	bill := &database.Bill{
		BusinessID: 1, TableID: 1, BillNumber: "PAYING", Items: "[]",
		Status: database.BillStatusOpen, Subtotal: 10000, TotalAmount: 10000,
	}
	require.NoError(t, db.Create(bill).Error)
	return db, bill
}

func insertQuote(t *testing.T, db *gorm.DB, billID uint, issuedAt time.Time) uint {
	t.Helper()
	quote := database.CryptoPaymentQuote{
		BillID: billID, BusinessID: 1, ChainID: 8453,
		SettlementAddress: "0x1111111111111111111111111111111111111111",
		ExactMicrounits:   100_000_001, BaseMicrounits: 100_000_000, OffsetMicrounits: 1,
		PaymentMethod: "usdc_payment", Status: database.CryptoPaymentQuoteStatusActive,
		IssuedAt: issuedAt.UTC(), ExpiresAt: issuedAt.Add(30 * time.Minute).UTC(),
	}
	require.NoError(t, db.Create(&quote).Error)
	return quote.ID
}

func insertRequest(t *testing.T, db *gorm.DB, billID uint, method database.AlternativePaymentMethod, cents int64, session string) {
	t.Helper()
	expires := time.Now().Add(5 * time.Minute).UTC()
	require.NoError(t, db.Create(&database.AlternativePayment{
		BillID: billID, ParticipantAddr: "guest", Amount: cents, BillAmountCents: cents,
		PaymentMethod: method, Status: database.AltPaymentStatusPending,
		ExpiresAt: &expires, PayerGuestSession: &session, CreatedAt: time.Now().UTC(),
	}).Error)
}

func TestRedeemPointsWaitsForAPaymentInProgress(t *testing.T) {
	own := "own-session"
	cases := []struct {
		name    string
		pay     func(t *testing.T, db *gorm.DB, billID uint) GuestPayments
		refused bool
	}{
		{"another guest's USDC transfer", func(t *testing.T, db *gorm.DB, billID uint) GuestPayments {
			insertQuote(t, db, billID, time.Now())
			return GuestPayments{}
		}, true},
		{"a USDC quote the guest turned down", func(t *testing.T, db *gorm.DB, billID uint) GuestPayments {
			return GuestPayments{RefusedQuoteIDs: []uint{insertQuote(t, db, billID, time.Now())}}
		}, false},
		{"an abandoned USDC quote", func(t *testing.T, db *gorm.DB, billID uint) GuestPayments {
			insertQuote(t, db, billID, time.Now().Add(-6*time.Minute))
			return GuestPayments{}
		}, false},
		{"a cashier request for the whole bill", func(t *testing.T, db *gorm.DB, billID uint) GuestPayments {
			insertRequest(t, db, billID, "cash", 10000, "someone-else")
			return GuestPayments{Session: &own}
		}, true},
		{"a cashier request that still fits", func(t *testing.T, db *gorm.DB, billID uint) GuestPayments {
			insertRequest(t, db, billID, "cash", 8000, "someone-else")
			return GuestPayments{Session: &own}
		}, false},
		{"another guest's card checkout", func(t *testing.T, db *gorm.DB, billID uint) GuestPayments {
			insertRequest(t, db, billID, "stripe", 10000, "someone-else")
			return GuestPayments{Session: &own}
		}, true},
		{"the guest's own card checkout", func(t *testing.T, db *gorm.DB, billID uint) GuestPayments {
			insertRequest(t, db, billID, "stripe", 10000, own)
			return GuestPayments{Session: &own}
		}, false},
		{"two held halves", func(t *testing.T, db *gorm.DB, billID uint) GuestPayments {
			hold := time.Now().Add(5 * time.Minute).UTC()
			for _, guest := range []string{"a", "b"} {
				require.NoError(t, db.Create(&database.BillSplitShare{
					BillID: billID, GuestSessionID: guest, Mode: "even", AmountCents: 5000,
					Status: database.BillSplitShareStatusHeld, HoldExpiresAt: &hold, UpdatedAt: time.Now().UTC(),
				}).Error)
			}
			return GuestPayments{}
		}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, bill := setupRedeemWhilePaying(t)
			guest := tc.pay(t, db, bill.ID)

			_, _, _, err := RedeemPointsForGuest(db, 1, bill.ID, 1, 2000, guest)

			var got database.Bill
			require.NoError(t, db.First(&got, bill.ID).Error)
			var member database.CustomerBusiness
			require.NoError(t, db.Where("customer_id = ?", 1).First(&member).Error)
			if tc.refused {
				require.ErrorIs(t, err, ErrBillBeingPaid)
				require.EqualValues(t, 10000, got.TotalAmount)
				require.Equal(t, 2000, member.LoyaltyPoints, "a refusal keeps the points")
				return
			}
			require.NoError(t, err)
			require.EqualValues(t, 8000, got.TotalAmount)
			require.Zero(t, member.LoyaltyPoints)
		})
	}
}
