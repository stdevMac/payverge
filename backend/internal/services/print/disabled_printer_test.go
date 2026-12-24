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
