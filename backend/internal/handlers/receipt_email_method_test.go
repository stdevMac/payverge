package handlers

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// The receipt email has the total of the bill, so it names a method only when
// that method paid all of it.
func TestReceiptEmailNamesNoMethodForAMixedPayment(t *testing.T) {
	setupHandlerTestDB(t)
	business := createTestBusiness(t)
	bill := database.Bill{BusinessID: business.ID, BillNumber: "MIXED-1", Items: "[]", TotalAmount: 3000, Status: database.BillStatusPaid}
	require.NoError(t, database.GetDB().Create(&bill).Error)
	now := time.Now()
	require.NoError(t, database.GetDB().Create(&database.Payment{
		BillID: bill.ID, PayerAddr: "0xguest", TxHash: "0xmixed", PaymentMethod: "crypto", Amount: 2000,
		Status: database.PaymentStatusConfirmed, ConfirmedAt: &now,
	}).Error)

	method, transaction := receiptEmailMethod(database.GetDB(), bill.ID, "USDC", "0xmixed")
	assert.Equal(t, "USDC", method)
	assert.Equal(t, "0xmixed", transaction)

	require.NoError(t, database.GetDB().Create(&database.AlternativePayment{
		BillID: bill.ID, PaymentMethod: database.PaymentMethodCash, Amount: 1000, BillAmountCents: 1000,
		Status: database.AltPaymentStatusConfirmed, ConfirmedAt: &now,
	}).Error)
	method, transaction = receiptEmailMethod(database.GetDB(), bill.ID, "USDC", "0xmixed")
	assert.Empty(t, method)
	assert.Empty(t, transaction)
}
