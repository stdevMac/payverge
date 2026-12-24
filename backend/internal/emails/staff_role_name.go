package emails

import "strings"

// StaffRoleDisplayName localizes role tokens for staff emails by language family.
func StaffRoleDisplayName(role, language string) string {
	family := strings.ToLower(strings.TrimSpace(language))
	family = strings.ReplaceAll(family, "_", "-")
	if family == "es-ar" || strings.HasPrefix(family, "es-ar") {
		family = "es_ar"
	} else if family == "es" || strings.HasPrefix(family, "es") {
		family = "es"
	} else {
		family = "en"
	}
	names := map[string]map[string]string{
		"en": {
			"kitchen": "Kitchen",
			"server":  "Server",
			"host":    "Host",
			"manager": "Manager",
		},
		"es": {
			"kitchen": "Cocina",
			"server":  "Camarero",
			"host":    "Recepción",
			"manager": "Encargado",
		},
		"es_ar": {
			"kitchen": "Cocina",
			"server":  "Mozo",
			"host":    "Recepción",
			"manager": "Encargado",
		},
	}
	roleKey := strings.ToLower(strings.TrimSpace(role))
	if m, ok := names[family]; ok {
		if label, ok := m[roleKey]; ok {
			return label
		}
	}
	if m, ok := names["en"]; ok {
		if label, ok := m[roleKey]; ok {
			return label
		}
	}
	return role
}
