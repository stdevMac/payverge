package print

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func (f changeFixture) namedPrinter(t *testing.T, name string) database.Printer {
	t.Helper()
	p := database.Printer{
		BusinessID: f.business.ID, Name: name, Role: "kitchen", Transport: "browser", PaperWidthMM: 80, Enabled: true,
	}
	require.NoError(t, f.db.Create(&p).Error)
	return p
}

func (f changeFixture) disable(t *testing.T, id uint) {
	t.Helper()
	require.NoError(t, f.db.Model(&database.Printer{}).Where("id = ?", id).Update("enabled", false).Error)
}

func (f changeFixture) kitchenTicket(t *testing.T) *database.PrintJob {
	t.Helper()
	job, err := f.svc.Enqueue(context.Background(), EnqueueParams{
		BusinessID: f.business.ID, Kind: database.PrintJobKindKitchen,
		SourceType: "order", SourceID: f.order.ID, OrderID: &f.order.ID,
	})
	require.NoError(t, err)
	require.Equal(t, database.PrintJobStatusRouted, job.Status)
	return job
}

func TestRetryWorker_MovesTicketsOffADisabledPrinter(t *testing.T) {
	f, worker := newWaitingFixture(t)
	old := f.namedPrinter(t, "old")
	queued := f.kitchenTicket(t)
	f.disable(t, old.ID)

	sweep(t, worker)
	waiting := f.job(t, queued.ID)
	require.Equal(t, database.PrintJobStatusPending, waiting.Status, "no other printer yet")
	require.Nil(t, waiting.PrinterID)

	replacement := f.namedPrinter(t, "new")
	f.due(t, queued.ID, time.Minute)
	sweep(t, worker)
	moved := f.job(t, queued.ID)
	require.Equal(t, database.PrintJobStatusRouted, moved.Status)
	require.Equal(t, replacement.ID, *moved.PrinterID)
	require.NotNil(t, moved.PayloadHTML)
	require.Zero(t, moved.AttemptCount, "no printer ever had it")
}

func TestReleaseFromDisabledPrinters_LeavesPaperThatMayBeOut(t *testing.T) {
	f, _ := newWaitingFixture(t)
	printer := f.namedPrinter(t, "old")
	job := f.kitchenTicket(t)
	ctx, now := context.Background(), time.Now()
	claimed, err := f.svc.queue.ClaimBrowserJobForPrinter(ctx, f.business.ID, printer.ID, "tablet", now, 45*time.Second)
	require.NoError(t, err)
	require.NotNil(t, claimed)
	f.disable(t, printer.ID)

	n, err := f.svc.queue.ReleaseFromDisabledPrinters(ctx, printer.ID, now)
	require.NoError(t, err)
	require.Zero(t, n, "the station still holds it")
	require.NoError(t, f.svc.queue.MarkPresented(ctx, job.ID, "tablet", now))

	// The station never came back.
	n, err = f.svc.queue.ReleaseFromDisabledPrinters(ctx, 0, now.Add(time.Minute))
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	released := f.job(t, job.ID)
	require.Equal(t, database.PrintJobStatusPending, released.Status)
	require.Equal(t, 1, released.AttemptCount, "a cancel must still print a void ticket")
}

func TestReleaseFromDisabledPrinters_LeavesOtherJobsAlone(t *testing.T) {
	f, _ := newWaitingFixture(t)
	f.namedPrinter(t, "on")
	job := f.kitchenTicket(t)
	off := f.namedPrinter(t, "off")
	f.disable(t, off.ID)
	done := database.PrintJob{
		BusinessID: f.business.ID, PrinterID: &off.ID, Kind: database.PrintJobKindBill,
		SourceType: "bill", SourceID: 1, Status: database.PrintJobStatusPrinted, MaxAttempts: 6,
	}
	require.NoError(t, f.db.Create(&done).Error)
	n, err := f.svc.queue.ReleaseFromDisabledPrinters(context.Background(), 0, time.Now())
	require.NoError(t, err)
	require.Zero(t, n)
	require.Equal(t, database.PrintJobStatusRouted, f.job(t, job.ID).Status)
}

// billJobs queues a bill and a receipt on a new bill printer.
func (f changeFixture) billJobs(t *testing.T) (printer database.Printer, ids []uint) {
	t.Helper()
	printer = f.billPrinter(t)
	require.NoError(t, f.db.Model(&database.Bill{}).Where("id = ?", f.order.BillID).
		Updates(map[string]interface{}{"status": database.BillStatusPaid, "closed_at": time.Now()}).Error)
	for _, kind := range []database.PrintJobKind{database.PrintJobKindBill, database.PrintJobKindReceipt} {
		job, err := f.svc.Enqueue(context.Background(), EnqueueParams{
			BusinessID: f.business.ID, Kind: kind, SourceType: "bill", SourceID: f.order.BillID,
		})
		require.NoError(t, err)
		require.Equal(t, database.PrintJobStatusRouted, job.Status)
		ids = append(ids, job.ID)
	}
	return printer, ids
}

func (f changeFixture) billPrinter(t *testing.T) database.Printer {
	t.Helper()
	p := database.Printer{
		BusinessID: f.business.ID, Name: "front", Role: "bill", Transport: "browser", PaperWidthMM: 80, Enabled: true,
	}
	require.NoError(t, f.db.Create(&p).Error)
	return p
}

func TestRetryWorker_BillsOfADisabledPrinterPrintOnceOneIsBack(t *testing.T) {
	for _, replace := range []bool{false, true} {
		f, worker := newWaitingFixture(t)
		printer, ids := f.billJobs(t)
		f.disable(t, printer.ID)
		// The reason must outlast every failed try.
		for range 2 {
			sweep(t, worker)
			for _, id := range ids {
				waiting := f.job(t, id)
				require.Equal(t, database.PrintJobStatusPending, waiting.Status)
				require.WithinDuration(t, time.Now().Add(routeRetryInterval), *waiting.NextAttemptAt, 5*time.Second)
				f.due(t, id, time.Minute)
			}
		}

		if replace {
			printer = f.billPrinter(t)
		} else {
			require.NoError(t, f.db.Model(&database.Printer{}).Where("id = ?", printer.ID).Update("enabled", true).Error)
		}
		sweep(t, worker)
		for _, id := range ids {
			back := f.job(t, id)
			require.Equal(t, database.PrintJobStatusRouted, back.Status, "replace=%v", replace)
			require.Equal(t, printer.ID, *back.PrinterID)
			require.NotNil(t, back.PayloadHTML)
		}
		require.Empty(t, f.alerts(t))
	}
}

func TestRetryWorker_BillsOfADisabledPrinterAlertWhenNoneComesBack(t *testing.T) {
	f, worker := newWaitingFixture(t)
	printer, ids := f.billJobs(t)
	f.disable(t, printer.ID)
	sweep(t, worker)
	for _, id := range ids {
		// The last try is due at the give-up time itself.
		created := time.Now().Add(-routeGiveUpAfter - time.Second)
		require.NoError(t, f.db.Model(&database.PrintJob{}).Where("id = ?", id).Updates(map[string]interface{}{
			"created_at": created, "next_attempt_at": created.Add(routeGiveUpAfter),
		}).Error)
	}
	sweep(t, worker)
	for _, id := range ids {
		require.Equal(t, database.PrintJobStatusFailedPermanent, f.job(t, id).Status)
	}
	require.Len(t, f.alerts(t), len(ids))
}

func TestRetryWorker_OldBillsOfADisabledPrinterFailQuietly(t *testing.T) {
	f, worker := newWaitingFixture(t)
	printer, ids := f.billJobs(t)
	kitchen := f.namedPrinter(t, "kitchen")
	ticket := f.kitchenTicket(t)
	require.NoError(t, f.db.Model(&database.PrintJob{}).Where("1 = 1").
		Update("created_at", time.Now().Add(-time.Hour)).Error)
	f.disable(t, printer.ID)
	f.disable(t, kitchen.ID)
	f.billPrinter(t)

	sweep(t, worker)
	for _, id := range append(ids, ticket.ID) {
		require.Equal(t, database.PrintJobStatusFailedPermanent, f.job(t, id).Status)
	}
	alerts := f.alerts(t)
	require.Len(t, alerts, 1, "only the kitchen has to hear about it")
	require.EqualValues(t, ticket.ID, alerts[0].ResourceID)

	// Staff can still send an old receipt to the new printer.
	routed, err := f.svc.Reroute(context.Background(), ids[1], "operator")
	require.NoError(t, err)
	require.Equal(t, database.PrintJobStatusRouted, routed.Status)
}
