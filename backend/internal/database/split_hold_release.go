package database

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CreateConfirmedAlternativePaymentReleasingHolds records a staff payment after
// staff were told that guests are holding shares of the bill and chose to take
// the money anyway: the guest said "I pay you for my share" at the counter.
// The holds go only when the payment needs what they reserve, and never the one
// of a guest who is paying online (ErrOnlineCheckoutInProgress).
func CreateConfirmedAlternativePaymentReleasingHolds(payment *AlternativePayment, closingStaffID *uint) (*Bill, bool, error) {
	return createConfirmedAlternativePayment(payment, closingStaffID, staffPaymentHolds{release: true})
}

// CreateConfirmedAlternativePaymentForShare records money that staff took for
// one held share. The share is settled with it, so its guest is not asked to
// pay again, and the other shares stay reserved.
func CreateConfirmedAlternativePaymentForShare(payment *AlternativePayment, shareID uint, closingStaffID *uint) (*Bill, bool, error) {
	if shareID == 0 {
		return nil, false, ErrSplitShareNotFound
	}
	payment.ParticipantAddr = BillSplitAlternativePaymentParticipantAddr(shareID)
	return createConfirmedAlternativePayment(payment, closingStaffID, staffPaymentHolds{shareID: shareID})
}

// staffPaymentActor names who records a staff payment in the bill's history.
func staffPaymentActor(payment *AlternativePayment, staffID *uint) string {
	if payment.ConfirmedBy == "" && staffID != nil {
		return fmt.Sprintf("staff:%d", *staffID)
	}
	return payment.ConfirmedBy
}

// staffPaymentHolds says what a staff payment does with the shares guests hold.
// The zero value refuses a payment that needs money somebody has reserved.
type staffPaymentHolds struct {
	release bool // give them back when the payment needs their money
	shareID uint // the payment is for this share
}

// lockHeldShareForStaffPaymentTx locks the share that a staff payment is for.
// The caller holds the bill row lock.
func lockHeldShareForStaffPaymentTx(tx *gorm.DB, payment *AlternativePayment, shareID uint, now time.Time) (*BillSplitShare, error) {
	var share BillSplitShare
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&share, shareID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSplitShareNotFound
		}
		return nil, err
	}
	switch {
	case share.BillID != payment.BillID:
		return nil, ErrSplitShareNotFound
	case share.Status != BillSplitShareStatusHeld:
		return nil, ErrSplitShareAlreadyFinal
	case share.AmountCents != payment.Amount:
		return nil, ErrSplitAmountUnavailable
	}
	paying, err := sharesBeingPaidOnlineTx(tx, payment.BillID, now)
	switch {
	case err != nil:
		return nil, err
	case slices.Contains(paying.byProvider, shareID):
		return nil, ErrOnlineCheckoutInProgress
	case slices.Contains(paying.byQuote, shareID):
		return nil, &quotesInTheWayError{shareIDs: []uint{shareID}}
	}
	return &share, nil
}

// refuseShareBeingPaidInUSDCTx is a quotesInTheWayError while the guest of a
// share is paying it in USDC. The caller holds the bill row lock.
func refuseShareBeingPaidInUSDCTx(tx *gorm.DB, billID, shareID uint, now time.Time) error {
	paying, err := sharesBeingPaidOnlineTx(tx, billID, now)
	if err != nil {
		return err
	}
	if slices.Contains(paying.byQuote, shareID) {
		return &quotesInTheWayError{shareIDs: []uint{shareID}}
	}
	return nil
}

// refuseBillBeingPaidInUSDCTx is a quotesInTheWayError while a guest is paying
// the bill in USDC, for no held share, and the bill cannot take that transfer
// any more once it has taken request and the shares that are being paid in USDC.
// The caller holds the bill row lock.
func refuseBillBeingPaidInUSDCTx(tx *gorm.DB, bill *Bill, request *AlternativePayment, now time.Time) error {
	// Focused SQLite tests own only some of these tables.
	if tx.Name() != "postgres" && !tx.Migrator().HasTable(&CryptoPaymentQuote{}) {
		return nil
	}
	rest := bill.TotalAmount - bill.PaidAmount - request.Amount
	if rest < 0 {
		return nil // the bill does not take the request itself
	}
	var open []CryptoPaymentQuote
	if err := cryptoQuotesInProgress(tx, bill.ID, now).
		Select("base_microunits", "tip_cents", "issued_at", "split_share_id").Find(&open).Error; err != nil {
		return fmt.Errorf("failed to look for USDC payments: %w", err)
	}
	var quotes []CryptoPaymentQuote
	var shareIDs []uint
	for _, quote := range open {
		if quote.SplitShareID == nil {
			quotes = append(quotes, quote)
		} else {
			shareIDs = append(shareIDs, *quote.SplitShareID)
		}
	}
	if len(quotes) == 0 {
		return nil
	}
	reserved, err := heldCentsOfSharesTx(tx, bill.ID, shareIDs)
	if err != nil {
		return err
	}
	rest -= reserved
	for _, quote := range quotes {
		if rest > 0 {
			// A new quote has to fit beside the waiting requests, so this one
			// does as long as the bill is what it was then. A payment that staff
			// record now has no date yet, and no quote took it into account.
			if !request.CreatedAt.IsZero() && quote.IssuedAt.After(request.CreatedAt) && !bill.UpdatedAt.After(quote.IssuedAt) {
				continue
			}
			cents, err := quoteBillCentsTx(tx, bill.BusinessID, quote)
			if err != nil {
				return err
			}
			if cents <= rest {
				continue
			}
		}
		return &quotesInTheWayError{shareIDs: []uint{0}}
	}
	return nil
}

// heldCentsOfSharesTx totals those of the given shares that are still held.
func heldCentsOfSharesTx(tx *gorm.DB, billID uint, shareIDs []uint) (int64, error) {
	if len(shareIDs) == 0 {
		return 0, nil
	}
	var cents int64
	if err := tx.Model(&BillSplitShare{}).Select("COALESCE(SUM(amount_cents), 0)").
		Where("bill_id = ? AND status = ? AND id IN ?", billID, BillSplitShareStatusHeld, shareIDs).
		Scan(&cents).Error; err != nil {
		return 0, fmt.Errorf("failed to total shares paid in USDC: %w", err)
	}
	return cents, nil
}

// quoteBillCentsTx is how much of the bill a USDC quote pays, at the rates it
// was made with. For a quote whose tip is not known the tip is included. Without
// a rate it is more than any bill.
func quoteBillCentsTx(tx *gorm.DB, businessID uint, quote CryptoPaymentQuote) (int64, error) {
	var currency string
	if err := tx.Model(&Business{}).Where("id = ?", businessID).Pluck("default_currency", &currency).Error; err != nil {
		return 0, fmt.Errorf("load currency of business %d: %w", businessID, err)
	}
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if currency == "" || currency == "USD" {
		cents := quote.BaseMicrounits / 10_000
		if quote.TipCents != nil {
			cents -= *quote.TipCents
		}
		return cents, nil
	}
	rates := &CurrencyService{db: tx}
	rate, err := rates.GetExchangeRateAtOrBefore("USDC", currency, quote.IssuedAt)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return math.MaxInt64, nil
	}
	if err != nil {
		return 0, fmt.Errorf("load rate of USDC quote: %w", err)
	}
	if quote.TipCents == nil {
		// The quote was converted through dollars and rounded, so this can come out a
		// little high. Half a percent less keeps an exact fit an exact fit.
		return int64(float64(quote.BaseMicrounits) * rate.Rate / 10_000 * 0.995), nil
	}
	// The amount was converted to dollars with both rates and rounded to a
	// millionth. Undoing that gives the exact cents back, or the lowest that
	// make this amount in a currency where a millionth is more than a cent.
	dollars := 1.0
	switch usd, err := rates.GetExchangeRateAtOrBefore("USDC", "USD", quote.IssuedAt); {
	case err == nil && usd.Rate > 0:
		dollars = usd.Rate
	case err != nil && !errors.Is(err, gorm.ErrRecordNotFound):
		return 0, fmt.Errorf("load dollar rate of USDC quote: %w", err)
	}
	centsPerMicrounit := rate.Rate / dollars / 10_000
	cents := math.Ceil(float64(quote.BaseMicrounits)*centsPerMicrounit - max(0.5, centsPerMicrounit/2))
	return int64(cents) - *quote.TipCents, nil
}

// quotesInTheWayError is ErrOnlineCheckoutInProgress for a staff payment that
// only the USDC quotes of these shares hold up. Share 0 stands for quotes that
// pay for no share.
type quotesInTheWayError struct{ shareIDs []uint }

func (e *quotesInTheWayError) Error() string { return ErrOnlineCheckoutInProgress.Error() }
func (e *quotesInTheWayError) Unwrap() error { return ErrOnlineCheckoutInProgress }

// pauseQuotesInTheWayTx pauses the quotes that made a staff payment fail, so
// that asking again and again cannot keep staff waiting for good. It returns nil
// when it did, and the caller must commit the pause and still refuse the
// payment. Any other error comes back as it is.
func pauseQuotesInTheWayTx(tx *gorm.DB, bill *Bill, refusal error, actor string, now time.Time) error {
	var inTheWay *quotesInTheWayError
	if !errors.As(refusal, &inTheWay) {
		return refusal
	}
	return pauseCryptoQuotesOfSharesTx(tx, bill, inTheWay.shareIDs, actor, now)
}

// releaseHoldsForStaffPaymentTx gives back the held shares of a bill for a staff
// payment that needs them. A share that is being paid in USDC right now keeps its
// hold when the payment fits beside it and beside the other USDC payments. The
// caller holds the bill row lock, which settling a share and starting a payment
// for it both take.
func releaseHoldsForStaffPaymentTx(tx *gorm.DB, bill *Bill, payment *AlternativePayment, now time.Time) error {
	billID := bill.ID
	paying, err := sharesBeingPaidOnlineTx(tx, billID, now)
	if err != nil {
		return err
	}
	if len(paying.byProvider) > 0 {
		return ErrOnlineCheckoutInProgress
	}
	if len(paying.byQuote) > 0 {
		reserved, err := heldCentsOfSharesTx(tx, billID, paying.byQuote)
		if err != nil {
			return err
		}
		if payment.Amount > bill.TotalAmount-bill.PaidAmount-reserved {
			return &quotesInTheWayError{shareIDs: paying.byQuote}
		}
		// Before anything is released: a refusal commits what was done so far.
		if err := refuseBillBeingPaidInUSDCTx(tx, bill, payment, now); err != nil {
			return err
		}
	}
	if err := releaseActiveBillSplitSharesTx(tx, now, billID, paying.byQuote...); err != nil {
		return fmt.Errorf("failed to release split holds for staff payment: %w", err)
	}
	// Confirming a request for a share that is gone could only fail.
	return expireShareCounterRequestsTx(tx, billID, 0, now, paying.byQuote...)
}

// sharesPaidOnline names the shares of a bill that guests are paying online.
type sharesPaidOnline struct {
	byProvider []uint
	byQuote    []uint // 0 stands for a quote that pays for no share
}

// sharesBeingPaidOnlineTx looks for provider checkouts started in the last
// AlternativePaymentRequestTTL, the window in which a checkout reserves its
// amount everywhere else, and for USDC transfers that may be on their way (see
// CryptoQuotePaymentInProgressTx).
func sharesBeingPaidOnlineTx(tx *gorm.DB, billID uint, now time.Time) (sharesPaidOnline, error) {
	var paying sharesPaidOnline
	now = now.UTC()
	var checkouts []AlternativePayment
	if err := tx.Select("id", "participant_addr", "participant_name").
		Where("bill_id = ? AND status = ? AND created_at > ?", billID, AltPaymentStatusPending, now.Add(-AlternativePaymentRequestTTL)).
		Where("payment_method NOT IN ? AND COALESCE(participant_name, '') LIKE ?",
			billManagedAlternativePaymentMethods, "%split_share_id=%").
		Find(&checkouts).Error; err != nil {
		return paying, fmt.Errorf("failed to look for online share payments: %w", err)
	}
	for _, checkout := range checkouts {
		id, _ := splitShareIDFromAlternativePayment(checkout)
		paying.byProvider = append(paying.byProvider, id)
	}
	// Focused SQLite tests own only some of these tables.
	if tx.Name() != "postgres" && !tx.Migrator().HasTable(&CryptoPaymentQuote{}) {
		return paying, nil
	}
	if err := cryptoQuotesInProgress(tx, billID, now).Distinct().
		Pluck("COALESCE(split_share_id, 0)", &paying.byQuote).Error; err != nil {
		return paying, fmt.Errorf("failed to look for USDC share payments: %w", err)
	}
	return paying, nil
}
