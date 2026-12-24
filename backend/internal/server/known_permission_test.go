package server

import (
	"os"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
)

// Every permission declared in rbac.go can be granted; anything else is refused.
func TestIsKnownPermissionCoversEveryDeclaredPermission(t *testing.T) {
	src, err := os.ReadFile("rbac.go")
	require.NoError(t, err)
	declared := regexp.MustCompile(`(?m)^\tPerm\w+\s+Permission = "([^"]+)"`).FindAllStringSubmatch(string(src), -1)
	require.Greater(t, len(declared), 100)
	for _, match := range declared {
		require.True(t, IsKnownPermission(match[1]), match[1])
	}
	require.True(t, IsKnownPermission("menu:*"))
	for _, unknown := range []string{"god:mode", "god:*", "menu", ""} {
		require.False(t, IsKnownPermission(unknown), unknown)
	}
}
