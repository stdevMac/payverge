package ar

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/fiscal"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// fakeAuthority numbers vouchers per point of sale and type, as ARCA does for
// one environment and issuer.
type fakeAuthority struct {
	name     string
	vouchers map[string]*CompConsultarResponse
	last     map[string]int64
	requests int
	// loseResponses makes the next requests fail after the voucher is authorized.
	loseResponses int
	consultErr    error
}

func newFakeAuthority(name string) *fakeAuthority {
	return &fakeAuthority{name: name, vouchers: map[string]*CompConsultarResponse{}, last: map[string]int64{}}
}

func (f *fakeAuthority) Dummy(context.Context) error        { return nil }
func (f *fakeAuthority) Authenticate(context.Context) error { return nil }
func (f *fakeAuthority) LastAuthorized(_ context.Context, p WSFEPayload) (int64, error) {
	return f.last[fmt.Sprintf("%d-%d", p.ReceiptTypeCode, p.PointOfSale)], nil
}

func (f *fakeAuthority) RequestCAE(_ context.Context, p WSFEPayload, n int64) (*CAEResponse, error) {
	f.requests++
	cae := fmt.Sprintf("%s%012d", f.name, f.requests)
	f.last[fmt.Sprintf("%d-%d", p.ReceiptTypeCode, p.PointOfSale)] = n
	f.vouchers[encodeProviderReceiptID(int64(p.ReceiptTypeCode), int64(p.PointOfSale), n)] = &CompConsultarResponse{
		Resultado: "A", CAE: cae, ReceiptNumber: n, IssueDate: time.Now(),
		ImpTotal:    fmt.Sprintf("%.2f", float64(p.TotalCents)/100),
		ImpNeto:     fmt.Sprintf("%.2f", float64(p.NetCents)/100),
		ImpIVA:      fmt.Sprintf("%.2f", float64(p.VATCents)/100),
		ImpOpEx:     fmt.Sprintf("%.2f", float64(p.OpExCents)/100),
		AlicuotaIDs: []int{p.IVAAlicuotaID},
	}
	if f.loseResponses > 0 {
		f.loseResponses--
		f.consultErr = errors.New("connection reset")
		return nil, errors.New("connection reset")
	}
	return &CAEResponse{ReceiptNumber: n, CAE: cae, CAEExpiresAt: time.Now().Add(240 * time.Hour)}, nil
}

func (f *fakeAuthority) CompConsultar(_ context.Context, _, pos, typ, n int64) (*CompConsultarResponse, error) {
	if err := f.consultErr; err != nil {
		f.consultErr = nil
		return nil, err
	}
	if v := f.vouchers[encodeProviderReceiptID(typ, pos, n)]; v != nil {
		return v, nil
	}
	missing := &CompConsultarResponse{}
	missing.Errors = append(missing.Errors, struct {
		Code int
		Msg  string
	}{afipVoucherNotFoundCode, "no existen datos"})
	return missing, nil
}

// issuerVenue is a venue whose setup can move between authorities.
type issuerVenue struct {
	t           *testing.T
	db          *gorm.DB
	svc         *fiscal.Service
	authorities map[string]*fakeAuthority
	settings    database.BusinessFiscalSettings
	bills       uint
}

func (v *issuerVenue) Build(_ context.Context, s *database.BusinessFiscalSettings) (fiscal.Provider, error) {
	cuit, err := parseFixedDigits(s.TaxID, 11)
	if err != nil {
		return nil, err
	}
	return NewProvider(v.authorities[s.Environment+s.TaxID], cuit), nil
}

const issuerA, issuerB = "20123456789", "30711111114"

func newIssuerVenue(t *testing.T) *issuerVenue {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&database.Business{}, &database.Bill{}, &database.BusinessFiscalSettings{},
		&database.FiscalReceipt{}, &database.FiscalJob{}, &database.FiscalDeliveryTask{}))
	// As in migration 000002.
	require.NoError(t, db.Exec(`CREATE UNIQUE INDEX idx_fiscal_receipts_unique_document ON fiscal_receipts
		(business_id, country, provider, COALESCE(environment, ''), COALESCE(issuer_tax_id, ''), receipt_type, receipt_number, COALESCE(provider_receipt_id, ''))
		WHERE receipt_number IS NOT NULL`).Error)
	require.NoError(t, db.Create(&database.Business{ID: 1, BusinessId: "b1", Name: "Cafe", OwnerAddress: "0x1", DefaultCurrency: "ARS"}).Error)
	pos := 1
	v := &issuerVenue{t: t, db: db, authorities: map[string]*fakeAuthority{
		"sandbox" + issuerA:    newFakeAuthority("11"),
		"production" + issuerA: newFakeAuthority("22"),
		"production" + issuerB: newFakeAuthority("33"),
	}, settings: database.BusinessFiscalSettings{
		BusinessID: 1, Country: "AR", Provider: "arca", Mode: database.FiscalModeManual,
		Environment: "sandbox", TaxID: issuerA, TaxCondition: "responsable_inscripto", PointOfSale: &pos,
	}}
	require.NoError(t, db.Create(&v.settings).Error)
	v.svc = fiscal.NewService(db, nil).WithProviderFactory(v)
	return v
}

func (v *issuerVenue) setup(environment, taxID string, pos int) {
	v.t.Helper()
	v.settings.Environment, v.settings.TaxID, v.settings.PointOfSale = environment, taxID, &pos
	require.NoError(v.t, v.db.Save(&v.settings).Error)
}

func (v *issuerVenue) newJob() database.FiscalJob {
	v.t.Helper()
	v.bills++
	require.NoError(v.t, v.db.Create(&database.Bill{ID: v.bills, BusinessID: 1, BillNumber: fmt.Sprint("B", v.bills),
		Items: "[]", Status: database.BillStatusPaid, TotalAmount: 12100, PaidAmount: 12100}).Error)
	owner := "w"
	job := database.FiscalJob{BusinessID: 1, SettingsID: v.settings.ID, BillID: v.bills, Action: fiscal.ActionIssueReceipt,
		IdempotencyKey: fmt.Sprint("issue-", v.bills), Status: database.FiscalStatusPending, LockedBy: &owner}
	require.NoError(v.t, v.db.Create(&job).Error)
	return job
}

func (v *issuerVenue) run(job database.FiscalJob) *fiscal.JobOutcome {
	v.t.Helper()
	require.NoError(v.t, v.db.First(&job, job.ID).Error)
	outcome, err := v.svc.ProcessClaimedJob(context.Background(), job)
	require.NoError(v.t, err)
	return outcome
}

func (v *issuerVenue) issue() database.FiscalReceipt {
	v.t.Helper()
	outcome := v.run(v.newJob())
	require.Equal(v.t, database.FiscalStatusAuthorized, outcome.TerminalStatus, "%+v", outcome)
	var receipt database.FiscalReceipt
	require.NoError(v.t, v.db.First(&receipt, *outcome.ReceiptID).Error)
	return receipt
}

// forgetIssuer makes the stored rows look as if an earlier version wrote them.
func (v *issuerVenue) forgetIssuer() {
	v.t.Helper()
	require.NoError(v.t, v.db.Exec("UPDATE fiscal_receipts SET environment = NULL, issuer_tax_id = NULL").Error)
	require.NoError(v.t, v.db.Exec("UPDATE fiscal_jobs SET attempted_environment = NULL, attempted_issuer_tax_id = NULL").Error)
}

func TestIssue_NumberOneAgainAfterChangeOfSetup(t *testing.T) {
	for name, move := range map[string]struct {
		environment, taxID string
		pos                int
	}{
		"second point of sale":  {"sandbox", issuerA, 2},
		"sandbox to production": {"production", issuerA, 1},
	} {
		for _, legacy := range []bool{false, true} {
			t.Run(fmt.Sprint(name, " legacy=", legacy), func(t *testing.T) {
				v := newIssuerVenue(t)
				first := v.issue()
				require.Equal(t, "6-1-1", *first.ProviderReceiptID)
				if legacy {
					v.forgetIssuer()
				}
				v.setup(move.environment, move.taxID, move.pos)
				authority := v.authorities[move.environment+move.taxID]
				before := authority.requests

				second := v.issue()
				require.Equal(t, "1", *second.ReceiptNumber)
				require.Equal(t, move.environment, *second.Environment)
				require.Equal(t, move.taxID, *second.IssuerTaxID)
				require.Equal(t, 1, authority.requests-before)
			})
		}
	}
}

// The answer to the first production invoice is lost. The retry must adopt it,
// although the sandbox receipt has the same number.
func TestIssue_LostAnswerIsAdoptedAlthoughTheTestInvoiceHasItsNumber(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(fmt.Sprint("legacy=", legacy), func(t *testing.T) {
			v := newIssuerVenue(t)
			require.Equal(t, "6-1-1", *v.issue().ProviderReceiptID)
			v.setup("production", issuerA, 1)
			production := v.authorities["production"+issuerA]
			production.loseResponses = 1
			job := v.newJob()
			require.True(t, v.run(job).Retryable)
			if legacy {
				v.forgetIssuer()
			}

			outcome := v.run(job)
			require.Equal(t, database.FiscalStatusAuthorized, outcome.TerminalStatus, "%+v", outcome)
			require.Equal(t, 1, production.requests, "one bill gets one legal invoice")
		})
	}
}

// Each job recorded a number whose answer was lost, and then the setup changed.
func TestIssue_AttemptUnderAnEarlierSetup(t *testing.T) {
	lost := func(t *testing.T, environment string) (*issuerVenue, database.FiscalJob) {
		v := newIssuerVenue(t)
		v.setup(environment, issuerA, 1)
		v.authorities[environment+issuerA].loseResponses = 1
		job := v.newJob()
		require.True(t, v.run(job).Retryable)
		return v, job
	}

	t.Run("a test voucher is forgotten", func(t *testing.T) {
		v, job := lost(t, "sandbox")
		v.setup("production", issuerA, 1)
		outcome := v.run(job)
		require.Equal(t, database.FiscalStatusAuthorized, outcome.TerminalStatus, "%+v", outcome)
		require.Equal(t, 1, v.authorities["production"+issuerA].requests)
	})
	t.Run("a legal one stops for a person", func(t *testing.T) {
		v, job := lost(t, "production")
		v.setup("production", issuerB, 1)
		outcome := v.run(job)
		require.Equal(t, database.FiscalStatusFailedPermanent, outcome.TerminalStatus)
		require.Equal(t, "attempt_under_other_issuer", outcome.ErrorCode)
		require.Zero(t, v.authorities["production"+issuerB].requests)

		v.setup("production", issuerA, 1)
		require.Equal(t, database.FiscalStatusAuthorized, v.run(job).TerminalStatus, "with the earlier setup it is adopted")
		require.Equal(t, 1, v.authorities["production"+issuerA].requests)
	})
	t.Run("an unknown one stops for a person", func(t *testing.T) {
		v, job := lost(t, "production")
		v.forgetIssuer()
		v.setup("production", issuerB, 1)
		outcome := v.run(job)
		require.Equal(t, database.FiscalStatusFailedPermanent, outcome.TerminalStatus, "%+v", outcome)
		require.Zero(t, v.authorities["production"+issuerB].requests)
	})
}

func (v *issuerVenue) credit(original database.FiscalReceipt) *fiscal.JobOutcome {
	v.t.Helper()
	owner := "w"
	job := database.FiscalJob{BusinessID: 1, SettingsID: v.settings.ID, BillID: original.BillID, ReceiptID: &original.ID,
		Action: fiscal.ActionCreditNote, IdempotencyKey: fmt.Sprint("credit-", original.ID), LockedBy: &owner}
	require.NoError(v.t, v.db.Create(&job).Error)
	return v.run(job)
}

func TestCreditNote_OnlyForAnInvoiceOfTheCurrentIssuer(t *testing.T) {
	t.Run("test invoice", func(t *testing.T) {
		v := newIssuerVenue(t)
		original := v.issue()
		v.setup("production", issuerA, 1)
		require.Equal(t, "test_invoice", v.credit(original).ErrorCode)
		require.Zero(t, v.authorities["production"+issuerA].requests)
	})
	t.Run("other issuer", func(t *testing.T) {
		v := newIssuerVenue(t)
		v.setup("production", issuerA, 1)
		original := v.issue()
		v.setup("production", issuerB, 1)
		require.Equal(t, "invoice_under_other_issuer", v.credit(original).ErrorCode)
	})
	t.Run("old invoice whose number is another voucher now", func(t *testing.T) {
		v := newIssuerVenue(t)
		original := v.issue()
		v.forgetIssuer()
		require.NoError(t, v.db.First(&original, original.ID).Error)
		v.setup("production", issuerA, 1)
		v.issue()
		outcome := v.credit(original)
		require.Equal(t, database.FiscalStatusFailedPermanent, outcome.TerminalStatus, "%+v", outcome)
		require.Equal(t, 1, v.authorities["production"+issuerA].requests, "only the other bill's invoice")
	})
	t.Run("old invoice of the current issuer", func(t *testing.T) {
		v := newIssuerVenue(t)
		original := v.issue()
		v.forgetIssuer()
		outcome := v.credit(original)
		require.Equal(t, database.FiscalStatusAuthorized, outcome.TerminalStatus, "%+v", outcome)
	})
}

func TestStatusCheck_OnlyUnderTheIssuerOfTheVoucher(t *testing.T) {
	check := func(v *issuerVenue, receipt database.FiscalReceipt) *fiscal.JobOutcome {
		require.NoError(v.t, v.db.Exec("UPDATE fiscal_receipts SET status = 'failed_retryable', raw_request = NULL WHERE id = ?", receipt.ID).Error)
		job := database.FiscalJob{BusinessID: 1, SettingsID: v.settings.ID, BillID: receipt.BillID, ReceiptID: &receipt.ID,
			Action: fiscal.ActionStatusCheck, IdempotencyKey: "check"}
		require.NoError(v.t, v.db.Create(&job).Error)
		return v.run(job)
	}
	for _, legacy := range []bool{false, true} {
		t.Run(fmt.Sprint("setup changed, legacy=", legacy), func(t *testing.T) {
			v := newIssuerVenue(t)
			receipt := v.issue()
			if legacy {
				v.forgetIssuer()
			}
			v.setup("production", issuerA, 1)
			require.Equal(t, "receipt_under_other_issuer", check(v, receipt).ErrorCode)
		})
	}
	t.Run("same setup, keeps the declared split", func(t *testing.T) {
		v := newIssuerVenue(t)
		receipt := v.issue()
		require.Equal(t, database.FiscalStatusAuthorized, check(v, receipt).TerminalStatus)
		var got database.FiscalReceipt
		require.NoError(t, v.db.First(&got, receipt.ID).Error)
		require.Equal(t, receipt.RawRequest, got.RawRequest)
		require.NotEmpty(t, got.RawRequest)
	})
}
