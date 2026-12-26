package database

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// The Change* functions apply what one editor changed and leave the rest, so a
// page left open cannot undo what was saved elsewhere in the meantime. The
// Update* functions in hospitality.go replace the whole list instead.

// changeBusinessContent runs change while it holds the business row, so two
// saves of the same venue follow each other.
func changeBusinessContent(businessID uint, change func(tx *gorm.DB, stored *Business) error) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var stored Business
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&stored, businessID).Error; err != nil {
			return fmt.Errorf("failed to lock business: %w", err)
		}
		return change(tx, &stored)
	})
}

// ChangeBusinessOperatingHours replaces the days in hours and clears
// removedDays. A day is the unit: a split shift is several rows.
func ChangeBusinessOperatingHours(businessID uint, hours []BusinessOperatingHours, removedDays []int) error {
	if err := ValidateBusinessOperatingHours(hours); err != nil {
		return err
	}
	days := slices.Clone(removedDays)
	for _, hour := range hours {
		days = append(days, hour.DayOfWeek)
	}
	if len(days) == 0 {
		return nil
	}
	return changeBusinessContent(businessID, func(tx *gorm.DB, _ *Business) error {
		if err := tx.Where("business_id = ? AND day_of_week IN ?", businessID, days).Delete(&BusinessOperatingHours{}).Error; err != nil {
			return err
		}
		for _, hour := range hours {
			hour.ID, hour.BusinessID = 0, businessID
			hour.CreatedAt, hour.UpdatedAt = time.Time{}, time.Time{}
			if err := tx.Create(&hour).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// ChangeBusinessOperatingExceptions stores rows, each replacing the one of the
// same date, and deletes the removed dates.
func ChangeBusinessOperatingExceptions(businessID uint, rows []BusinessOperatingException, removed []time.Time) error {
	if err := ValidateBusinessOperatingExceptions(rows); err != nil {
		return err
	}
	utcDay := func(t time.Time) time.Time {
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	}
	dates := make([]time.Time, 0, len(rows)+len(removed))
	for _, day := range removed {
		dates = append(dates, utcDay(day))
	}
	for _, row := range rows {
		dates = append(dates, utcDay(row.ExceptionDate))
	}
	if len(dates) == 0 {
		return nil
	}
	return changeBusinessContent(businessID, func(tx *gorm.DB, _ *Business) error {
		if err := tx.Where("business_id = ? AND exception_date IN ?", businessID, dates).Delete(&BusinessOperatingException{}).Error; err != nil {
			return err
		}
		for _, row := range rows {
			row.ID, row.BusinessID, row.ExceptionDate = 0, businessID, utcDay(row.ExceptionDate)
			row.CreatedAt, row.UpdatedAt = time.Time{}, time.Time{}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// ChangeBusinessGalleryImages stores the changed images and deletes the removed
// ones. ids holds the stored id of each image, in the order they were sent.
func ChangeBusinessGalleryImages(businessID uint, images []BusinessGalleryImage, removed []uint) (ids []uint, result GalleryUpdateResult, err error) {
	err = changeBusinessContent(businessID, func(tx *gorm.DB, _ *Business) error {
		if err := deleteBusinessRows[BusinessGalleryImage](tx, businessID, removed); err != nil {
			return err
		}
		result.DeletedIDs = removed
		for i := range images {
			image := &images[i]
			image.BusinessID = businessID
			var prior BusinessGalleryImage
			found, err := findBusinessRow(tx, businessID, image.ID, &prior)
			if err != nil {
				return err
			}
			if found {
				err = tx.Model(&prior).Select("image_url", "caption", "is_active", "updated_at").Updates(BusinessGalleryImage{
					ImageURL: image.ImageURL, Caption: image.Caption, IsActive: image.IsActive, UpdatedAt: time.Now(),
				}).Error
				result.PreservedIDs = append(result.PreservedIDs, image.ID)
			} else {
				image.ID, image.CreatedAt, image.UpdatedAt = 0, time.Time{}, time.Time{}
				if image.DisplayOrder, err = nextDisplayOrder[BusinessGalleryImage](tx, businessID); err == nil {
					err = tx.Create(image).Error
				}
				result.CreatedIDs = append(result.CreatedIDs, image.ID)
			}
			if err != nil {
				return err
			}
			result.CaptionsChanged = result.CaptionsChanged || prior.Caption != image.Caption
			ids = append(ids, image.ID)
		}
		return nil
	})
	return ids, result, err
}

// ChangeBusinessSpecialFeatures stores the changed features and deletes the
// removed ones. A stored feature keeps its id, which its translations hang on.
// ids holds the stored id of each feature, in the order they were sent.
func ChangeBusinessSpecialFeatures(businessID uint, features []BusinessSpecialFeature, removed []uint) (ids []uint, err error) {
	err = changeBusinessContent(businessID, func(tx *gorm.DB, _ *Business) error {
		if err := deleteBusinessRows[BusinessSpecialFeature](tx, businessID, removed); err != nil {
			return err
		}
		for i := range features {
			feature := &features[i]
			feature.BusinessID = businessID
			var prior BusinessSpecialFeature
			found, err := findBusinessRow(tx, businessID, feature.ID, &prior)
			if err != nil {
				return err
			}
			if found {
				err = tx.Model(&prior).Select("title", "description", "icon", "is_active", "updated_at").Updates(BusinessSpecialFeature{
					Title: feature.Title, Description: feature.Description, Icon: feature.Icon,
					IsActive: feature.IsActive, UpdatedAt: time.Now(),
				}).Error
			} else {
				feature.ID, feature.CreatedAt, feature.UpdatedAt = 0, time.Time{}, time.Time{}
				if feature.DisplayOrder, err = nextDisplayOrder[BusinessSpecialFeature](tx, businessID); err == nil {
					err = tx.Create(feature).Error
				}
			}
			if err != nil {
				return err
			}
			ids = append(ids, feature.ID)
		}
		return nil
	})
	return ids, err
}

// ChangeBusinessDesign changes the stored design settings and saves them.
func ChangeBusinessDesign(businessID uint, change func(*BusinessDesignSettings) error) error {
	return changeBusinessContent(businessID, func(tx *gorm.DB, stored *Business) error {
		if err := change(&stored.DesignSettings); err != nil {
			return err
		}
		return tx.Model(stored).Select(businessDesignColumns).Updates(stored).Error
	})
}

func deleteBusinessRows[T any](tx *gorm.DB, businessID uint, ids []uint) error {
	if len(ids) == 0 {
		return nil
	}
	return tx.Where("business_id = ? AND id IN ?", businessID, ids).Delete(new(T)).Error
}

// findBusinessRow reads one row of the venue. A row that is new, or that was
// deleted elsewhere while it was edited here, is not found.
func findBusinessRow[T any](tx *gorm.DB, businessID, id uint, row *T) (bool, error) {
	if id == 0 {
		return false, nil
	}
	err := tx.Where("business_id = ? AND id = ?", businessID, id).First(row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	return err == nil, err
}

func nextDisplayOrder[T any](tx *gorm.DB, businessID uint) (int, error) {
	var next int
	err := tx.Model(new(T)).Where("business_id = ?", businessID).
		Select("COALESCE(MAX(display_order) + 1, 0)").Scan(&next).Error
	return next, err
}
