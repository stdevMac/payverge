package services

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDeliveryZonesSavedFromAStaleWindow(t *testing.T) {
	svc, businessID := newDeliveryTestService(t)
	save := func(input UpdateDeliverySettingsInput) (*DeliverySettingsDTO, error) {
		return svc.UpdateDeliverySettingsDTO(businessID, input)
	}
	zones := func(list ...UpdateDeliveryZoneInput) *[]UpdateDeliveryZoneInput { return &list }
	loaded, err := save(UpdateDeliverySettingsInput{
		DeliveryEnabled: deliveryTestPtr(true), InHouseDeliveryEnabled: deliveryTestPtr(true),
		Zones: zones(cityZoneInput("A", "Rosario", 1, true), cityZoneInput("B", "Cordoba", 2, false)),
	})
	require.NoError(t, err)
	ids := map[string]int{}
	for _, zone := range loaded.Zones {
		ids[zone.Name] = int(zone.ID)
	}

	// Another window adds C and deletes B.
	_, err = save(UpdateDeliverySettingsInput{
		Zones: zones(cityZoneInput("C", "Salta", 3, true)), RemovedZoneIDs: &[]uint{uint(ids["B"])},
	})
	require.NoError(t, err)

	changed := cityZoneInput("A2", "Rosario", 1, false)
	changed.ID = deliveryTestPtr(ids["A"])
	dto, err := save(UpdateDeliverySettingsInput{Zones: zones(changed), RemovedZoneIDs: &[]uint{},
		InHouseDeliveryEnabled: deliveryTestPtr(false)})
	require.NoError(t, err)
	names := []string{}
	for _, zone := range dto.Zones {
		names = append(names, zone.Name)
	}
	require.ElementsMatch(t, []string{"A2", "C"}, names)
	require.True(t, dto.InHouseDeliveryEnabled, "zone C is active, whatever the stale window believed")

	// The checks see the zones of both windows.
	_, err = save(UpdateDeliverySettingsInput{Zones: zones(cityZoneInput("D", "Jujuy", 3, true)), RemovedZoneIDs: &[]uint{}})
	require.ErrorContains(t, err, "duplicate active zone priority")

	gone := cityZoneInput("B", "Cordoba", 2, true)
	gone.ID = deliveryTestPtr(ids["B"])
	_, err = save(UpdateDeliverySettingsInput{Zones: zones(gone), RemovedZoneIDs: &[]uint{}})
	require.ErrorIs(t, err, ErrDeliveryZoneRemoved)
	_, err = save(UpdateDeliverySettingsInput{RemovedZoneIDs: &[]uint{uint(ids["B"])}})
	require.NoError(t, err, "deleting it twice is fine")
}

func TestStaleWindowCannotRemoveAnotherVenuesZone(t *testing.T) {
	svc, businessID := newDeliveryTestService(t)
	other := createTestHospitalityBusiness(t, svc.db, "other-venue")
	dto, err := svc.UpdateDeliverySettingsDTO(other.ID, UpdateDeliverySettingsInput{
		Zones: &[]UpdateDeliveryZoneInput{cityZoneInput("Theirs", "Rosario", 1, true)}})
	require.NoError(t, err)
	_, err = svc.UpdateDeliverySettingsDTO(businessID, UpdateDeliverySettingsInput{RemovedZoneIDs: &[]uint{dto.Zones[0].ID}})
	require.NoError(t, err)
	dto, err = svc.GetDeliverySettingsDTO(other.ID, false)
	require.NoError(t, err)
	require.Len(t, dto.Zones, 1)
}

func TestMergeExternalPartnerLinks(t *testing.T) {
	const (
		rappi  = `{"name":"Rappi","url":"https://rappi.com/a","provider_key":"rappi"}`
		rappi2 = `{"name":"Rappi","url":"https://rappi.com/b","provider_key":"rappi"}`
		uber   = `{"name":"Uber","url":"https://ubereats.com/a","provider_key":"ubereats"}`
		own    = `{"name":"Own","url":"https://own.test","icon_url":"https://own.test/i.png"}`
		own2   = `{"name":"Own 2","url":"https://own2.test","icon_url":"https://own.test/i.png"}`
		// Sent by a save that may or may not have arrived.
		rappiMaybe = `{"name":"","url":"https://rappi.com/a","provider_key":"rappi"}`
	)
	for name, tc := range map[string]struct{ base, stored, next, want string }{
		"added in both":               {"[" + rappi + "]", "[" + rappi + "," + uber + "]", "[" + rappi + "," + own + "]", "[" + rappi + "," + own + "," + uber + "]"},
		"cleared here":                {"[" + rappi + "]", "[" + rappi + "," + uber + "]", "[]", "[" + uber + "]"},
		"removed elsewhere":           {"[" + rappi + "," + own + "]", "[" + own + "]", "[" + rappi + "," + own + "," + own2 + "]", "[" + own + "," + own2 + "]"},
		"edited elsewhere":            {"[" + rappi + "]", "[" + rappi2 + "]", "[" + rappi + "," + own + "]", "[" + rappi2 + "," + own + "]"},
		"edited here":                 {"[" + rappi + "]", "[" + rappi + "," + own + "]", "[" + rappi2 + "]", "[" + rappi2 + "," + own + "]"},
		"custom address edited":       {"[" + own + "]", "[" + own + "," + uber + "]", "[" + own2 + "]", "[" + own2 + "," + uber + "]"},
		"same provider twice":         {"[" + rappi + "]", "[" + rappi + "," + rappi2 + "]", "[" + rappi + "," + own + "]", "[" + rappi + "," + own + "," + rappi2 + "]"},
		"unsure save never arrived":   {"[" + own + "," + rappiMaybe + "]", "[" + own + "]", "[" + own + "," + rappi + "]", "[" + own + "," + rappi + "]"},
		"unsure save arrived, undone": {"[" + own + "," + rappiMaybe + "]", "[" + own + "," + rappi + "]", "[" + own + "]", "[" + own + "]"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := MergeExternalPartnerLinks(json.RawMessage(tc.base), json.RawMessage(tc.stored), json.RawMessage(tc.next))
			require.NoError(t, err)
			require.JSONEq(t, tc.want, string(got))
		})
	}

	five := `[{"name":"1","url":"https://1.test"},{"name":"2","url":"https://2.test"},{"name":"3","url":"https://3.test"},{"name":"4","url":"https://4.test"},{"name":"5","url":"https://5.test"}]`
	_, err := MergeExternalPartnerLinks(json.RawMessage(`[]`), json.RawMessage(five), json.RawMessage("["+rappi+"]"))
	require.ErrorIs(t, err, ErrTooManyPartnerLinks)
}

func TestPartnerLinksSavedFromAStaleWindow(t *testing.T) {
	const a, b = `{"name":"A","url":"https://a.test"}`, `{"name":"B","url":"https://b.test"}`
	raw := func(s string) *json.RawMessage { r := json.RawMessage(s); return &r }

	svc, businessID := newDeliveryTestService(t)
	_, err := svc.UpdateDeliverySettingsDTO(businessID, UpdateDeliverySettingsInput{
		DeliveryEnabled: deliveryTestPtr(true), ThirdPartyEnabled: deliveryTestPtr(true), ExternalPartnerLinks: raw("[" + a + "," + b + "]")})
	require.NoError(t, err)
	dto, err := svc.UpdateDeliverySettingsDTO(businessID, UpdateDeliverySettingsInput{
		ThirdPartyEnabled: deliveryTestPtr(false), ExternalPartnerLinks: raw("[]"), ExternalPartnerLinksBase: raw("[" + a + "]")})
	require.NoError(t, err)
	require.JSONEq(t, "["+b+"]", string(dto.ExternalPartnerLinks))
	require.True(t, dto.ThirdPartyEnabled, "link B is still there")

	reservations := NewReservationService(svc.db)
	_, err = reservations.UpdateSettings(businessID, UpdateReservationSettingsInput{ExternalPartnerLinks: raw("[" + a + "," + b + "]")})
	require.NoError(t, err)
	saved, err := reservations.UpdateSettings(businessID, UpdateReservationSettingsInput{
		ExternalPartnerLinks: raw("[]"), ExternalPartnerLinksBase: raw("[" + a + "]")})
	require.NoError(t, err)
	got, err := json.Marshal(saved.ExternalPartnerLinks)
	require.NoError(t, err)
	require.JSONEq(t, "["+b+"]", string(got))
}
