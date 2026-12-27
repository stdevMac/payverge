package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/spaces"
)

// callSpace runs one operator space handler and decodes its answer.
func callSpace(t *testing.T, biz *database.Business, handler gin.HandlerFunc, spaceID uint, body any, wantStatus int) map[string]json.RawMessage {
	t.Helper()
	c, w := spaceOwnerContext(t, biz, http.MethodPost, "/", body)
	c.Params = gin.Params{{Key: "id", Value: biz.BusinessId}, {Key: "spaceId", Value: fmt.Sprint(spaceID)}}
	handler(c)
	require.Equal(t, wantStatus, w.Code, w.Body.String())
	var out map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
	return out
}

func putLayout(t *testing.T, biz *database.Business, spaceID uint, tables ...spaces.LayoutTable) {
	t.Helper()
	callSpace(t, biz, PutSpaceLayoutDraft, spaceID, map[string]any{
		"expected_revision": reloadSpace(t, biz, spaceID).DraftRevision,
		"layout":            spaces.LayoutDocument{SchemaVersion: 1, WidthMm: 5000, HeightMm: 4000, Tables: tables},
	}, http.StatusOK)
}

func publishSpace(t *testing.T, biz *database.Business, spaceID uint) {
	t.Helper()
	callSpace(t, biz, PublishSpaceLayout, spaceID,
		map[string]any{"expected_revision": reloadSpace(t, biz, spaceID).DraftRevision}, http.StatusOK)
}

func reloadSpace(t *testing.T, biz *database.Business, spaceID uint) *database.RestaurantSpace {
	t.Helper()
	space, err := database.GetRestaurantSpaceByID(biz.ID, spaceID)
	require.NoError(t, err)
	return space
}

func layoutTables(t *testing.T, raw []byte) []spaces.LayoutTable {
	t.Helper()
	doc, err := spaces.ParseLayoutDocument(raw)
	require.NoError(t, err)
	return doc.Tables
}

func placed(id uint, name string, seats int) spaces.LayoutTable {
	low, high, drawn := 2, seats, seats
	return spaces.LayoutTable{
		TableID: id, Name: name, XMm: 100, YMm: 100, WidthMm: 900, HeightMm: 900, Shape: "square",
		MinCapacity: &low, MaxCapacity: &high, VisibleSeatCount: &drawn,
	}
}

// newSpaceTables creates a space with n four-seat tables assigned to it.
func newSpaceTables(t *testing.T, suffix string, n int) (*database.Business, *database.RestaurantSpace, []database.Table) {
	t.Helper()
	setupSpaceHandlerTestDB(t)
	biz := createSpaceHandlerBusiness(t, suffix)
	space := &database.RestaurantSpace{BusinessID: biz.ID, Name: "Main", SpaceType: "indoor"}
	require.NoError(t, database.CreateRestaurantSpace(space))
	tables := make([]database.Table, n)
	ids := make([]uint, n)
	for i := range tables {
		tables[i] = database.Table{
			BusinessID: biz.ID, TableCode: fmt.Sprintf("%s-%d", suffix, i), Name: fmt.Sprintf("T%d", i+1), Capacity: 4, IsActive: true,
		}
		require.NoError(t, database.GetDB().Create(&tables[i]).Error)
		ids[i] = tables[i].ID
	}
	require.NoError(t, database.AssignTablesToSpace(biz.ID, space.ID, ids))
	return biz, space, tables
}

func reloadTable(t *testing.T, id uint) database.Table {
	t.Helper()
	table, err := database.GetTableByID(id)
	require.NoError(t, err)
	return *table
}

func updateTableDetails(t *testing.T, biz *database.Business, tableID uint, body map[string]any) {
	t.Helper()
	c, w := spaceOwnerContext(t, biz, http.MethodPut, "/", body)
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(tableID)}}
	UpdateTableDetails(c)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
}

func TestTableEditReachesReservationsAndThePublishedPlan(t *testing.T) {
	for name, update := range map[string]func(*testing.T, *database.Business, uint, map[string]any){
		"details": updateTableDetails,
		"full": func(t *testing.T, biz *database.Business, tableID uint, body map[string]any) {
			c, w := spaceOwnerContext(t, biz, http.MethodPut, "/", body)
			c.Params = gin.Params{{Key: "id", Value: biz.BusinessId}, {Key: "tableId", Value: fmt.Sprint(tableID)}}
			UpdateTable(c)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		},
	} {
		t.Run(name, func(t *testing.T) {
			biz, space, tables := newSpaceTables(t, "seat-edit-"+name, 1)
			id := tables[0].ID
			putLayout(t, biz, space.ID, placed(id, "T1", 4))
			publishSpace(t, biz, space.ID)
			before := reloadSpace(t, biz, space.ID)

			update(t, biz, id, map[string]any{"name": "Window 1", "capacity": 8})
			row := reloadTable(t, id)
			assert.Equal(t, 8, row.Capacity)
			assert.Equal(t, 8, *row.MaxCapacity)
			assert.Equal(t, 8, *row.VisibleSeatCount)
			after := reloadSpace(t, biz, space.ID)
			assert.Equal(t, before.DraftRevision+1, after.DraftRevision, "an open editor must get a conflict")
			assert.False(t, after.HasUnpublishedChanges)

			publishSpace(t, biz, space.ID)
			row = reloadTable(t, id)
			assert.Equal(t, 8, row.Capacity)
			assert.Equal(t, "Window 1", row.Name)
			assert.Equal(t, tables[0].TableCode, row.TableCode)

			update(t, biz, id, map[string]any{"capacity": 1})
			assert.Equal(t, 1, *reloadTable(t, id).MinCapacity)
			publishSpace(t, biz, space.ID)
			assert.Equal(t, 1, reloadTable(t, id).Capacity)
		})
	}
}

func TestPublishKeepsABanquetTableOverNinetyNineSeats(t *testing.T) {
	biz, space, tables := newSpaceTables(t, "banquet", 1)
	id := tables[0].ID
	putLayout(t, biz, space.ID, placed(id, "T1", 4))
	publishSpace(t, biz, space.ID)

	updateTableDetails(t, biz, id, map[string]any{"capacity": 120})
	publishSpace(t, biz, space.ID)
	row := reloadTable(t, id)
	assert.Equal(t, 120, row.Capacity)
	assert.Equal(t, 120, *row.MaxCapacity)

	// A plan drawn with the real number of seats can be published too.
	putLayout(t, biz, space.ID, placed(id, "T1", 130))
	publishSpace(t, biz, space.ID)
	assert.Equal(t, 130, reloadTable(t, id).Capacity)
}

func TestResendingTheSameSeatsKeepsThePlanUntouched(t *testing.T) {
	biz, space, tables := newSpaceTables(t, "seat-same", 1)
	entry := placed(tables[0].ID, "T1", 4)
	drawn := 3
	entry.VisibleSeatCount = &drawn
	putLayout(t, biz, space.ID, entry)
	publishSpace(t, biz, space.ID)
	before := reloadSpace(t, biz, space.ID).DraftRevision

	updateTableDetails(t, biz, tables[0].ID, map[string]any{"name": "T1", "capacity": 4})
	assert.Equal(t, 3, *reloadTable(t, tables[0].ID).VisibleSeatCount)
	assert.Equal(t, before, reloadSpace(t, biz, space.ID).DraftRevision)
}

func TestPublishRenamesTableAndReleasesRemovedOnes(t *testing.T) {
	biz, space, tables := newSpaceTables(t, "release", 2)
	putLayout(t, biz, space.ID, placed(tables[0].ID, "T1", 4), placed(tables[1].ID, "T2", 4))
	publishSpace(t, biz, space.ID)

	putLayout(t, biz, space.ID, placed(tables[0].ID, " Window 1 ", 4))
	publishSpace(t, biz, space.ID)
	assert.Equal(t, "Window 1", reloadTable(t, tables[0].ID).Name)
	removed := reloadTable(t, tables[1].ID)
	assert.Nil(t, removed.SpaceID)
	assert.True(t, removed.IsActive)
	assert.Equal(t, tables[1].TableCode, removed.TableCode)
	unassigned, err := database.ListUnassignedTables(biz.ID)
	require.NoError(t, err)
	require.Len(t, unassigned, 1)

	putLayout(t, biz, space.ID, placed(tables[0].ID, "", 4))
	publishSpace(t, biz, space.ID)
	assert.Equal(t, "Window 1", reloadTable(t, tables[0].ID).Name, "an empty name does not blank the table")
}

func TestSpaceDetailLeavesOutDeletedTables(t *testing.T) {
	biz, space, tables := newSpaceTables(t, "deleted", 2)
	putLayout(t, biz, space.ID, placed(tables[0].ID, "T1", 4), placed(tables[1].ID, "T2", 4))
	publishSpace(t, biz, space.ID)
	require.NoError(t, database.DeleteTable(tables[1].ID))

	var listed []database.Table
	require.NoError(t, json.Unmarshal(callSpace(t, biz, GetSpace, space.ID, nil, http.StatusOK)["tables"], &listed))
	require.Len(t, listed, 1)
	assert.Equal(t, tables[0].ID, listed[0].ID)
	drawn := layoutTables(t, callSpace(t, biz, GetSpaceLayoutDraft, space.ID, nil, http.StatusOK)["layout"])
	require.Len(t, drawn, 1)
	assert.Equal(t, tables[0].ID, drawn[0].TableID)
}

// Table edits made before they were copied into the plan left the stored
// layouts behind. The editor must open with the live values.
func TestDraftOfAnUpgradedVenueOpensWithLiveTableValues(t *testing.T) {
	biz, space, tables := newSpaceTables(t, "upgrade", 2)
	putLayout(t, biz, space.ID, placed(tables[0].ID, "T1", 4), placed(tables[1].ID, "T2", 4))
	publishSpace(t, biz, space.ID)
	require.NoError(t, database.GetDB().Model(&database.Table{}).Where("business_id = ?", biz.ID).
		Updates(map[string]any{"name": "Renamed", "capacity": 8}).Error)
	// The second table also has a newer, unpublished edit in the draft.
	putLayout(t, biz, space.ID, placed(tables[0].ID, "T1", 4), placed(tables[1].ID, "Draft name", 6))
	stored := reloadSpace(t, biz, space.ID)

	drawn := layoutTables(t, callSpace(t, biz, GetSpaceLayoutDraft, space.ID, nil, http.StatusOK)["layout"])
	require.Len(t, drawn, 2)
	assert.Equal(t, "Renamed", drawn[0].Name)
	assert.Equal(t, 8, *drawn[0].MaxCapacity)
	assert.Equal(t, 8, *drawn[0].VisibleSeatCount)
	assert.Equal(t, "Draft name", drawn[1].Name)
	assert.Equal(t, 6, *drawn[1].MaxCapacity)
	assert.Equal(t, stored.DraftRevision, reloadSpace(t, biz, space.ID).DraftRevision, "opening saves nothing")
}

func TestDuplicatedSpacePublishesWithItsOwnTables(t *testing.T) {
	biz, space, tables := newSpaceTables(t, "dup", 2)
	region := uint(7)
	first := placed(tables[0].ID, "T1", 4)
	first.RegionID = &region
	putLayout(t, biz, space.ID, first, placed(tables[1].ID, "T2", 6))
	publishSpace(t, biz, space.ID)

	var cloneID uint
	require.NoError(t, json.Unmarshal(callSpace(t, biz, DuplicateSpace, space.ID, map[string]any{"name": "Upstairs"}, http.StatusCreated)["id"], &cloneID))
	publishSpace(t, biz, cloneID)
	copies, err := database.ListTablesBySpace(biz.ID, cloneID)
	require.NoError(t, err)
	require.Len(t, copies, 2)
	assert.Equal(t, "T1 copy", copies[0].Name)
	assert.Nil(t, copies[0].RegionID)
	assert.Equal(t, 6, copies[1].Capacity)

	// Publishing the copy again must not create more.
	publishSpace(t, biz, cloneID)
	copies, err = database.ListTablesBySpace(biz.ID, cloneID)
	require.NoError(t, err)
	assert.Len(t, copies, 2)
	for _, table := range tables {
		original := reloadTable(t, table.ID)
		assert.Equal(t, space.ID, *original.SpaceID)
		assert.Equal(t, table.TableCode, original.TableCode)
	}
}

// Copies made by earlier versions still point at the tables of the original.
func TestOldCopyOfASpaceOpensWithDetachedTables(t *testing.T) {
	biz, space, tables := newSpaceTables(t, "oldcopy", 1)
	putLayout(t, biz, space.ID, placed(tables[0].ID, "T1", 4))
	publishSpace(t, biz, space.ID)
	clone := &database.RestaurantSpace{
		BusinessID: biz.ID, Name: "Old copy", SpaceType: "indoor", DraftLayoutJSON: reloadSpace(t, biz, space.ID).DraftLayoutJSON,
	}
	require.NoError(t, database.CreateRestaurantSpace(clone))

	drawn := layoutTables(t, callSpace(t, biz, GetSpaceLayoutDraft, clone.ID, nil, http.StatusOK)["layout"])
	require.Len(t, drawn, 1)
	assert.True(t, drawn[0].IsCandidate())
}

func TestReorderSpacesLeavesArchivedOnesOut(t *testing.T) {
	setupSpaceHandlerTestDB(t)
	biz := createSpaceHandlerBusiness(t, "reorder-archived")
	ids := make([]uint, 3)
	for i := range ids {
		space := &database.RestaurantSpace{BusinessID: biz.ID, Name: fmt.Sprintf("S%d", i), SpaceType: "indoor", SortOrder: i}
		require.NoError(t, database.CreateRestaurantSpace(space))
		ids[i] = space.ID
	}
	require.NoError(t, database.ArchiveRestaurantSpace(biz.ID, ids[2]))
	var listed []database.RestaurantSpace
	require.NoError(t, json.Unmarshal(callSpace(t, biz, ReorderSpaces, 0, []map[string]any{
		{"id": ids[1], "sort_order": 0}, {"id": ids[0], "sort_order": 1},
	}, http.StatusOK)["spaces"], &listed))
	require.Len(t, listed, 2)
	assert.Equal(t, ids[1], listed[0].ID)
}

func drawnTables(t *testing.T, biz *database.Business, spaceID uint) []spaces.LayoutTable {
	t.Helper()
	return layoutTables(t, callSpace(t, biz, GetSpaceLayoutDraft, spaceID, nil, http.StatusOK)["layout"])
}

func TestReactivatedTableIsBackAtItsPlace(t *testing.T) {
	for name, publishWhileInactive := range map[string]bool{"activated before publish": false, "activated after publish": true} {
		t.Run(name, func(t *testing.T) {
			biz, space, tables := newSpaceTables(t, fmt.Sprintf("season-%v", publishWhileInactive), 2)
			second := placed(tables[1].ID, "T2", 4)
			off := false
			second.XMm, second.Shape, second.IsReservable = 2500, "round", &off
			putLayout(t, biz, space.ID, placed(tables[0].ID, "T1", 4), second)
			publishSpace(t, biz, space.ID)

			updateTableDetails(t, biz, tables[1].ID, map[string]any{"is_active": false})
			require.Len(t, drawnTables(t, biz, space.ID), 1)
			moved := placed(tables[0].ID, "T1", 4)
			moved.XMm = 700
			putLayout(t, biz, space.ID, moved)
			if publishWhileInactive {
				publishSpace(t, biz, space.ID)
			}

			opened := reloadSpace(t, biz, space.ID).DraftRevision
			updateTableDetails(t, biz, tables[1].ID, map[string]any{"is_active": true})
			assert.Equal(t, opened+1, reloadSpace(t, biz, space.ID).DraftRevision, "an editor without the table must get a conflict")
			drawn := drawnTables(t, biz, space.ID)
			require.Len(t, drawn, 2)
			assert.Equal(t, 700, drawn[0].XMm)
			assert.Equal(t, 2500, drawn[1].XMm)
			putLayout(t, biz, space.ID, drawn...)
			publishSpace(t, biz, space.ID)

			row := reloadTable(t, tables[1].ID)
			require.NotNil(t, row.SpaceID)
			assert.Equal(t, space.ID, *row.SpaceID)
			assert.Equal(t, 2500, *row.PosXMm)
			assert.Equal(t, "round", row.Shape)
			assert.False(t, row.IsReservable)

			// Removing it from the plan still releases it.
			putLayout(t, biz, space.ID, moved)
			publishSpace(t, biz, space.ID)
			assert.Nil(t, reloadTable(t, tables[1].ID).SpaceID)
		})
	}
}

func TestSpaceListAndCopiesLeaveOutInactiveTables(t *testing.T) {
	biz, space, tables := newSpaceTables(t, "list-deleted", 2)
	putLayout(t, biz, space.ID, placed(tables[0].ID, "T1", 4), placed(tables[1].ID, "T2", 4))
	publishSpace(t, biz, space.ID)
	require.NoError(t, database.DeleteTable(tables[1].ID))

	var listed []database.RestaurantSpace
	require.NoError(t, json.Unmarshal(callSpace(t, biz, ListSpaces, 0, nil, http.StatusOK)["spaces"], &listed))
	require.Len(t, listed, 1)
	assert.Len(t, layoutTables(t, listed[0].DraftLayoutJSON), 1)
	assert.Len(t, layoutTables(t, listed[0].PublishedLayoutJSON), 1)
	assert.Len(t, layoutTables(t, callSpace(t, biz, GetSpaceLayoutPublished, space.ID, nil, http.StatusOK)["layout"]), 1)

	var cloneID uint
	require.NoError(t, json.Unmarshal(callSpace(t, biz, DuplicateSpace, space.ID, map[string]any{"name": "Copy"}, http.StatusCreated)["id"], &cloneID))
	copied := layoutTables(t, reloadSpace(t, biz, cloneID).DraftLayoutJSON)
	require.Len(t, copied, 1)
	assert.Equal(t, "T1 copy", copied[0].Name)
}

// Version 1.1.0 published a renamed table without writing its name to the row.
func TestNameChangedOnlyInThePlanSurvivesTheUpgrade(t *testing.T) {
	biz, space, tables := newSpaceTables(t, "plan-rename", 1)
	id := tables[0].ID
	putLayout(t, biz, space.ID, placed(id, "Window 1", 4))
	publishSpace(t, biz, space.ID)
	require.NoError(t, database.GetDB().Model(&database.Table{}).Where("id = ?", id).UpdateColumn("name", "T1").Error)

	drawn := drawnTables(t, biz, space.ID)
	require.Equal(t, "Window 1", drawn[0].Name)
	putLayout(t, biz, space.ID, drawn...)
	publishSpace(t, biz, space.ID)
	assert.Equal(t, "Window 1", reloadTable(t, id).Name)
}

func TestUnpublishedDraftTakesALaterNameFromTables(t *testing.T) {
	biz, space, tables := newSpaceTables(t, "old-draft", 2)
	putLayout(t, biz, space.ID, placed(tables[0].ID, "T1", 4), placed(tables[1].ID, "Typed in the plan", 4))
	// 1.1.0 changed only the row.
	require.NoError(t, database.GetDB().Model(&database.Table{}).Where("id = ?", tables[0].ID).Update("name", "Window 1").Error)

	drawn := drawnTables(t, biz, space.ID)
	require.Len(t, drawn, 2)
	assert.Equal(t, "Window 1", drawn[0].Name)
	assert.Equal(t, "Typed in the plan", drawn[1].Name)
	putLayout(t, biz, space.ID, drawn...)
	publishSpace(t, biz, space.ID)
	assert.Equal(t, "Window 1", reloadTable(t, tables[0].ID).Name)
}
