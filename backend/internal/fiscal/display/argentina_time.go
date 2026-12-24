package display

import "time"

// ArgentinaLocation is the civil timezone of the dates on Argentine vouchers
// (CbteFch, the QR "fecha" and the printed issue date). Instants stay UTC
// everywhere we store them; only the calendar date is shifted.
// America/Argentina/Buenos_Aires is UTC-3 year-round; if zoneinfo is missing, a
// fixed ART offset matches it.
var ArgentinaLocation = loadArgentinaLocation()

func loadArgentinaLocation() *time.Location {
	loc, err := time.LoadLocation("America/Argentina/Buenos_Aires")
	if err != nil {
		return time.FixedZone("ART", -3*3600)
	}
	return loc
}
