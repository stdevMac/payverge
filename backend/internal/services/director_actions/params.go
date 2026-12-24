package director_actions

import (
	"fmt"
	"strings"
)

// canonicalDietaryTags mirrors internal/services/menu_enum_validation.go:canonicalDietaryTagIDs.
// Do NOT cross-import — that would create an import cycle. The guard test
// TestDietaryTagsMatchCanonical will fail if these diverge.
var canonicalDietaryTags = map[string]struct{}{
	"vegan": {}, "vegetarian": {}, "gluten-free": {}, "dairy-free": {},
	"nut-free": {}, "mild": {}, "low-sodium": {},
}

// CanonicalDietaryTag returns the menu's ID for a tag however it is written
// ("Vegan", "gluten_free"), by the same rule as services.CanonicalDietaryTagID.
func CanonicalDietaryTag(v string) (string, bool) {
	fold := strings.NewReplacer(" ", "", "_", "", "-", "")
	key := fold.Replace(strings.ToLower(strings.TrimSpace(v)))
	for tag := range canonicalDietaryTags {
		if fold.Replace(tag) == key {
			return tag, true
		}
	}
	return "", false
}

// PriceChangeParams is the validated payload for menu.adjust_prices.
type PriceChangeParams struct {
	Scope     string  `json:"scope"`     // "all" | "category:<id>" | "item:<id>"
	Mode      string  `json:"mode"`      // "percent" | "flat"
	Value     float64 `json:"value"`     // > 0
	Direction string  `json:"direction"` // "up" | "down"
	// WholeUnits is set at propose time for a currency guests can only pay in
	// whole units (JPY, CLP, COP…). It is stored with the proposal so that
	// applying it writes exactly the previewed prices.
	WholeUnits bool `json:"whole_units,omitempty"`
}

// AvailabilityParams is the validated payload for menu.set_availability.
type AvailabilityParams struct {
	Target    string `json:"target"` // "all" | "category:<id>" | "item:<id>"
	Available bool   `json:"available"`
}

// ContentEditParams is the validated payload for menu.edit_content.
type ContentEditParams struct {
	ItemID      string    `json:"item_id"`
	Description *string   `json:"description,omitempty"`  // nil = unchanged
	DietaryTags *[]string `json:"dietary_tags,omitempty"` // nil = unchanged
}

// ParsePriceChangeParams parses and validates price change tool args.
func ParsePriceChangeParams(args map[string]any) (PriceChangeParams, error) {
	p := PriceChangeParams{
		Scope:     strOr(args, "scope", "all"),
		Mode:      strOr(args, "mode", "percent"),
		Direction: strOr(args, "direction", "up"),
	}
	v, ok := args["value"].(float64)
	if !ok {
		return p, fmt.Errorf("propose_price_change: value must be a number")
	}
	p.Value = v
	if err := validateScope(p.Scope); err != nil {
		return p, err
	}
	if p.Mode != "percent" && p.Mode != "flat" {
		return p, fmt.Errorf("propose_price_change: mode must be percent|flat")
	}
	if p.Direction != "up" && p.Direction != "down" {
		return p, fmt.Errorf("propose_price_change: direction must be up|down")
	}
	if p.Value <= 0 {
		return p, fmt.Errorf("propose_price_change: value must be > 0")
	}
	return p, nil
}

// ParseAvailabilityParams parses and validates availability change tool args.
func ParseAvailabilityParams(args map[string]any) (AvailabilityParams, error) {
	p := AvailabilityParams{
		Target: strOr(args, "target", "all"),
	}
	// A missing or mistyped flag must not read as "take it off the menu".
	av, ok := args["available"].(bool)
	if !ok {
		return p, fmt.Errorf("propose_availability_change: available must be true or false")
	}
	p.Available = av
	if err := validateScope(p.Target); err != nil {
		return p, fmt.Errorf("propose_availability_change: %w", err)
	}
	return p, nil
}

// ParseContentEditParams parses and validates content edit tool args.
func ParseContentEditParams(args map[string]any) (ContentEditParams, error) {
	p := ContentEditParams{}
	itemID, ok := args["item_id"].(string)
	if !ok || itemID == "" {
		return p, fmt.Errorf("propose_content_edit: item_id is required")
	}
	p.ItemID = itemID

	if raw, given := args["description"]; given && raw != nil {
		desc, ok := raw.(string)
		if !ok {
			return p, fmt.Errorf("propose_content_edit: description must be text")
		}
		p.Description = &desc
	}
	// ComputeContentEdit checks the tags against the menu and the dish.
	tags, given, err := ParseTagList(args, "dietary_tags")
	if err != nil {
		return p, err
	}
	if given {
		p.DietaryTags = &tags
	}

	if p.Description == nil && p.DietaryTags == nil {
		return p, fmt.Errorf("propose_content_edit: at least one of description or dietary_tags must be provided")
	}
	return p, nil
}

// ParseDietaryTags is ParseTagList for tags to add: they become menu IDs, and an
// unknown tag is an error, so a requested tag is never dropped silently.
func ParseDietaryTags(args map[string]any, key string) (tags []string, given bool, err error) {
	raw, given, err := ParseTagList(args, key)
	if err != nil || !given {
		return nil, given, err
	}
	tags = make([]string, 0, len(raw))
	for _, value := range raw {
		tag, ok := CanonicalDietaryTag(value)
		if !ok {
			return nil, true, fmt.Errorf("propose_content_edit: unknown dietary tag %q (allowed: vegan, vegetarian, gluten-free, dairy-free, nut-free, mild, low-sodium)", value)
		}
		tags = append(tags, tag)
	}
	return tags, true, nil
}

// ParseTagList reads a tag list argument: a JSON array, or the comma-separated
// text some models send instead. given is false when the argument is absent; a
// value of another type is an error.
func ParseTagList(args map[string]any, key string) (tags []string, given bool, err error) {
	switch raw := args[key].(type) {
	case nil:
		return nil, false, nil
	case []string:
		tags = append([]string{}, raw...)
	case []any:
		for _, rt := range raw {
			tag, ok := rt.(string)
			if !ok {
				return nil, true, fmt.Errorf("propose_content_edit: %s must be strings", key)
			}
			tags = append(tags, tag)
		}
	case string:
		tags = strings.Split(raw, ",")
	default:
		return nil, true, fmt.Errorf("propose_content_edit: %s must be a list of tags", key)
	}
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		if tag = strings.TrimSpace(tag); tag != "" {
			out = append(out, tag)
		}
	}
	return out, true, nil
}

// validateScope accepts "all", "category:<nonempty>", "item:<nonempty>".
func validateScope(scope string) error {
	if scope == "all" {
		return nil
	}
	if strings.HasPrefix(scope, "category:") && len(scope) > len("category:") {
		return nil
	}
	if strings.HasPrefix(scope, "item:") && len(scope) > len("item:") {
		return nil
	}
	return fmt.Errorf("invalid scope %q (allowed: all, category:<id>, item:<id>)", scope)
}

// strOr reads a string arg with a default.
func strOr(args map[string]any, key, def string) string {
	if v, ok := args[key].(string); ok && v != "" {
		return v
	}
	return def
}
