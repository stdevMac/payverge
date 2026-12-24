package print

import (
	"context"
	"errors"
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
)

type changeFixture struct {
	db       *gorm.DB
	svc      *Service
	business *database.Business
	order    *database.Order
}

func newChangeFixture(t *testing.T, orderItems string) changeFixture {
	t.Helper()
	db := setupTestDB(t)
	requireNoErr(t, db.AutoMigrate(&database.BillHistoryEvent{}, &database.Menu{}))
	business := mustCreateBusiness(t, db)
	requireNoErr(t, db.Create(&database.Menu{
		BusinessID: business.ID, IsActive: true,
		Categories: `[{"name":"Mains","items":[{"id":"m1","name":"Milanesa","allergens":["gluten"]}]}]`,
	}).Error)
	bill := mustCreateBill(t, db, business.ID)
	order := &database.Order{
		BusinessID: business.ID, BillID: bill.ID, OrderNumber: "77", Items: orderItems,
		Status: database.OrderStatusApproved,
	}
	requireNoErr(t, db.Create(order).Error)
	return changeFixture{db: db, svc: NewService(db), business: business, order: order}
}

const (
	changeItemA = `{"id":"a","menu_item_id":"m1","menu_item_name":"Milanesa","quantity":2,"options":[{"name":"Sin sal"}],"special_requests":"bien cocida"}`
	changeItemB = `{"id":"b","menu_item_id":"m2","menu_item_name":"Ensalada","quantity":1}`
)

func (f changeFixture) printer(t *testing.T) {
	t.Helper()
	requireNoErr(t, f.db.Create(&database.Printer{
		BusinessID: f.business.ID, Name: "k", Role: "kitchen", Transport: "browser", PaperWidthMM: 80, Enabled: true,
	}).Error)
}

func (f changeFixture) cancelEvent(t *testing.T) *database.BillHistoryEvent {
	t.Helper()
	event := &database.BillHistoryEvent{
		BillID: f.order.BillID, BusinessID: f.business.ID, EventType: database.BillHistoryEventOrderCanceled,
		OrderID: &f.order.ID, Reason: "guest left",
	}
	requireNoErr(t, f.db.Create(event).Error)
	return event
}

func (f changeFixture) lineVoidEvent(t *testing.T, orderCancelled bool) *database.BillHistoryEvent {
	t.Helper()
	event := &database.BillHistoryEvent{
		BillID: f.order.BillID, BusinessID: f.business.ID, EventType: database.BillHistoryEventItemVoided,
		Reason: "wrong dish",
		Details: map[string]interface{}{
			"order_id": f.order.ID, "order_cancelled": orderCancelled,
			"order_items": []map[string]interface{}{{
				"id": "a", "menu_item_id": "m1", "menu_item_name": "Milanesa", "quantity": 2,
				"options": []map[string]interface{}{{"name": "Sin sal"}}, "special_requests": "bien cocida",
			}},
		},
	}
	requireNoErr(t, f.db.Create(event).Error)
	return event
}

func (f changeFixture) params(kind database.PrintJobKind, eventID uint) EnqueueParams {
	return EnqueueParams{
		BusinessID: f.business.ID, Kind: kind, SourceType: SourceTypeBillEvent, SourceID: eventID,
		OrderID: &f.order.ID, Language: "en", CreatedBy: "staff",
	}
}

func payload(t *testing.T, job *database.PrintJob) string {
	t.Helper()
	if job.Status != database.PrintJobStatusRouted || job.PayloadHTML == nil {
		last := ""
		if job.LastError != nil {
			last = *job.LastError
		}
		t.Fatalf("expected a rendered routed job, got status=%q last_error=%q", job.Status, last)
	}
	return *job.PayloadHTML
}

func assertHas(t *testing.T, html string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(html, part) {
			t.Fatalf("missing %q in:\n%s", part, html)
		}
	}
}

func TestOrderChange_VoidListsWholeCancelledOrder(t *testing.T) {
	f := newChangeFixture(t, "["+changeItemA+","+changeItemB+"]")
	f.printer(t)
	job, err := f.svc.Enqueue(context.Background(), f.params(database.PrintJobKindVoid, f.cancelEvent(t).ID))
	requireNoErr(t, err)
	assertHas(t, payload(t, job), "VOID", "2x Milanesa", "Sin sal", "bien cocida", "Gluten", "1x Ensalada", "guest left")
}

func TestOrderChange_VoidOfLastLineListsTheRemovedItem(t *testing.T) {
	f := newChangeFixture(t, "[]")
	f.printer(t)
	job, err := f.svc.Enqueue(context.Background(), f.params(database.PrintJobKindVoid, f.lineVoidEvent(t, true).ID))
	requireNoErr(t, err)
	assertHas(t, payload(t, job), "VOID", "2x Milanesa", "Sin sal", "Gluten", "wrong dish")
}

func TestOrderChange_ModifyListsRemovedAndRemaining(t *testing.T) {
	f := newChangeFixture(t, "["+changeItemB+"]")
	f.printer(t)
	job, err := f.svc.Enqueue(context.Background(), f.params(database.PrintJobKindModify, f.lineVoidEvent(t, false).ID))
	requireNoErr(t, err)
	html := payload(t, job)
	assertHas(t, html, "ORDER CHANGE", "2x Milanesa", "STILL ON THE ORDER", "1x Ensalada", "wrong dish")
	if strings.Index(html, "2x Milanesa") > strings.Index(html, "STILL ON THE ORDER") {
		t.Fatal("the removed line belongs above the remaining section")
	}
}

func TestOrderChange_OneJobPerEvent(t *testing.T) {
	f := newChangeFixture(t, "["+changeItemB+"]")
	f.printer(t)
	first := f.lineVoidEvent(t, false)
	a, err := f.svc.Enqueue(context.Background(), f.params(database.PrintJobKindModify, first.ID))
	requireNoErr(t, err)
	b, err := f.svc.Enqueue(context.Background(), f.params(database.PrintJobKindModify, first.ID))
	requireNoErr(t, err)
	if a.ID != b.ID {
		t.Fatalf("a repeated event must return job %d, got %d", a.ID, b.ID)
	}
	// A second change to the same order is a ticket of its own.
	c, err := f.svc.Enqueue(context.Background(), f.params(database.PrintJobKindModify, f.lineVoidEvent(t, false).ID))
	requireNoErr(t, err)
	if c.ID == a.ID {
		t.Fatal("a different event must get its own job")
	}
	var count int64
	requireNoErr(t, f.db.Model(&database.PrintJob{}).Count(&count).Error)
	if count != 2 {
		t.Fatalf("expected 2 jobs, got %d", count)
	}
}

func TestOrderChange_RerouteRendersFromTheStoredEvent(t *testing.T) {
	f := newChangeFixture(t, "["+changeItemB+"]")
	job, err := f.svc.Enqueue(context.Background(), f.params(database.PrintJobKindModify, f.lineVoidEvent(t, false).ID))
	requireNoErr(t, err)
	if job.Status != database.PrintJobStatusPending {
		t.Fatalf("expected pending without a printer, got %q", job.Status)
	}
	f.printer(t)
	routed, err := f.svc.Reroute(context.Background(), job.ID, "operator")
	requireNoErr(t, err)
	assertHas(t, payload(t, routed), "2x Milanesa", "1x Ensalada", "wrong dish")
}

func TestOrderChange_EventMustBelongToBusinessAndOrder(t *testing.T) {
	f := newChangeFixture(t, "["+changeItemA+"]")
	f.printer(t)

	foreign := f.cancelEvent(t)
	requireNoErr(t, f.db.Model(foreign).Updates(map[string]interface{}{"business_id": f.business.ID + 1, "reason": "SECRET"}).Error)

	otherOrder := f.lineVoidEvent(t, true)
	otherOrder.Details["order_id"] = f.order.ID + 1
	requireNoErr(t, f.db.Save(otherOrder).Error)

	unrelated := f.cancelEvent(t)
	requireNoErr(t, f.db.Model(unrelated).Update("event_type", database.BillHistoryEventBillClosed).Error)

	for name, id := range map[string]uint{"another business": foreign.ID, "another order": otherOrder.ID, "another event type": unrelated.ID} {
		t.Run(name, func(t *testing.T) {
			job, err := f.svc.Enqueue(context.Background(), f.params(database.PrintJobKindVoid, id))
			requireNoErr(t, err)
			var stored database.PrintJob
			requireNoErr(t, f.db.First(&stored, job.ID).Error)
			if stored.PayloadHTML != nil || stored.Status != database.PrintJobStatusFailedRetryable {
				t.Fatalf("event must not render: status=%q payload=%v", stored.Status, stored.PayloadHTML)
			}
			if stored.LastError != nil && strings.Contains(*stored.LastError, "SECRET") {
				t.Fatal("error leaks the foreign event")
			}
		})
	}
}

// Every kind the model defines must have a render branch.
func TestRenderHTML_KnowsEveryDefinedKind(t *testing.T) {
	f := newChangeFixture(t, "[]")
	for _, kind := range []database.PrintJobKind{
		database.PrintJobKindBill, database.PrintJobKindReceipt, database.PrintJobKindKitchen,
		database.PrintJobKindBar, database.PrintJobKindVoid, database.PrintJobKindModify,
	} {
		_, err := f.svc.renderHTML(context.Background(), f.params(kind, 999), database.Printer{PaperWidthMM: 80})
		if err != nil && strings.Contains(err.Error(), "unknown print job kind") {
			t.Fatalf("kind %q has no formatter", kind)
		}
	}
	if _, err := f.svc.renderHTML(context.Background(), f.params("garbage", 1), database.Printer{PaperWidthMM: 80}); err == nil {
		t.Fatal("expected an error for an undefined kind")
	}
}

func TestOrderChange_BarPrinterStandsInOnEnqueueAndReroute(t *testing.T) {
	f := newChangeFixture(t, "["+changeItemB+"]")
	queued, err := f.svc.Enqueue(context.Background(), f.params(database.PrintJobKindModify, f.lineVoidEvent(t, false).ID))
	requireNoErr(t, err)
	if queued.PrinterID != nil {
		t.Fatal("no printer yet")
	}
	f.printer(t)
	requireNoErr(t, f.db.Model(&database.Printer{}).Where("role = ?", "kitchen").Update("role", "bar").Error)
	rerouted, err := f.svc.Reroute(context.Background(), queued.ID, "operator")
	requireNoErr(t, err)
	assertHas(t, payload(t, rerouted), "2x Milanesa")
	void, err := f.svc.Enqueue(context.Background(), f.params(database.PrintJobKindVoid, f.cancelEvent(t).ID))
	requireNoErr(t, err)
	assertHas(t, payload(t, void), "VOID")
}

const changeMoneyRows = `{"id":"h","menu_item_name":"Combo Header","quantity":1,"item_type":"bundle"},` +
	`{"id":"i","menu_item_name":"Combo Dish","quantity":2,"item_type":"bundle_item"},` +
	`{"id":"d","menu_item_name":"Ten Off","quantity":1,"item_type":"discount"}`

// changeItemB has no item_type, as orders from before that field have.
func TestKitchenTickets_ListOnlyWhatIsPrepared(t *testing.T) {
	f := newChangeFixture(t, "["+changeItemB+","+changeMoneyRows+"]")
	f.printer(t)
	kitchen, err := f.svc.Enqueue(context.Background(), EnqueueParams{
		BusinessID: f.business.ID, Kind: database.PrintJobKindKitchen, SourceType: "order",
		SourceID: f.order.ID, OrderID: &f.order.ID, Language: "en",
	})
	requireNoErr(t, err)
	void, err := f.svc.Enqueue(context.Background(), f.params(database.PrintJobKindVoid, f.cancelEvent(t).ID))
	requireNoErr(t, err)
	modify, err := f.svc.Enqueue(context.Background(), f.params(database.PrintJobKindModify, f.lineVoidEvent(t, false).ID))
	requireNoErr(t, err)
	for _, job := range []*database.PrintJob{kitchen, void, modify} {
		html := payload(t, job)
		assertHas(t, html, "Ensalada", "Combo Dish")
		if strings.Contains(html, "Combo Header") || strings.Contains(html, "Ten Off") {
			t.Fatalf("%s ticket lists a money row:\n%s", job.Kind, html)
		}
	}
}

func (f changeFixture) kitchenParams() EnqueueParams {
	return EnqueueParams{
		BusinessID: f.business.ID, Kind: database.PrintJobKindKitchen, SourceType: "order",
		SourceID: f.order.ID, OrderID: &f.order.ID, Language: "en",
	}
}

func TestKitchenTicket_NotQueuedForACancelledOrder(t *testing.T) {
	f := newChangeFixture(t, "["+changeItemA+"]")
	f.printer(t)
	requireNoErr(t, f.db.Model(f.order).Update("status", database.OrderStatusOrderCancelled).Error)

	if _, err := f.svc.Enqueue(context.Background(), f.kitchenParams()); !errors.Is(err, ErrOrderCancelled) {
		t.Fatalf("expected ErrOrderCancelled, got %v", err)
	}
	var count int64
	requireNoErr(t, f.db.Model(&database.PrintJob{}).Count(&count).Error)
	if count != 0 {
		t.Fatalf("expected no ticket, got %d", count)
	}
	// The void ticket of a cancelled order still prints.
	void, err := f.svc.Enqueue(context.Background(), f.params(database.PrintJobKindVoid, f.cancelEvent(t).ID))
	requireNoErr(t, err)
	assertHas(t, payload(t, void), "VOID")
}

// A cancel can land between the insert of the job and its routing.
func TestKitchenTicket_CancelledWhileRenderingStaysCancelled(t *testing.T) {
	for name, items := range map[string]string{
		"rendered":      "[" + changeItemA + "]",
		"render failed": "not json",
	} {
		t.Run(name, func(t *testing.T) {
			f := newChangeFixture(t, items)
			f.printer(t)
			requireNoErr(t, f.db.Callback().Create().After("gorm:create").Register("test:cancel_job", func(tx *gorm.DB) {
				if tx.Statement.Table == "print_jobs" {
					_ = tx.AddError(tx.Session(&gorm.Session{NewDB: true}).
						Exec("UPDATE print_jobs SET status = ?", database.PrintJobStatusCancelled).Error)
				}
			}))
			_, err := f.svc.Enqueue(context.Background(), f.kitchenParams())
			requireNoErr(t, err)
			var job database.PrintJob
			requireNoErr(t, f.db.First(&job).Error)
			if job.Status != database.PrintJobStatusCancelled || job.PayloadHTML != nil {
				t.Fatalf("cancelled ticket came back: status=%q", job.Status)
			}
		})
	}
}

func TestReroute_DoesNotReviveACancelledTicket(t *testing.T) {
	f := newChangeFixture(t, "["+changeItemA+"]")
	queued, err := f.svc.Enqueue(context.Background(), f.kitchenParams())
	requireNoErr(t, err)
	f.printer(t)
	// Cancel after Reroute has read the job, when it looks for a printer.
	requireNoErr(t, f.db.Callback().Query().After("gorm:query").Register("test:cancel_job", func(tx *gorm.DB) {
		if tx.Statement.Table == "printers" {
			_ = tx.AddError(tx.Session(&gorm.Session{NewDB: true}).
				Exec("UPDATE print_jobs SET status = ?", database.PrintJobStatusCancelled).Error)
		}
	}))
	if _, err := f.svc.Reroute(context.Background(), queued.ID, "operator"); !errors.Is(err, ErrJobNotReroutable) {
		t.Fatalf("expected ErrJobNotReroutable, got %v", err)
	}
	var job database.PrintJob
	requireNoErr(t, f.db.First(&job, queued.ID).Error)
	if job.Status != database.PrintJobStatusCancelled {
		t.Fatalf("cancelled ticket came back: status=%q", job.Status)
	}
}
