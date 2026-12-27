package database

import (
	"errors"
	"fmt"
	"log"
	"math"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Everything reserved on a bill fits what is still owed. Two things reserve
// money: a share that a guest holds or is paying, and a USDC payment for no
// share whose wallet was opened. A share with a USDC payment is one reservation.
// A quote whose wallet was never opened reserves nothing, because opening it
// checks for room again.
//
// Whoever would break this asks billReservationsTx first, under the bill's row
// lock: guests who start a payment or hold a share, staff who take money, and
// every change that lowers the total. A transfer cannot be sent back, so one
// whose opening was accepted always has to find its room.

// billReservations is what guests have reserved of a bill, in cents.
type billReservations struct {
	billID       uint
	held         int64  // all held shares
	paidShares   int64  // the part of held that is being paid in USDC
	paidShareIDs []uint // those shares
	usdc         int64  // opened USDC payments for no share
	usdcOpen     bool   // there are some
	own          int64  // what usdc leaves out because of reservationsBeside
}

// opened is what has to be left for transfers that may be on their way.
func (r billReservations) opened() int64 { return r.usdc + r.paidShares }

// all is every reservation, each counted once.
func (r billReservations) all() int64 { return r.usdc + r.held }

// anyOpened reports whether a transfer may be on its way, however small.
func (r billReservations) anyOpened() bool { return r.usdcOpen || len(r.paidShareIDs) > 0 }

// inTheWay names the USDC payments that a change has to wait for.
func (r billReservations) inTheWay() error {
	shareIDs := slices.Clone(r.paidShareIDs)
	if r.usdcOpen {
		shareIDs = append(shareIDs, 0)
	}
	return &quotesInTheWayError{billID: r.billID, shareIDs: shareIDs}
}

// reservationsBeside leaves out what a payment replaces: the share it pays, or,
// when it pays for no share, the USDC payments the same guest opened before. A
// new share replaces those too. Its own quote does not count at all.
type reservationsBeside struct {
	payer   *string // guestsession.Fingerprint, nil when it is not known
	shareID uint
	quoteID uint
}

func (b reservationsBeside) replaces(quote *CryptoPaymentQuote) bool {
	return b.shareID == 0 && b.payer != nil && *b.payer != "" &&
		quote.PayerGuestSession != nil && *quote.PayerGuestSession == *b.payer
}

// shareBeingPaidInUSDCTx reports whether a transfer for a share may be on its
// way. The caller holds the bill row lock.
func shareBeingPaidInUSDCTx(tx *gorm.DB, billID, shareID uint, now time.Time) (bool, error) {
	if tx.Name() != "postgres" && !tx.Migrator().HasTable(&CryptoPaymentQuote{}) {
		return false, nil
	}
	var opened int64
	if err := openedCryptoQuotes(tx, billID, now).Where("split_share_id = ?", shareID).Count(&opened).Error; err != nil {
		return false, fmt.Errorf("look for a USDC payment of share %d: %w", shareID, err)
	}
	return opened > 0, nil
}

// billReservationsTx is the one place that decides what is reserved. The caller
// holds the row lock of the bill and has loaded its id, business and amounts.
func billReservationsTx(tx *gorm.DB, bill *Bill, beside reservationsBeside, now time.Time) (billReservations, error) {
	reserved := billReservations{billID: bill.ID}
	now = now.UTC()
	var shares []struct { // GORM makes room for 20 rows, and a whole share is large
		ID          uint
		AmountCents int64
	}
	// Focused SQLite tests own only some of these tables.
	if tx.Name() == "postgres" || tx.Migrator().HasTable(&BillSplitShare{}) {
		if err := tx.Model(&BillSplitShare{}).Select("id", "amount_cents").
			Where("bill_id = ? AND status = ? AND (hold_expires_at IS NULL OR hold_expires_at > ?)", bill.ID, BillSplitShareStatusHeld, now).
			Find(&shares).Error; err != nil {
			return reserved, fmt.Errorf("load held shares: %w", err)
		}
	}
	var quotes []CryptoPaymentQuote
	if tx.Name() == "postgres" || tx.Migrator().HasTable(&CryptoPaymentQuote{}) {
		if err := openedCryptoQuotes(tx, bill.ID, now).Where("id <> ?", beside.quoteID).
			Select("id", "base_microunits", "bill_cents", "issued_at", "split_share_id", "payer_guest_session").
			Find(&quotes).Error; err != nil {
			return reserved, fmt.Errorf("load opened USDC payments: %w", err)
		}
	}

	ofShares := make(map[uint]bool, len(quotes))
	for i := range quotes {
		quote := &quotes[i]
		if quote.SplitShareID != nil {
			ofShares[*quote.SplitShareID] = true
			continue
		}
		cents, err := quoteBillCentsTx(tx, bill, quote)
		if err != nil {
			return reserved, err
		}
		if beside.replaces(quote) {
			reserved.own += cents
			continue
		}
		reserved.usdc += cents
		reserved.usdcOpen = true
	}
	for _, share := range shares {
		if share.ID == beside.shareID {
			continue
		}
		reserved.held += share.AmountCents
		if ofShares[share.ID] {
			reserved.paidShares += share.AmountCents
			reserved.paidShareIDs = append(reserved.paidShareIDs, share.ID)
		}
	}
	return reserved, nil
}

// openedCryptoQuotes selects the USDC payments of a bill that may be on their
// way: the guest's page opened the wallet, and a transfer could still settle,
// with time to report the last one. Whether a quote from before bill_cents was
// opened is not known, so each of them counts.
func openedCryptoQuotes(tx *gorm.DB, billID uint, now time.Time) *gorm.DB {
	return tx.Model(&CryptoPaymentQuote{}).
		Where("bill_id = ? AND status IN ?", billID,
			[]CryptoPaymentQuoteStatus{CryptoPaymentQuoteStatusActive, CryptoPaymentQuoteStatusExpired}).
		Where("expires_at > ? AND (submitted_at IS NOT NULL OR bill_cents IS NULL)",
			now.UTC().Add(-CryptoQuoteLateTransferGrace-cryptoTransferReportMargin))
}

// quoteBillCentsTx is how much of the bill a USDC quote pays. Quotes from before
// bill_cents count with all they are worth, a tip included, but never with more
// than the bill owes.
func quoteBillCentsTx(tx *gorm.DB, bill *Bill, quote *CryptoPaymentQuote) (int64, error) {
	if quote.BillCents != nil {
		return *quote.BillCents, nil
	}
	owed := openBillRemainingCents(*bill)
	var currency string
	if err := tx.Model(&Business{}).Where("id = ?", bill.BusinessID).Pluck("default_currency", &currency).Error; err != nil {
		return 0, fmt.Errorf("load currency of business %d: %w", bill.BusinessID, err)
	}
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if currency == "" || currency == "USD" {
		return min(quote.BaseMicrounits/10_000, owed), nil
	}
	rate, err := (&CurrencyService{db: tx}).GetExchangeRateAtOrBefore("USDC", currency, quote.IssuedAt)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return owed, nil
	}
	if err != nil {
		return 0, fmt.Errorf("load rate of USDC quote: %w", err)
	}
	// The quote was converted through dollars and rounded, so this can come out a
	// little high. Half a percent less keeps an exact fit an exact fit.
	return min(int64(math.Min(float64(quote.BaseMicrounits)*rate.Rate/10_000*0.995, math.MaxInt32*1e6)), owed), nil
}

// refuseGuestPaymentTx decides whether a guest may start to pay cents of a bill,
// by any method: it has to fit beside everything reserved and beside the
// payments that others are making. beside says whose payment it is. For a held
// share, whose own reservation it uses, that holds unless the bill became
// smaller. The caller holds the bill row lock.
func refuseGuestPaymentTx(tx *gorm.DB, bill *Bill, cents int64, beside reservationsBeside, now time.Time) error {
	owed := openBillRemainingCents(*bill)
	if cents > owed {
		return ErrPaymentExceedsRemaining
	}
	reserved, err := billReservationsTx(tx, bill, beside, now)
	if err != nil {
		return err
	}
	var pending int64
	if tx.Name() == "postgres" || tx.Migrator().HasTable(&AlternativePayment{}) {
		if pending, err = activeOrdinaryPendingAlternativePaymentCentsTx(tx, bill.ID, beside.payer, now); err != nil {
			return err
		}
	}
	if cents <= owed-reserved.all()-pending {
		return nil
	}
	return noRoomReasonTx(tx, bill.ID, cents, owed-reserved.held, pending, reserved.usdc, beside.payer, now)
}

// noRoomReasonTx says why cents do not fit in what is open besides held shares:
// pending payments claim part of it, opened USDC payments another.
func noRoomReasonTx(tx *gorm.DB, billID uint, cents, open, pending, usdc int64, payer *string, now time.Time) error {
	var atCounter int64
	if pending > 0 {
		query, args := pendingPaymentCentsSQL(billID, payer, AlternativePaymentRequestMaxAge, now)
		if err := tx.Raw(query+` AND payment_method IN ?`, append(args, billManagedAlternativePaymentMethods)...).
			Scan(&atCounter).Error; err != nil {
			return err
		}
	}
	online := pending - atCounter + usdc
	free := open - atCounter // once the online payments are over
	switch {
	case atCounter > 0 && free <= 0:
		// Staff already have requests for the whole open balance: this is a
		// repeat "pay at the counter", not a stale amount.
		return ErrPaymentRequestAlreadyPending
	case online > 0 && free > 0 && (free <= online || cents <= free):
		if usdc > 0 && cents > free-usdc {
			return ErrUSDCPaymentInProgress // the end of the card checkouts is not enough
		}
		return ErrOnlineCheckoutInProgress
	default:
		return ErrPaymentExceedsRemaining
	}
}

// RefuseGuestCheckout decides whether a guest may start a card checkout for cents
// of a bill, or for a held share, before its provider is asked for one. The
// payments of others that are not paid yet do not stop it: whichever card
// payment comes second and does not fit is refunded.
func RefuseGuestCheckout(billID uint, cents int64, payer *string, shareID uint, now time.Time) error {
	return db.Transaction(func(tx *gorm.DB) error {
		bill, err := lockPayableBillTx(tx, billID)
		if err != nil {
			return err
		}
		owed := openBillRemainingCents(*bill)
		reserved, err := billReservationsTx(tx, bill, reservationsBeside{payer: payer, shareID: shareID}, now)
		if err != nil || cents <= owed-reserved.all() {
			return err
		}
		return noRoomReasonTx(tx, bill.ID, cents, owed-reserved.held, 0, reserved.usdc, payer, now)
	})
}

// RefuseStaffCharge is makeRoomForStaffPaymentTx for a card that staff are about
// to charge through a provider. Idle shares do not stop it. It returns what the
// bill still owes.
func RefuseStaffCharge(billID uint, cents int64, actor string, now time.Time) (owed int64, err error) {
	err = db.Transaction(func(tx *gorm.DB) error {
		bill, err := lockPayableBillTx(tx, billID)
		if err != nil {
			return err
		}
		if owed = openBillRemainingCents(*bill); cents > owed {
			return ErrPaymentExceedsRemaining
		}
		return refuseOwedBelowUSDCTx(tx, bill, owed, owed-cents, now)
	})
	return owed, PauseUSDCAfterRefusal(err, actor)
}

// makeRoomForStaffPaymentTx refuses money that staff take for a bill when it
// needs what guests have reserved. USDC payments that were opened always keep
// their room. Idle shares give way when staff agreed to that; for one share,
// whose own reservation it uses, the payment leaves the others alone. The caller
// holds the bill row lock.
func makeRoomForStaffPaymentTx(tx *gorm.DB, bill *Bill, cents int64, holds staffPaymentHolds, now time.Time) error {
	if billStatusIsSettled(bill.Status) || bill.Status == BillStatusVoided {
		return ErrBillNotPayable
	}
	owed := bill.TotalAmount - bill.PaidAmount
	if cents > owed {
		return ErrPaymentExceedsRemaining // releasing shares would not make room
	}
	reserved, err := billReservationsTx(tx, bill, reservationsBeside{}, now)
	if err != nil {
		return err
	}
	switch {
	case holds.shareID != 0 && slices.Contains(reserved.paidShareIDs, holds.shareID):
		return &quotesInTheWayError{billID: bill.ID, shareIDs: []uint{holds.shareID}}
	case reserved.anyOpened() && cents > owed-reserved.opened():
		return reserved.inTheWay()
	case holds.shareID != 0 || cents <= owed-reserved.all():
		return nil
	case !holds.release:
		return ErrSplitAmountUnavailable
	}
	checkouts, err := openShareCheckoutsTx(tx, bill.ID, now)
	if err != nil {
		return err
	}
	if len(checkouts) > 0 {
		return ErrOnlineCheckoutInProgress
	}
	if err := releaseActiveBillSplitSharesTx(tx, now, bill.ID, reserved.paidShareIDs...); err != nil {
		return fmt.Errorf("failed to release split holds for staff payment: %w", err)
	}
	// Confirming a request for a share that is gone could only fail.
	return expireShareCounterRequestsTx(tx, bill.ID, 0, now, reserved.paidShareIDs...)
}

// keepRoomForUSDCTx refuses a change that lowered the total of a bill, already
// written, when the opened USDC payments do not fit in what is owed now. Idle
// shares do not stop it. The caller holds the bill row lock and rolls back.
func keepRoomForUSDCTx(tx *gorm.DB, bill *Bill, totalBefore int64, now time.Time) error {
	if bill.TotalAmount >= totalBefore {
		return nil
	}
	return refuseOwedBelowUSDCTx(tx, bill, totalBefore-bill.PaidAmount, bill.TotalAmount-bill.PaidAmount, now)
}

func refuseOwedBelowUSDCTx(tx *gorm.DB, bill *Bill, before, after int64, now time.Time) error {
	if before <= 0 || after >= before {
		return nil // nothing was owed, so no transfer could settle anyway
	}
	reserved, err := billReservationsTx(tx, bill, reservationsBeside{}, now)
	if err != nil {
		return err
	}
	if reserved.anyOpened() && reserved.opened() > max(after, 0) {
		return reserved.inTheWay()
	}
	return nil
}

// keepRoomForUSDCSinceTx is keepRoomForUSDCTx for a bill that was saved without
// a loaded row: it reads the new total. before is the bill as it was.
func keepRoomForUSDCSinceTx(tx *gorm.DB, before *Bill, now time.Time) error {
	var after Bill
	if err := tx.Select("id", "business_id", "total_amount", "paid_amount").First(&after, before.ID).Error; err != nil {
		return fmt.Errorf("failed to reload changed bill: %w", err)
	}
	return keepRoomForUSDCTx(tx, &after, before.TotalAmount, now)
}

// OpenedUSDCCentsTx is how much of a bill USDC payments need whose wallet was
// opened: those for no share, and all of them. The caller holds the bill row lock.
func OpenedUSDCCentsTx(tx *gorm.DB, bill *Bill, now time.Time) (forNoShare, all int64, err error) {
	reserved, err := billReservationsTx(tx, bill, reservationsBeside{}, now)
	return reserved.usdc, reserved.opened(), err
}

// RefuseDeliveryCallOffTx refuses to call off a delivery while a USDC payment is
// on its way that the rest of its bill does not need. Its own bill is written
// off with it; the check of a table or counter only loses the order and the
// delivery's fee and tip. The caller holds the bill row lock.
func RefuseDeliveryCallOffTx(tx *gorm.DB, delivery *DeliveryOrder, billID uint, now time.Time) error {
	var bill Bill
	if err := tx.First(&bill, billID).Error; err != nil {
		return fmt.Errorf("load bill of delivery: %w", err)
	}
	owed := bill.TotalAmount - bill.PaidAmount
	if billStatusIsSettled(bill.Status) || owed <= 0 {
		return nil
	}
	reserved, err := billReservationsTx(tx, &bill, reservationsBeside{}, now)
	if err != nil || !reserved.anyOpened() {
		return err
	}
	if !bill.AtTableOrCounter() {
		return reserved.inTheWay()
	}
	if delivery.OrderID != nil {
		left, _, err := billWithoutOrdersTx(tx, &bill, []uint{*delivery.OrderID}, false)
		if err != nil {
			return err
		}
		owed = left.TotalAmount - bill.PaidAmount
	}
	if reserved.opened() > owed-delivery.DeliveryFee-delivery.DriverTip {
		return reserved.inTheWay()
	}
	return nil
}

// refuseSettlementWithoutRoomTx refuses to record a payment that came in when it
// would take the room of an opened USDC payment. A transfer whose wallet was
// opened has its own room. Everything else may come too late for the room it
// had: a card checkout, which is refunded, or a transfer whose quote was
// replaced, ran out or was never reported as opened, which staff review. The
// caller holds the bill row lock and has not changed bill yet.
func refuseSettlementWithoutRoomTx(tx *gorm.DB, bill *Bill, input ConfirmedPaymentInput, now time.Time) error {
	beside := reservationsBeside{payer: input.CheckoutGuestSession, shareID: input.HeldShareID}
	if input.SplitShare != nil {
		beside.shareID = input.SplitShare.ShareID
	}
	quoteID := input.CryptoQuoteID
	if quoteID != 0 {
		var quote CryptoPaymentQuote
		if err := tx.Select("id", "split_share_id", "payer_guest_session").
			Where("id = ? AND bill_id = ?", quoteID, bill.ID).Limit(1).Find(&quote).Error; err != nil {
			return fmt.Errorf("load quote of transfer: %w", err)
		}
		beside = reservationsBeside{payer: quote.PayerGuestSession, shareID: quote.shareID(), quoteID: quoteID}
	}
	owed := bill.TotalAmount - bill.PaidAmount
	if input.Amount > owed {
		return ErrPaymentExceedsRemaining
	}
	reserved, err := billReservationsTx(tx, bill, beside, now)
	if err != nil {
		return err
	}
	if reserved.anyOpened() && input.Amount > owed-reserved.opened() {
		if quoteID == 0 {
			return ErrPaymentExceedsRemaining
		}
		var opened int64
		if err := openedCryptoQuotes(tx, bill.ID, now).Where("id = ?", quoteID).Count(&opened).Error; err != nil {
			return fmt.Errorf("check wallet of transfer: %w", err)
		}
		if opened == 0 {
			return ErrPaymentExceedsRemaining
		}
	}
	// The same guest paid already: what they opened before gave way to this
	// payment. A transfer of theirs that comes in as well needs free room.
	if reserved.own > 0 && (quoteID != 0 || reserved.opened()+reserved.own > owed-input.Amount) {
		return giveUpOpenedQuotesTx(tx, &CryptoPaymentQuote{ID: quoteID, BillID: bill.ID, PayerGuestSession: beside.payer}, now)
	}
	return nil
}

// giveUpOpenedQuotesTx takes back the room of what the guest of a quote opened
// before it for the same purpose: its share, or no share. The other one may still
// settle if its money arrives and fits.
func giveUpOpenedQuotesTx(tx *gorm.DB, quote *CryptoPaymentQuote, now time.Time) error {
	earlier := openedCryptoQuotes(tx, quote.BillID, now).Where("id <> ?", quote.ID)
	switch {
	case quote.SplitShareID != nil:
		earlier = earlier.Where("split_share_id = ?", *quote.SplitShareID)
	case quote.PayerGuestSession != nil && *quote.PayerGuestSession != "":
		earlier = earlier.Where("split_share_id IS NULL AND payer_guest_session = ?", *quote.PayerGuestSession)
	default:
		return nil
	}
	if err := earlier.Updates(map[string]any{"submitted_at": nil, "updated_at": now.UTC()}).Error; err != nil {
		return fmt.Errorf("replace opened USDC payments of a guest: %w", err)
	}
	return nil
}

// quotesInTheWayError is ErrUSDCPaymentInProgress for something that only the
// USDC payments of these shares hold up. Share 0 stands for payments for no
// share.
type quotesInTheWayError struct {
	billID   uint
	shareIDs []uint
}

func (e *quotesInTheWayError) Error() string { return ErrUSDCPaymentInProgress.Error() }
func (e *quotesInTheWayError) Unwrap() error { return ErrUSDCPaymentInProgress }

// PauseUSDCAfterRefusal stops the guests whose USDC payments made staff wait from
// opening another one, and returns the refusal: a guest who opens the wallet
// again and again would otherwise keep staff waiting for good. Call it after the
// transaction that was refused. Any other error comes back as it is.
func PauseUSDCAfterRefusal(refusal error, actor string) error {
	var inTheWay *quotesInTheWayError
	if errors.As(refusal, &inTheWay) {
		pauseCryptoQuotes(inTheWay.billID, inTheWay.shareIDs, actor)
	}
	return refusal
}

// pauseCryptoQuotes pauses new USDC payments for these shares of a bill, or for
// all of it without any. Staff were told to wait already, so a failure is logged.
func pauseCryptoQuotes(billID uint, shareIDs []uint, actor string) {
	err := db.Transaction(func(tx *gorm.DB) error {
		var bill Bill
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "business_id").First(&bill, billID).Error; err != nil {
			return err
		}
		return pauseCryptoQuotesTx(tx, &bill, shareIDs, actor, time.Now())
	})
	if err != nil {
		log.Printf("pause USDC payments of bill %d: %v", billID, err)
	}
}
