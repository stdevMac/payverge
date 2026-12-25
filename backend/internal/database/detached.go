package database

import (
	"context"
	"time"
)

// Limits for work that goes on after its caller hung up. A request uses at most
// one transaction and a few steps, which has to fit into the 30 seconds that a
// shutdown waits for open requests.
const (
	DetachedTxLimit   = 15 * time.Second
	DetachedStepLimit = 5 * time.Second
)

// Detached returns a context for work that must not stop half way because the
// phone or browser that asked for it hung up: a transaction whose COMMIT the
// database may keep although the driver reports a cancelled context, and the
// events, alerts and tickets that follow a saved change.
//
// The work ends after limit, or at an earlier deadline of ctx, so that callers
// who are gone cannot hold database connections, or wait for one, without end.
// A ctx that nobody can cancel is returned as it is.
func Detached(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	if ctx.Done() == nil {
		return ctx, func() {}
	}
	end := time.Now().Add(limit)
	if own, ok := ctx.Deadline(); ok && own.Before(end) {
		end = own
	}
	return context.WithDeadline(context.WithoutCancel(ctx), end)
}
