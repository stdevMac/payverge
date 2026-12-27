package database

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/schema/genesis"
)

// statusColumn ties a status-like column to the Go values written to it: every
// string constant in dir (relative to internal/) whose name starts with prefix
// or whose declared type is typ, plus literals the code writes without a
// constant.
type statusColumn struct {
	column   string // table.column
	dir      string
	prefix   string
	typ      string
	literals []string
}

var statusColumns = []statusColumn{
	// Columns with a CHECK list in the baseline.
	{column: "activation_event_outbox.event_name", dir: "activation", typ: "Name"},
	{column: "activation_event_outbox.delivery_status", literals: []string{"pending", "processing", "delivered", "failed"}},
	{column: "ai_spend_reservations.status", dir: "llm", prefix: "Reservation"},
	{column: "businesses.kind", dir: "database", typ: "BusinessKind"},
	{column: "cash_register_movements.movement_type", dir: "database", typ: "CashRegisterMovementType"},
	{column: "cash_register_sessions.status", dir: "database", typ: "CashRegisterSessionStatus"},
	{column: "crypto_payment_quotes.status", dir: "database", typ: "CryptoPaymentQuoteStatus"},
	{column: "email_suppressions.reason", dir: "emails", typ: "SuppressionReason"},
	{column: "fiscal_delivery_tasks.channel", dir: "database", prefix: "FiscalDeliveryChannel"},
	{column: "fiscal_delivery_tasks.status", dir: "database", prefix: "FiscalDeliveryStatus"},
	{column: "marketing_activities.status", dir: "services/marketing", prefix: "ActivityStatus"},
	{column: "missing_translations.status", dir: "database", prefix: "MissingTranslationStatus"},
	{column: "ops_assistant_requests.status", literals: []string{"pending", "processing", "completed", "failed"}},
	{column: "payment_adjustments.kind", dir: "database", typ: "PaymentAdjustmentKind"},
	{column: "report_deliveries.state", dir: "database", typ: "ReportDeliveryState"},
	{column: "restaurant_spaces.measurement_unit", dir: "database", prefix: "SpaceUnit"},
	{column: "restaurant_spaces.status", dir: "database", prefix: "SpaceStatus"},
	{column: "runtime_controls.key", dir: "runtimecontrol", typ: "ControlKey"},
	{column: "space_layout_elements.element_type", dir: "database", prefix: "LayoutElement"},
	{column: "space_scan_sessions.status", dir: "database", prefix: "ScanStatus"},
	{column: "space_scan_uploads.upload_kind", dir: "database", prefix: "ScanUpload"},
	{column: "tables.shape", dir: "database", prefix: "TableShape"},
	{column: "whatsapp_business_devices.status", dir: "database", prefix: "WhatsAppDeviceStatus"},

	// Columns limited only by their length.
	{column: "accounting_categories.entry_type", dir: "database", typ: "AccountingEntryType"},
	{column: "bill_split_shares.mode", dir: "database", typ: "BillSplitMode"},
	{column: "bill_split_shares.status", dir: "database", typ: "BillSplitShareStatus"},
	{column: "business_fiscal_settings.mode", dir: "database", typ: "FiscalMode"},
	{column: "business_milestone_events.milestone_type", dir: "database", typ: "BusinessMilestoneType"},
	{column: "business_milestone_events.status", dir: "database", typ: "BusinessMilestoneStatus"},
	{column: "checklist_runs.status", dir: "database", prefix: "ChecklistRun"},
	{column: "checklist_templates.kind", dir: "database", prefix: "ChecklistKind"},
	{column: "director_proposed_actions.kind", dir: "services/director_actions", typ: "Kind"},
	{column: "director_proposed_actions.status", dir: "database", typ: "DirectorProposalStatus"},
	{column: "email_outbound_sends.message_type", dir: "emails", typ: "MessageType"},
	{column: "email_outbound_sends.status", dir: "emails", prefix: "OutboundStatus"},
	{column: "email_outbox.delivery_status", dir: "database", typ: "CommunicationStatus"},
	{column: "email_outbox.status", dir: "emails", prefix: "OutboxStatus"},
	{column: "escalations.source", dir: "database", typ: "EscalationSource"},
	{column: "fiscal_receipts.status", dir: "database", typ: "FiscalStatus"},
	{column: "marketing_activities.play", dir: "services/marketing", typ: "Play"},
	{column: "payment_refund_destinations.evidence_type", dir: "database", typ: "RefundEvidenceType"},
	{column: "payment_refunds.status", dir: "database", typ: "PaymentRefundStatus"},
	{column: "polls.status", dir: "database", prefix: "PollStatus"},
	{column: "push_subscriptions.principal_type", dir: "database", prefix: "PushPrincipal"},
	{column: "shift_notes.category", dir: "database", prefix: "ShiftNoteCategory"},
	{column: "shoutouts.visibility", dir: "database", prefix: "ShoutoutVisibility"},
}

var (
	baselineTable    = regexp.MustCompile(`(?s)CREATE TABLE public\.(\w+) \(\n(.*?)\n\);`)
	baselineVarchar  = regexp.MustCompile(`(?m)^    "?(\w+)"? character varying\((\d+)\)`)
	baselineEnumList = regexp.MustCompile(`CONSTRAINT \w+ CHECK \(.*?\(?(\w+)\)?(?:::text)? = ANY \(ARRAY\[(.*?)\]\)`)
	sqlLiteral       = regexp.MustCompile(`'([^']*)'`)
)

// baselineColumnRules reads the allowed values of every single-column CHECK
// list and the length of every varchar column from the genesis baseline, which
// is regenerated with each migration.
func baselineColumnRules(schemaSQL string) (allowed map[string]map[string]bool, maxLen map[string]int) {
	allowed, maxLen = map[string]map[string]bool{}, map[string]int{}
	for _, table := range baselineTable.FindAllStringSubmatch(schemaSQL, -1) {
		for _, col := range baselineVarchar.FindAllStringSubmatch(table[2], -1) {
			n, _ := strconv.Atoi(col[2])
			maxLen[table[1]+"."+col[1]] = n
		}
		for _, check := range baselineEnumList.FindAllStringSubmatch(table[2], -1) {
			values := map[string]bool{}
			for _, lit := range sqlLiteral.FindAllStringSubmatch(check[2], -1) {
				values[lit[1]] = true
			}
			allowed[table[1]+"."+check[1]] = values
		}
	}
	return allowed, maxLen
}

// goStatusValues returns the string constants of a statusColumn, by value.
func goStatusValues(t *testing.T, c statusColumn) []string {
	t.Helper()
	values := append([]string(nil), c.literals...)
	if c.dir == "" {
		return values
	}
	files, err := filepath.Glob(filepath.Join("..", filepath.FromSlash(c.dir), "*.go"))
	require.NoError(t, err)
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		src, err := os.ReadFile(file)
		require.NoError(t, err)
		parsed, err := parser.ParseFile(token.NewFileSet(), file, src, parser.SkipObjectResolution)
		require.NoError(t, err)
		for _, decl := range parsed.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				vs := spec.(*ast.ValueSpec)
				declared, _ := vs.Type.(*ast.Ident)
				typed := c.typ != "" && declared != nil && declared.Name == c.typ
				for i, name := range vs.Names {
					if !typed && (c.prefix == "" || !strings.HasPrefix(name.Name, c.prefix)) {
						continue
					}
					if i >= len(vs.Values) {
						continue
					}
					if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
						value, err := strconv.Unquote(lit.Value)
						require.NoError(t, err)
						values = append(values, value)
					}
				}
			}
		}
	}
	return values
}

// SQLite enforces neither the CHECK lists nor the varchar lengths of the
// production schema, so a new status can pass every unit test and still be
// rejected by PostgreSQL. This compares the Go values with the baseline.
func TestStatusValuesFitTheProductionSchema(t *testing.T) {
	allowed, maxLen := baselineColumnRules(genesis.SchemaSQL)

	covered := map[string]bool{}
	for _, c := range statusColumns {
		covered[c.column] = true
		values := goStatusValues(t, c)
		require.NotEmptyf(t, values, "%s: no Go values found, did the constants move?", c.column)
		list, hasList := allowed[c.column]
		limit, hasLimit := maxLen[c.column]
		require.Truef(t, hasList || hasLimit, "%s: not a limited column of the baseline", c.column)
		for _, value := range values {
			if hasList && !list[value] {
				t.Errorf("%s: the code writes %q, which the CHECK constraint rejects; add a migration that allows it", c.column, value)
			}
			if hasLimit && utf8.RuneCountInString(value) > limit {
				t.Errorf("%s: %q is longer than varchar(%d)", c.column, value, limit)
			}
		}
	}
	for column := range allowed {
		if !covered[column] {
			t.Errorf("%s has a CHECK list in the baseline but no entry in statusColumns", column)
		}
	}
}
