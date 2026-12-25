package database

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupHistoryNames(t testing.TB) {
	t.Helper()
	setupBillHistoryDB(t, 0)
	require.NoError(t, db.AutoMigrate(&Staff{}, &User{}))
	require.NoError(t, db.Create(&[]Staff{
		{BusinessID: 1, Email: "Ana@resto.test", Name: "Ana López", Role: StaffRoleServer, InvitedBy: "o"},
		{BusinessID: 2, Email: "other@resto.test", Name: "Someone Else", Role: StaffRoleServer, InvitedBy: "o"},
	}).Error)
	require.NoError(t, db.Create(&User{Email: "owner@resto.test", Name: "Olga"}).Error)
}

// countQueries counts the raw reads that run while fn does.
func countQueries(t testing.TB, fn func()) int {
	t.Helper()
	queries := 0
	name := "count_" + t.Name()
	require.NoError(t, db.Callback().Row().Before("gorm:row").Register(name, func(*gorm.DB) { queries++ }))
	require.NoError(t, db.Callback().Query().Before("gorm:query").Register(name, func(*gorm.DB) { queries++ }))
	fn()
	require.NoError(t, db.Callback().Row().Remove(name))
	require.NoError(t, db.Callback().Query().Remove(name))
	return queries
}

func TestNameBillHistoryActors(t *testing.T) {
	setupHistoryNames(t)
	history := []BillHistoryEvent{
		{Actor: "ana@resto.test"}, {Actor: "owner@resto.test"}, {Actor: "other@resto.test"},
		{Actor: "system"}, {Actor: "0xabc"}, {Actor: ""}, {Actor: "ANA@resto.test"},
	}
	queries := countQueries(t, func() { require.NoError(t, NameBillHistoryActors(1, history)) })
	var got []string
	for _, event := range history {
		got = append(got, event.ActorName)
	}
	// Staff of another business are never named.
	assert.Equal(t, []string{"Ana López", "Olga", "", "", "", "", "Ana López"}, got)
	assert.Equal(t, 2, queries, "one staff and one account read, whatever the history length")

	var ana, other Staff
	require.NoError(t, db.Where("business_id = 1").First(&ana).Error)
	require.NoError(t, db.Where("business_id = 2").First(&other).Error)
	require.NoError(t, db.Model(&ana).Update("is_active", false).Error)
	byID := []BillHistoryEvent{
		{Actor: fmt.Sprintf("staff:%d", ana.ID)}, {Actor: fmt.Sprintf("staff:%d", other.ID)}, {Actor: "staff:Ana"}, {Actor: "owner@resto.test"},
	}
	require.NoError(t, NameBillHistoryActors(1, byID))
	assert.Equal(t, "Ana López", byID[0].ActorName, "someone who left keeps their name")
	assert.Empty(t, byID[1].ActorName)
	assert.Empty(t, byID[2].ActorName)
	assert.Equal(t, "Olga", byID[3].ActorName)

	staffOnly := []BillHistoryEvent{{Actor: "ana@resto.test"}, {Actor: "ana@resto.test"}}
	assert.Equal(t, 1, countQueries(t, func() { require.NoError(t, NameBillHistoryActors(1, staffOnly)) }))
	assert.Equal(t, 0, countQueries(t, func() {
		require.NoError(t, NameBillHistoryActors(1, []BillHistoryEvent{{Actor: "guest"}}))
	}))
}

func BenchmarkBillHistoryWithActorNames(b *testing.B) {
	billID := setupBillHistoryDB(b, 500)
	require.NoError(b, db.AutoMigrate(&Staff{}, &User{}))
	require.NoError(b, db.Exec("CREATE UNIQUE INDEX idx_staff_business_email_lower ON staff (business_id, lower(trim(email)))").Error)
	require.NoError(b, db.Create(&Staff{BusinessID: 1, Email: "ana@resto.test", Name: "Ana", Role: StaffRoleServer, InvitedBy: "o"}).Error)
	require.NoError(b, db.Exec("UPDATE bill_history_events SET actor = 'ana@resto.test'").Error)
	for _, named := range []bool{false, true} {
		name := "before"
		if named {
			name = "after"
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				events, _, err := GetBillHistoryByBillIDLimited(billID, 50)
				if err != nil {
					b.Fatal(err)
				}
				if named {
					if err := NameBillHistoryActors(1, events); err != nil || events[0].ActorName != "Ana" {
						b.Fatal(err, events[0].ActorName)
					}
				}
			}
		})
	}
}

func TestNameOrderCancelActors(t *testing.T) {
	setupHistoryNames(t)
	orders := []Order{
		{Status: OrderStatusApproved, CancelledBy: "owner@resto.test"},
		{Status: OrderStatusOrderCancelled, CancelledBy: "ana@resto.test"},
		{Status: OrderStatusOrderCancelled, CancelledBy: "owner@resto.test"},
		{Status: OrderStatusOrderCancelled, CancelledBy: "guest"},
	}
	require.Equal(t, 2, countQueries(t, func() { require.NoError(t, NameOrderCancelActors(1, orders)) }))
	assert.Empty(t, orders[0].CancelledByName)
	assert.Equal(t, "Ana López", orders[1].CancelledByName)
	assert.Equal(t, "Olga", orders[2].CancelledByName)
	assert.Empty(t, orders[3].CancelledByName)
	require.Zero(t, countQueries(t, func() { require.NoError(t, NameOrderCancelActors(1, orders[:1])) }), "a list without a cancelled order")
}

func TestDeliveryHistoryNamesPeopleKnownByEmail(t *testing.T) {
	setupHistoryNames(t)
	history := []DeliveryStatusHistory{{ChangedBy: "ana@resto.test"}, {ChangedBy: "owner@resto.test"}, {ChangedBy: "system"}}
	require.NoError(t, NameDeliveryHistoryActors(1, history))
	assert.Equal(t, "Ana López", history[0].ChangedByName)
	assert.Equal(t, "Olga", history[1].ChangedByName)
	assert.Empty(t, history[2].ChangedByName)
}

func BenchmarkNameOrderCancelActors(b *testing.B) {
	setupHistoryNames(b)
	for _, cancelled := range []int{0, 20} {
		b.Run(fmt.Sprintf("cancelled_%d", cancelled), func(b *testing.B) {
			orders := make([]Order, 100)
			for i := range orders {
				orders[i].Status = OrderStatusApproved
				if i < cancelled {
					orders[i] = Order{Status: OrderStatusOrderCancelled, CancelledBy: "ana@resto.test"}
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := NameOrderCancelActors(1, orders); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
