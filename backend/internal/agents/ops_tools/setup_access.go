package ops_tools

import (
	"strings"

	"github.com/stdevmac/payverge/backend/internal/agents"
	"github.com/stdevmac/payverge/backend/internal/services"

	"gorm.io/gorm"
)

type tabLock struct {
	Locked bool
	Hidden bool
}

func tabLockMeta(tab string, env agents.ToolEnv) tabLock {
	tab = strings.TrimSpace(strings.ToLower(tab))
	if env.IsSuspended && tab != "settings" {
		return tabLock{Locked: true, Hidden: env.IsStaffUser}
	}
	return tabLock{}
}

func allTabKeys() []string {
	return []string{
		"overview", "menu", "tables", "bills", "kitchen", "counter", "reservations",
		"delivery", "analytics", "crm", "plugins", "staff", "settings",
		"business-page", "ai-waiter", "director-console", "inventory", "accounting",
	}
}

// computeSetupStatusForBusiness renders the shared setup status, so the
// assistant never disagrees with the setup hub about what is done.
func computeSetupStatusForBusiness(db *gorm.DB, businessID uint) (map[string]any, error) {
	status, err := services.ComputeSetupStatusWithDB(db, businessID)
	if err != nil {
		return nil, err
	}
	in := status.Input
	return map[string]any{
		"completed_count": status.CompletedCount,
		"total_count":     status.TotalCount,
		"required_done":   status.RequiredDone,
		"all_done":        status.AllDone,
		"steps": map[string]any{
			"business_profile": map[string]any{"done": status.ProfileDone},
			"tables":           map[string]any{"done": status.TablesDone, "count": in.TableCount},
			"menu":             map[string]any{"done": status.MenuDone, "categories": in.MenuCategories, "items": in.MenuItems},
			"staff":            map[string]any{"done": status.StaffDone, "count": in.StaffCount},
			"payment": map[string]any{
				"done": status.PaymentDone, "count": in.ActivePluginCount,
				"has_settlement_address": in.HasSettlementAddress,
			},
		},
	}, nil
}
