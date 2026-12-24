package print

// FormatterOutput is what every formatter returns. Only HTML is filled today.
type FormatterOutput struct {
	HTML   string
	ESCPOS []byte // reserved for an ESC/POS transport; always empty
}
