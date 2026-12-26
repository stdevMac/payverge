package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/stdevmac/payverge/backend/internal/database"
)

// Two windows of the business page loaded the same data. What one saves must
// not undo what the other saved.
func TestBusinessPageSavesFromAStaleWindow(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupStaffHandlerTestDB(t)
	require.NoError(t, database.GetDB().AutoMigrate(&database.BusinessGalleryImage{}, &database.BusinessOperatingHours{},
		&database.BusinessOperatingException{}, &database.BusinessSpecialFeature{}))
	business := createBusinessHandlerTestBusiness(t, "0xOwnerWindows", "biz-windows")
	other := createBusinessHandlerTestBusiness(t, "0xOther", "biz-other")

	send := func(handler gin.HandlerFunc, body string) *httptest.ResponseRecorder {
		t.Helper()
		c, w := makeTestContext("PUT", "/", gin.Params{{Key: "id", Value: business.BusinessId}})
		c.Request = httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set("address", "0xOwnerWindows")
		handler(c)
		return w
	}
	put := func(handler gin.HandlerFunc, body string) []uint {
		t.Helper()
		w := send(handler, body)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var reply struct{ IDs []uint }
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &reply))
		return reply.IDs
	}
	stored := func() *database.Business {
		t.Helper()
		b, err := database.GetBusinessByID(business.ID)
		require.NoError(t, err)
		return b
	}

	t.Run("weekly hours", func(t *testing.T) {
		open := func(day, from, to string) string {
			return `{"day_of_week":` + day + `,"open_time":"` + from + `","close_time":"` + to + `"}`
		}
		put(UpdateBusinessOperatingHours, `[`+open("1", "09:00", "17:00")+`,`+open("2", "09:00", "17:00")+`,`+open("3", "09:00", "17:00")+`]`)
		put(UpdateBusinessOperatingHours, `{"changes":[`+open("1", "11:00", "15:00")+`,`+open("1", "19:00", "23:00")+`]}`)
		put(UpdateBusinessOperatingHours, `{"changes":[`+open("2", "10:00", "18:00")+`],"removed":[3]}`)
		rows, err := database.GetBusinessOperatingHours(business.ID)
		require.NoError(t, err)
		got := []string{}
		for _, row := range rows {
			got = append(got, string(rune('0'+row.DayOfWeek))+" "+row.OpenTime)
		}
		require.Equal(t, []string{"1 11:00", "1 19:00", "2 10:00"}, got)
		require.Equal(t, http.StatusBadRequest, send(UpdateBusinessOperatingHours, `{}`).Code)
		require.Equal(t, http.StatusBadRequest, send(UpdateBusinessOperatingHours, `null`).Code)
	})

	t.Run("closures", func(t *testing.T) {
		closed := func(date, label string) string {
			return `{"exception_date":"` + date + `","is_closed":true,"label":"` + label + `"}`
		}
		put(UpdateBusinessOperatingExceptions, `[`+closed("2027-01-01", "New Year")+`,`+closed("2027-01-06", "Kings")+`]`)
		put(UpdateBusinessOperatingExceptions, `{"changes":[`+closed("2027-05-01", "Labour Day")+`]}`)
		put(UpdateBusinessOperatingExceptions, `{"changes":[`+closed("2027-01-01", "Holiday")+`],"removed":["2027-01-06"]}`)
		rows, err := database.GetBusinessOperatingExceptions(business.ID)
		require.NoError(t, err)
		got := []string{}
		for _, row := range rows {
			got = append(got, row.ExceptionDate.Format("2006-01-02")+" "+row.Label)
		}
		require.Equal(t, []string{"2027-01-01 Holiday", "2027-05-01 Labour Day"}, got)
		require.Equal(t, http.StatusBadRequest, send(UpdateBusinessOperatingExceptions, `{"removed":["soon"]}`).Code)
	})

	t.Run("gallery", func(t *testing.T) {
		theirs := database.BusinessGalleryImage{BusinessID: other.ID, ImageURL: "/media/theirs.jpg", IsActive: true}
		require.NoError(t, database.GetDB().Create(&theirs).Error)
		theirID, err := json.Marshal(theirs.ID)
		require.NoError(t, err)

		image := func(id, url, caption string) string {
			return `{` + id + `"image_url":"/media/` + url + `","caption":"` + caption + `","is_active":true}`
		}
		first := put(UpdateBusinessGalleryImages, `{"changes":[`+image("", "a.jpg", "")+`,`+image("", "b.jpg", "")+`]}`)
		require.Len(t, first, 2)
		put(UpdateBusinessGalleryImages, `{"changes":[`+image("", "c.jpg", "")+`]}`)
		a, _ := json.Marshal(first[0])
		b, _ := json.Marshal(first[1])
		require.Equal(t, first[:1], put(UpdateBusinessGalleryImages,
			`{"changes":[`+image(`"id":`+string(a)+`,`, "a.jpg", "Terrace")+`],"removed":[`+string(b)+`,`+string(theirID)+`]}`))
		rows, err := database.GetBusinessGalleryImages(business.ID)
		require.NoError(t, err)
		require.Len(t, rows, 2)
		require.Equal(t, "Terrace", rows[0].Caption)
		require.Equal(t, "/media/c.jpg", rows[1].ImageURL)
		rows, err = database.GetBusinessGalleryImages(other.ID)
		require.NoError(t, err)
		require.Len(t, rows, 1, "another venue's image cannot be removed")

		// Its id cannot be used to change it either.
		put(UpdateBusinessGalleryImages, `{"changes":[`+image(`"id":`+string(theirID)+`,`, "mine.jpg", "")+`]}`)
		rows, err = database.GetBusinessGalleryImages(other.ID)
		require.NoError(t, err)
		require.Equal(t, "/media/theirs.jpg", rows[0].ImageURL)
	})

	t.Run("special features", func(t *testing.T) {
		ids := put(UpdateBusinessSpecialFeatures, `{"changes":[{"title":"Wifi"},{"title":"Parking"}]}`)
		put(UpdateBusinessSpecialFeatures, `{"changes":[{"title":"Patio","is_active":false}]}`)
		wifi, _ := json.Marshal(ids[0])
		parking, _ := json.Marshal(ids[1])
		put(UpdateBusinessSpecialFeatures, `{"changes":[{"id":`+string(wifi)+`,"title":"Fast wifi"}],"removed":[`+string(parking)+`]}`)
		rows, err := database.GetBusinessSpecialFeatures(business.ID)
		require.NoError(t, err)
		require.Len(t, rows, 2)
		require.Equal(t, ids[0], rows[0].ID, "translations hang on the id")
		require.Equal(t, "Fast wifi", rows[0].Title)
		require.Equal(t, "Patio", rows[1].Title)
		require.False(t, rows[1].IsActive)
	})

	t.Run("design", func(t *testing.T) {
		put(UpdateBusinessDesignSettings, `{"primary_color":"#111111","show_images":false}`)
		put(UpdateBusinessDesignSettings, `{"secondary_color":"#222222"}`)
		design := stored().DesignSettings
		require.Equal(t, "#111111", design.PrimaryColor)
		require.Equal(t, "#222222", design.SecondaryColor)
		require.False(t, design.ShowImages)
		require.Equal(t, http.StatusBadRequest, send(UpdateBusinessDesignSettings, `{"theme":"</style>"}`).Code)

		// Demo venues were stored with a layout that does not exist.
		require.NoError(t, database.GetDB().Model(&database.Business{}).Where("id = ?", business.ID).
			Update("design_hero_layout", "immersive").Error)
		require.Equal(t, http.StatusBadRequest, send(UpdateBusinessDesignSettings, `{"hero_layout":"immersive"}`).Code)
		put(UpdateBusinessDesignSettings, `{"primary_color":"#333333"}`)
		require.Equal(t, "#333333", stored().DesignSettings.PrimaryColor)
		require.Equal(t, "centered", stored().DesignSettings.HeroLayout)
	})

	t.Run("address", func(t *testing.T) {
		put(UpdateBusiness, `{"address":{"street":"Main 1","city":"Rosario","state":"SF","postal_code":"2000","country":"AR"}}`)
		put(UpdateBusiness, `{"address":{"city":"Cordoba"}}`)
		put(UpdateBusiness, `{"address":{"street":"Main 2","state":""}}`)
		require.Equal(t, database.BusinessAddress{Street: "Main 2", City: "Cordoba", PostalCode: "2000", Country: "AR"}, stored().Address)
	})

	t.Run("social links", func(t *testing.T) {
		put(UpdateBusiness, `{"social_media_changes":{"instagram":"mine","facebook":"us"}}`)
		put(UpdateBusiness, `{"social_media_changes":{"tiktok":"clips"}}`)
		put(UpdateBusiness, `{"social_media_changes":{"instagram":"ours","facebook":""}}`)
		require.JSONEq(t, `{"instagram":"ours","tiktok":"clips"}`, stored().SocialMedia)
	})
}
