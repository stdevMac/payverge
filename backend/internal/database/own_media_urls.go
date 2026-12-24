package database

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"
)

// ownMediaColumn is a column that holds image URLs, either as the whole value
// or inside a JSON document.
type ownMediaColumn struct {
	table  string
	column string
	// touch bumps updated_at, which the guest ETags are derived from.
	touch bool
}

var ownMediaColumns = []ownMediaColumn{
	{"businesses", "logo", true},
	{"businesses", "banner_images", true},
	{"businesses", "default_qr_logo_url", true},
	{"business_gallery_images", "image_url", false},
	{"tables", "qr_logo_url", false},
	{"menus", "categories", true},
	{"offers", "image", true},
	{"bundles", "image", true},
	{"delivery_settings", "external_partner_links", false},
	{"reservation_settings", "external_partner_links", false},
	{"marketing_activities", "image_url", false},
	{"marketing_activities", "creative_snapshot", false},
	{"menu_extraction_jobs", "extracted_menu", false},
	{"menu_wizard_sessions", "generated_menu", false},
}

// absoluteMediaURL matches "http(s)://<host>/media/<key>" only when it is a
// whole value: the entire column, or a whole JSON string (possibly nested, so
// the closing quote may be escaped). The key grammar is s3.ValidateKey's.
var absoluteMediaURL = regexp.MustCompile(`(^|")(?i:https?)://[^/"\\\s?#@]+/media/([A-Za-z0-9/_.~!()+,=@-]+)(\\*"|$)`)

const ownMediaBatch = 100

// RelativizeOwnMediaURLs rewrites stored "https://<any host>/media/<key>" image
// URLs to "/media/<key>" and returns how many rows changed.
//
// Releases up to 1.1.0 stored the PUBLIC_URL of the day with every upload, so a
// domain change left the photos pointing at the old host. The old host is not
// known, so owned decides: it must report true only when this instance's public
// store holds the key. Any other URL, a third party's "/media/" path included,
// is left exactly as it is. Safe to repeat, and safe next to live writes: a row
// that changed since it was read is skipped.
//
// cdnBase is the configured S3_PUBLIC_BASE_URL ("" for none). URLs below it are
// kept: a bucket or CDN path may itself end in "/media".
func RelativizeOwnMediaURLs(ctx context.Context, db *gorm.DB, cdnBase string, owned func(ctx context.Context, key string) (bool, error)) (int64, error) {
	var changed int64
	var errs []error
	known := map[string]bool{}
	isOwned := func(key string) bool {
		if ok, seen := known[key]; seen {
			return ok
		}
		ok, err := owned(ctx, key)
		if err != nil {
			errs = append(errs, fmt.Errorf("look up %q: %w", key, err))
		}
		known[key] = ok && err == nil
		return known[key]
	}
	for _, col := range ownMediaColumns {
		n, err := relativizeMediaColumn(ctx, db, col, cdnBase, isOwned)
		changed += n
		if err != nil {
			errs = append(errs, fmt.Errorf("%s.%s: %w", col.table, col.column, err))
		}
		if ctx.Err() != nil {
			break
		}
	}
	return changed, errors.Join(errs...)
}

func relativizeMediaColumn(ctx context.Context, db *gorm.DB, col ownMediaColumn, cdnBase string, isOwned func(string) bool) (int64, error) {
	asText := "CAST(" + col.column + " AS TEXT)"
	var changed int64
	var lastID uint
	for {
		var rows []struct {
			ID    uint
			Value string
		}
		if err := db.WithContext(ctx).Table(col.table).
			Select("id, "+asText+" AS value").
			Where("id > ? AND "+asText+" LIKE ?", lastID, "%://%/media/%").
			Order("id").Limit(ownMediaBatch).Scan(&rows).Error; err != nil {
			return changed, err
		}
		for _, row := range rows {
			lastID = row.ID
			next := relativizeMediaURLs(row.Value, cdnBase, isOwned)
			if next == row.Value {
				continue
			}
			updates := map[string]interface{}{col.column: next}
			if col.touch {
				updates["updated_at"] = time.Now()
			}
			res := db.WithContext(ctx).Table(col.table).
				Where("id = ? AND "+asText+" = ?", row.ID, row.Value).
				Updates(updates)
			if res.Error != nil {
				return changed, res.Error
			}
			changed += res.RowsAffected
		}
		if len(rows) < ownMediaBatch {
			return changed, nil
		}
	}
}

func relativizeMediaURLs(value, cdnBase string, isOwned func(key string) bool) string {
	cdnBase = strings.TrimRight(strings.TrimSpace(cdnBase), "/")
	var out strings.Builder
	last := 0
	for _, m := range absoluteMediaURL.FindAllStringSubmatchIndex(value, -1) {
		// m[2:4] is the opening quote, m[4:6] the key, m[6:8] the closing quote.
		key := value[m[4]:m[5]]
		if cdnBase != "" && strings.HasPrefix(value[m[3]:m[5]], cdnBase+"/") {
			continue
		}
		if !isOwned(key) {
			continue
		}
		out.WriteString(value[last:m[3]])
		out.WriteString("/media/")
		out.WriteString(key)
		last = m[5]
	}
	if last == 0 {
		return value
	}
	out.WriteString(value[last:])
	return out.String()
}
