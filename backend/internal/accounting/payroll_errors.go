package accounting

import "errors"

// ErrPayrollRunNotFound is returned for a run that does not exist in the venue.
var ErrPayrollRunNotFound = errors.New("payroll run not found")

// InvalidPayrollError is a payroll request the operator has to correct. Its text
// is safe to return to the client, unlike a database error.
type InvalidPayrollError string

func (e InvalidPayrollError) Error() string { return string(e) }
