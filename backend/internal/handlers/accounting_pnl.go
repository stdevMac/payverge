package handlers

import (
	"encoding/csv"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/stdevmac/payverge/backend/internal/accounting"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/reporting"
	"github.com/stdevmac/payverge/backend/internal/server"
	"github.com/stdevmac/payverge/backend/internal/services/foodcost"

	"github.com/gin-gonic/gin"
)

// ProfitLossLine is one category line on the statement (dollars on the wire).
type ProfitLossLine struct {
	Category string  `json:"category"`
	Amount   float64 `json:"amount"`
}

// ProfitLossPeriod is one window of the P&L statement.
type ProfitLossPeriod struct {
	StartDate             time.Time        `json:"start_date"`
	EndDate               time.Time        `json:"end_date"`
	Currency              string           `json:"currency"`
	Revenue               float64          `json:"revenue"` // recognized platform payments (GetSummary.auto_income)
	OtherIncome           float64          `json:"other_income"`
	OtherIncomeByCategory []ProfitLossLine `json:"other_income_by_category"`
	COGS                  float64          `json:"cogs"`
	Labor                 float64          `json:"labor"` // paid payroll total (GetSummary.payroll_total)
	Opex                  float64          `json:"opex"`
	OpexByCategory        []ProfitLossLine `json:"opex_by_category"`
	Net                   float64          `json:"net"`
}

// ProfitLossStatement is the full response; Previous is set when compare=prev.
type ProfitLossStatement struct {
	Current  ProfitLossPeriod  `json:"current"`
	Previous *ProfitLossPeriod `json:"previous,omitempty"`
	Delta    *ProfitLossDelta  `json:"delta,omitempty"`
}

// ProfitLossDelta is current − previous for headline totals.
type ProfitLossDelta struct {
	Revenue     float64 `json:"revenue"`
	OtherIncome float64 `json:"other_income"`
	COGS        float64 `json:"cogs"`
	Labor       float64 `json:"labor"`
	Opex        float64 `json:"opex"`
	Net         float64 `json:"net"`
}

// ComposeProfitLoss builds a P&L period from a GetSummary result + food-cost COGS.
// Pure of I/O so access-shape tests can assert composition without HTTP.
//
// COGS here is the recipe-based ESTIMATE from foodcost (ingredient usage priced
// from recipes × sales), NOT purchases. Manual "inventory" expense entries are
// deliberately kept as a separate opex line: they are a cash-purchases ledger,
// a different basis that must not be netted against the estimate. An operator
// logging both will see both lines — the FE statement labels COGS as estimated
// so the distinction is visible rather than silently merged.
func ComposeProfitLoss(summary *accounting.Summary, cogsDollars float64) ProfitLossPeriod {
	if summary == nil {
		return ProfitLossPeriod{}
	}
	otherLines := make([]ProfitLossLine, 0, len(summary.IncomeBreakdown))
	for _, c := range summary.IncomeBreakdown {
		otherLines = append(otherLines, ProfitLossLine{Category: c.Category, Amount: c.Total})
	}
	opexLines := make([]ProfitLossLine, 0, len(summary.ExpenseBreakdown))
	for _, c := range summary.ExpenseBreakdown {
		opexLines = append(opexLines, ProfitLossLine{Category: c.Category, Amount: c.Total})
	}
	net := summary.AutoIncomeTotal + summary.ManualIncomeTotal - cogsDollars - summary.PayrollTotal - summary.ExpenseTotal
	return ProfitLossPeriod{
		StartDate:             summary.StartDate,
		EndDate:               summary.EndDate,
		Currency:              summary.Currency,
		Revenue:               summary.AutoIncomeTotal,
		OtherIncome:           summary.ManualIncomeTotal,
		OtherIncomeByCategory: otherLines,
		COGS:                  cogsDollars,
		Labor:                 summary.PayrollTotal,
		Opex:                  summary.ExpenseTotal,
		OpexByCategory:        opexLines,
		Net:                   net,
	}
}

// previousPeriodWindow returns the immediately preceding window of the same
// CALENDAR-DAY length, re-derived on business-local day boundaries (midnight or
// the venue's service-day cutoff). Subtracting the raw UTC duration instead would
// skew the boundary by an hour whenever the prior window crosses a DST transition.
func previousPeriodWindow(start, end time.Time, loc *time.Location) (time.Time, time.Time) {
	prior := reporting.PriorWindow(reporting.Window{Start: start, End: end, Label: "custom", Loc: loc})
	return prior.Start, start
}

func (h *AccountingHandler) buildProfitLossPeriod(business *database.Business, start, end time.Time) (ProfitLossPeriod, error) {
	businessID := business.ID
	entriesStart, entriesEnd := calendarDateRange(start, end, business)
	summary, err := h.accounting.GetSummaryWithEntryDates(businessID, start, end, entriesStart, entriesEnd)
	if err != nil {
		return ProfitLossPeriod{}, err
	}
	calc := foodcost.NewCalculator(h.db, h.businessAnalytics(business))
	report, err := calc.AnalyzeWindow(businessID, start, end)
	if err != nil {
		// A cost of goods of 0 would overstate the result without a word.
		return ProfitLossPeriod{}, fmt.Errorf("cost of goods: %w", err)
	}
	return ComposeProfitLoss(summary, report.EstimatedCOGS), nil
}

// GetProfitLoss handles GET /accounting/profit-loss?start&end[&compare=prev].
func (h *AccountingHandler) GetProfitLoss(c *gin.Context) {
	_, business, ok := h.loadBusiness(c)
	if !ok {
		return
	}
	start, end, ok := parseDateRange(c, business)
	if !ok {
		return
	}

	current, err := h.buildProfitLossPeriod(business, start, end)
	if err != nil {
		log.Printf("accounting: profit & loss of business %d failed: %v", business.ID, err)
		server.RespondWithError(c, http.StatusInternalServerError, server.ErrCodeInternal, "Failed to compute profit & loss")
		return
	}

	stmt := ProfitLossStatement{Current: current}
	if strings.EqualFold(strings.TrimSpace(c.Query("compare")), "prev") {
		prevStart, prevEnd := previousPeriodWindow(start, end, resolveBusinessLocation(business))
		prev, perr := h.buildProfitLossPeriod(business, prevStart, prevEnd)
		if perr != nil {
			log.Printf("accounting: profit & loss of business %d failed: %v", business.ID, perr)
			server.RespondWithError(c, http.StatusInternalServerError, server.ErrCodeInternal, "Failed to compute prior-period profit & loss")
			return
		}
		stmt.Previous = &prev
		stmt.Delta = &ProfitLossDelta{
			Revenue:     current.Revenue - prev.Revenue,
			OtherIncome: current.OtherIncome - prev.OtherIncome,
			COGS:        current.COGS - prev.COGS,
			Labor:       current.Labor - prev.Labor,
			Opex:        current.Opex - prev.Opex,
			Net:         current.Net - prev.Net,
		}
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "data": stmt})
}

// ExportProfitLossCSV handles GET /accounting/profit-loss/export.csv.
func (h *AccountingHandler) ExportProfitLossCSV(c *gin.Context) {
	_, business, ok := h.loadBusiness(c)
	if !ok {
		return
	}
	start, end, ok := parseDateRange(c, business)
	if !ok {
		return
	}
	current, err := h.buildProfitLossPeriod(business, start, end)
	if err != nil {
		log.Printf("accounting: profit & loss of business %d failed: %v", business.ID, err)
		server.RespondWithError(c, http.StatusInternalServerError, server.ErrCodeInternal, "Failed to export profit & loss")
		return
	}

	categoryLabel := h.customCategoryLabels(business.ID)
	c.Header("Content-Type", "text/csv; charset=utf-8")
	// The days of the venue; end is the first moment after the last one.
	day := func(at time.Time) string {
		return reporting.ServiceDayStart(at, resolveBusinessLocation(business), business.ServiceDayStartMinute).Format("2006-01-02")
	}
	c.Header("Content-Disposition", fmt.Sprintf(
		`attachment; filename="profit-loss-%s-%s.csv"`, day(start), day(end.Add(-time.Nanosecond)),
	))
	w := csv.NewWriter(c.Writer)
	// #930: headers follow the operator locale like every other accounting
	// export; the section/category values below stay machine keys.
	_ = w.Write(profitLossCSVHeaders(resolveExportLang(c)))
	writePLCSV := func(section, category string, amount float64) {
		_ = w.Write([]string{section, category, fmt.Sprintf("%.2f", amount), current.Currency})
	}
	writePLCSV("revenue", "recognized_payments", current.Revenue)
	for _, line := range current.OtherIncomeByCategory {
		writePLCSV("other_income", categoryLabel(database.AccountingEntryTypeIncome, line.Category), line.Amount)
	}
	writePLCSV("other_income", "_total", current.OtherIncome)
	writePLCSV("cogs", "estimated_food_cost", current.COGS)
	writePLCSV("labor", "paid_payroll", current.Labor)
	for _, line := range current.OpexByCategory {
		writePLCSV("opex", categoryLabel(database.AccountingEntryTypeExpense, line.Category), line.Amount)
	}
	writePLCSV("opex", "_total", current.Opex)
	writePLCSV("net", "net_profit_loss", current.Net)
	w.Flush()
}
