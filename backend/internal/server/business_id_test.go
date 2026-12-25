package server

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGenerateUniqueBusinessIdFoldsTheName(t *testing.T) {
	for name, want := range map[string]string{
		"La Parrilla de Sofía":       "la-parrilla-de-sofia",
		"Café Ñandú":                 "cafe-nandu",
		"Dana's Diner & Grill":       "danas-diner-grill",
		"Dana’s Diner":               "danas-diner",
		"Tacos El Güero \"Tijuana\"": "tacos-el-guero-tijua",
		"Aaaa Bbbb Cccc Dddd Eeee":   "aaaa-bbbb-cccc-dddd",
		"鮨 さくら":                      "venue",
	} {
		id, err := generateUniqueBusinessId(name)
		require.NoError(t, err)
		require.Regexp(t, "^"+regexp.QuoteMeta(want)+"-[0-9a-f]{8}$", id, name)
	}
}
