package formatters

import (
	"html/template"
	"strings"
	"unicode/utf8"
)

// DeliveryInfo is what a paper bill needs to match a bag to its driver.
type DeliveryInfo struct {
	Number       string
	CustomerName string
	Phone        string
	Address      string
	Instructions string
	Contactless  bool
	LeaveAtDoor  bool
}

// ticketRow is one label and value line.
type ticketRow struct{ Label, Value string }

var locationFuncs = template.FuncMap{
	"location":     locationText,
	"locationRows": locationRows,
}

// locationText says on one line where an order goes: its table, else its
// counter, and its delivery number. It is empty when there is none of these.
func locationText(l printLabels, table, counter, delivery string) string {
	var parts []string
	if strings.TrimSpace(table) != "" {
		parts = append(parts, EntityName(l.Table, table))
	} else if strings.TrimSpace(counter) != "" {
		parts = append(parts, EntityName(l.Counter, counter))
	}
	if delivery != "" {
		parts = append(parts, l.Delivery+" "+delivery)
	}
	return strings.Join(parts, " · ")
}

// locationRows is locationText for a bill or receipt, which also lists where
// a delivery goes.
func locationRows(l printLabels, in BillInput) []ticketRow {
	var rows []ticketRow
	if strings.TrimSpace(in.TableName) != "" {
		rows = append(rows, ticketRow{l.Table, EntityValue(l.Table, in.TableName)})
	} else if strings.TrimSpace(in.CounterName) != "" {
		rows = append(rows, ticketRow{l.Counter, EntityValue(l.Counter, in.CounterName)})
	}
	if in.Delivery == nil {
		return rows
	}
	d := in.Delivery
	instructions := make([]string, 0, 3)
	if d.Contactless {
		instructions = append(instructions, l.Contactless)
	}
	if d.LeaveAtDoor {
		instructions = append(instructions, l.LeaveAtDoor)
	}
	if d.Instructions != "" {
		instructions = append(instructions, d.Instructions)
	}
	rows = append(rows, ticketRow{l.Delivery, d.Number})
	for _, row := range []ticketRow{
		{l.Customer, d.CustomerName},
		{l.Phone, d.Phone},
		{l.Address, d.Address},
		{l.DropNotes, strings.Join(instructions, ". ")},
	} {
		if strings.TrimSpace(row.Value) != "" {
			rows = append(rows, row)
		}
	}
	return rows
}

// optionalRowsMM is the page height of the rows a delivery and a loyalty
// discount add to a bill or receipt. The base height includes one table row.
func optionalRowsMM(in BillInput, l printLabels, paperWidthMM int) int {
	height := 0
	for _, amount := range []float64{in.LoyaltyDiscount, in.DeliveryFee, in.DriverTip} {
		if amount > 0 {
			height += extraRowMM
		}
	}
	if in.Delivery == nil {
		return height
	}
	for _, row := range locationRows(l, in)[1:] {
		width := thermalCharsPerLine(paperWidthMM) - utf8.RuneCountInString(row.Label) - 2
		height += extraRowMM * wrappedLineCount(row.Value, max(width, 8))
	}
	return height
}
