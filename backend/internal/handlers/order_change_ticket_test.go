package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	printsvc "github.com/stdevmac/payverge/backend/internal/services/print"
)

func changeTicketJobs(t *testing.T, db *gorm.DB, orderID uint) []database.PrintJob {
	t.Helper()
	var jobs []database.PrintJob
	require.NoError(t, db.Where("order_id = ? AND kind IN ?", orderID,
		[]database.PrintJobKind{database.PrintJobKindVoid, database.PrintJobKindModify}).Order("id").Find(&jobs).Error)
	return jobs
}

func cancelOrder(t *testing.T, orderID uint) {
	t.Helper()
	require.NoError(t, database.UpdateOrderStatus(orderID, database.OrderStatusOrderCancelled, "staff@example.com", "guest left"))
}

// syncBillSnapshot copies the seeded bill_items rows into the JSON snapshot
// that line edits read.
func syncBillSnapshot(t *testing.T, db *gorm.DB, billID uint) {
	t.Helper()
	var items []database.BillItem
	require.NoError(t, db.Where("bill_id = ?", billID).Order("id").Find(&items).Error)
	raw, err := json.Marshal(items)
	require.NoError(t, err)
	require.NoError(t, db.Model(&database.Bill{}).Where("id = ?", billID).Update("items", string(raw)).Error)
}

func TestOrderChangeTicket_CancelQueuesOneVoid(t *testing.T) {
	db, business := setupOrderChangeTicketDB(t)
	addTicketPrinter(t, db, business.ID, "kitchen")
	_, order := seedApprovedOrder(t, db, business, "1", true)

	cancelOrder(t, order.ID)
	cancelOrder(t, order.ID)

	jobs := changeTicketJobs(t, db, order.ID)
	require.Len(t, jobs, 1)
	job := jobs[0]
	require.Equal(t, database.PrintJobKindVoid, job.Kind)
	require.Equal(t, database.PrintJobStatusRouted, job.Status)
	require.Equal(t, "es", job.Language)
	require.Equal(t, "staff@example.com", job.CreatedBy)
	require.NotNil(t, job.PayloadHTML)
	for _, want := range []string{"ANULACIÓN", "2x Milanesa", "Sin sal", "1x Ensalada", "guest left"} {
		require.Contains(t, *job.PayloadHTML, want)
	}

	// The same event delivered again finds its job.
	enqueueOrderChangeTicket(database.OrderTicketChange{
		BusinessID: business.ID, OrderID: order.ID, BillEventID: job.SourceID, OrderCancelled: true,
	})
	require.Len(t, changeTicketJobs(t, db, order.ID), 1)
}

func TestOrderChangeTicket_VoidLinesQueueModifyThenVoid(t *testing.T) {
	db, business := setupOrderChangeTicketDB(t)
	addTicketPrinter(t, db, business.ID, "kitchen")
	bill, order := seedApprovedOrder(t, db, business, "1", true)
	syncBillSnapshot(t, db, bill.ID)

	_, _, err := database.AdjustBillItem(bill.ID, changeTicketLineA, "staff@example.com", nil, true, "wrong dish")
	require.NoError(t, err)
	jobs := changeTicketJobs(t, db, order.ID)
	require.Len(t, jobs, 1)
	require.Equal(t, database.PrintJobKindModify, jobs[0].Kind)
	require.NotNil(t, jobs[0].PayloadHTML)
	require.Contains(t, *jobs[0].PayloadHTML, "2x Milanesa")
	require.Contains(t, *jobs[0].PayloadHTML, "1x Ensalada")

	_, _, err = database.AdjustBillItem(bill.ID, changeTicketLineB, "staff@example.com", nil, true, "wrong dish")
	require.NoError(t, err)
	jobs = changeTicketJobs(t, db, order.ID)
	require.Len(t, jobs, 2)
	require.Equal(t, database.PrintJobKindVoid, jobs[1].Kind)
	require.NotNil(t, jobs[1].PayloadHTML)
	require.Contains(t, *jobs[1].PayloadHTML, "1x Ensalada")
	require.NotContains(t, *jobs[1].PayloadHTML, "Milanesa")
}

func TestOrderChangeTicket_NotQueuedWhenTheKitchenHasNothing(t *testing.T) {
	for _, tc := range []struct {
		name     string
		ticketed bool
		printer  func(*testing.T, *gorm.DB, uint)
	}{
		{"no printer", true, func(*testing.T, *gorm.DB, uint) {}},
		{"disabled printer", true, func(t *testing.T, db *gorm.DB, businessID uint) {
			addTicketPrinter(t, db, businessID, "kitchen")
			require.NoError(t, db.Model(&database.Printer{}).Where("business_id = ?", businessID).Update("enabled", false).Error)
		}},
		{"only a bill printer", true, func(t *testing.T, db *gorm.DB, businessID uint) { addTicketPrinter(t, db, businessID, "bill") }},
		{"order never sent", false, func(t *testing.T, db *gorm.DB, businessID uint) { addTicketPrinter(t, db, businessID, "kitchen") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, business := setupOrderChangeTicketDB(t)
			tc.printer(t, db, business.ID)
			_, order := seedApprovedOrder(t, db, business, "1", tc.ticketed)
			cancelOrder(t, order.ID)
			require.Empty(t, changeTicketJobs(t, db, order.ID))
		})
	}
}

func TestOrderChangeTicket_FailureDoesNotFailTheCancel(t *testing.T) {
	db, business := setupOrderChangeTicketDB(t)
	addTicketPrinter(t, db, business.ID, "kitchen")
	_, order := seedApprovedOrder(t, db, business, "1", true)
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("test:fail_print_job", func(tx *gorm.DB) {
		if tx.Statement.Table == "print_jobs" {
			_ = tx.AddError(errors.New("queue is down"))
		}
	}))
	cancelOrder(t, order.ID)
	var reloaded database.Order
	require.NoError(t, db.First(&reloaded, order.ID).Error)
	require.Equal(t, database.OrderStatusOrderCancelled, reloaded.Status)
}

func TestOrderChangeTicket_NoServiceIsANoOp(t *testing.T) {
	db, business := setupOrderChangeTicketDB(t)
	addTicketPrinter(t, db, business.ID, "kitchen")
	_, order := seedApprovedOrder(t, db, business, "1", true)
	SetSharedPrintService(nil)
	cancelOrder(t, order.ID)
	require.Empty(t, changeTicketJobs(t, db, order.ID))
}

// The cancel path is shared with venues that never print, so its extra cost
// there is pinned to one COUNT, and the ticket render reads no full rows.
func TestOrderChangeTicket_AccessShape(t *testing.T) {
	run := func(t *testing.T, printer bool) []string {
		db, business := setupOrderChangeTicketDB(t)
		if printer {
			addTicketPrinter(t, db, business.ID, "kitchen")
		}
		_, order := seedApprovedOrder(t, db, business, "1", true)
		var event database.BillHistoryEvent
		service := sharedPrintService
		SetSharedPrintService(nil)
		cancelOrder(t, order.ID)
		SetSharedPrintService(service)
		require.NoError(t, db.Where("order_id = ?", order.ID).First(&event).Error)

		var queries []string
		record := func(tx *gorm.DB) { queries = append(queries, strings.ToLower(tx.Statement.SQL.String())) }
		require.NoError(t, db.Callback().Query().After("gorm:query").Register("test:record", record))
		enqueueOrderChangeTicket(database.OrderTicketChange{
			BusinessID: business.ID, OrderID: order.ID, BillEventID: event.ID, OrderCancelled: true,
		})
		return queries
	}

	t.Run("no printer", func(t *testing.T) {
		queries := run(t, false)
		require.Len(t, queries, 1, "%v", queries)
		require.Contains(t, queries[0], "count(*)")
		require.Contains(t, queries[0], "printers")
	})
	t.Run("ticketed", func(t *testing.T) {
		for _, q := range run(t, true) {
			for _, table := range []string{"orders", "bills", "businesses", "tables", "bill_history_events"} {
				require.NotContains(t, q, "select * from `"+table+"`")
			}
		}
	})
}

func setKitchenJob(t *testing.T, db *gorm.DB, orderID uint, updates map[string]interface{}) {
	t.Helper()
	require.NoError(t, db.Model(&database.PrintJob{}).
		Where("order_id = ? AND kind = ?", orderID, database.PrintJobKindKitchen).Updates(updates).Error)
}

func kitchenJobStatus(t *testing.T, db *gorm.DB, orderID uint) database.PrintJobStatus {
	t.Helper()
	var job database.PrintJob
	require.NoError(t, db.Where("order_id = ? AND kind = ?", orderID, database.PrintJobKindKitchen).First(&job).Error)
	return job.Status
}

func TestOrderChangeTicket_CancelStopsAnUnprintedKitchenTicket(t *testing.T) {
	cancelWhole := func(t *testing.T, _ uint, orderID uint) { cancelOrder(t, orderID) }
	voidEveryLine := func(t *testing.T, billID uint, _ uint) {
		for _, line := range []string{changeTicketLineA, changeTicketLineB} {
			_, _, err := database.AdjustBillItem(billID, line, "staff@example.com", nil, true, "wrong dish")
			require.NoError(t, err)
		}
	}
	for _, tc := range []struct {
		from     database.PrintJobStatus
		attempts int
		want     database.PrintJobStatus
		void     bool
	}{
		{database.PrintJobStatusPending, 0, database.PrintJobStatusCancelled, false},
		{database.PrintJobStatusRouted, 0, database.PrintJobStatusCancelled, false},
		{database.PrintJobStatusFailedRetryable, 0, database.PrintJobStatusCancelled, false},
		// The queue gave up without ever finding a printer.
		{database.PrintJobStatusFailedPermanent, 0, database.PrintJobStatusCancelled, false},
		// A printer took it once, so paper may have come out.
		{database.PrintJobStatusRouted, 1, database.PrintJobStatusCancelled, true},
		{database.PrintJobStatusPrinting, 0, database.PrintJobStatusPrinting, true},
		{database.PrintJobStatusPrinted, 0, database.PrintJobStatusPrinted, true},
	} {
		for name, change := range map[string]func(*testing.T, uint, uint){"cancel": cancelWhole, "void every line": voidEveryLine} {
			t.Run(fmt.Sprintf("%s/%s/%d", name, tc.from, tc.attempts), func(t *testing.T) {
				db, business := setupOrderChangeTicketDB(t)
				addTicketPrinter(t, db, business.ID, "kitchen")
				bill, order := seedApprovedOrder(t, db, business, "1", true)
				syncBillSnapshot(t, db, bill.ID)
				job := map[string]interface{}{"status": tc.from, "attempt_count": tc.attempts}
				if tc.from == database.PrintJobStatusFailedPermanent {
					job["printer_id"] = nil
				}
				setKitchenJob(t, db, order.ID, job)

				change(t, bill.ID, order.ID)

				require.Equal(t, tc.want, kitchenJobStatus(t, db, order.ID))
				live := 0
				for _, job := range changeTicketJobs(t, db, order.ID) {
					if job.Status != database.PrintJobStatusCancelled && job.Kind == database.PrintJobKindVoid {
						live++
					}
					if !tc.void {
						require.Equal(t, database.PrintJobStatusCancelled, job.Status, "nothing is left to print")
					}
				}
				if tc.void {
					require.Equal(t, 1, live)
				}
			})
		}
	}
}

// The queued ticket still lists the removed dish, so the change ticket has to
// follow it.
func TestOrderChangeTicket_LineVoidKeepsAQueuedKitchenTicket(t *testing.T) {
	db, business := setupOrderChangeTicketDB(t)
	addTicketPrinter(t, db, business.ID, "kitchen")
	bill, order := seedApprovedOrder(t, db, business, "1", true)
	syncBillSnapshot(t, db, bill.ID)
	setKitchenJob(t, db, order.ID, map[string]interface{}{"status": database.PrintJobStatusRouted})

	_, _, err := database.AdjustBillItem(bill.ID, changeTicketLineA, "staff@example.com", nil, true, "wrong dish")
	require.NoError(t, err)
	require.Equal(t, database.PrintJobStatusRouted, kitchenJobStatus(t, db, order.ID))
	require.Len(t, changeTicketJobs(t, db, order.ID), 1)
}

// The kitchen tablet put the ticket on paper and went silent before anyone
// confirmed it. Another station's poll then returned the job to the queue.
func TestOrderChangeTicket_CancelAfterAnExpiredBrowserLeasePrintsAVoid(t *testing.T) {
	db, business := setupOrderChangeTicketDB(t)
	addTicketPrinter(t, db, business.ID, "kitchen")
	addTicketPrinter(t, db, business.ID, "bill")
	_, order := seedApprovedOrder(t, db, business, "1", true)
	var kitchen, counter database.Printer
	require.NoError(t, db.Where("business_id = ? AND role = ?", business.ID, "kitchen").First(&kitchen).Error)
	require.NoError(t, db.Where("business_id = ? AND role = ?", business.ID, "bill").First(&counter).Error)
	setKitchenJob(t, db, order.ID, map[string]interface{}{"status": database.PrintJobStatusRouted, "printer_id": kitchen.ID})
	queue, ctx, now := printsvc.NewQueue(db), context.Background(), time.Now()
	job, err := queue.ClaimBrowserJobForPrinter(ctx, business.ID, kitchen.ID, "tablet", now, 45*time.Second)
	require.NoError(t, err)
	require.NotNil(t, job)
	require.NoError(t, queue.MarkPresented(ctx, job.ID, "tablet", now))
	_, err = queue.ClaimBrowserJobForPrinter(ctx, business.ID, counter.ID, "counter", now.Add(time.Minute), 45*time.Second)
	require.NoError(t, err)

	cancelOrder(t, order.ID)

	require.Equal(t, database.PrintJobStatusCancelled, kitchenJobStatus(t, db, order.ID))
	jobs := changeTicketJobs(t, db, order.ID)
	require.Len(t, jobs, 1)
	require.Equal(t, database.PrintJobKindVoid, jobs[0].Kind)
}

func TestOrderChangeTicket_LowerQuantityQueuesOneModify(t *testing.T) {
	db, business := setupOrderChangeTicketDB(t)
	addTicketPrinter(t, db, business.ID, "kitchen")
	bill, order := seedApprovedOrder(t, db, business, "1", true)
	syncBillSnapshot(t, db, bill.ID)

	quantity := 1
	_, _, err := database.AdjustBillItem(bill.ID, changeTicketLineA, "staff@example.com", &quantity, false, "")
	require.NoError(t, err)
	jobs := changeTicketJobs(t, db, order.ID)
	require.Len(t, jobs, 1)
	require.Equal(t, database.PrintJobKindModify, jobs[0].Kind)
	require.NotNil(t, jobs[0].PayloadHTML)
	// One of the two is off, one is left.
	require.Equal(t, 2, strings.Count(*jobs[0].PayloadHTML, "1x Milanesa"))
	require.Contains(t, *jobs[0].PayloadHTML, "1x Ensalada")
}
