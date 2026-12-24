package server

import (
	"os"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
)

// Every partner list in the demo seed must be one the settings screens can save
// again; otherwise an unrelated change to a demo venue is refused.
func TestDemoSeedPartnerLinksCanBeSaved(t *testing.T) {
	seed, err := os.ReadFile("../../scripts/demo_seed.sql")
	require.NoError(t, err)

	lists := regexp.MustCompile(`'(\[\{[^']*"provider_key"[^']*\])'`).FindAllSubmatch(seed, -1)
	require.NotEmpty(t, lists)
	for _, list := range lists {
		_, err := NormalizeAndValidateExternalPartnerLinks(list[1])
		require.NoError(t, err, "%s", list[1])
	}
}
