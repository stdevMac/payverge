package database

import (
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func menuImportCategories(name string) []MenuCategory {
	return []MenuCategory{{Name: name, Items: []MenuItem{{Name: name + " dish", Price: 3}}}}
}

func importMenuForTest(t *testing.T, businessID uint, name, key string) (uint, bool, error) {
	t.Helper()
	categories := menuImportCategories(name)
	hash, err := MenuImportContentHash(categories)
	require.NoError(t, err)
	return ImportMenuCategoriesOnce(businessID, categories, key, hash)
}

func menuCategoryNames(t *testing.T, businessID uint) []string {
	t.Helper()
	_, categories, err := GetMenuByBusinessID(businessID)
	require.NoError(t, err)
	names := make([]string, 0, len(categories))
	for _, category := range categories {
		names = append(names, category.Name)
	}
	return names
}

func TestImportMenuCategoriesOnce(t *testing.T) {
	setupTestDB(t)
	require.NoError(t, db.AutoMigrate(&Business{}, &Menu{}, &MenuImportReceipt{}))
	venue, _ := seedMenuForBulkWrite(t)
	other := &Business{BusinessId: "other-import", Name: "Other"}
	require.NoError(t, db.Create(other).Error)

	version, replayed, err := importMenuForTest(t, venue.ID, "Drinks", "key-1")
	require.NoError(t, err)
	require.False(t, replayed)
	require.EqualValues(t, 2, version)

	version, replayed, err = importMenuForTest(t, venue.ID, "Drinks", "key-1")
	require.NoError(t, err)
	require.True(t, replayed)
	require.EqualValues(t, 2, version, "the first result comes back")
	require.Equal(t, []string{"Mains", "Drinks"}, menuCategoryNames(t, venue.ID))

	_, _, err = importMenuForTest(t, venue.ID, "Edited drinks", "key-1")
	require.ErrorIs(t, err, ErrMenuAlreadyImported)
	require.Equal(t, []string{"Mains", "Drinks"}, menuCategoryNames(t, venue.ID))

	_, replayed, err = importMenuForTest(t, venue.ID, "Drinks", "key-2")
	require.NoError(t, err)
	require.False(t, replayed, "a new review may add the same dishes on purpose")

	_, replayed, err = importMenuForTest(t, other.ID, "Drinks", "key-1")
	require.NoError(t, err)
	require.False(t, replayed, "keys belong to one venue")
	require.Equal(t, []string{"Drinks"}, menuCategoryNames(t, other.ID))
}

// The key must stay usable when nothing was imported.
func TestImportMenuCategoriesOnce_FailedImportKeepsTheKeyFree(t *testing.T) {
	setupTestDB(t)
	require.NoError(t, db.AutoMigrate(&Business{}, &Menu{}, &MenuImportReceipt{}))
	venue, _ := seedMenuForBulkWrite(t)

	require.NoError(t, db.Callback().Update().Before("gorm:update").Register("test:fail_menu", func(tx *gorm.DB) {
		if tx.Statement.Table == "menus" {
			_ = tx.AddError(gorm.ErrInvalidData)
		}
	}))
	_, _, err := importMenuForTest(t, venue.ID, "Drinks", "key-1")
	require.Error(t, err)
	require.NoError(t, db.Callback().Update().Remove("test:fail_menu"))

	_, replayed, err := importMenuForTest(t, venue.ID, "Drinks", "key-1")
	require.NoError(t, err)
	require.False(t, replayed)
	require.Equal(t, []string{"Mains", "Drinks"}, menuCategoryNames(t, venue.ID))
}

// Pasting more drinks later fills the category that is there.
func TestImportMenuCategoriesOnce_JoinsACategoryOfTheSameName(t *testing.T) {
	setupTestDB(t)
	require.NoError(t, db.AutoMigrate(&Business{}, &Menu{}, &MenuImportReceipt{}))
	venue := &Business{BusinessId: "join-import", Name: "Join"}
	require.NoError(t, db.Create(venue).Error)
	_, err := AppendMenuCategories(venue.ID, []MenuCategory{
		{Name: "Drinks", Description: "Cold", Items: []MenuItem{{Name: "Water", Price: 2}}},
		{Name: "Mains", Items: []MenuItem{{Name: "Pie", Price: 9}}},
	})
	require.NoError(t, err)
	_, before, err := GetMenuByBusinessID(venue.ID)
	require.NoError(t, err)

	more := []MenuCategory{
		{Name: " drinks ", Items: []MenuItem{{Name: "Tea", Price: 2.5}, {Name: "Water", Price: 3}}},
		{Name: "Brunch", Items: []MenuItem{{Name: "Pancakes", Price: 9}}},
		{Name: "brunch", Items: []MenuItem{{Name: "Waffles", Price: 8}}},
		{Name: "", Items: []MenuItem{{Name: "Loose", Price: 1}}},
	}
	hash, err := MenuImportContentHash(more)
	require.NoError(t, err)
	for _, wantReplay := range []bool{false, true} {
		_, replayed, err := ImportMenuCategoriesOnce(venue.ID, more, "key-1", hash)
		require.NoError(t, err)
		require.Equal(t, wantReplay, replayed)

		_, after, err := GetMenuByBusinessID(venue.ID)
		require.NoError(t, err)
		require.Equal(t, []string{"Drinks", "Mains", "Brunch", ""}, menuCategoryNames(t, venue.ID))
		require.Equal(t, before[0].ID, after[0].ID)
		require.Equal(t, "Cold", after[0].Description)
		require.Len(t, after[0].Items, 3)
		require.Equal(t, before[0].Items[0], after[0].Items[0], "dishes on the menu stay as they are")
		require.Equal(t, "Tea", after[0].Items[1].Name)
		require.NotEmpty(t, after[0].Items[1].ID)
		require.Equal(t, before[1], after[1])
		require.Len(t, after[2].Items, 2, "also when a list repeats its own heading")
	}
}
