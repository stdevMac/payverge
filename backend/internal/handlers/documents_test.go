package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func newDocumentTestServer(t *testing.T, staffID uint, role database.StaffRole) (
	func(method, url string, body interface{}) *httptest.ResponseRecorder, *database.DB, func()) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())
	gormDB, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Error)})
	require.NoError(t, err)
	sqlDB, _ := gormDB.DB()
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, gormDB.AutoMigrate(&database.Business{}, &database.Staff{}, &database.Position{}, &database.StaffPosition{}, &database.Document{}, &database.DocumentAck{}))
	database.SetTestDB(gormDB)
	d := database.GetDBWrapper()
	h := NewDocumentHandler(d)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if staffID != 0 {
			c.Set("staff_id", staffID)
			c.Set("staff_role", string(role))
		}
		c.Next()
	})
	r.GET("/b/:id/documents", h.List)
	r.POST("/b/:id/documents", h.Create)
	r.PUT("/b/:id/documents/:docId", h.Update)
	r.POST("/b/:id/documents/:docId/ack", h.Ack)
	r.GET("/b/:id/documents/:docId/acks", h.Acks)
	do := func(method, url string, body interface{}) *httptest.ResponseRecorder {
		var rdr *bytes.Reader
		if body != nil {
			bb, _ := json.Marshal(body)
			rdr = bytes.NewReader(bb)
		} else {
			rdr = bytes.NewReader(nil)
		}
		req, _ := http.NewRequest(method, url, rdr)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	return do, d, func() { _ = sqlDB.Close() }
}

// TestDocumentCreateRequiresContentOrURL: a doc with neither body nor link 400s.
func TestDocumentCreateRequiresContentOrURL(t *testing.T) {
	do, d, cleanup := newDocumentTestServer(t, 1, database.StaffRoleManager)
	defer cleanup()
	require.NoError(t, d.GetGorm().Create(&database.Business{ID: 1, BusinessId: "biz-1"}).Error)

	w := do(http.MethodPost, "/b/1/documents", map[string]any{"title": "Handbook", "require_ack": true})
	require.Equal(t, http.StatusBadRequest, w.Code)

	w = do(http.MethodPost, "/b/1/documents", map[string]any{"title": "Handbook", "content": "be kind", "require_ack": true})
	require.Equal(t, http.StatusCreated, w.Code)
}

// TestDocumentAckRoundtrip: ack returns 200; unknown doc 404; no dollars leak.
func TestDocumentAckRoundtrip(t *testing.T) {
	do, d, cleanup := newDocumentTestServer(t, 7, database.StaffRoleServer)
	defer cleanup()
	require.NoError(t, d.GetGorm().Create(&database.Business{ID: 1, BusinessId: "biz-1"}).Error)
	doc := &database.Document{BusinessID: 1, CreatedByStaffID: 1, Title: "Handbook", Content: "v1", Version: 1, RequireAck: true, AudienceFilter: "all", IsActive: true}
	require.NoError(t, d.GetGorm().Create(doc).Error)

	w := do(http.MethodPost, fmt.Sprintf("/b/1/documents/%d/ack", doc.ID), map[string]any{})
	require.Equal(t, http.StatusOK, w.Code)

	w = do(http.MethodPost, "/b/1/documents/9999/ack", map[string]any{})
	require.Equal(t, http.StatusNotFound, w.Code)

	w = do(http.MethodGet, "/b/1/documents", nil)
	require.Equal(t, http.StatusOK, w.Code)
	require.NotContains(t, w.Body.String(), "dollar")
	require.NotContains(t, w.Body.String(), "amount")
}

// TestDocumentListReturnsAckedMap: GET /documents carries a per-caller `acked`
// map; ack flips the caller's entry to true; a version bump re-opens it (false).
func TestDocumentListReturnsAckedMap(t *testing.T) {
	do, d, cleanup := newDocumentTestServer(t, 7, database.StaffRoleServer)
	defer cleanup()
	require.NoError(t, d.GetGorm().Create(&database.Business{ID: 1, BusinessId: "biz-1"}).Error)
	doc := &database.Document{BusinessID: 1, CreatedByStaffID: 1, Title: "Handbook", Content: "v1", Version: 1, RequireAck: true, AudienceFilter: "all", IsActive: true}
	require.NoError(t, d.GetGorm().Create(doc).Error)

	type listResp struct {
		Data  []struct{ ID uint } `json:"data"`
		Acked map[uint]bool       `json:"acked"`
	}
	parse := func(w *httptest.ResponseRecorder) listResp {
		var r listResp
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &r))
		return r
	}

	w := do(http.MethodGet, "/b/1/documents", nil)
	require.Equal(t, http.StatusOK, w.Code)
	require.False(t, parse(w).Acked[doc.ID], "not yet acked")

	w = do(http.MethodPost, fmt.Sprintf("/b/1/documents/%d/ack", doc.ID), map[string]any{})
	require.Equal(t, http.StatusOK, w.Code)
	w = do(http.MethodGet, "/b/1/documents", nil)
	require.True(t, parse(w).Acked[doc.ID], "acked at current version")

	// Manager bumps the version via PUT → re-opens ack for the server caller.
	asMgr := documentRouterUpdateAs(2, database.StaffRoleManager)
	w = asMgr(http.MethodPut, fmt.Sprintf("/b/1/documents/%d", doc.ID), map[string]any{"title": "Handbook", "content": "v2"})
	require.Equal(t, http.StatusOK, w.Code)

	w = do(http.MethodGet, "/b/1/documents", nil)
	require.False(t, parse(w).Acked[doc.ID], "version bump re-opens ack")
}

// TestDocumentUpdateMissingIs404: PUT on an unknown doc 404s.
func TestDocumentUpdateMissingIs404(t *testing.T) {
	do, d, cleanup := newDocumentTestServer(t, 1, database.StaffRoleManager)
	defer cleanup()
	require.NoError(t, d.GetGorm().Create(&database.Business{ID: 1, BusinessId: "biz-1"}).Error)
	w := do(http.MethodPut, "/b/1/documents/9999", map[string]any{"title": "X", "content": "y"})
	require.Equal(t, http.StatusNotFound, w.Code)
}

// documentRouterUpdateAs drives the PUT route as a different identity against the
// CURRENT test DB.
func documentRouterUpdateAs(staffID uint, role database.StaffRole) func(method, url string, body interface{}) *httptest.ResponseRecorder {
	h := NewDocumentHandler(database.GetDBWrapper())
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("staff_id", staffID)
		c.Set("staff_role", string(role))
		c.Next()
	})
	r.PUT("/b/:id/documents/:docId", h.Update)
	return func(method, url string, body interface{}) *httptest.ResponseRecorder {
		var rdr *bytes.Reader
		if body != nil {
			bb, _ := json.Marshal(body)
			rdr = bytes.NewReader(bb)
		} else {
			rdr = bytes.NewReader(nil)
		}
		req, _ := http.NewRequest(method, url, rdr)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
}

// TestDocumentCreateRejectsInvalidAudience: a malformed audience filter 400s.
func TestDocumentCreateRejectsInvalidAudience(t *testing.T) {
	do, d, cleanup := newDocumentTestServer(t, 1, database.StaffRoleManager)
	defer cleanup()
	require.NoError(t, d.GetGorm().Create(&database.Business{ID: 1, BusinessId: "biz-1"}).Error)

	w := do(http.MethodPost, "/b/1/documents", map[string]any{"title": "Handbook", "content": "be kind", "audience_filter": "role:"})
	require.Equal(t, http.StatusBadRequest, w.Code)
}

// TestDocumentListAudiencePrivacy: a line-staff caller sees only docs targeted at
// "all"/their role/their dept; a manager caller sees every doc.
func TestDocumentListAudiencePrivacy(t *testing.T) {
	do, d, cleanup := newDocumentTestServer(t, 7, database.StaffRoleServer)
	defer cleanup()
	require.NoError(t, d.GetGorm().Create(&database.Business{ID: 1, BusinessId: "biz-1"}).Error)
	for _, aud := range []string{"all", "role:server", "role:manager"} {
		require.NoError(t, d.GetGorm().Create(&database.Document{BusinessID: 1, CreatedByStaffID: 1, Title: "D", Content: "x", Version: 1, AudienceFilter: aud, IsActive: true}).Error)
	}

	w := do(http.MethodGet, "/b/1/documents", nil)
	require.Equal(t, http.StatusOK, w.Code)
	var resp struct {
		Data []struct {
			AudienceFilter string `json:"audience_filter"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.Len(t, resp.Data, 2, "server sees all + role:server, not role:manager")

	asMgr := documentRouterAs(2, database.StaffRoleManager)
	w = asMgr(http.MethodGet, "/b/1/documents", nil)
	require.Equal(t, http.StatusOK, w.Code)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.Len(t, resp.Data, 3, "manager sees every doc")
}

// documentRouterAs drives the document routes as a different identity against the
// CURRENT test DB.
func documentRouterAs(staffID uint, role database.StaffRole) func(method, url string, body interface{}) *httptest.ResponseRecorder {
	h := NewDocumentHandler(database.GetDBWrapper())
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("staff_id", staffID)
		c.Set("staff_role", string(role))
		c.Next()
	})
	r.GET("/b/:id/documents", h.List)
	return func(method, url string, body interface{}) *httptest.ResponseRecorder {
		var rdr *bytes.Reader
		if body != nil {
			bb, _ := json.Marshal(body)
			rdr = bytes.NewReader(bb)
		} else {
			rdr = bytes.NewReader(nil)
		}
		req, _ := http.NewRequest(method, url, rdr)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
}

func TestDocumentLinkIsStoredAsAFullURL(t *testing.T) {
	do, d, cleanup := newDocumentTestServer(t, 1, database.StaffRoleManager)
	defer cleanup()
	require.NoError(t, d.GetGorm().Create(&database.Business{ID: 1, BusinessId: "biz-1"}).Error)
	doc := &database.Document{BusinessID: 1, CreatedByStaffID: 1, Title: "Old", URL: "example.com", Version: 1, AudienceFilter: "all", IsActive: true}
	require.NoError(t, d.GetGorm().Create(doc).Error)
	update := fmt.Sprintf("/b/1/documents/%d", doc.ID)

	for typed, want := range map[string]string{
		"example.com/handbook":         "https://example.com/handbook",
		"example.com:8080/x":           "https://example.com:8080/x",
		"http://example.com/a?b=c#d":   "http://example.com/a?b=c#d",
		" HTTPS://Example.com/Policy ": "HTTPS://Example.com/Policy",
		"":                             "",
	} {
		for method, path := range map[string]string{http.MethodPost: "/b/1/documents", http.MethodPut: update} {
			w := do(method, path, map[string]any{"title": "T", "content": "c", "url": typed})
			require.Less(t, w.Code, 300, "%s %q: %s", method, typed, w.Body.String())
			var resp struct {
				Data database.Document `json:"data"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
			require.Equal(t, want, resp.Data.URL)
		}
	}
	for _, typed := range []string{
		"javascript:alert(1)", "javascript://example.com/%0aalert(1)", "data:text/html,hi", "mailto:a@example.com",
		"ftp://example.com/x", "https://", "/files/x.pdf", "see the office",
		"example.com/" + strings.Repeat("a", 1010), // fits only without the prefix
	} {
		require.Equal(t, http.StatusBadRequest, do(http.MethodPost, "/b/1/documents", map[string]any{"title": "T", "url": typed}).Code, typed)
		require.Equal(t, http.StatusBadRequest, do(http.MethodPut, update, map[string]any{"title": "T", "url": typed}).Code, typed)
	}
}

// The list covers the active people the document is for, at its current version.
func TestDocumentAcksRoster(t *testing.T) {
	do, d, cleanup := newDocumentTestServer(t, 1, database.StaffRoleManager)
	defer cleanup()
	g := d.GetGorm()
	require.NoError(t, g.Create(&database.Business{ID: 1, BusinessId: "biz-1"}).Error)
	add := func(id uint, name string, role database.StaffRole, active bool) {
		require.NoError(t, g.Create(&database.Staff{ID: id, BusinessID: 1, Email: name + "@x.co", Name: name, Role: role, IsActive: true, InvitedBy: "o"}).Error)
		if !active {
			require.NoError(t, g.Model(&database.Staff{}).Where("id = ?", id).Update("is_active", false).Error)
		}
	}
	add(1, "Mia", database.StaffRoleManager, true)
	add(7, "Ana", database.StaffRoleServer, true)
	add(8, "Bo", database.StaffRoleServer, true)
	add(9, "Gone", database.StaffRoleServer, false)
	newDoc := func(audience string, version int) uint {
		doc := &database.Document{BusinessID: 1, CreatedByStaffID: 1, Title: "Allergens", Content: "x", Version: version, RequireAck: true, AudienceFilter: audience, IsActive: true}
		require.NoError(t, g.Create(doc).Error)
		return doc.ID
	}
	ack := func(docID, staffID uint, version int) {
		require.NoError(t, g.Create(&database.DocumentAck{BusinessID: 1, DocumentID: docID, StaffID: staffID, Version: version, AcknowledgedAt: time.Now().UTC()}).Error)
	}
	roster := func(docID uint) (acked, pending []string) {
		w := do(http.MethodGet, fmt.Sprintf("/b/1/documents/%d/acks", docID), nil)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var resp struct {
			Data struct {
				Acked   []struct{ Name string } `json:"acked"`
				Pending []struct{ Name string } `json:"pending"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		for _, m := range resp.Data.Acked {
			acked = append(acked, m.Name)
		}
		for _, m := range resp.Data.Pending {
			pending = append(pending, m.Name)
		}
		return acked, pending
	}

	servers := newDoc("role:server", 2)
	ack(servers, 7, 2)
	ack(servers, 8, 1) // an older version does not count
	ack(servers, 9, 2) // no longer works here
	acked, pending := roster(servers)
	require.Equal(t, []string{"Ana"}, acked)
	require.Equal(t, []string{"Bo"}, pending)

	acked, pending = roster(newDoc("all", 1))
	require.Empty(t, acked)
	require.Equal(t, []string{"Ana", "Bo", "Mia"}, pending)

	require.NoError(t, g.Create(&database.Position{ID: 5, BusinessID: 1, Name: "Cook", Department: "kitchen", IsActive: true}).Error)
	require.NoError(t, g.Create(&database.StaffPosition{BusinessID: 1, StaffID: 8, PositionID: 5}).Error)
	_, pending = roster(newDoc("dept:kitchen", 1))
	require.Equal(t, []string{"Bo"}, pending)

	require.Equal(t, http.StatusNotFound, do(http.MethodGet, "/b/1/documents/9999/acks", nil).Code)
	require.Equal(t, http.StatusNotFound, do(http.MethodGet, fmt.Sprintf("/b/2/documents/%d/acks", servers), nil).Code)
}
