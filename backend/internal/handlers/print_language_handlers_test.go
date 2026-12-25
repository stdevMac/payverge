package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPrintLanguageIsReadAndChosen(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, business := setupPrinterHandlerTestDB(t)
	h := NewPrinterHandlers(db)
	router := gin.New()
	router.GET("/businesses/:id/printers/language", h.GetPrintLanguage)
	router.PUT("/businesses/:id/printers/language", h.UpdatePrintLanguage)
	call := func(method, body string) (int, string) {
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, httptest.NewRequest(method, fmt.Sprintf("/businesses/%d/printers/language", business.ID), strings.NewReader(body)))
		return rr.Code, rr.Body.String()
	}

	code, body := call(http.MethodGet, "")
	require.Equal(t, http.StatusOK, code)
	require.JSONEq(t, `{"print_language":"en"}`, body)

	for _, bad := range []string{``, `{}`, `{"print_language":"pt"}`} {
		code, body = call(http.MethodPut, bad)
		require.Equal(t, http.StatusBadRequest, code, body)
	}
	code, body = call(http.MethodPut, `{"print_language":"es-ar"}`)
	require.Equal(t, http.StatusOK, code, body)
	_, body = call(http.MethodGet, "")
	require.JSONEq(t, `{"print_language":"es-AR"}`, body)
}
