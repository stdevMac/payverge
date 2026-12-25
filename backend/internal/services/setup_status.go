package services

import (
	"encoding/json"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"

	"gorm.io/gorm"
)

// SetupStatusInput carries the raw, already-queried setup signals for a business.
// It is the pure input to ComputeSetupStatusFromInput so the boolean logic can be
// unit-tested without a database (the server onboarding handler feeds it the same
// values it renders in the setup-status API).
//
// ActivePluginCount counts enabled payment-category plugins only: reports,
// Telegram and Trustpilot are plugins too but do not let guests pay.
type SetupStatusInput struct {
	BusinessName    string
	AddressCity     string
	DefaultCurrency string
	TableCount      int64
	MenuCategories  int
	MenuItems       int
	StaffCount      int64
	// PendingInvites counts staff invitations that can still be accepted. One is
	// enough for the staff step: the owner has done their part. This matches the
	// Team tab, which counts an invitation as a started team.
	PendingInvites    int64
	ActivePluginCount int64
	// CryptoPluginCount is how many of ActivePluginCount are crypto wallet rails
	// (USDC / cross-chain). Those only let guests pay once a settlement (payout)
	// address exists — both the guest UI and the payment API fail closed without
	// one — so they only complete the payment step together with
	// HasSettlementAddress.
	CryptoPluginCount    int64
	HasSettlementAddress bool
	// QRPreviewed is a persisted business milestone, never inferred from a
	// client event. It is the final first-value setup step.
	QRPreviewed bool
}

// SetupStatus is the derived onboarding progress for a business. It is the single
// source of truth shared by the server onboarding handler (HTTP response) and the
// lifecycle scheduler (setup-summary sentence + first missing step in nudge
// emails).
type SetupStatus struct {
	Input SetupStatusInput

	ProfileDone bool
	TablesDone  bool
	MenuDone    bool
	StaffDone   bool
	PaymentDone bool
	QRPreviewed bool

	HasName     bool
	HasAddress  bool
	HasCurrency bool

	CompletedCount int
	TotalCount     int
	// RequiredCompleted / RequiredTotal count only the steps an owner needs
	// before taking orders, so "2 steps left" never includes optional ones.
	RequiredCompleted int
	RequiredTotal     int
	RequiredDone      bool
	AllDone           bool
}

// ComputeSetupStatusFromInput applies the setup-completion rules to already-fetched
// signals. Required-to-go-live steps are profile + tables + menu (RequiredDone);
// staff and payments round out the five-step total.
func ComputeSetupStatusFromInput(in SetupStatusInput) SetupStatus {
	hasName := strings.TrimSpace(in.BusinessName) != ""
	// City is informational only (P3 2026-07-16): registration marks it
	// optional and nothing in guest ordering consumes it, so it must not gate
	// the required profile step. HasAddress remains in the payload for display.
	hasAddress := strings.TrimSpace(in.AddressCity) != ""
	hasCurrency := strings.TrimSpace(in.DefaultCurrency) != ""
	profileDone := hasName && hasCurrency

	tablesDone := in.TableCount > 0
	menuDone := in.MenuCategories > 0 && in.MenuItems > 0
	staffDone := in.StaffCount > 0 || in.PendingInvites > 0
	// Payment step means "guests can actually pay digitally": a fiat plugin
	// (Stripe etc.) counts on its own; crypto rails count only once the payout
	// wallet is set.
	fiatPluginCount := in.ActivePluginCount - in.CryptoPluginCount
	paymentDone := fiatPluginCount > 0 || (in.CryptoPluginCount > 0 && in.HasSettlementAddress)
	required := []bool{profileDone, tablesDone, menuDone}
	requiredCompleted := countDone(required...)
	requiredDone := requiredCompleted == len(required)
	completed := requiredCompleted + countDone(staffDone, paymentDone)

	return SetupStatus{
		Input:             in,
		ProfileDone:       profileDone,
		TablesDone:        tablesDone,
		MenuDone:          menuDone,
		StaffDone:         staffDone,
		PaymentDone:       paymentDone,
		QRPreviewed:       in.QRPreviewed,
		HasName:           hasName,
		HasAddress:        hasAddress,
		HasCurrency:       hasCurrency,
		CompletedCount:    completed,
		TotalCount:        5,
		RequiredCompleted: requiredCompleted,
		RequiredTotal:     len(required),
		RequiredDone:      requiredDone,
		AllDone:           completed == 5,
	}
}

func countDone(steps ...bool) int {
	done := 0
	for _, step := range steps {
		if step {
			done++
		}
	}
	return done
}

// SetupSignals are the per-domain reads behind the setup status. The setup-status
// API and ComputeSetupStatus share them, so the setup card and the setup emails
// can never count differently.
type SetupSignals struct {
	TableCount     int64
	MenuCategories int
	MenuItems      int
	StaffCount     int64
	// PendingInvites is nil when the lookup failed: unknown, not zero.
	PendingInvites    *int64
	ActivePluginCount int64
	CryptoPluginCount int64
}

// LoadSetupSignals runs one narrow query per domain. The invitation lookup is
// fail-quiet because the staff step is optional; every other error is returned.
func LoadSetupSignals(db *gorm.DB, businessID uint) (SetupSignals, error) {
	var signals SetupSignals

	if err := db.Model(&database.Table{}).
		Where("business_id = ? AND is_active = ?", businessID, true).
		Count(&signals.TableCount).Error; err != nil {
		return SetupSignals{}, err
	}

	var menu database.Menu
	if err := db.Select("categories").
		Where("business_id = ? AND is_active = ?", businessID, true).
		First(&menu).Error; err == nil && menu.Categories != "" {
		// Only the number of dishes matters here, so none of them is decoded.
		var cats []struct {
			Items []struct{} `json:"items"`
		}
		if json.Unmarshal([]byte(menu.Categories), &cats) == nil {
			signals.MenuCategories = len(cats)
			for _, cat := range cats {
				signals.MenuItems += len(cat.Items)
			}
		}
	} else if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return SetupSignals{}, err
	}

	if err := db.Model(&database.Staff{}).
		Where("business_id = ? AND is_active = ?", businessID, true).
		Count(&signals.StaffCount).Error; err != nil {
		return SetupSignals{}, err
	}

	var pendingInvites int64
	if err := db.Model(&database.StaffInvitation{}).
		Where("business_id = ? AND status = ? AND expires_at > ?",
			businessID, database.InvitationStatusPending, time.Now()).
		Count(&pendingInvites).Error; err != nil {
		log.Printf("setup status: pending-invitation lookup failed for business %d: %v", businessID, err)
	} else {
		signals.PendingInvites = &pendingInvites
	}

	var plugins struct {
		Active int64
		Crypto int64
	}
	cryptoRails := []string{PluginNameUSDCPayment, PluginNameCrossChainPayment}
	if err := db.Model(&database.BusinessPlugin{}).
		Select("COALESCE(SUM(CASE WHEN plugins.category = ? THEN 1 ELSE 0 END), 0) AS active, "+
			"COALESCE(SUM(CASE WHEN plugins.name IN ? THEN 1 ELSE 0 END), 0) AS crypto",
			database.PluginCategoryPayment, cryptoRails).
		Joins("JOIN plugins ON plugins.id = business_plugins.plugin_id").
		Where("business_plugins.business_id = ? AND business_plugins.is_enabled = ? AND plugins.is_active = ? AND (plugins.category = ? OR plugins.name IN ?)",
			businessID, true, true, database.PluginCategoryPayment, cryptoRails).
		Scan(&plugins).Error; err != nil {
		return SetupSignals{}, err
	}
	signals.ActivePluginCount = plugins.Active
	signals.CryptoPluginCount = plugins.Crypto

	return signals, nil
}

// ComputeSetupStatus loads the shared signals and derives the status. The
// business read stays a projection, never a full hydration.
func ComputeSetupStatus(businessID uint) (SetupStatus, error) {
	return ComputeSetupStatusWithDB(database.GetDB(), businessID)
}

// ComputeSetupStatusWithDB is ComputeSetupStatus against an explicit database
// handle, for callers that are given one (the operations assistant tools).
func ComputeSetupStatusWithDB(db *gorm.DB, businessID uint) (SetupStatus, error) {
	var biz database.Business
	if err := db.Model(&database.Business{}).
		Select("name", "city", "default_currency", "settlement_addr", "qr_previewed_at").
		Where("id = ?", businessID).
		First(&biz).Error; err != nil {
		return SetupStatus{}, err
	}

	signals, err := LoadSetupSignals(db, businessID)
	if err != nil {
		return SetupStatus{}, err
	}
	var pendingInvites int64
	if signals.PendingInvites != nil {
		pendingInvites = *signals.PendingInvites
	}

	return ComputeSetupStatusFromInput(SetupStatusInput{
		BusinessName:         biz.Name,
		AddressCity:          biz.Address.City,
		DefaultCurrency:      biz.DefaultCurrency,
		TableCount:           signals.TableCount,
		MenuCategories:       signals.MenuCategories,
		MenuItems:            signals.MenuItems,
		StaffCount:           signals.StaffCount,
		PendingInvites:       pendingInvites,
		ActivePluginCount:    signals.ActivePluginCount,
		CryptoPluginCount:    signals.CryptoPluginCount,
		HasSettlementAddress: strings.TrimSpace(biz.SettlementAddr) != "",
		QRPreviewed:          biz.QRPreviewedAt != nil,
	}), nil
}

// MissingRequiredSteps lists the required (go-live) steps that are not yet done,
// in priority order menu → tables → profile (the menu is the single biggest
// blocker to a first order, so it is surfaced first).
func (s SetupStatus) MissingRequiredSteps() []string {
	var missing []string
	if !s.MenuDone {
		missing = append(missing, "menu")
	}
	if !s.TablesDone {
		missing = append(missing, "tables")
	}
	if !s.ProfileDone {
		missing = append(missing, "profile")
	}
	return missing
}

// FirstMissingRequiredStep returns the step to do next, or "" when all required
// steps are complete.
func (s SetupStatus) FirstMissingRequiredStep() string {
	if missing := s.MissingRequiredSteps(); len(missing) > 0 {
		return missing[0]
	}
	return ""
}
