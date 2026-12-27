package services

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// MaxExternalPartnerLinks is how many partner links one settings page holds.
const MaxExternalPartnerLinks = 5

// ErrTooManyPartnerLinks: with the links added elsewhere the list is too long.
var ErrTooManyPartnerLinks = fmt.Errorf("invalid external_partner_links: supports up to %d links", MaxExternalPartnerLinks)

type partnerLink struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	ProviderKey string `json:"provider_key,omitempty"`
	IconURL     string `json:"icon_url,omitempty"`
}

// MergeExternalPartnerLinks applies the changes between base (the list a window
// loaded) and next (the list it saves) to the stored list, so links added,
// edited or removed elsewhere in the meantime stay that way. A link edited on
// both sides takes the value of next. A base entry that differs from the link
// in next, like one without a name, marks that link as edited.
func MergeExternalPartnerLinks(base, stored, next json.RawMessage) (json.RawMessage, error) {
	baseLinks, err := decodePartnerLinks(base)
	if err != nil {
		return nil, err
	}
	storedLinks, err := decodePartnerLinks(stored)
	if err != nil {
		return nil, err
	}
	nextLinks, err := decodePartnerLinks(next)
	if err != nil {
		return nil, err
	}

	// A provider listed twice in one list is told apart by its address too.
	repeated := map[string]bool{}
	for _, list := range [][]partnerLink{storedLinks, nextLinks} {
		seen := map[string]bool{}
		for _, link := range list {
			repeated[link.ProviderKey] = repeated[link.ProviderKey] || seen[link.ProviderKey]
			seen[link.ProviderKey] = true
		}
	}
	sameLink := func(link partnerLink) func(partnerLink) bool {
		return func(other partnerLink) bool {
			return other.ProviderKey == link.ProviderKey &&
				(other.URL == link.URL || (link.ProviderKey != "" && !repeated[link.ProviderKey]))
		}
	}

	merged := make([]partnerLink, 0, len(nextLinks)+len(storedLinks))
	for _, link := range nextLinks {
		known := slices.ContainsFunc(baseLinks, sameLink(link))
		edited := slices.ContainsFunc(baseLinks, func(b partnerLink) bool { return sameLink(link)(b) && b != link })
		if !known || edited {
			merged = append(merged, link)
		} else if i := slices.IndexFunc(storedLinks, sameLink(link)); i >= 0 {
			merged = append(merged, storedLinks[i])
		}
	}
	for _, link := range storedLinks {
		if !slices.ContainsFunc(baseLinks, sameLink(link)) && !slices.ContainsFunc(nextLinks, sameLink(link)) {
			merged = append(merged, link)
		}
	}
	if len(merged) > MaxExternalPartnerLinks {
		return nil, ErrTooManyPartnerLinks
	}
	return json.Marshal(merged)
}

func decodePartnerLinks(raw json.RawMessage) ([]partnerLink, error) {
	var links []partnerLink
	if err := json.Unmarshal(normalizeJSONRaw(raw, "[]"), &links); err != nil {
		return nil, fmt.Errorf("invalid external_partner_links: %w", err)
	}
	for i := range links {
		links[i].Name = strings.TrimSpace(links[i].Name)
		links[i].URL = strings.TrimSpace(links[i].URL)
		links[i].ProviderKey = strings.ToLower(strings.TrimSpace(links[i].ProviderKey))
		links[i].IconURL = strings.TrimSpace(links[i].IconURL)
	}
	return links, nil
}

// mergePartnerLinks replaces the sent links with the merged ones when the
// sender named its base.
func (input *UpdateDeliverySettingsInput) mergePartnerLinks(settings *database.DeliverySettings) error {
	if input.ExternalPartnerLinks == nil || input.ExternalPartnerLinksBase == nil {
		return nil
	}
	merged, err := MergeExternalPartnerLinks(*input.ExternalPartnerLinksBase, json.RawMessage(settings.ExternalPartnerLinks), *input.ExternalPartnerLinks)
	if err != nil {
		return err
	}
	input.ExternalPartnerLinks = &merged
	return nil
}
