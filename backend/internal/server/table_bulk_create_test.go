package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/stdevmac/payverge/backend/internal/database"
)

type bulkTablesResponse struct {
	Created []database.Table `json:"created"`
	Skipped []string         `json:"skipped"`
}

func bulkTablesRouter(business *database.Business) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("address", business.OwnerAddress) })
	router.POST("/inside/businesses/:id/tables/bulk", CreateTablesBulk)
	return router
}

func bulkTablesPath(business *database.Business) string {
	return "/inside/businesses/" + business.BusinessId + "/tables/bulk"
}

func numberedTableNames(n int) []string {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("Table %d", i+1)
	}
	return names
}

func decodeBulkTables(t *testing.T, body []byte) bulkTablesResponse {
	t.Helper()
	var resp bulkTablesResponse
	require.NoError(t, json.Unmarshal(body, &resp))
	return resp
}

func countBusinessTables(t *testing.T, businessID uint) int64 {
	t.Helper()
	var n int64
	require.NoError(t, database.GetDB().Model(&database.Table{}).Where("business_id = ?", businessID).Count(&n).Error)
	return n
}

func TestCreateTablesBulk_CreatesAllAndARetryAddsNothing(t *testing.T) {
	setupTableHandlerTestDB(t)
	business := createTableHandlerBusiness(t, "bulk")
	router := bulkTablesRouter(business)
	req := CreateTablesBulkRequest{Names: numberedTableNames(12), Capacity: 6}

	w := performTableHandlerRequest(t, router, http.MethodPost, bulkTablesPath(business), req)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	resp := decodeBulkTables(t, w.Body.Bytes())
	require.Len(t, resp.Created, 12)
	require.Empty(t, resp.Skipped)
	require.Contains(t, w.Body.String(), `"skipped":[]`)
	require.NotContains(t, w.Body.String(), `"business":`)
	codes := map[string]bool{}
	for i, table := range resp.Created {
		require.NotZero(t, table.ID)
		require.Equal(t, fmt.Sprintf("Table %d", i+1), table.Name)
		require.Equal(t, 6, table.Capacity)
		require.True(t, table.IsActive)
		require.Len(t, table.TableCode, 10)
		codes[table.TableCode] = true
	}
	require.Len(t, codes, 12, "every table needs its own code")

	w = performTableHandlerRequest(t, router, http.MethodPost, bulkTablesPath(business), req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	resp = decodeBulkTables(t, w.Body.Bytes())
	require.Contains(t, w.Body.String(), `"created":[]`)
	require.Len(t, resp.Skipped, 12)
	require.EqualValues(t, 12, countBusinessTables(t, business.ID))
}

func TestCreateTablesBulk_SkipsExistingAndRepeatedNamesIgnoringCase(t *testing.T) {
	setupTableHandlerTestDB(t)
	business := createTableHandlerBusiness(t, "bulkskip")
	other := createTableHandlerBusiness(t, "bulkskipother")
	createTableHandlerRecord(t, business.ID, "table 2")
	createTableHandlerRecord(t, other.ID, "Table 1")

	w := performTableHandlerRequest(t, bulkTablesRouter(business), http.MethodPost, bulkTablesPath(business),
		CreateTablesBulkRequest{Names: []string{" Table 1 ", "Table 2", "TABLE 1", "Table 3"}})
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	resp := decodeBulkTables(t, w.Body.Bytes())
	require.Len(t, resp.Created, 2)
	require.Equal(t, "Table 1", resp.Created[0].Name)
	require.Equal(t, 4, resp.Created[0].Capacity, "seats default to 4")
	require.Equal(t, []string{"Table 2", "TABLE 1"}, resp.Skipped)
	require.EqualValues(t, 1, countBusinessTables(t, other.ID), "another venue's names do not matter")
}

func TestCreateTablesBulk_Limits(t *testing.T) {
	setupTableHandlerTestDB(t)
	business := createTableHandlerBusiness(t, "bulklimits")
	router := bulkTablesRouter(business)

	for name, req := range map[string]CreateTablesBulkRequest{
		"no names":       {},
		"101 names":      {Names: numberedTableNames(101)},
		"blank name":     {Names: []string{"Table 1", "  "}},
		"long name":      {Names: []string{strings.Repeat("x", 65)}},
		"negative seats": {Names: []string{"Table 1"}, Capacity: -1},
		"1000 seats":     {Names: []string{"Table 1"}, Capacity: 1000},
	} {
		t.Run(name, func(t *testing.T) {
			w := performTableHandlerRequest(t, router, http.MethodPost, bulkTablesPath(business), req)
			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		})
	}
	require.Zero(t, countBusinessTables(t, business.ID))

	w := performTableHandlerRequest(t, router, http.MethodPost, bulkTablesPath(business),
		CreateTablesBulkRequest{Names: numberedTableNames(100), Capacity: 999})
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	require.EqualValues(t, 100, countBusinessTables(t, business.ID))
}

func TestCreateTablesBulk_OtherVenueAndStaffPermission(t *testing.T) {
	setupTableHandlerTestDB(t)
	business := createTableHandlerBusiness(t, "bulkown")
	other := createTableHandlerBusiness(t, "bulkforeign")
	req := CreateTablesBulkRequest{Names: []string{"Table 1"}}

	w := performTableHandlerRequest(t, bulkTablesRouter(business), http.MethodPost, bulkTablesPath(other), req)
	require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())

	for role, want := range map[database.StaffRole]int{
		database.StaffRoleManager: http.StatusCreated,
		database.StaffRoleServer:  http.StatusForbidden,
	} {
		staff := createTableHandlerStaff(t, business.ID, role, string(role)+"@example.com")
		router := gin.New()
		router.Use(func(c *gin.Context) {
			c.Set("token_type", "staff")
			c.Set("staff_role", string(role))
			c.Set("staff_id", staff.ID)
			c.Set("staff_business_id", business.ID)
		})
		router.POST("/inside/businesses/:id/tables/bulk", RoleBasedAccessMiddleware("tables:create"), CreateTablesBulk)
		w := performTableHandlerRequest(t, router, http.MethodPost, bulkTablesPath(business), req)
		require.Equal(t, want, w.Code, "%s: %s", role, w.Body.String())
		w = performTableHandlerRequest(t, router, http.MethodPost, bulkTablesPath(other), req)
		require.Equal(t, http.StatusForbidden, w.Code, "%s in another venue: %s", role, w.Body.String())
	}
	require.Zero(t, countBusinessTables(t, other.ID))
}

// A failure on any row leaves none of the batch behind.
func TestCreateTablesBulk_RollsBack(t *testing.T) {
	gormDB := setupTableHandlerTestDB(t)
	business := createTableHandlerBusiness(t, "bulkrollback")
	require.NoError(t, gormDB.Exec(`CREATE TRIGGER refuse_third AFTER INSERT ON tables WHEN NEW.name = 'Table 3'
		BEGIN SELECT RAISE(ABORT, 'refused'); END`).Error)

	w := performTableHandlerRequest(t, bulkTablesRouter(business), http.MethodPost, bulkTablesPath(business),
		CreateTablesBulkRequest{Names: numberedTableNames(5)})
	require.Equal(t, http.StatusInternalServerError, w.Code, w.Body.String())
	require.NotContains(t, w.Body.String(), "refused", "driver text must not reach the operator")
	require.Zero(t, countBusinessTables(t, business.ID))
}

// The number of statements must not grow with the number of tables.
func TestCreateTablesBulk_QueryShape(t *testing.T) {
	gormDB := setupTableHandlerTestDB(t)
	business := createTableHandlerBusiness(t, "bulkshape")
	var statements []string
	record := func(tx *gorm.DB) { statements = append(statements, tx.Statement.SQL.String()) }
	require.NoError(t, gormDB.Callback().Query().After("gorm:query").Register("bulk:query", record))
	require.NoError(t, gormDB.Callback().Create().After("gorm:create").Register("bulk:create", record))

	count := func(names []string) int {
		statements = nil
		_, _, err := database.CreateTablesBulk(business.ID, names, 4)
		require.NoError(t, err)
		for _, sql := range statements {
			require.NotContains(t, sql, "SELECT *")
		}
		return len(statements)
	}
	small := count([]string{"Bar"})
	require.Equal(t, small, count(numberedTableNames(50)))
	require.LessOrEqual(t, small, 4)
}

// A bulk create stamps onboarding once, like a single create.
func TestCreateTablesBulk_StampsOnboardingOnce(t *testing.T) {
	setupTableHandlerTestDB(t)
	stamps := 0
	runStampOnboardingAsync = func(func()) { stamps++ }
	business := createTableHandlerBusiness(t, "bulkstamp")
	w := performTableHandlerRequest(t, bulkTablesRouter(business), http.MethodPost, bulkTablesPath(business),
		CreateTablesBulkRequest{Names: numberedTableNames(3)})
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	require.Equal(t, 1, stamps)
}

func BenchmarkCreateTwentyTablesSQLite(b *testing.B) {
	setup := func(b *testing.B, name string) *database.Business {
		gormDB, err := gorm.Open(sqlite.Open("file:"+name+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Discard})
		if err == nil {
			err = gormDB.AutoMigrate(&database.Business{}, &database.Table{})
		}
		if err != nil {
			b.Fatal(err)
		}
		sqlDB, err := gormDB.DB()
		if err != nil {
			b.Fatal(err)
		}
		sqlDB.SetMaxOpenConns(1)
		b.Cleanup(func() { _ = sqlDB.Close() })
		database.SetTestDB(gormDB)
		business := &database.Business{BusinessId: name, Name: "Bench", OwnerAddress: "0x" + name}
		if err := gormDB.Create(business).Error; err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		b.ResetTimer()
		return business
	}
	clean := func(b *testing.B, businessID uint) {
		b.StopTimer()
		if err := database.GetDB().Where("business_id = ?", businessID).Delete(&database.Table{}).Error; err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
	}
	names := numberedTableNames(20)

	b.Run("single", func(b *testing.B) {
		business := setup(b, "bench-tables-single")
		for range b.N {
			var err error
			for _, name := range names {
				var code string
				if code, err = database.GenerateUniqueTableCode(business.ID, name); err == nil {
					err = database.CreateTable(&database.Table{BusinessID: business.ID, Name: name, TableCode: code, Capacity: 4, IsActive: true})
				}
				if err != nil {
					b.Fatal(err)
				}
			}
			clean(b, business.ID)
		}
	})
	b.Run("bulk", func(b *testing.B) {
		business := setup(b, "bench-tables-bulk")
		for range b.N {
			created, _, err := database.CreateTablesBulk(business.ID, names, 4)
			if err != nil || len(created) != len(names) {
				b.Fatal(errors.Join(err, fmt.Errorf("created %d", len(created))))
			}
			clean(b, business.ID)
		}
	})
}
