package server

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/stdevmac/payverge/backend/internal/auththrottle"
	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/logger"
)

// kioskPinThrottleKind namespaces shared-terminal clock-in PIN attempts in the
// auth_attempts table. It is DISTINCT from managerPinThrottleKind so a kiosk
// lockout never bleeds into the manager step-up counter (and vice versa): a
// staffer fat-fingering their clock-in PIN must not lock them out of comps, and
// a comp lockout must not stop them clocking in.
const kioskPinThrottleKind = "kiosk_pin"

// ErrKioskPinLocked is returned by VerifyKioskPin when the per-staff kiosk PIN
// throttle is engaged (too many recent failures) or the throttle backend is
// unavailable. Both fail closed — a shared terminal must not become an
// unthrottled PIN oracle.
var ErrKioskPinLocked = errors.New("kiosk pin locked")

// errPinCheckUnavailable is the ErrKioskPinLocked returned when the attempt
// could not be counted, for callers that word the two cases differently.
var errPinCheckUnavailable = fmt.Errorf("%w: attempt could not be counted", ErrKioskPinLocked)

// VerifyKioskPin verifies a shared-terminal clock-in PIN for one staffer,
// reusing the manager-PIN throttle instance under the distinct kiosk kind.
//
// Returns:
//   - nil on a correct PIN (throttle cleared)
//   - ErrKioskPinLocked (with retryAt when known) while locked, or when the
//     throttle backend errors (fail-closed, mirroring RequireManagerPIN)
//   - database.ErrPinNotSet when the staffer never enrolled a PIN
//   - database.ErrPinInvalid on a mismatch (a failed attempt is recorded)
//
// The caller MUST tenant-scope the staffer (business + active) BEFORE calling
// this — database.VerifyStaffPin does not check business_id.
func VerifyKioskPin(ctx context.Context, staffID uint, pin string) (retryAt time.Time, err error) {
	return verifyThrottledPin(ctx, staffID, pin, kioskPinThrottleKind)
}

// verifyThrottledPin checks a PIN against the lockout counter of one kind.
// Guesses at one staffer's PIN take turns, so sending them together does not
// get past the lockout. Only a genuine wrong PIN counts toward it.
func verifyThrottledPin(ctx context.Context, staffID uint, pin, kind string) (retryAt time.Time, err error) {
	return pinThrottleResult(staffID, kind, managerPinThrottle.Attempt(
		ctx, managerPinPrincipal(staffID), kind, database.ErrPinInvalid,
		func() error { return database.VerifyStaffPin(staffID, pin) },
	))
}

// pinThrottleResult turns the throttle's own errors into ErrKioskPinLocked and
// passes every other result through. It fails CLOSED: when the lockout backend
// is unavailable the PIN counts as locked rather than unthrottled.
func pinThrottleResult(staffID uint, kind string, err error) (retryAt time.Time, _ error) {
	var locked *auththrottle.LockedError
	switch {
	case errors.As(err, &locked):
		return locked.Until, ErrKioskPinLocked
	case errors.Is(err, auththrottle.ErrUnavailable):
		if !errors.Is(err, context.Canceled) {
			logger.Logger.Errorf("[StaffPin] %s throttle backend error for %s; failing closed: %v", kind, managerPinPrincipal(staffID), err)
		}
		return time.Time{}, errPinCheckUnavailable
	}
	return time.Time{}, err
}
