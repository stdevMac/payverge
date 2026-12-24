package formatters

import (
	"bytes"
	"fmt"
	"html/template"
)

var orderChangeTemplateCompiled = template.Must(template.New("order_change").Funcs(template.FuncMap{
	"section": func(l printLabels, items []KitchenLineItem) itemSection { return itemSection{l, items} },
}).Funcs(locationFuncs).Parse(orderChangeTemplate))

// itemSection is the argument of the shared "items" template.
type itemSection struct {
	L     printLabels
	Items []KitchenLineItem
}

// OrderChangeTicketInput is the data needed to tell the kitchen that an order
// it already has a ticket for was cancelled or lost a line.
type OrderChangeTicketInput struct {
	BusinessName string
	TableName    string
	CounterName  string
	// DeliveryNumber and CustomerName are set for a delivery.
	DeliveryNumber string
	CustomerName   string
	BillNumber     string
	OrderNumber    string
	ChangedAt      string
	Reason         string
	Cancelled      []KitchenLineItem // stop preparing these
	Remaining      []KitchenLineItem // still to prepare; ModifyTicket only
	Language       string
}

// VoidTicket renders the ticket for an order that was cancelled as a whole.
// Supported widths: 80, 58.
func VoidTicket(in OrderChangeTicketInput, paperWidthMM int) (string, error) {
	in.Remaining = nil
	return orderChangeTicket(in, labelsFor(in.Language).Void, paperWidthMM)
}

// ModifyTicket renders the ticket for an order that lost a line and still has
// others to prepare. Supported widths: 80, 58.
func ModifyTicket(in OrderChangeTicketInput, paperWidthMM int) (string, error) {
	return orderChangeTicket(in, labelsFor(in.Language).Modify, paperWidthMM)
}

func orderChangeTicket(in OrderChangeTicketInput, title string, paperWidthMM int) (string, error) {
	if paperWidthMM != 80 && paperWidthMM != 58 {
		return "", fmt.Errorf("unsupported paper width: %dmm", paperWidthMM)
	}
	var buf bytes.Buffer
	buf.Grow(2048 + (len(in.Cancelled)+len(in.Remaining))*128)
	if err := orderChangeTemplateCompiled.Execute(&buf, struct {
		OrderChangeTicketInput
		Title      string
		WidthClass string
		L          printLabels
	}{in, title, widthClass(paperWidthMM), labelsFor(in.Language)}); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// orderChangeTemplate follows the kitchen ticket layout. The title and the
// cancelled heading are boxed so the ticket cannot be mistaken for a new
// order; it uses borders because browsers drop backgrounds when printing.
const orderChangeTemplate = `{{define "items"}}{{$l := .L}}{{range .Items}}<div class="item">
  <div class="item-name">{{.Quantity}}x {{.Name}}</div>
  {{if .Modifiers}}<div class="mods">{{range .Modifiers}}<div class="mod-line">+ {{.}}</div>{{end}}</div>{{end}}
  {{if .Notes}}<div class="notes">&quot;{{.Notes}}&quot;</div>{{end}}
  {{if .Allergens}}<div class="allergens">{{$l.Allergens}} {{range $i, $a := .Allergens}}{{if $i}}, {{end}}{{$a}}{{end}}</div>{{end}}
</div>{{end}}{{end}}<!doctype html>
<html lang="{{.Language}}"><head><meta charset="utf-8">
<style>
  @page { size: {{if eq .WidthClass "thermal-58mm"}}58mm{{else}}80mm{{end}} auto; margin: 0; }
  body { font-family: ui-monospace, monospace; font-size: 13px; margin: 0; padding: 4mm; }
  h1   { font-size: 18px; text-align: center; margin: 0 0 4px; padding: 4px 0; letter-spacing: 1px; border: 3px solid #000; }
  h2   { font-size: 13px; text-align: center; margin: 4px 0; }
  .meta { font-size: 11px; text-align: center; margin-bottom: 4px; }
  .sep { border-top: 1px dashed #000; margin: 6px 0; }
  .reason { font-weight: 700; text-align: center; padding: 4px 0; overflow-wrap: anywhere; }
  .cancelled h2 { border: 1px solid #000; padding: 2px 0; }
  .item { margin: 4px 0; }
  .item-name { font-weight: 700; font-size: 14px; }
  .mods { padding-left: 8px; font-size: 12px; }
  .mod-line { margin: 0; }
  .notes { padding-left: 8px; font-style: italic; font-size: 12px; }
  .allergens { padding-left: 8px; font-weight: 700; text-transform: uppercase; font-size: 12px; }
  .footer { text-align: center; margin-top: 6px; font-size: 11px; }
</style></head><body>
<h1>{{.Title}}</h1>
<div class="meta">{{.BusinessName}}</div>
<div class="sep"></div>
<div class="meta">{{.L.OrderNum}}{{.OrderNumber}} &middot; {{.L.Bill}} {{.BillNumber}}</div>
<div class="meta">{{with location .L .TableName .CounterName .DeliveryNumber}}{{.}} &middot; {{end}}{{.ChangedAt}}</div>
{{if .CustomerName}}<div class="meta">{{.CustomerName}}</div>
{{end}}<div class="sep"></div>
{{if .Reason}}<div class="reason">{{.L.Reason}}: {{.Reason}}</div>{{end}}
<div class="cancelled"><h2>{{.L.Cancelled}}</h2>{{template "items" (section .L .Cancelled)}}</div>
{{if .Remaining}}<div class="sep"></div>
<div class="remaining"><h2>{{.L.Remaining}}</h2>{{template "items" (section .L .Remaining)}}</div>{{end}}
<div class="sep"></div>
<div class="footer">{{.L.EndOfTicket}}</div>
</body></html>`
