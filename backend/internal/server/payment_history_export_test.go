package server

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm/logger"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func TestPaymentHistoryCSVIsReadable(t *testing.T) {
	counterID := uint(3)
	hash := "0x" + strings.Repeat("ab", 32)
	wallet := "0x" + strings.Repeat("cd", 20)
	at := time.Date(2026, 12, 25, 1, 30, 0, 0, time.UTC)
	buenosAires, err := time.LoadLocation("America/Argentina/Buenos_Aires")
	require.NoError(t, err)
	shown := int64(12)
	items := []PaymentHistoryItem{
		{BillID: 402, BillNumber: "B1-0d60c280-49f", DisplayNumber: &shown, TableName: "Patio 1", Method: "cash", Status: "confirmed",
			PayerAddress: "B1-0d60c280-49f", TxHash: "mark-alt-17", CreatedAt: at},
		{BillID: 403, BillNumber: "A-7", CounterID: &counterID, CounterName: "Caja 2", Method: "card", Status: "refund_pending",
			PayerAddress: "guest_split_share:14", TxHash: "guest-alt-1", CreatedAt: at},
		{BillID: 404, BillNumber: "DEMO-9", Method: "crypto", Status: "refunded", PayerAddress: wallet, TxHash: hash, RefundedAmount: 12.5, CreatedAt: at},
		{BillID: 405, BillNumber: "8", TableName: "4", Method: "other", Status: "new_status", PayerAddress: "Ana", CreatedAt: at},
		{BillID: 406, BillNumber: "9", TableName: "4", Method: "card", Status: "confirmed", PayerAddress: "plugin", TxHash: "plugin_pi_3NxABC", CreatedAt: at},
		{BillID: 407, BillNumber: "10", TableName: "4", Method: "card", Status: "confirmed", PayerAddress: "plugin", TxHash: "plugin_=1+1", CreatedAt: at},
		{BillID: 408, BillNumber: "11", TableName: "4", Method: "cash", Status: "confirmed", PayerAddress: "guest", CreatedAt: at},
	}
	read := func(lang string) [][]string {
		content, err := exportPaymentHistoryCSV(items, lang, buenosAires)
		require.NoError(t, err)
		rows, err := csv.NewReader(strings.NewReader(string(content))).ReadAll()
		require.NoError(t, err)
		return rows
	}

	es := read("es-AR")
	require.Equal(t, []string{"Fecha", "Número de cuenta", "Mesa", "Monto", "Propina", "Moneda", "Estado",
		"Dirección del pagador", "Hash de transacción", "Método", "Cuenta en pantalla", "Monto reembolsado", "Zona horaria"}, es[0])
	// place, status, payer, hash, method, number on screen
	pick := func(row []string) []string {
		return []string{row[2], row[6], row[7], row[8], row[9], row[10]}
	}
	require.Equal(t, []string{"Patio 1", "Confirmado", "", "", "Efectivo", "12"}, pick(es[1]))
	require.Equal(t, []string{"Caja 2", "Reembolso sin terminar", "", "", "Tarjeta", "A-7"}, pick(es[2]))
	require.Equal(t, []string{"Delivery", "Reembolsado", wallet, hash, "Cripto", "9"}, pick(es[3]))
	require.Equal(t, []string{"4", "new_status", "Ana", "", "Otro", "8"}, pick(es[4]))
	require.Equal(t, "pi_3NxABC", es[5][8], "the provider's id, to match with their payout list")
	require.Equal(t, "'=1+1", es[6][8], "never a formula")
	require.Empty(t, es[7][7], "nobody named the payer")
	require.Equal(t, "2026-12-24T22:30:00-03:00", es[1][0], "the venue's day, not the server's")
	require.Equal(t, []string{"12.50", "America/Argentina/Buenos_Aires"}, es[3][11:])
	en := read("en")
	require.Equal(t, "Cash", en[1][9])
	require.Equal(t, "confirmed", en[1][6], "a saved import matches on the stored word")
}

// Counter names come from one query for the page, however many counter bills
// it holds, and none without them.
func TestPaymentHistoryReadsCounterNamesOnce(t *testing.T) {
	recorder := &publicGuestSQLRecorder{Interface: logger.Default.LogMode(logger.Silent)}
	business, start, end := setupPaymentHistoryPerfDB(t, recorder)
	db := database.GetDB()
	require.NoError(t, db.AutoMigrate(&database.Counter{}))
	_, _, err := loadPaymentHistoryItemsFiltered(business.ID, start, end, PaymentHistoryFilter{Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Zero(t, recorder.selectCount("counters"))

	counter := &database.Counter{BusinessID: business.ID, CounterNumber: 1, Name: "Bar", IsActive: true}
	require.NoError(t, db.Create(counter).Error)
	require.NoError(t, db.Model(&database.Bill{}).Where("business_id = ?", business.ID).
		Updates(map[string]any{"table_id": 0, "counter_id": counter.ID}).Error)
	before := recorder.selectCount("counters")
	items, _, err := loadPaymentHistoryItemsFiltered(business.ID, start, end, PaymentHistoryFilter{Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Len(t, items, 20)
	require.Equal(t, 1, recorder.selectCount("counters")-before)
	for _, item := range items {
		require.Empty(t, item.TableName)
		require.Equal(t, "Bar", item.CounterName)
	}
}

func TestPaymentHistoryExportLeavesUnnamedPayersEmpty(t *testing.T) {
	payers := append([]string{"guest_split_share:12", "Crypto_Guest"}, database.PlaceholderPayerAddrs...)
	for _, payer := range append(payers, "0xabc") {
		content, err := exportPaymentHistoryCSV([]PaymentHistoryItem{{PayerAddress: payer}}, "en", time.UTC)
		require.NoError(t, err)
		rows, err := csv.NewReader(bytes.NewReader(content)).ReadAll()
		require.NoError(t, err)
		want := ""
		if payer == "0xabc" {
			want = payer
		}
		require.Equal(t, want, rows[1][7], payer)
	}
}
