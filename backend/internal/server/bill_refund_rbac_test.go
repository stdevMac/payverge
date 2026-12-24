package server

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// TestBillRefundIsOwnerOnly locks F-REFUND-RBAC: void/refund move/cancel money,
// so only the owner may do it unless they grant bills:refund to one staff
// member. NO staff role may hold it, or a whole role would silently gain refund
// power. Operational bill ops (close) stay with staff.
func TestBillRefundIsOwnerOnly(t *testing.T) {
	require.Equal(t, Permission("bills:refund"), PermBillsRefund)

	for role, perms := range StaffRolePermissions {
		require.NotContainsf(t, perms, PermBillsRefund,
			"staff role %q must not hold bills:refund (owner-only void/refund)", role)
	}

	// Staff keep day-to-day bill operations.
	manager := StaffRolePermissions[database.StaffRoleManager]
	require.Contains(t, manager, PermBillsClose)
	require.Contains(t, manager, PermBillsWrite)
	server := StaffRolePermissions[database.StaffRoleServer]
	require.Contains(t, server, PermBillsClose)
}
