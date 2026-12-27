package handlers

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTestPrint_ShowsTheProductName(t *testing.T) {
	t.Setenv("PRODUCT_NAME", "Casa & Co.")
	page := renderTestPrintHTML("en", 80)
	require.Contains(t, page, "<h1>Casa &amp; Co.</h1>")
	require.NotContains(t, page, "Payverge")
}
