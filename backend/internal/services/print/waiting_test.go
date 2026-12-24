package print

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testperf"
)

func newWaitingFixture(t *testing.T) (changeFixture, *RetryWorker) {
	t.Helper()
	f := newChangeFixture(t, "["+changeItemA+"]")
	require.NoError(t, f.db.AutoMigrate(&database.OperationalAlert{}, &database.OperationalAlertEvent{}, &database.PrintAuditLog{}))
	return f, NewRetryWorker(f.db, nil, RetryWorkerConfig{})
}

func sweep(t *testing.T, w *RetryWorker) {
	t.Helper()
	_, err := w.RunOnce(context.Background())
	require.NoError(t, err)
}

func (f changeFixture) job(t *testing.T, id uint) database.PrintJob {
	t.Helper()
	var job database.PrintJob
	require.NoError(t, f.db.First(&job, id).Error)
	return job
}

func (f changeFixture) alerts(t *testing.T) []database.OperationalAlert {
	t.Helper()
	var alerts []database.OperationalAlert
	require.NoError(t, f.db.Find(&alerts).Error)
	return alerts
}

// due makes a job eligible for the next sweep and sets its age.
func (f changeFixture) due(t *testing.T, id uint, age time.Duration) {
	t.Helper()
	require.NoError(t, f.db.Model(&database.PrintJob{}).Where("id = ?", id).Updates(map[string]interface{}{
		"created_at": time.Now().Add(-age), "next_attempt_at": time.Now().Add(-time.Second),
	}).Error)
}

// A failure between storing a ticket and routing it must not lose the ticket.
func TestRetryWorker_RoutesATicketInterruptedBeforeRouting(t *testing.T) {
	for name, table := range map[string]string{"finding the printer": "printers", "rendering": "orders", "storing the route": "print_jobs"} {
		t.Run(name, func(t *testing.T) {
			f, worker := newWaitingFixture(t)
			f.printer(t)
			armed := false
			fail := func(tx *gorm.DB) {
				if armed && tx.Statement.Table == table {
					armed = false
					_ = tx.AddError(errors.New("connection reset"))
				}
			}
			require.NoError(t, f.db.Callback().Create().After("gorm:create").Register("test:arm", func(tx *gorm.DB) {
				if tx.Statement.Table == "print_jobs" {
					armed = true
				}
			}))
			if table == "print_jobs" {
				require.NoError(t, f.db.Callback().Update().Before("gorm:update").Register("test:fail", fail))
			} else {
				require.NoError(t, f.db.Callback().Query().Before("gorm:query").Register("test:fail", fail))
			}

			job, err := f.svc.Enqueue(context.Background(), f.kitchenParams())
			require.NoError(t, err, "the ticket is stored, so the caller must not queue it again")
			require.Nil(t, f.job(t, job.ID).PrinterID, "the failure was not injected")

			sweep(t, worker)
			got := f.job(t, job.ID)
			assertHas(t, payload(t, &got), "2x Milanesa")
			require.NotNil(t, got.PrinterID)
			require.Nil(t, got.LastError)
			require.Zero(t, got.AttemptCount, "no printer has started on it")

			sweep(t, worker)
			require.Equal(t, database.PrintJobStatusRouted, f.job(t, job.ID).Status, "a routed browser job waits for its station")
			var jobs int64
			require.NoError(t, f.db.Model(&database.PrintJob{}).Count(&jobs).Error)
			require.EqualValues(t, 1, jobs)
			require.Empty(t, f.alerts(t))
		})
	}
}

// Tickets stuck since before the upgrade, or over a night offline, must not
// come out in the middle of another service. Staff hear about them instead.
func TestRetryWorker_OldUnroutedTicketsFailWithAnAlert(t *testing.T) {
	f, worker := newWaitingFixture(t)
	f.printer(t)
	noTransport := "no transport configured" // what 1.0.3 recorded
	stuck := map[database.PrintJobStatus]uint{}
	for _, status := range []database.PrintJobStatus{
		database.PrintJobStatusPending, database.PrintJobStatusFailedRetryable, database.PrintJobStatusFailedPermanent,
	} {
		job := database.PrintJob{
			BusinessID: f.business.ID, OrderID: &f.order.ID, Kind: database.PrintJobKindKitchen, SourceType: "order",
			SourceID: f.order.ID, Status: status, AttemptCount: 3, MaxAttempts: 6, LastError: &noTransport,
		}
		require.NoError(t, f.db.Create(&job).Error)
		f.due(t, job.ID, routeGiveUpAfter+time.Second)
		stuck[status] = job.ID
	}

	// 1.0.3 left this one for every receipt of a venue without a bill printer.
	require.NoError(t, f.db.Create(&database.PrintJob{
		BusinessID: f.business.ID, Kind: database.PrintJobKindReceipt, SourceType: "bill", SourceID: f.order.BillID,
		Status: database.PrintJobStatusFailedRetryable, LastError: &noTransport, CreatedAt: time.Now().Add(-time.Hour),
	}).Error)

	sweep(t, worker)
	sweep(t, worker)
	for from, id := range stuck {
		job := f.job(t, id)
		require.Equal(t, database.PrintJobStatusFailedPermanent, job.Status, "was %s", from)
		require.Nil(t, job.PrinterID)
		require.Nil(t, job.PayloadHTML)
	}
	alerts := f.alerts(t)
	require.Len(t, alerts, 2, "one per ticket that failed now")
	require.Equal(t, database.OperationalAlertTypePrintQueueStale, alerts[0].AlertType)
	require.Contains(t, alerts[0].Body, "order 77")
	require.Contains(t, string(alerts[0].Metadata), `"order_number":"77"`)
	require.Contains(t, string(alerts[0].Metadata), `"kind":"kitchen"`)

	// Staff can still send one on purpose.
	routed, err := f.svc.Reroute(context.Background(), stuck[database.PrintJobStatusPending], "operator")
	require.NoError(t, err)
	assertHas(t, payload(t, routed), "2x Milanesa")
}

func TestRetryWorker_KeepsTheTicketUntilTheAlertIsRaised(t *testing.T) {
	f, worker := newWaitingFixture(t)
	job, err := f.svc.Enqueue(context.Background(), f.kitchenParams())
	require.NoError(t, err)
	f.due(t, job.ID, routeGiveUpAfter+time.Second)
	fails := 1
	require.NoError(t, f.db.Callback().Create().Before("gorm:create").Register("test:fail", func(tx *gorm.DB) {
		if fails > 0 && tx.Statement.Table == "operational_alerts" {
			fails--
			_ = tx.AddError(errors.New("connection reset"))
		}
	}))
	sweep(t, worker)
	require.Equal(t, database.PrintJobStatusPending, f.job(t, job.ID).Status)
	sweep(t, worker)
	require.Equal(t, database.PrintJobStatusFailedPermanent, f.job(t, job.ID).Status)
	require.Len(t, f.alerts(t), 1)
}

func TestRetryWorker_WaitingForAPrinterToBeAdded(t *testing.T) {
	f, worker := newWaitingFixture(t)
	kitchen, err := f.svc.Enqueue(context.Background(), f.kitchenParams())
	require.NoError(t, err)
	bill, err := f.svc.Enqueue(context.Background(), EnqueueParams{
		BusinessID: f.business.ID, Kind: database.PrintJobKindBill, SourceType: "bill", SourceID: f.order.BillID,
	})
	require.NoError(t, err)
	sweep(t, worker)

	f.printer(t)
	require.NoError(t, f.db.Create(&database.Printer{
		BusinessID: f.business.ID, Name: "front", Role: "bill", Transport: "browser", PaperWidthMM: 80, Enabled: true,
	}).Error)
	require.NoError(t, f.db.Model(&database.PrintJob{}).Where("id = ?", kitchen.ID).
		Update("next_attempt_at", time.Now().Add(-time.Second)).Error)
	sweep(t, worker)
	require.Equal(t, database.PrintJobStatusRouted, f.job(t, kitchen.ID).Status)

	// A new bill printer must not print every bill that had none.
	waiting := f.job(t, bill.ID)
	require.Nil(t, waiting.PrinterID)
	require.WithinDuration(t, waiting.CreatedAt.Add(routeGiveUpAfter), *waiting.NextAttemptAt, time.Second)
	f.due(t, bill.ID, routeGiveUpAfter+time.Second)
	sweep(t, worker)
	require.Equal(t, database.PrintJobStatusFailedPermanent, f.job(t, bill.ID).Status)
	require.Empty(t, f.alerts(t), "a venue without a bill printer is no news")
}

func TestReroute_RefusesATicketOfACancelledOrder(t *testing.T) {
	f, worker := newWaitingFixture(t)
	job, err := f.svc.Enqueue(context.Background(), f.kitchenParams())
	require.NoError(t, err)
	f.printer(t)
	require.NoError(t, f.db.Model(f.order).Update("status", database.OrderStatusOrderCancelled).Error)
	_, err = f.svc.Reroute(context.Background(), job.ID, "operator")
	require.ErrorIs(t, err, ErrOrderCancelled)
	sweep(t, worker)
	require.Equal(t, database.PrintJobStatusCancelled, f.job(t, job.ID).Status)
}

// The worker's sweep can meet a ticket between its insert and its routing. Only
// Postgres runs both at once.
func TestEnqueue_PostgresWithABusyRetryWorkerLosesNoTicket(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping PostgreSQL print queue race test in short mode")
	}
	ctx := context.Background()
	pg, err := testperf.StartIsolatedPostgres(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	require.NoError(t, pg.DB.AutoMigrate(&database.Business{}, &database.Table{}, &database.Bill{}, &database.Menu{},
		&database.Order{}, &database.Printer{}, &database.PrintJob{}, &database.OperationalAlert{}, &database.OperationalAlertEvent{}))
	business := mustCreateBusiness(t, pg.DB)
	bill := mustCreateBill(t, pg.DB, business.ID)
	require.NoError(t, pg.DB.Create(&database.Printer{
		BusinessID: business.ID, Name: "k", Role: "kitchen", Transport: "browser", PaperWidthMM: 80, Enabled: true,
	}).Error)

	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker := NewRetryWorker(pg.DB, nil, RetryWorkerConfig{})
		for !stop.Load() {
			_, _ = worker.RunOnce(ctx)
		}
	}()
	const tickets = 200
	svc := NewService(pg.DB)
	for i := 0; i < tickets; i++ {
		order := &database.Order{BusinessID: business.ID, BillID: bill.ID, OrderNumber: "77", Items: "[" + changeItemA + "]", Status: database.OrderStatusApproved}
		require.NoError(t, pg.DB.Create(order).Error)
		job, err := svc.Enqueue(ctx, EnqueueParams{
			BusinessID: business.ID, Kind: database.PrintJobKindKitchen, SourceType: "order", SourceID: order.ID, OrderID: &order.ID,
		})
		require.NoError(t, err)
		require.Equal(t, database.PrintJobStatusRouted, job.Status)
	}
	stop.Store(true)
	<-done

	var routed, all int64
	require.NoError(t, pg.DB.Model(&database.PrintJob{}).Count(&all).Error)
	require.NoError(t, pg.DB.Model(&database.PrintJob{}).
		Where("status = ? AND printer_id IS NOT NULL AND payload_html IS NOT NULL AND attempt_count = 0", database.PrintJobStatusRouted).
		Count(&routed).Error)
	require.EqualValues(t, tickets, all)
	require.EqualValues(t, tickets, routed)
}

// After an upgrade, or once a printer is added, a ticket nobody could print must
// not come out when the kitchen is already done with the order.
func TestRetryWorker_DropsTheTicketOfAServedOrder(t *testing.T) {
	for _, tc := range []struct {
		status  database.OrderStatus
		age     time.Duration
		dropped bool
	}{
		{database.OrderStatusApproved, 10 * time.Minute, false},
		{database.OrderStatusInKitchen, 10 * time.Minute, false},
		{database.OrderStatusOrderReady, 10 * time.Minute, true},
		{database.OrderStatusOrderDelivered, 10 * time.Minute, true},
		{database.OrderStatusOrderDelivered, time.Hour, true},
	} {
		t.Run(string(tc.status)+" "+tc.age.String(), func(t *testing.T) {
			f, worker := newWaitingFixture(t)
			job, err := f.svc.Enqueue(context.Background(), f.kitchenParams())
			require.NoError(t, err)
			f.printer(t)
			require.NoError(t, f.db.Model(f.order).Update("status", tc.status).Error)
			f.due(t, job.ID, tc.age)

			sweep(t, worker)
			sweep(t, worker)
			got := f.job(t, job.ID)
			if !tc.dropped {
				require.Equal(t, database.PrintJobStatusRouted, got.Status)
				return
			}
			require.Equal(t, database.PrintJobStatusCancelled, got.Status)
			require.Nil(t, got.PrinterID)
			require.Empty(t, f.alerts(t), "there is nothing left to tell the kitchen")
		})
	}
}

// A dish removed after it was served still concerns the kitchen's records.
func TestRetryWorker_StillPrintsTheVoidTicketOfAServedOrder(t *testing.T) {
	f, worker := newWaitingFixture(t)
	event := f.lineVoidEvent(t, false)
	job := database.PrintJob{
		BusinessID: f.business.ID, OrderID: &f.order.ID, Kind: database.PrintJobKindModify, SourceType: "bill_event",
		SourceID: event.ID, Status: database.PrintJobStatusPending, MaxAttempts: 6,
	}
	require.NoError(t, f.db.Create(&job).Error)
	f.printer(t)
	require.NoError(t, f.db.Model(f.order).Update("status", database.OrderStatusOrderDelivered).Error)
	sweep(t, worker)
	require.NotEqual(t, database.PrintJobStatusCancelled, f.job(t, job.ID).Status)
}
