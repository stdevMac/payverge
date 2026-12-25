package server

import (
	"context"
	"fmt"
	"testing"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/testperf/genesisdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// A guest whose language has no text reads English when it is stored. The menu
// still counts as incomplete, so the missing texts keep being translated.
func TestGuestMenuFallsBackToEnglish(t *testing.T) {
	db := setupMenuTranslationTestDB(t)
	const bizID = uint(41)
	categories := []database.MenuCategory{{Name: "Platos", Items: []database.MenuItem{
		{Name: "Milanesa", Description: "Con papas"},
		{Name: "Pizza"},
		{Name: "Locro", Options: []database.MenuItemOption{{Name: "Grande"}}},
	}}}
	bundles := []database.Bundle{{ID: 5, BusinessID: bizID, Name: "Menú del día"}}
	seedTranslationWithOriginal(t, db, bizID, "category", 0, "name", "fr", "Platos", "Plats")
	seedTranslationWithOriginal(t, db, bizID, "category", 0, "name", "en", "Platos", "Mains")
	seedTranslationWithOriginal(t, db, bizID, "menu_item", 0, "name", "en", "Milanesa", "Breaded steak")
	seedTranslationWithOriginal(t, db, bizID, "menu_item", 0, "description", "en", "Con ensalada", "With salad")
	seedTranslationWithOriginal(t, db, bizID, "menu_item", 1, "name", "fr", "Pizza", "Pizza")
	seedTranslationWithOriginal(t, db, bizID, "menu_item", 1, "name", "en", "Pizza", "Pizza pie")
	seedTranslationWithOriginal(t, db, bizID, "bundle", 5, "name", "en", "Menú del día", "Meal of the day")

	var queries int64
	require.NoError(t, db.Callback().Row().After("gorm:row").
		Register("count_translation_reads", func(*gorm.DB) { queries++ }))
	translate := func(language, venue string) ([]database.MenuCategory, []database.Bundle, bool, string) {
		queries = 0
		menu, _, translatedBundles, missing, missingPromotions, revision, err :=
			translateGuestMenuForLanguage(bizID, categories, nil, bundles, language, venue)
		require.NoError(t, err)
		return menu, translatedBundles, missing && missingPromotions, revision
	}

	menu, translatedBundles, missing, revision := translate("fr", "es")
	assert.Equal(t, "Plats", menu[0].Name, "the guest's own language wins")
	assert.Equal(t, "Breaded steak", menu[0].Items[0].Name)
	assert.Equal(t, "Con papas", menu[0].Items[0].Description, "English of an older text is not used")
	assert.Equal(t, "Pizza", menu[0].Items[1].Name, "a name that stays the same is translated")
	assert.Equal(t, "Locro", menu[0].Items[2].Name, "no English either: as the venue wrote it")
	assert.Equal(t, "Meal of the day", translatedBundles[0].Name)
	assert.True(t, missing)
	assert.EqualValues(t, 2, queries)

	seedTranslationWithOriginal(t, db, bizID, "menu_item", 2, "name", "en", "Locro", "Corn stew")
	_, _, _, changed := translate("fr", "es")
	assert.NotEqual(t, revision, changed, "new English text must change the cache tag")

	// Spanish written by the venue is closer to an es-AR guest than English.
	menu, _, _, _ = translate("es-AR", "es")
	assert.Equal(t, "Milanesa", menu[0].Items[0].Name)
	assert.EqualValues(t, 1, queries)
	menu, _, _, _ = translate("en", "es")
	assert.Equal(t, "Breaded steak", menu[0].Items[0].Name)
	assert.EqualValues(t, 1, queries)
}

// A menu that is fully translated keeps its single read.
func TestTranslatedGuestMenuReadsOnce(t *testing.T) {
	db := setupMenuTranslationTestDB(t)
	const bizID = uint(42)
	seedTranslationWithOriginal(t, db, bizID, "category", 0, "name", "fr", "Platos", "Plats")
	seedTranslationWithOriginal(t, db, bizID, "category", 0, "name", "en", "Platos", "Mains")
	var queries int64
	require.NoError(t, db.Callback().Row().After("gorm:row").
		Register("count_translation_reads", func(*gorm.DB) { queries++ }))

	menu, _, _, missing, _, _, err := translateGuestMenuForLanguage(
		bizID, []database.MenuCategory{{Name: "Platos"}}, nil, nil, "fr", "es")
	require.NoError(t, err)
	assert.Equal(t, "Plats", menu[0].Name)
	assert.False(t, missing)
	assert.EqualValues(t, 1, queries)
}

// BenchmarkTranslateGuestMenuForLanguage covers the whole translation step of a
// guest menu: 10 categories of 10 dishes from a Spanish venue, read in French,
// with stored French and English rows for every name and description, then with
// some and with all French rows gone.
func BenchmarkTranslateGuestMenuForLanguage(b *testing.B) {
	if testing.Short() {
		b.Skip("needs Docker or TEST_DATABASE_URL")
	}
	pg, err := genesisdb.Start(context.Background())
	require.NoError(b, err)
	b.Cleanup(func() { _ = pg.Terminate(context.Background()) })
	db := pg.DB
	database.SetTestDB(db)
	require.NoError(b, db.Exec("INSERT INTO businesses (id, business_id, name, owner_address, settlement_addr, tipping_addr, created_at, updated_at) VALUES (31, 'bench-tr', 'Bench', 'x', 'x', 'x', now(), now())").Error)
	const bizID = uint(31)
	var rows []database.Translation
	add := func(entityType string, entityID uint, field, original string) {
		for _, lang := range []string{"fr", "en"} {
			rows = append(rows, database.Translation{BusinessID: bizID, EntityType: entityType, EntityID: entityID,
				FieldName: field, LanguageCode: lang, OriginalText: original, TranslatedText: original + " " + lang})
		}
	}
	categories := make([]database.MenuCategory, 10)
	for i := range categories {
		categories[i].Name = fmt.Sprintf("Categoria %d", i)
		add("category", uint(i), "name", categories[i].Name)
		for j := 0; j < 10; j++ {
			item := database.MenuItem{Name: fmt.Sprintf("Plato %d-%d", i, j), Description: "Con papas y salsa de la casa"}
			add("menu_item", uint(i*1000+j), "name", item.Name)
			add("menu_item", uint(i*1000+j), "description", item.Description)
			categories[i].Items = append(categories[i].Items, item)
		}
	}
	require.NoError(b, db.CreateInBatches(&rows, 50).Error)
	require.NoError(b, db.Exec("ANALYZE translations").Error)
	run := func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, _, _, _, _, _, err := translateGuestMenuForLanguage(bizID, categories, nil, nil, "fr", "es"); err != nil {
				b.Fatal(err)
			}
		}
	}
	b.Run("translated", run)
	require.NoError(b, db.Exec("DELETE FROM translations WHERE language_code = 'fr' AND entity_type = 'menu_item' AND entity_id % 10 = 0").Error)
	b.Run("ten_dishes_missing", run)
	require.NoError(b, db.Exec("DELETE FROM translations WHERE language_code = 'fr'").Error)
	b.Run("nothing_translated", run)
}
