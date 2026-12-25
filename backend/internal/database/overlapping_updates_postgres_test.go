package database

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func startOverlapDB(t *testing.T, slug string) (*gorm.DB, uint) {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping Postgres container test in -short")
	}
	gdb := startGenesisPostgres(t).DB
	previousDB := db
	SetTestDB(gdb)
	t.Cleanup(func() { SetTestDB(previousDB) })
	return gdb, seedGenesisBusiness(t, gdb, slug)
}

func runTogether(t *testing.T, calls ...func() error) {
	t.Helper()
	errs := make([]error, len(calls))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, call := range calls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = call()
		}()
	}
	close(start)
	wg.Wait()
	for _, err := range errs {
		require.NoError(t, err)
	}
}

// One Save in Currency & Languages sends the currency and the timezone as two
// requests. Both load the row before either writes it.
func TestUpdateBusinessChangesOverlapping_Postgres(t *testing.T) {
	gdb, id := startOverlapDB(t, "overlap-business")
	edits := []func(*Business){
		func(b *Business) { b.DisplayCurrency = "GBP" },
		func(b *Business) { b.Timezone = "Asia/Tokyo" },
		func(b *Business) { b.Description = "Open late" },
		func(b *Business) { b.SettlementAddr = "0x2222222222222222222222222222222222222222" },
		func(b *Business) { b.WelcomeMessage = "Hi"; b.ShowWelcomeMessage = !b.ShowWelcomeMessage },
	}
	rows := make([]*Business, len(edits))
	calls := make([]func() error, len(edits))
	for i := range edits {
		row, err := GetBusinessByID(id)
		require.NoError(t, err)
		rows[i] = row
		calls[i] = func() error {
			before := *row
			edits[i](row)
			return UpdateBusinessChanges(&before, row)
		}
	}
	shown := rows[0].ShowWelcomeMessage
	runTogether(t, calls...)

	var saved Business
	require.NoError(t, gdb.First(&saved, id).Error)
	require.Equal(t, "GBP", saved.DisplayCurrency)
	require.Equal(t, "Asia/Tokyo", saved.Timezone)
	require.Equal(t, "Open late", saved.Description)
	require.Equal(t, "0x2222222222222222222222222222222222222222", saved.SettlementAddr)
	require.Equal(t, "Hi", saved.WelcomeMessage)
	require.Equal(t, !shown, saved.ShowWelcomeMessage)

	// The answer to a request also carries what the other one saved.
	stale := saved
	require.NoError(t, gdb.Model(&Business{}).Where("id = ?", id).Update("phone", "555").Error)
	before := stale
	stale.Website = "https://example.test"
	require.NoError(t, UpdateBusinessChanges(&before, &stale))
	require.Equal(t, "555", stale.Phone)
}

// Each request on its own keeps the two payout wallets apart; together they
// must not make them equal.
func TestUpdateBusinessChangesKeepsPayoutWalletsApart_Postgres(t *testing.T) {
	gdb, id := startOverlapDB(t, "overlap-wallets")
	const wallet = "0x2222222222222222222222222222222222222222"
	sales, err := GetBusinessByID(id)
	require.NoError(t, err)
	tips := *sales
	before := *sales
	sales.SettlementAddr = wallet
	require.NoError(t, UpdateBusinessChanges(&before, sales))
	tips.TippingAddr = wallet
	require.ErrorIs(t, UpdateBusinessChanges(&before, &tips), ErrPayoutWalletsMatch)
	var saved Business
	require.NoError(t, gdb.First(&saved, id).Error)
	require.Equal(t, wallet, saved.SettlementAddr)
	require.Empty(t, saved.TippingAddr)
}

func TestPricingCurrencyRefusedWhileMoneyIsOpen_Postgres(t *testing.T) {
	gdb, id := startOverlapDB(t, "currency-in-use")
	change := func(currency string) error {
		row, err := GetBusinessByID(id)
		require.NoError(t, err)
		before := *row
		row.DefaultCurrency = currency
		row.DisplayCurrency = currency
		return UpdateBusinessChanges(&before, row)
	}
	bill := &Bill{BusinessID: id, BillNumber: "CUR-1", Items: "[]", TotalAmount: 1800, Status: BillStatusPartial}
	require.NoError(t, gdb.Create(bill).Error)
	drawer := &CashRegisterSession{BusinessID: id, Status: CashRegisterSessionStatusOpen, OpenedAt: time.Now()}
	require.NoError(t, gdb.Create(drawer).Error)

	var inUse *PricingCurrencyInUseError
	require.ErrorAs(t, change("EUR"), &inUse)
	require.EqualValues(t, 1, inUse.OpenBills)
	require.True(t, inUse.DrawerOpen)
	saved, err := GetBusinessByID(id)
	require.NoError(t, err)
	require.NotEqual(t, "EUR", saved.DefaultCurrency)
	require.NotEqual(t, "EUR", saved.DisplayCurrency, "a refused save changes nothing")

	require.NoError(t, change("USD"), "a blank currency already counts as USD")

	require.NoError(t, gdb.Model(bill).Update("status", BillStatusPaid).Error)
	require.ErrorAs(t, change("EUR"), &inUse)
	require.Zero(t, inUse.OpenBills)

	require.NoError(t, gdb.Model(drawer).Updates(map[string]any{"status": CashRegisterSessionStatusClosed, "closed_at": time.Now()}).Error)
	require.NoError(t, change("EUR"))
}

func TestOtherSettingsOverlapping_Postgres(t *testing.T) {
	gdb, id := startOverlapDB(t, "overlap-others")

	_, err := GetReservationSettings(id)
	require.NoError(t, err)
	runTogether(t,
		func() error {
			_, err := ChangeReservationSettings(id, func(s *ReservationSettings) error { s.MaxPartySize = 9; return nil })
			return err
		},
		func() error {
			_, err := ChangeReservationSettings(id, func(s *ReservationSettings) error { s.SendReminderEmail = false; return nil })
			return err
		},
		func() error {
			_, err := ChangeReservationSettings(id, func(s *ReservationSettings) error { s.MaxAdvanceDays = 77; return nil })
			return err
		},
	)
	settings, err := GetReservationSettings(id)
	require.NoError(t, err)
	require.Equal(t, 9, settings.MaxPartySize)
	require.False(t, settings.SendReminderEmail)
	require.Equal(t, 77, settings.MaxAdvanceDays)

	table := &Table{BusinessID: id, Name: "T1", TableCode: "OVERLAP1", Capacity: 4, IsActive: true}
	require.NoError(t, gdb.Create(table).Error)
	renamed, resized := *table, *table
	renamed.Name = "Window"
	resized.SetSeats(6)
	require.NoError(t, UpdateTableAndLayout(table, &renamed, true, false, false))
	require.NoError(t, UpdateTableAndLayout(table, &resized, false, true, false))
	var savedTable Table
	require.NoError(t, gdb.First(&savedTable, table.ID).Error)
	require.Equal(t, "Window", savedTable.Name)
	require.Equal(t, 6, savedTable.Capacity)

	bundle := &Bundle{BusinessID: id, Name: "Lunch", Price: 1000, Currency: "USD", Items: "[]", IsActive: true}
	require.NoError(t, CreateBundle(bundle))
	paused, priced := *bundle, *bundle
	paused.IsActive = false
	priced.Price = 1200
	require.NoError(t, UpdateBundle(bundle, &paused))
	require.NoError(t, UpdateBundle(bundle, &priced))
	savedBundle, err := GetBundleByID(bundle.ID)
	require.NoError(t, err)
	require.False(t, savedBundle.IsActive)
	require.EqualValues(t, 1200, savedBundle.Price)

	_, _, _, err = AddMenuCategory(id, MenuCategory{Name: "Start"})
	require.NoError(t, err)
	adds := make([]func() error, 3)
	for i := range adds {
		adds[i] = func() error {
			_, _, _, err := AddMenuCategory(id, MenuCategory{Name: fmt.Sprintf("C%d", i)})
			return err
		}
	}
	runTogether(t, adds...)
	_, categories, err := GetMenuByBusinessID(id)
	require.NoError(t, err)
	require.Len(t, categories, 4)
}
