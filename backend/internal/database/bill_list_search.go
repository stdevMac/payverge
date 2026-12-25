package database

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/currency"
	"gorm.io/gorm"
)

// The words the dashboard puts before the name of a place, in each language of
// the operators. "Mesa 9" on the screen can be a table named "9" or "Table 9".
var billSearchPlaceWords = map[string]string{
	"table": "tables", "mesa": "tables",
	"counter": "counters", "mostrador": "counters",
}

// applyBillSearch keeps the bills that match what an operator typed: the bill's
// number, the name of its table or counter, or its total.
func applyBillSearch(query *gorm.DB, businessID uint, raw string) *gorm.DB {
	search := strings.ToLower(strings.TrimSpace(raw))
	search = strings.TrimSpace(strings.TrimPrefix(search, "#"))
	if search == "" {
		return query
	}
	anywhere := "%" + escapeSQLLike(search) + "%"

	conditions := []string{"LOWER(COALESCE(bills.bill_number, '')) LIKE ? ESCAPE '\\'"}
	args := []interface{}{anywhere}

	// The dashboard shows the id as the bill's number.
	if id, err := strconv.ParseUint(search, 10, 31); err == nil {
		conditions = append(conditions, "bills.id = ?")
		args = append(args, id)
	}

	places, err := billSearchPlaces(businessID, search)
	if err != nil {
		_ = query.AddError(err)
		return query
	}
	for _, column := range []string{"bills.table_id", "bills.counter_id"} {
		if ids := places[column]; len(ids) > 0 {
			conditions = append(conditions, column+" IN ?")
			args = append(args, ids)
		}
	}

	if from, to, ok := parseBillSearchAmount(search); ok {
		conditions = append(conditions, "bills.total_amount BETWEEN ? AND ?")
		args = append(args, from, to)
	}
	return query.Where("("+strings.Join(conditions, " OR ")+")", args...)
}

// billSearchPlaces finds the venue's tables and counters by name, by the bill
// column that points at them. Their ids go into the list query as values: as a
// subquery they would keep Postgres from using the indexes of bills.
func billSearchPlaces(businessID uint, search string) (map[string][]uint, error) {
	word, name, _ := strings.Cut(search, " ")
	name = strings.TrimSpace(name)

	var parts []string
	var args []interface{}
	for _, place := range []struct{ relation, column, word string }{
		{"tables", "bills.table_id", "table"},
		{"counters", "bills.counter_id", "counter"},
	} {
		names := "LOWER(name) LIKE ? ESCAPE '\\'"
		args = append(args, businessID, "%"+escapeSQLLike(search)+"%")
		if name != "" && billSearchPlaceWords[word] == place.relation {
			names += " OR LOWER(name) LIKE ? ESCAPE '\\' OR LOWER(name) LIKE ? ESCAPE '\\'"
			start := escapeSQLLike(name) + "%"
			args = append(args, start, place.word+" "+start)
		}
		parts = append(parts, "SELECT '"+place.column+"' AS place, id FROM "+place.relation+
			" WHERE business_id = ? AND ("+names+")")
	}

	var rows []struct {
		Place string
		ID    uint
	}
	if err := db.Raw(strings.Join(parts, " UNION ALL "), args...).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("failed to search tables and counters: %w", err)
	}
	places := map[string][]uint{}
	for _, row := range rows {
		places[row.Place] = append(places[row.Place], row.ID)
	}
	return places, nil
}

// parseBillSearchAmount reads an amount as any language of the dashboard shows
// it, with or without its currency: "139,300", "$1,234.50", "ARS 1.234,50". The
// answer is the range in cents: without decimals, "42" means 42.00 to 42.99.
func parseBillSearchAmount(search string) (from, to int64, ok bool) {
	search = strings.TrimFunc(search, func(r rune) bool {
		return unicode.Is(unicode.Sc, r) || unicode.IsSpace(r)
	})
	isLetter := func(r rune) bool { return unicode.IsLetter(r) || unicode.Is(unicode.Sc, r) }
	number := strings.TrimSpace(strings.TrimFunc(search, isLetter))
	if letters := strings.TrimSpace(strings.Replace(search, number, "", 1)); letters != "" {
		// "US$", "MX$" and the like, or a currency code. "Bar 3" is no amount.
		if _, err := currency.ParseISO(letters); err != nil && !strings.HasSuffix(letters, "$") {
			return 0, 0, false
		}
	}

	number = strings.ReplaceAll(number, "\u00a0", "")
	whole, decimals := number, ""
	// One or two digits after the last separator are cents. Three are thousands.
	if at := strings.LastIndexAny(number, ".,"); at >= 0 && len(number)-at <= 3 {
		whole, decimals = number[:at], number[at+1:]
		if decimals == "" {
			return 0, 0, false
		}
	}
	groups := strings.FieldsFunc(whole, func(r rune) bool { return r == '.' || r == ',' })
	for i, group := range groups {
		if i > 0 && len(group) != 3 {
			return 0, 0, false
		}
	}
	cents, err := strconv.ParseUint(strings.Join(groups, "")+(decimals + "00")[:2], 10, 62)
	if err != nil || len(groups) == 0 {
		return 0, 0, false
	}
	from = int64(cents)
	if decimals == "" {
		return from, from + 99, true
	}
	return from, from, true
}
