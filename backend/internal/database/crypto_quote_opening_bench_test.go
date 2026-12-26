package database

import (
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm/logger"
)

// BenchmarkOpenWalletForCryptoQuote is what the guest page waits for before it
// opens the wallet.
func BenchmarkOpenWalletForCryptoQuote(b *testing.B) {
	b.Run("table", func(b *testing.B) { benchmarkOpenWallet(b, false) })
	b.Run("delivery", func(b *testing.B) { benchmarkOpenWallet(b, true) })
}

func benchmarkOpenWallet(b *testing.B, delivery bool) {
	setupStaffBesideQuotes(b)
	if err := db.AutoMigrate(&DeliveryOrder{}); err != nil {
		b.Fatal(err)
	}
	db.Logger = db.Logger.LogMode(logger.Silent)
	now := time.Now().UTC()
	quotes := make([]*CryptoPaymentQuote, b.N)
	for i := range quotes {
		bill := &Bill{BusinessID: 1, TableID: uint(i + 1), BillNumber: fmt.Sprintf("OW-%d", i), Status: BillStatusOpen, Items: "[]", Subtotal: 9_800, TotalAmount: 9_800}
		if delivery {
			bill.TableID = 0
		}
		if err := db.Create(bill).Error; err != nil {
			b.Fatal(err)
		}
		if delivery {
			order := &DeliveryOrder{BusinessID: 1, BillID: bill.ID, DeliveryNumber: bill.BillNumber, Status: DeliveryStatusConfirmed}
			if err := db.Create(order).Error; err != nil {
				b.Fatal(err)
			}
		}
		in := quoteInput(bill, quoteTestWallet, int64(i+1)*20_000, now)
		in.AmountCents = 4_000
		quote, err := IssueCryptoPaymentQuote(in)
		if err != nil {
			b.Fatal(err)
		}
		quotes[i] = quote
	}
	b.ReportAllocs()
	b.ResetTimer()
	for _, quote := range quotes {
		if err := SetCryptoPaymentQuoteSubmitted(quote.ID, quote.BillID, true, now); err != nil {
			b.Fatal(err)
		}
	}
}
