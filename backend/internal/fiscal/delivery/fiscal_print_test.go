package delivery

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/fiscal"
	"github.com/stdevmac/payverge/backend/internal/runtimecontrol"
	printsvc "github.com/stdevmac/payverge/backend/internal/services/print"
)

// The paid receipt is rendered before the tax authority answers. With the real
// print service, the invoice must still get its own ticket with the CAE, once.
func TestFiscalTicketPrintsAfterThePaidReceipt(t *testing.T) {
	ctx := context.Background()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&database.Business{}, &database.Table{}, &database.Bill{}, &database.Payment{},
		&database.AlternativePayment{}, &database.Printer{}, &database.PrintJob{}, &database.Order{},
		&database.BusinessFiscalSettings{}, &database.FiscalReceipt{}, &database.FiscalJob{}, &database.FiscalDeliveryTask{}, &runtimecontrol.Control{}))
	require.NoError(t, db.Create(&runtimecontrol.Control{Key: runtimecontrol.ControlFiscal, Enabled: true, Owner: "test",
		Reason: "test", UpdatedBy: "test", ExpiresAt: time.Now().Add(time.Hour), UpdatedAt: time.Now()}).Error)
	printLanguage := "en"
	require.NoError(t, db.Create(&database.Business{ID: 1, BusinessId: "b1", Name: "Cafe", OwnerAddress: "0x1", PrintLanguage: &printLanguage}).Error)
	require.NoError(t, db.Create(&database.Printer{BusinessID: 1, Name: "bar", Role: "bill", Transport: "browser", Enabled: true, PaperWidthMM: 80}).Error)
	closed := time.Now().Add(-time.Second)
	require.NoError(t, db.Create(&database.Bill{ID: 5, BusinessID: 1, BillNumber: "B5", Items: "[]",
		Status: database.BillStatusPaid, TotalAmount: 12100, PaidAmount: 12100, ClosedAt: &closed}).Error)
	settings := database.BusinessFiscalSettings{BusinessID: 1, Country: "AR", Provider: "arca", TaxID: "20123456789"}
	require.NoError(t, db.Create(&settings).Error)

	prints := printsvc.NewService(db)
	courtesy, err := prints.Enqueue(ctx, printsvc.EnqueueParams{BusinessID: 1, Kind: database.PrintJobKindReceipt,
		SourceType: "bill", SourceID: 5, CreatedBy: "system"})
	require.NoError(t, err)
	require.Equal(t, database.PrintJobStatusRouted, courtesy.Status)

	issue := func(action, number, cae string) database.FiscalReceipt {
		receiptType, qr := "factura_b", "https://www.arca.gob.ar/fe/qr/?p=e30="
		if action == fiscal.ActionCreditNote {
			receiptType = "nota_de_credito_b"
		}
		receipt := database.FiscalReceipt{BusinessID: 1, SettingsID: settings.ID, BillID: 5, Country: "AR", Provider: "arca",
			Action: action, ReceiptType: receiptType, ReceiptNumber: &number, AuthCode: &cae, QRPayload: &qr,
			TotalAmountCents: 12100, Status: database.FiscalStatusAuthorized}
		require.NoError(t, db.Create(&receipt).Error)
		return receipt
	}
	dispatcher := &Dispatcher{print: prints}
	svc := fiscal.NewService(db, nil).WithDelivery(dispatcher)
	worker := fiscal.NewDeliveryWorker(db, svc, dispatcher)
	deliver := func(receipt database.FiscalReceipt) {
		// Only the print channel; the others need storage and mail.
		require.NoError(t, fiscal.NewRepository(db).EnqueueDeliveryTasks(db, receipt.ID, 1,
			[]fiscal.DeliveryChannelSpec{{Channel: database.FiscalDeliveryChannelPrint}}, "test", time.Now().Add(-time.Second)))
		_, err := worker.ProcessDue(ctx)
		require.NoError(t, err)
	}
	tickets := func() (jobs []database.PrintJob) {
		require.NoError(t, db.Where("source_type = ?", database.PrintSourceFiscalReceipt).Order("id").Find(&jobs).Error)
		return jobs
	}

	invoice := issue(fiscal.ActionIssueReceipt, "7", "70123456789012")
	deliver(invoice)
	require.Len(t, tickets(), 1)
	require.NotContains(t, *courtesy.PayloadHTML, "70123456789012")
	require.Contains(t, *tickets()[0].PayloadHTML, "70123456789012")

	// A later partial credit note neither replaces the invoice on a ticket nor
	// gets a "paid" ticket of its own.
	deliver(issue(fiscal.ActionCreditNote, "1", "71999999999999"))
	require.Len(t, tickets(), 1)
	require.NoError(t, db.Model(&database.PrintJob{}).Where("id = ?", tickets()[0].ID).Update("status", database.PrintJobStatusPrinted).Error)
	// The venue prints in English, so its Argentine invoice ticket does too.
	require.Equal(t, "en", tickets()[0].Language)
	reprint, err := prints.Reprint(ctx, tickets()[0].ID, "0xmanager")
	require.NoError(t, err)
	require.Contains(t, *reprint.PayloadHTML, "70123456789012")

	// An operator sends the invoice again.
	require.NoError(t, svc.RetryDeliveryTask(ctx, 1, 1, "manager"), "a finished task is left alone")
	require.NoError(t, db.Model(&database.FiscalDeliveryTask{}).Where("receipt_id = ?", invoice.ID).Update("status", "dead").Error)
	require.NoError(t, svc.RetryDeliveryTask(ctx, 1, 1, "manager"))
	_, err = worker.ProcessDue(ctx)
	require.NoError(t, err)
	require.Len(t, tickets(), 2)
}

func TestFiscalTicketNeedsAPaidBill(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&database.Bill{}, &database.PrintJob{}, &database.Printer{}))
	require.NoError(t, db.Create(&database.Bill{ID: 5, BusinessID: 1, BillNumber: "B5", Items: "[]", Status: database.BillStatusOpen}).Error)
	err = (&Dispatcher{print: printsvc.NewService(db)}).EnqueueReceiptPrint(context.Background(), 1, 5, "es")
	require.ErrorIs(t, err, printsvc.ErrReceiptRequiresPaidBill)
}
