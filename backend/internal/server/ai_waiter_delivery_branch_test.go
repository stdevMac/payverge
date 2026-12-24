package server

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/services"
)

func TestBuildDeliveryContext(t *testing.T) {
	cases := []struct {
		name       string
		settings   *database.DeliverySettings
		wantSubstr string
	}{
		{
			name: "InHouse",
			settings: &database.DeliverySettings{
				DeliveryEnabled:        true,
				InHouseDeliveryEnabled: true,
				FlatDeliveryFee:        500,  // $5.00 cents
				FreeDeliveryMinimum:    3000, // $30.00 cents
			},
			wantSubstr: "Order Delivery",
		},
		{
			name: "PartnerOnly",
			settings: &database.DeliverySettings{
				DeliveryEnabled:      true,
				ThirdPartyEnabled:    true,
				ExternalPartnerLinks: database.JSONRawMessage(`[{"name":"Talabat","url":"https://x"}]`),
			},
			wantSubstr: "delivery partners",
		},
		{
			name: "Off",
			settings: &database.DeliverySettings{
				DeliveryEnabled: false,
			},
			wantSubstr: "",
		},
		{
			name:       "Nil",
			settings:   nil,
			wantSubstr: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildDeliveryContext(tc.settings, services.DeliveryFeeRange{Low: 500, High: 500})
			if tc.wantSubstr == "" {
				assert.Empty(t, got)
			} else {
				assert.Contains(t, got, tc.wantSubstr)
			}
		})
	}
}

func TestBuildDeliveryContextUsesZoneFees(t *testing.T) {
	newVenue := &database.DeliverySettings{DeliveryEnabled: true, InHouseDeliveryEnabled: true}

	got := buildDeliveryContext(newVenue, services.DeliveryFeeRange{Low: 250000, High: 250000})
	assert.Contains(t, got, "The delivery fee is 2500.00.")
	assert.NotContains(t, got, " 0.00")
	assert.NotContains(t, got, "free")

	got = buildDeliveryContext(newVenue, services.DeliveryFeeRange{Low: 0, High: 250000})
	assert.Contains(t, got, "depends on the address, from 0.00 to 2500.00")
	assert.NotContains(t, got, "free")

	assert.Contains(t, buildDeliveryContext(newVenue, services.DeliveryFeeRange{}), "Delivery is free.")

	withThreshold := *newVenue
	withThreshold.FreeDeliveryMinimum = 3000
	assert.Contains(t, buildDeliveryContext(&withThreshold, services.DeliveryFeeRange{Low: 500, High: 500}),
		"Delivery is free for orders of 30.00 or more.")
}
