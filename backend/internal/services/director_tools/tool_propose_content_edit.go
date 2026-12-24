package director_tools

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/llm"
	"github.com/stdevmac/payverge/backend/internal/services/director_actions"
)

// ProposeContentEditTool stages (dry-run only) a content edit (description
// and/or dietary tags) for a single menu item. It NEVER writes menu data — it
// persists a pending proposal row the operator applies later.
//
// ALLERGEN STANCE: This tool may ADD a dietary tag when the owner confirms an
// ingredient. It never removes an allergen or claims a dish is safe for any
// dietary restriction.
type ProposeContentEditTool struct{}

func (t *ProposeContentEditTool) Name() string { return "propose_content_edit" }

func (t *ProposeContentEditTool) HumanLabel(locale string) string {
	switch locale {
	case "es", "es_ar":
		return "Preparando edición de contenido"
	case "fr":
		return "Préparation de l'édition de contenu"
	case "ar":
		return "إعداد تحرير المحتوى"
	default:
		return "Preparing content edit"
	}
}

func (t *ProposeContentEditTool) Description() string {
	return "Stages a PROPOSED content edit (description and/or dietary tags) for a single menu item — does not change anything itself. Call when the owner wants to update an item description or add a dietary tag. May ADD a dietary tag (e.g. 'vegan', 'gluten-free') but NEVER removes an allergen or claims a dish is safe for any restriction. Returns a preview diff and a proposal the operator applies with one click. Never claim the item was changed."
}

func (t *ProposeContentEditTool) Schema() *llm.JSONSchema {
	return &llm.JSONSchema{
		Type: llm.TypeObject,
		Properties: map[string]*llm.JSONSchema{
			"item_name":    {Type: llm.TypeString, Description: "Name of the item as the owner said it (e.g. 'Caesar Salad'). The server resolves it to the right item — ALWAYS use this when the owner names an item; never guess IDs."},
			"item_id":      {Type: llm.TypeString, Description: "Only when not using item_name: the known ID of the menu item."},
			"description":  {Type: llm.TypeString, Description: "New description text (max 500 characters, one paragraph). Omit to leave unchanged."},
			"dietary_tags": dietaryTagListSchema("Dietary tags to ADD. The tags the item already has are kept. Omit when no tag is added."),
			"remove_dietary_tags": {
				Type: llm.TypeArray, Items: &llm.JSONSchema{Type: llm.TypeString},
				Description: "Dietary tags to take off. Only when the owner asked to remove them. Any tag the item has, including older ones such as 'spicy'.",
			},
		},
	}
}

func menuItemName(categories []database.MenuCategory, itemID string) string {
	for _, cat := range categories {
		for _, item := range cat.Items {
			if item.ID == itemID {
				return strings.TrimSpace(item.Name)
			}
		}
	}
	return ""
}

func dietaryTagListSchema(description string) *llm.JSONSchema {
	return &llm.JSONSchema{
		Type:        llm.TypeArray,
		Description: description,
		Items: &llm.JSONSchema{Type: llm.TypeString, Enum: []string{
			"vegan", "vegetarian", "gluten-free", "dairy-free", "nut-free", "mild", "low-sodium",
		}},
	}
}

// contentEditArgs turns what the model sent into the stored edit: the item name
// becomes an ID, and tags to add or remove become the item's full new tag list.
// The model does not know the current tags, so a list taken as a replacement
// would silently drop them.
func contentEditArgs(args map[string]any, categories []database.MenuCategory, env ToolEnv) (map[string]any, error) {
	itemID, _ := args["item_id"].(string)
	itemName, _ := args["item_name"].(string)
	scope, err := resolveScopeFromNames(env.DB, env.BusinessID, categories, itemID, itemName, "")
	if err != nil {
		return nil, err
	}
	itemID = strings.TrimPrefix(strings.TrimSpace(scope), "item:")
	if itemID == "" {
		return nil, fmt.Errorf("propose_content_edit: item_name is required")
	}
	out := map[string]any{"item_id": itemID, "description": args["description"]}

	add, _, err := director_actions.ParseDietaryTags(args, "dietary_tags")
	if err != nil {
		return nil, err
	}
	remove, _, err := director_actions.ParseTagList(args, "remove_dietary_tags")
	if err != nil {
		return nil, err
	}
	if len(add) == 0 && len(remove) == 0 {
		return out, nil
	}
	var current []string
	for _, cat := range categories {
		for _, item := range cat.Items {
			if item.ID == itemID {
				current = item.DietaryTags
			}
		}
	}
	// Menus hold tags in several spellings ("Vegan") and old ones ("spicy").
	// Known tags get the menu's ID, unknown ones stay as they are.
	current, remove = normalizedTags(current), normalizedTags(remove)
	for _, tag := range remove {
		if _, known := director_actions.CanonicalDietaryTag(tag); !known && !slices.ContainsFunc(current, func(has string) bool { return strings.EqualFold(has, tag) }) {
			return nil, fmt.Errorf("propose_content_edit: the item has no dietary tag %q, it has: [%s]", tag, strings.Join(current, ", "))
		}
	}
	tags := make([]string, 0, len(current)+len(add))
	for _, tag := range append(append([]string{}, current...), add...) {
		removed := slices.ContainsFunc(remove, func(r string) bool { return strings.EqualFold(r, tag) })
		if !removed && !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
	}
	if slices.Equal(tags, current) {
		if out["description"] == nil {
			return nil, fmt.Errorf("propose_content_edit: nothing to change, the item's dietary tags already are: [%s]", strings.Join(current, ", "))
		}
		return out, nil
	}
	out["dietary_tags"] = tags
	return out, nil
}

func normalizedTags(tags []string) []string {
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		if known, ok := director_actions.CanonicalDietaryTag(tag); ok {
			tag = known
		}
		if !slices.Contains(out, tag) {
			out = append(out, tag)
		}
	}
	return out
}

func (t *ProposeContentEditTool) Run(_ context.Context, args map[string]any, env ToolEnv) (ToolResult, error) {
	if env.DB == nil {
		return ToolResult{}, fmt.Errorf("propose_content_edit: nil DB in tool env")
	}
	menu, categories, err := database.GetMenuByBusinessID(env.BusinessID)
	if err != nil {
		return ToolResult{}, fmt.Errorf("propose_content_edit: load menu: %w", err)
	}
	// The model cannot know menu IDs or the item's current tags.
	args, err = contentEditArgs(args, categories, env)
	if err != nil {
		return ToolResult{}, err
	}
	params, err := director_actions.ParseContentEditParams(args)
	if err != nil {
		return ToolResult{}, err
	}
	_, preview, warnings, reconfirm, err := director_actions.ComputeContentEdit(categories, params)
	if err != nil {
		return ToolResult{}, err
	}
	title := director_actions.ContentEditTitle(params)
	if name := menuItemName(categories, params.ItemID); name != "" {
		title = strings.TrimSuffix(title, "item "+params.ItemID) + name
		preview.Summary = fmt.Sprintf("Updated %s.", name)
	}
	desc := director_actions.ContentEditDescription(preview)
	data := map[string]any{
		"kind":               string(director_actions.KindEditContent),
		"preview":            preview,
		"warnings":           warnings,
		"requires_reconfirm": reconfirm,
		"note":               "This is a preview only. The operator must apply it.",
	}
	if env.FreezeWrites {
		data["note"] = "Preview only. The operator asked not to change anything."
		return ToolResult{Summary: title, Data: data}, nil
	}
	row, err := persistProposal(env, database.DirectorProposedAction{
		BusinessID:  env.BusinessID,
		ThreadID:    env.ThreadID,
		Kind:        string(director_actions.KindEditContent),
		MenuVersion: menu.Version,
	}, params, preview, title, desc, warnings, reconfirm)
	if err != nil {
		return ToolResult{}, err
	}
	data["proposal_id"] = row.PublicID
	return ToolResult{
		Summary:    title,
		Data:       data,
		ProposalID: row.ID,
	}, nil
}
