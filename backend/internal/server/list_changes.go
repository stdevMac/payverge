package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// listChanges is the body of a request that saves a list: either all rows as an
// array, which replaces the stored list, or an object with only the changed
// rows and the keys of the removed ones, which leaves the others alone.
type listChanges[T, K any] struct {
	Changes []T `json:"changes"`
	Removed []K `json:"removed"`
	partial bool
}

func bindListChanges[T, K any](c *gin.Context) (listChanges[T, K], error) {
	var body listChanges[T, K]
	raw, err := c.GetRawData()
	if err != nil {
		return body, err
	}
	raw = bytes.TrimSpace(raw)
	if bytes.HasPrefix(raw, []byte("[")) {
		return body, json.Unmarshal(raw, &body.Changes)
	}
	if !bytes.HasPrefix(raw, []byte("{")) {
		return body, errors.New("expected an array or an object")
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return body, err
	}
	if body.Changes == nil && body.Removed == nil {
		return body, errors.New("changes or removed is required")
	}
	body.partial = true
	return body, nil
}

// businessAddressChange holds the parts of an address to change; "" empties one.
type businessAddressChange struct {
	Street     *string `json:"street"`
	City       *string `json:"city"`
	State      *string `json:"state"`
	PostalCode *string `json:"postal_code"`
	Country    *string `json:"country"`
}

func (change businessAddressChange) applyTo(address database.BusinessAddress) database.BusinessAddress {
	for _, part := range []struct {
		next   *string
		stored *string
	}{
		{change.Street, &address.Street},
		{change.City, &address.City},
		{change.State, &address.State},
		{change.PostalCode, &address.PostalCode},
		{change.Country, &address.Country},
	} {
		if part.next != nil {
			*part.stored = *part.next
		}
	}
	return address
}

// mergeSocialLinks puts the changed networks into the stored links; "" removes
// a network.
func mergeSocialLinks(stored string, changes map[string]string) string {
	links := map[string]any{}
	if json.Unmarshal([]byte(stored), &links) != nil || links == nil {
		links = map[string]any{}
	}
	for network, value := range changes {
		if value = strings.TrimSpace(value); value == "" {
			delete(links, network)
		} else {
			links[network] = value
		}
	}
	merged, err := json.Marshal(links)
	if err != nil {
		return stored
	}
	return string(merged)
}
