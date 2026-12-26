package services

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

func TestDeliveryGuestURLKeepsTheLanguageOfTheOrder(t *testing.T) {
	spanishVenue := &database.Business{DefaultLanguage: "es"}
	for _, tc := range []struct {
		name, locale string
		business     *database.Business
		want         string
	}{
		{"language of the order", "es-AR", spanishVenue, "/delivery/DEL-1/track?lang=es-AR"},
		{"a language without an email template", "ar", spanishVenue, "/delivery/DEL-1/track?lang=ar"},
		{"no language: the venue's", "", spanishVenue, "/delivery/DEL-1/track?lang=es"},
		{"nothing known", "", nil, "/delivery/DEL-1/track?lang=en"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			order := &database.DeliveryOrder{DeliveryNumber: "DEL-1", CustomerLocale: tc.locale}
			require.Equal(t, publicSiteBaseURL()+tc.want, deliveryGuestURL(order, tc.business, "track"))
		})
	}
}
