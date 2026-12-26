package database

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/stdevmac/payverge/backend/internal/txhash"
)

// Guest crypto payer binding.
//
// A USDC Transfer log proves "some wallet paid this venue wallet N
// micro-USDC"; it does not say which bill the money was for. Every guest
// crypto quote is therefore persisted with a server-chosen offset of
// 1..CryptoQuoteMaxOffsetMicrounits micro-USDC (always below one cent) on top
// of the converted amount, so no two ACTIVE quotes for one receiving wallet
// share an exact amount. Settlement then requires the on-chain value to equal
// the quote's exact amount and consumes the quote (active -> consumed) in the
// same transaction as the payment insert, so a transfer someone else made for
// a different quote can never settle this one, and a quote settles at most
// once.

type CryptoPaymentQuoteStatus string

const (
	CryptoPaymentQuoteStatusActive   CryptoPaymentQuoteStatus = "active"
	CryptoPaymentQuoteStatusConsumed CryptoPaymentQuoteStatus = "consumed"
	CryptoPaymentQuoteStatusExpired  CryptoPaymentQuoteStatus = "expired"
)

const (
	// CryptoQuoteMaxOffsetMicrounits bounds the unique offset. USDC has six
	// decimals, so 9999 micro-USDC is just under one cent: the guest never pays
	// a visible extra cent and the ledger (which records cents) is unchanged.
	CryptoQuoteMaxOffsetMicrounits int64 = 9999
	// CryptoQuoteMaxActivePerBill caps live quotes per bill. Each quote holds
	// one slot of the wallet's offset space for its TTL; the cap keeps one bill
	// (or one scripted client) from draining that space.
	CryptoQuoteMaxActivePerBill int64 = 40
	// CryptoQuoteMaxActivePerClient caps the live quotes one client (by
	// IssueCryptoPaymentQuoteInput.ClientKey) holds on one bill, below the
	// per-bill cap, so anyone holding the bill link cannot take every slot
	// from one address and lock the other payers out for a quote TTL. The
	// guest UI mints one quote per pay attempt, and a table behind one venue
	// NAT shares an address, so it leaves room for several payers and
	// retries.
	CryptoQuoteMaxActivePerClient int64 = 12
	// CryptoQuoteAmountReuseCooldown keeps an exact amount out of circulation
	// for a while after its quote stopped being active. A transfer sent for an
	// expired quote right before it expired would otherwise match a fresh quote
	// that reused the amount within the quote's block-time skew window.
	CryptoQuoteAmountReuseCooldown = 10 * time.Minute
	// CryptoQuoteLateTransferGrace is how far past a quote's expiry a transfer
	// may be mined and still settle it, however late it is reported: a guest
	// who approved the wallet prompt in the last seconds of the quote, plus
	// chain clock drift. It must stay below CryptoQuoteAmountReuseCooldown
	// minus the handler's block-time skew, so one transfer can never fall in
	// the window of two quotes that shared an exact amount.
	CryptoQuoteLateTransferGrace = 2 * time.Minute
	// CryptoQuotePauseDuration is how long a bill gives out no new quote after a
	// transfer that may be on its way kept staff from voiding or merging it. It
	// outlasts every quote the bill already had, grace included, so staff get
	// the bill to themselves at the end however often a guest asks.
	CryptoQuotePauseDuration = 45 * time.Minute
	// cryptoTransferReportMargin is how much longer a share stays held than its
	// quote takes transfers: the last one still needs its confirmations.
	cryptoTransferReportMargin = 3 * time.Minute
	// cryptoQuoteInsertAttempts bounds retries when a concurrent issuer took
	// the same exact amount between our read and our insert. Each failed
	// attempt implies another issuer succeeded, so with the random start
	// offset a retry is rare and a run of eight is practically impossible.
	cryptoQuoteInsertAttempts = 8
)

var (
	// ErrCryptoQuoteNotFound: the quote id carried by a signed token has no row.
	ErrCryptoQuoteNotFound = errors.New("crypto payment quote not found")
	// ErrCryptoQuoteUnavailable: the quote is no longer active (consumed,
	// expired) at the moment settlement tried to consume it.
	ErrCryptoQuoteUnavailable = errors.New("crypto payment quote is no longer active")
	// ErrCryptoQuoteExpired narrows ErrCryptoQuoteUnavailable: the quote ran
	// past its TTL (or was swept to expired) between the handler's check and
	// the consume. Consume errors wrap both sentinels, so callers matching
	// ErrCryptoQuoteUnavailable keep working and the guest-facing code can
	// tell an expired quote from one another transfer already consumed.
	ErrCryptoQuoteExpired = errors.New("crypto payment quote expired")
	// ErrCryptoQuoteLimitReached: the bill already holds the maximum number of
	// active quotes.
	ErrCryptoQuoteLimitReached = errors.New("too many active crypto payment quotes for this bill")
	// ErrCryptoQuoteClientLimitReached: the requesting client already holds
	// CryptoQuoteMaxActivePerClient active quotes on this bill.
	ErrCryptoQuoteClientLimitReached = errors.New("too many active crypto payment quotes from this client for this bill")
	// ErrCryptoQuotesPaused: staff are about to void or merge the bill, so no
	// new USDC payment may start on it (see CryptoQuotePauseDuration).
	ErrCryptoQuotesPaused = errors.New("new crypto payments are paused for this bill")
	// ErrCryptoQuoteAmountsExhausted: every exact amount near this base amount
	// is held by another live quote for the same wallet.
	ErrCryptoQuoteAmountsExhausted = errors.New("no unique crypto payment amount available")
)

// CryptoQuoteOffsetSource returns a pseudo-random int in [0, n). The offset
// does not need to be secret (it is shown to the guest and lands on-chain); it
// only needs to spread concurrent issuers so they rarely collide. Tests swap it
// to force collisions.
var CryptoQuoteOffsetSource = func(n int) int { return rand.IntN(n) }

// CryptoPaymentQuote is one server-issued guest crypto quote. ExactMicrounits
// is the only amount a transfer may carry to settle it.
type CryptoPaymentQuote struct {
	ID                uint                     `gorm:"primaryKey" json:"id"`
	BillID            uint                     `gorm:"not null;index:idx_crypto_payment_quotes_bill_status,priority:1" json:"bill_id"`
	BusinessID        uint                     `gorm:"not null;index:idx_crypto_payment_quotes_business_id" json:"business_id"`
	ChainID           int64                    `gorm:"not null;uniqueIndex:idx_crypto_payment_quotes_active_amount,where:status = 'active',priority:1;index:idx_crypto_payment_quotes_wallet_amount,priority:1" json:"chain_id"`
	SettlementAddress string                   `gorm:"size:42;not null;uniqueIndex:idx_crypto_payment_quotes_active_amount,where:status = 'active',priority:2;index:idx_crypto_payment_quotes_wallet_amount,priority:2" json:"settlement_address"`
	ExactMicrounits   int64                    `gorm:"not null;uniqueIndex:idx_crypto_payment_quotes_active_amount,where:status = 'active',priority:3;index:idx_crypto_payment_quotes_wallet_amount,priority:3" json:"exact_microunits"`
	PaymentMethod     string                   `gorm:"size:32;not null" json:"payment_method"`
	BaseMicrounits    int64                    `gorm:"not null" json:"base_microunits"`
	OffsetMicrounits  int64                    `gorm:"not null" json:"offset_microunits"`
	Status            CryptoPaymentQuoteStatus `gorm:"size:16;not null;default:active;index:idx_crypto_payment_quotes_bill_status,priority:2" json:"status"`
	IssuedAt          time.Time                `gorm:"not null" json:"issued_at"`
	ExpiresAt         time.Time                `gorm:"not null;index:idx_crypto_payment_quotes_wallet_amount,priority:4" json:"expires_at"`
	// SubmittedAt is when the guest's page opened the wallet to pay this quote.
	SubmittedAt *time.Time `json:"-"`
	// SplitShareID is the share of a split bill the quote pays. It is nil for
	// one that pays from what nobody reserved.
	SplitShareID *uint `json:"-"`
	// TipCents is the part of the amount that is a tip, in the currency of the
	// bill. It is nil for a quote from before this column, whose tip is not known.
	TipCents       *int64     `json:"-"`
	ConsumedAt     *time.Time `json:"consumed_at,omitempty"`
	ConsumedTxHash *string    `gorm:"size:66" json:"consumed_tx_hash,omitempty"`
	PaymentID      *uint      `gorm:"index:idx_crypto_payment_quotes_payment_id,where:payment_id IS NOT NULL" json:"payment_id,omitempty"`
	// ClientKey is an opaque keyed hash of the requesting client (never a raw
	// IP), held only while the quote is active; see CryptoQuoteMaxActivePerClient.
	ClientKey *string   `gorm:"size:64" json:"-"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (CryptoPaymentQuote) TableName() string { return "crypto_payment_quotes" }

// IssueCryptoPaymentQuoteInput describes the quote to persist. BaseMicrounits
// is the converted bill amount before the unique offset.
type IssueCryptoPaymentQuoteInput struct {
	BillID            uint
	BusinessID        uint
	SettlementAddress string
	ChainID           int64
	PaymentMethod     string
	BaseMicrounits    int64
	IssuedAt          time.Time
	ExpiresAt         time.Time
	// AmountCents is the part of the bill the quote pays, without the tip. It
	// is compared with what the bill still owes once the bill is locked. Zero
	// skips the check.
	AmountCents int64
	// TipCents is the tip that BaseMicrounits holds besides, in the same currency.
	TipCents int64
	// SplitShareID is the held share of a split bill the quote pays, or 0.
	SplitShareID uint
	// ClientKey identifies the requesting client for the per-client cap. It
	// must be an opaque 32-hex-char keyed hash, never a raw address; empty
	// skips the per-client cap (non-guest callers).
	ClientKey string
}

// NormalizeCryptoQuoteAddress is the single spelling quote rows use for a
// wallet: lowercase, trimmed. Uniqueness and lookups both key on it.
func NormalizeCryptoQuoteAddress(address string) string {
	return strings.ToLower(strings.TrimSpace(address))
}

// IssueCryptoPaymentQuote reserves a unique exact amount for one guest quote.
// The partial unique index on (chain_id, settlement_address, exact_microunits)
// WHERE status = 'active' is what guarantees uniqueness under concurrency; the
// read of taken amounts only makes a collision unlikely.
//
// The quote is written under the bill's row lock, and only while the bill takes
// payments. A void, merge or redemption holds the same lock while it looks for
// quotes, so none can appear behind its back.
func IssueCryptoPaymentQuote(in IssueCryptoPaymentQuoteInput) (*CryptoPaymentQuote, error) {
	return issueCryptoPaymentQuote(db, in)
}

func issueCryptoPaymentQuote(conn *gorm.DB, in IssueCryptoPaymentQuoteInput) (*CryptoPaymentQuote, error) {
	if conn == nil {
		return nil, errors.New("database unavailable")
	}
	address := NormalizeCryptoQuoteAddress(in.SettlementAddress)
	if in.BillID == 0 || in.BusinessID == 0 || address == "" || in.ChainID == 0 || in.BaseMicrounits <= 0 || in.TipCents < 0 {
		return nil, errors.New("invalid crypto payment quote input")
	}
	now := in.IssuedAt.UTC().Truncate(time.Second)
	expiresAt := in.ExpiresAt.UTC().Truncate(time.Second)
	if !expiresAt.After(now) {
		return nil, errors.New("crypto payment quote must expire after it is issued")
	}
	var clientKey *string
	if key := strings.TrimSpace(in.ClientKey); key != "" {
		clientKey = &key
	}

	// Free the wallet's lapsed slots so they stop counting against the
	// partial unique index. The status is a literal (not a bind parameter) so
	// the planner can prove the partial-index predicate and scan only the
	// wallet's active rows, not its whole quote history.
	if err := conn.Model(&CryptoPaymentQuote{}).
		Where("chain_id = ? AND settlement_address = ? AND status = '"+string(CryptoPaymentQuoteStatusActive)+"' AND expires_at <= ?",
			in.ChainID, address, now).
		Updates(map[string]any{"status": CryptoPaymentQuoteStatusExpired, "client_key": nil, "updated_at": now}).Error; err != nil {
		return nil, fmt.Errorf("expire stale crypto quotes: %w", err)
	}

	quote := &CryptoPaymentQuote{
		BillID:            in.BillID,
		BusinessID:        in.BusinessID,
		ChainID:           in.ChainID,
		SettlementAddress: address,
		PaymentMethod:     strings.TrimSpace(in.PaymentMethod),
		BaseMicrounits:    in.BaseMicrounits,
		TipCents:          &in.TipCents,
		Status:            CryptoPaymentQuoteStatusActive,
		IssuedAt:          now,
		ExpiresAt:         expiresAt,
		ClientKey:         clientKey,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if in.SplitShareID != 0 {
		quote.SplitShareID = &in.SplitShareID
	}
	err := conn.Transaction(func(tx *gorm.DB) error {
		bill, err := lockPayableBillTx(tx, in.BillID)
		if err != nil {
			return err
		}
		if in.AmountCents > 0 && in.AmountCents > openBillRemainingCents(*bill) {
			return ErrPaymentExceedsRemaining
		}
		if in.SplitShareID != 0 {
			if _, err := heldShareForQuoteTx(tx, in.BillID, in.SplitShareID, now); err != nil {
				return err
			}
		}
		if err := refusePausedCryptoQuotesTx(tx, in.BillID, in.SplitShareID, now); err != nil {
			return err
		}
		return insertCryptoPaymentQuoteTx(tx, quote)
	})
	if err != nil {
		return nil, err
	}
	return quote, nil
}

// lockPayableBillTx locks a bill for a payment that is about to start, or
// returns ErrBillNotPayable when it no longer takes one. An abandoned bill
// still does (see applyBillPaymentAmounts).
func lockPayableBillTx(tx *gorm.DB, billID uint) (*Bill, error) {
	var bill Bill
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("id", "status", "total_amount", "paid_amount").
		Where("id = ?", billID).Take(&bill).Error; err != nil {
		return nil, fmt.Errorf("lock bill for crypto quote: %w", err)
	}
	switch bill.Status {
	case BillStatusPaid, BillStatusClosed, BillStatusVoided:
		return nil, ErrBillNotPayable
	}
	return &bill, nil
}

// insertCryptoPaymentQuoteTx checks the caps and stores the quote with a unique
// offset, which it fills in.
func insertCryptoPaymentQuoteTx(tx *gorm.DB, quote *CryptoPaymentQuote) error {
	now := quote.IssuedAt
	// One read answers both caps: the bill's live quotes and, of those, the
	// ones this client holds. NULL client keys never match.
	// Scanned straight into two ints (Row, not Scan into a struct) so the
	// folded count costs no more than the plain COUNT it replaced.
	var activeForBill, activeForClient int64
	clientKeyArg := ""
	if quote.ClientKey != nil {
		clientKeyArg = *quote.ClientKey
	}
	if err := tx.Model(&CryptoPaymentQuote{}).
		Select("COUNT(*), COALESCE(SUM(CASE WHEN client_key = ? THEN 1 ELSE 0 END), 0)", clientKeyArg).
		Where("bill_id = ? AND status = ? AND expires_at > ?", quote.BillID, CryptoPaymentQuoteStatusActive, now).
		Row().Scan(&activeForBill, &activeForClient); err != nil {
		return fmt.Errorf("count active crypto quotes: %w", err)
	}
	if quote.ClientKey != nil && activeForClient >= CryptoQuoteMaxActivePerClient {
		return ErrCryptoQuoteClientLimitReached
	}
	if activeForBill >= CryptoQuoteMaxActivePerBill {
		return ErrCryptoQuoteLimitReached
	}

	low := quote.BaseMicrounits + 1
	high := quote.BaseMicrounits + CryptoQuoteMaxOffsetMicrounits
	reuseCutoff := now.Add(-CryptoQuoteAmountReuseCooldown)
	for attempt := 0; attempt < cryptoQuoteInsertAttempts; attempt++ {
		// Re-read on every attempt: a unique violation means another issuer
		// committed an amount since our last read, possibly more than one.
		var takenAmounts []int64
		if err := tx.Model(&CryptoPaymentQuote{}).
			Where("chain_id = ? AND settlement_address = ? AND exact_microunits BETWEEN ? AND ? AND expires_at > ?",
				quote.ChainID, quote.SettlementAddress, low, high, reuseCutoff).
			Pluck("exact_microunits", &takenAmounts).Error; err != nil {
			return fmt.Errorf("load taken crypto quote amounts: %w", err)
		}
		taken := make(map[int64]struct{}, len(takenAmounts))
		for _, amount := range takenAmounts {
			taken[amount-quote.BaseMicrounits] = struct{}{}
		}
		offset, ok := pickFreeCryptoQuoteOffset(taken)
		if !ok {
			return ErrCryptoQuoteAmountsExhausted
		}
		quote.ID = 0
		quote.OffsetMicrounits = offset
		quote.ExactMicrounits = quote.BaseMicrounits + offset
		// A savepoint: on Postgres a refused insert would otherwise end the
		// whole transaction.
		err := tx.Transaction(func(sp *gorm.DB) error { return sp.Create(quote).Error })
		if err == nil {
			return nil
		}
		if !isUniqueConstraintError(err) {
			return fmt.Errorf("create crypto quote: %w", err)
		}
		// A concurrent issuer won this exact amount; never hand it out twice.
	}
	return ErrCryptoQuoteAmountsExhausted
}

// pickFreeCryptoQuoteOffset starts at a random offset and probes forward
// (wrapping) for the first one not in taken. Offsets are 1..max.
func pickFreeCryptoQuoteOffset(taken map[int64]struct{}) (int64, bool) {
	span := CryptoQuoteMaxOffsetMicrounits
	if int64(len(taken)) >= span {
		return 0, false
	}
	start := int64(CryptoQuoteOffsetSource(int(span)))
	if start < 0 || start >= span {
		start = 0
	}
	for i := int64(0); i < span; i++ {
		offset := (start+i)%span + 1
		if _, used := taken[offset]; !used {
			return offset, true
		}
	}
	return 0, false
}

// BillAwaitsCryptoTransfer reports whether a guest may still have a USDC
// transfer under way for the bill: an unused quote that would accept a transfer
// mined now (see AcceptsTransferMinedAt). It includes quotes already swept to
// expired, which settle late transfers too.
func BillAwaitsCryptoTransfer(tx *gorm.DB, billID uint, now time.Time) (bool, error) {
	// Test databases without the table hold no quotes.
	if tx.Name() != "postgres" && !tx.Migrator().HasTable(&CryptoPaymentQuote{}) {
		return false, nil
	}
	var ids []uint
	err := tx.Model(&CryptoPaymentQuote{}).
		Where("bill_id = ? AND status IN ? AND expires_at > ?", billID,
			[]CryptoPaymentQuoteStatus{CryptoPaymentQuoteStatusActive, CryptoPaymentQuoteStatusExpired},
			now.UTC().Add(-CryptoQuoteLateTransferGrace)).
		Limit(1).Pluck("id", &ids).Error
	return len(ids) > 0, err
}

// GetCryptoPaymentQuote loads one quote row by id.
func GetCryptoPaymentQuote(id uint) (*CryptoPaymentQuote, error) {
	if db == nil {
		return nil, errors.New("database unavailable")
	}
	if id == 0 {
		return nil, ErrCryptoQuoteNotFound
	}
	var quote CryptoPaymentQuote
	if err := db.Where("id = ?", id).Take(&quote).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrCryptoQuoteNotFound
		}
		return nil, err
	}
	return &quote, nil
}

// PaymentTxHashHolder names the payment (and its bill) that already records an
// on-chain transfer. It is deliberately narrow: the guest crypto handler only
// needs to know which bill a replayed transfer already paid, so it can tell
// operators "this transfer already paid bill X" instead of filing the replay
// as a wrong-amount payment someone might settle or refund by hand.
type PaymentTxHashHolder struct {
	PaymentID     uint
	BillID        uint
	BusinessID    uint
	BillNumber    string
	DisplayNumber *int64
}

// FindPaymentTxHashHolder returns the payment already recorded under txHash
// (canonicalized the same way payments.tx_hash is written), or nil when no
// payment holds it. BusinessID and BillNumber are zero/empty if the bill row
// is gone. It is a single indexed lookup on payments.tx_hash; callers run it
// only on refusal paths, never on the settlement happy path.
func FindPaymentTxHashHolder(txHash string) (*PaymentTxHashHolder, error) {
	if db == nil {
		return nil, errors.New("database unavailable")
	}
	ref := txhash.NormalizeReference(txHash)
	if ref == "" {
		return nil, nil
	}
	var rows []PaymentTxHashHolder
	err := db.Table("payments").
		Select("payments.id AS payment_id, payments.bill_id AS bill_id, COALESCE(bills.business_id, 0) AS business_id, COALESCE(bills.bill_number, '') AS bill_number, bills.display_number AS display_number").
		Joins("LEFT JOIN bills ON bills.id = payments.bill_id").
		Where("payments.tx_hash = ?", ref).
		Limit(1).
		Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("find payment by tx hash: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// AcceptsTransferMinedAt reports whether a transfer mined at the given time was
// sent while the quote was open. The time of the report does not matter: the
// transfer is irreversible, so a guest who comes back after the quote lapsed
// has still paid it.
func (q *CryptoPaymentQuote) AcceptsTransferMinedAt(minedAt time.Time) bool {
	return q != nil && !minedAt.IsZero() && q.ExpiresAt.After(minedAt.UTC().Add(-CryptoQuoteLateTransferGrace))
}

// consumeCryptoPaymentQuoteTx flips an active, unexpired quote to consumed
// inside the settlement transaction. transferMinedAt, when known, is the
// verified transfer's block time and replaces the clock in the expiry check
// (see AcceptsTransferMinedAt), which also admits a quote already swept to
// expired. Without it only a live quote can be consumed. The conditional UPDATE is the single-use
// guarantee: of two settlements racing on one quote, exactly one sees a row
// affected; the other gets ErrCryptoQuoteUnavailable and its whole
// transaction (payment insert included) rolls back.
func consumeCryptoPaymentQuoteTx(tx *gorm.DB, quoteID uint, billID uint, exactMicrounits int64, txHash string, paymentID uint, now time.Time, transferMinedAt *time.Time) error {
	nowUTC := now.UTC()
	query := tx.Model(&CryptoPaymentQuote{}).
		Where("id = ? AND bill_id = ? AND exact_microunits = ?", quoteID, billID, exactMicrounits)
	if transferMinedAt != nil && !transferMinedAt.IsZero() {
		query = query.Where("status IN ?", []CryptoPaymentQuoteStatus{CryptoPaymentQuoteStatusActive, CryptoPaymentQuoteStatusExpired}).
			Where("expires_at > ?", transferMinedAt.UTC().Add(-CryptoQuoteLateTransferGrace))
	} else {
		query = query.Where("status = ?", CryptoPaymentQuoteStatusActive).Where("expires_at > ?", nowUTC)
	}
	res := query.Updates(map[string]any{
		"status":           CryptoPaymentQuoteStatusConsumed,
		"consumed_at":      nowUTC,
		"consumed_tx_hash": txHash,
		"payment_id":       paymentID,
		"client_key":       nil, // only live quotes keep the client key
		"updated_at":       nowUTC,
	})
	if res.Error != nil {
		return fmt.Errorf("consume crypto quote: %w", res.Error)
	}
	if res.RowsAffected != 1 {
		return cryptoQuoteConsumeRefusal(tx, quoteID, billID, exactMicrounits, nowUTC)
	}
	return nil
}

// cryptoQuoteConsumeRefusal explains a consume that matched no row. A quote
// for this bill and amount that is still active past its expiry, or already
// swept to expired, is reported as ErrCryptoQuoteExpired (wrapped in
// ErrCryptoQuoteUnavailable). Anything else (consumed by another transfer,
// another bill or amount, missing) stays plain ErrCryptoQuoteUnavailable.
func cryptoQuoteConsumeRefusal(tx *gorm.DB, quoteID uint, billID uint, exactMicrounits int64, now time.Time) error {
	var row struct {
		Status    CryptoPaymentQuoteStatus
		ExpiresAt time.Time
	}
	err := tx.Model(&CryptoPaymentQuote{}).
		Select("status", "expires_at").
		Where("id = ? AND bill_id = ? AND exact_microunits = ?", quoteID, billID, exactMicrounits).
		Take(&row).Error
	if err == nil {
		expired := row.Status == CryptoPaymentQuoteStatusExpired ||
			(row.Status == CryptoPaymentQuoteStatusActive && !row.ExpiresAt.After(now))
		if expired {
			return fmt.Errorf("%w: %w: quote %d", ErrCryptoQuoteUnavailable, ErrCryptoQuoteExpired, quoteID)
		}
	}
	return fmt.Errorf("%w: quote %d", ErrCryptoQuoteUnavailable, quoteID)
}

// SetCryptoPaymentQuoteSubmitted records that the guest's page is opening the
// wallet to pay a quote, or, with submitted false, that the guest said no
// there and nothing was sent. The first opening counts. It returns
// ErrBillNotPayable, ErrCryptoQuotesPaused or ErrCryptoQuoteUnavailable when
// the quote must not be paid any more, so the page can stop before the wallet opens.
func SetCryptoPaymentQuoteSubmitted(quoteID, billID uint, submitted bool, now time.Time) error {
	now = now.UTC()
	return db.Transaction(func(tx *gorm.DB) error {
		quote := tx.Model(&CryptoPaymentQuote{}).
			Where("id = ? AND bill_id = ? AND status = ?", quoteID, billID, CryptoPaymentQuoteStatusActive)
		if !submitted {
			return quote.Updates(map[string]any{"submitted_at": nil, "updated_at": now}).Error
		}
		if _, err := lockPayableBillTx(tx, billID); err != nil {
			return err
		}
		var opened CryptoPaymentQuote
		if err := tx.Select("id", "split_share_id", "expires_at").
			Where("id = ? AND bill_id = ?", quoteID, billID).Take(&opened).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrCryptoQuoteUnavailable
			}
			return fmt.Errorf("load crypto quote: %w", err)
		}
		if err := refusePausedCryptoQuotesTx(tx, billID, opened.shareID(), now); err != nil {
			return err
		}
		if opened.SplitShareID != nil {
			// Money sent for a share somebody else pays or took could not settle.
			if err := holdShareForTransferTx(tx, billID, &opened, now); err != nil {
				return err
			}
		}
		res := quote.Where("expires_at > ?", now).
			Updates(map[string]any{"submitted_at": gorm.Expr("COALESCE(submitted_at, ?)", now), "updated_at": now})
		if res.Error != nil {
			return fmt.Errorf("mark crypto quote submitted: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return ErrCryptoQuoteUnavailable
		}
		return nil
	})
}

// CryptoQuotePaymentInProgressTx reports whether a guest probably has a USDC
// transfer for a bill on its way. A quote the guest's page opened the wallet
// for counts for as long as a transfer could still settle it (see
// AcceptsTransferMinedAt), swept to expired or not. One it never did counts for
// AlternativePaymentRequestTTL: nothing ends a quote when the guest walks away.
//
// refusedQuoteIDs are quotes whose transfer the guest turned down in their
// wallet; they do not count either.
func CryptoQuotePaymentInProgressTx(tx *gorm.DB, billID uint, refusedQuoteIDs []uint, now time.Time) (bool, error) {
	if tx.Name() != "postgres" && !tx.Migrator().HasTable(&CryptoPaymentQuote{}) {
		return false, nil
	}
	query := cryptoQuotesInProgress(tx, billID, now)
	if len(refusedQuoteIDs) > 0 {
		query = query.Where("id NOT IN ?", refusedQuoteIDs)
	}
	var live int64
	if err := query.Limit(1).Count(&live).Error; err != nil {
		return false, fmt.Errorf("check open crypto quotes: %w", err)
	}
	return live > 0, nil
}

// cryptoQuotesInProgress selects the quotes CryptoQuotePaymentInProgressTx
// describes.
func cryptoQuotesInProgress(tx *gorm.DB, billID uint, now time.Time) *gorm.DB {
	now = now.UTC()
	return tx.Model(&CryptoPaymentQuote{}).
		Where("bill_id = ? AND status IN ?", billID,
			[]CryptoPaymentQuoteStatus{CryptoPaymentQuoteStatusActive, CryptoPaymentQuoteStatusExpired}).
		Where("(submitted_at IS NOT NULL AND expires_at > ?) OR (submitted_at IS NULL AND status = ? AND issued_at > ? AND expires_at > ?)",
			now.Add(-CryptoQuoteLateTransferGrace),
			CryptoPaymentQuoteStatusActive, now.Add(-AlternativePaymentRequestTTL), now)
}

// shareID is the share the quote pays, or 0 when it pays for none.
func (q *CryptoPaymentQuote) shareID() uint {
	if q.SplitShareID == nil {
		return 0
	}
	return *q.SplitShareID
}

// heldShareForQuoteTx locks the share a quote pays, which must still be held.
// The caller holds the bill row lock.
func heldShareForQuoteTx(tx *gorm.DB, billID, shareID uint, now time.Time) (*BillSplitShare, error) {
	var share BillSplitShare
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "status", "hold_expires_at").
		Where("bill_id = ?", billID).Take(&share, shareID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSplitShareNotFound
		}
		return nil, fmt.Errorf("lock split share of crypto quote: %w", err)
	}
	if share.Status != BillSplitShareStatusHeld {
		return nil, ErrSplitShareAlreadyFinal
	}
	if share.HoldExpiresAt != nil && !share.HoldExpiresAt.After(now) {
		return nil, ErrSplitHoldExpired
	}
	return &share, nil
}

// holdShareForTransferTx keeps the share of a quote reserved until no transfer
// for it can settle any more, with time to report the last one.
func holdShareForTransferTx(tx *gorm.DB, billID uint, quote *CryptoPaymentQuote, now time.Time) error {
	share, err := heldShareForQuoteTx(tx, billID, quote.shareID(), now)
	switch {
	case errors.Is(err, ErrSplitShareNotFound), errors.Is(err, ErrSplitShareAlreadyFinal), errors.Is(err, ErrSplitHoldExpired):
		return ErrCryptoQuoteUnavailable
	case err != nil:
		return err
	}
	until := quote.ExpiresAt.UTC().Add(CryptoQuoteLateTransferGrace + cryptoTransferReportMargin)
	if share.HoldExpiresAt == nil || !share.HoldExpiresAt.Before(until) {
		return nil
	}
	if err := tx.Model(&BillSplitShare{}).Where("id = ?", share.ID).
		Updates(map[string]any{"hold_expires_at": until, "updated_at": now}).Error; err != nil {
		return fmt.Errorf("hold split share for a transfer: %w", err)
	}
	return nil
}

// cryptoQuotePauseCauseStaffPayment marks a pause that a staff payment asked for.
const cryptoQuotePauseCauseStaffPayment = "staff_payment"

// cryptoQuoteSharePauseLimit is how many pauses of single shares a bill gets
// before the next one covers all of it. A guest who gives a share back and takes
// another one would otherwise never run out of quotes.
const cryptoQuoteSharePauseLimit = 2

// pauseCryptoQuotesTx stops new USDC payments on a bill that staff want to void
// or merge while a transfer may be on its way. Without it a guest who asks for
// quote after quote keeps the bill for good. A transfer already sent still
// settles. The history event is the record of the pause; the caller holds the
// bill row lock and must commit.
func pauseCryptoQuotesTx(tx *gorm.DB, bill *Bill, actor string, now time.Time) error {
	pauses, err := loadCryptoQuotePausesTx(tx, bill.ID, now)
	if err != nil || pauses.wholeBill {
		return err
	}
	return recordCryptoQuotePauseTx(tx, bill, actor, now, map[string]interface{}{})
}

// pauseCryptoQuotesOfSharesTx is pauseCryptoQuotesTx for a staff payment: it
// stops the guests who hold it up and lets the rest of the table pay. Share 0
// stands for quotes that pay for no share.
func pauseCryptoQuotesOfSharesTx(tx *gorm.DB, bill *Bill, shareIDs []uint, actor string, now time.Time) error {
	pauses, err := loadCryptoQuotePausesTx(tx, bill.ID, now)
	if err != nil {
		return err
	}
	if pauses.wholeBill || !slices.ContainsFunc(shareIDs, func(id uint) bool { return !slices.Contains(pauses.shareIDs, id) }) {
		return nil
	}
	details := map[string]interface{}{"cause": cryptoQuotePauseCauseStaffPayment}
	if pauses.ofShares < cryptoQuoteSharePauseLimit {
		details["split_share_ids"] = shareIDs
	}
	return recordCryptoQuotePauseTx(tx, bill, actor, now, details)
}

func recordCryptoQuotePauseTx(tx *gorm.DB, bill *Bill, actor string, now time.Time, details map[string]interface{}) error {
	details["minutes"] = int(CryptoQuotePauseDuration / time.Minute)
	if err := tx.Create(&BillHistoryEvent{
		BillID:     bill.ID,
		BusinessID: bill.BusinessID,
		EventType:  BillHistoryEventCryptoPaused,
		Actor:      actor,
		Details:    details,
		CreatedAt:  now.UTC(),
	}).Error; err != nil {
		return fmt.Errorf("pause crypto quotes: %w", err)
	}
	return nil
}

// cryptoQuotePauses are the pauses of a bill that still run.
type cryptoQuotePauses struct {
	wholeBill bool
	ofShares  int    // how many cover single shares only
	shareIDs  []uint // the shares they cover
}

func loadCryptoQuotePausesTx(tx *gorm.DB, billID uint, now time.Time) (cryptoQuotePauses, error) {
	var pauses cryptoQuotePauses
	if tx.Name() != "postgres" && !tx.Migrator().HasTable(&BillHistoryEvent{}) {
		return pauses, nil
	}
	var details []string
	if err := tx.Model(&BillHistoryEvent{}).
		Where("bill_id = ? AND created_at > ? AND event_type = ?",
							billID, now.UTC().Add(-CryptoQuotePauseDuration), BillHistoryEventCryptoPaused).
		Limit(cryptoQuoteSharePauseLimit+1). // nothing is added after a pause of the whole bill
		Pluck("COALESCE(details, '')", &details).Error; err != nil {
		return pauses, fmt.Errorf("check paused crypto quotes: %w", err)
	}
	for _, raw := range details {
		var pause struct {
			ShareIDs []uint `json:"split_share_ids"`
		}
		// Whatever cannot be read pauses the whole bill.
		if err := json.Unmarshal([]byte(raw), &pause); err != nil || len(pause.ShareIDs) == 0 {
			pauses.wholeBill = true
			continue
		}
		pauses.ofShares++
		pauses.shareIDs = append(pauses.shareIDs, pause.ShareIDs...)
	}
	return pauses, nil
}

// refusePausedCryptoQuotesTx returns ErrCryptoQuotesPaused while a bill gives
// out no new quotes for a share, or for no share with 0. The caller holds the
// bill row lock.
func refusePausedCryptoQuotesTx(tx *gorm.DB, billID, shareID uint, now time.Time) error {
	pauses, err := loadCryptoQuotePausesTx(tx, billID, now)
	if err != nil {
		return err
	}
	if pauses.wholeBill || slices.Contains(pauses.shareIDs, shareID) {
		return ErrCryptoQuotesPaused
	}
	return nil
}
