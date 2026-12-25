package database

import (
	"context"
	"fmt"
	"reflect"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SaveChangedColumns writes only the columns that differ between before, a copy
// of the row as it was loaded, and after, the same row with the edits applied.
// A whole-row save would put back what another request wrote in between.
// Zero values are written like any other change.
func SaveChangedColumns[T any](tx *gorm.DB, before, after *T) error {
	stmt := &gorm.Statement{DB: tx}
	if err := stmt.Parse(after); err != nil {
		return fmt.Errorf("read the columns to save: %w", err)
	}
	ctx := context.Background()
	oldRow, newRow := reflect.ValueOf(before).Elem(), reflect.ValueOf(after).Elem()
	columns := make([]string, 0, 8)
	for _, field := range stmt.Schema.Fields {
		if field.DBName == "" || field.PrimaryKey || !field.Updatable {
			continue
		}
		was, _ := field.ValueOf(ctx, oldRow)
		is, _ := field.ValueOf(ctx, newRow)
		if !sameColumnValue(was, is) {
			columns = append(columns, field.DBName)
		}
	}
	if len(columns) == 0 {
		return nil
	}
	return tx.Model(after).Select(columns).Omit(clause.Associations).Updates(after).Error
}

func sameColumnValue(a, b any) bool {
	if at, ok := a.(time.Time); ok {
		bt, ok := b.(time.Time)
		return ok && at.Equal(bt)
	}
	return reflect.DeepEqual(a, b)
}
