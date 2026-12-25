// Design: docs/architecture/isis/isis-6-lsdb.md -- IS-IS shutdown drain handler.
// Related: register.go -- OnDrain registration and Stage 1 DrainBudget
// Related: lsdb_wiring.go -- LSP 0 overload bit and Q-8 drain prefix metrics
// Related: config.go -- drain-on-shutdown leaf and commit-verify budget bound

package isis

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// isisDrainBudgetSeconds is the Stage 1 DrainBudget IS-IS declares and the
// upper bound commit verification enforces on `isis drain-on-shutdown`.
const isisDrainBudgetSeconds = rpc.DrainCeilingSeconds

// drain handles the daemon stop-drain RPC (rpc.MethodDrain). IS-IS has no
// graceful restart in Ze, so both stop and restart kinds drain identically
// (AC-25 (c)): when drain-on-shutdown is above 0 on an active instance, IS-IS
// marks drain active so LSP 0 sets the overload bit (RFC 3787 Section 4) and
// advertised IP reachability entries take the Q-8 drain metrics (0x7f000000
// wide, 63 narrow), regenerates and immediately floods across active levels,
// and waits min(drain-on-shutdown, deadline) while honoring ctx cancellation.
//
// Safe for concurrent use; runs on the SDK drain worker off the event loop so
// `show isis database` continues answering during the wait.
func (e *engine) drain(ctx context.Context, input rpc.DrainInput) error {
	// DrainKind is open on the wire; refuse an unspecified or unknown kind
	// instead of silently guessing how to stop.
	switch input.Kind {
	case rpc.DrainKindStop, rpc.DrainKindRestart:
		// IS-IS has no graceful restart in Ze, so restart drains like stop.
	case rpc.DrainKindUnspecified:
		return errors.New("isis drain: unspecified drain kind")
	default:
		return fmt.Errorf("isis drain: unknown drain kind %q", input.Kind)
	}

	e.mu.Lock()
	cfg := e.cfg
	e.mu.Unlock()
	if !cfg.Present() {
		return nil
	}
	if cfg.DrainOnShutdownSec == 0 {
		return nil
	}

	started := time.Now()
	wait := drainWaitDuration(time.Duration(cfg.DrainOnShutdownSec)*time.Second, input.Deadline, started)

	// RFC 3787 Section 4, RFC 5305 Section 4, RFC 5308 Section 2, RFC 1195 Section 3.2.
	e.draining.Store(true)
	e.originate()
	if e.flooder != nil {
		e.flooder.FloodTick()
	}

	e.log.Info("isis drain started",
		"kind", input.Kind.String(),
		"wait", wait.String())

	if wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			e.log.Info("isis drain canceled",
				"kind", input.Kind.String(),
				"elapsed", time.Since(started).String(),
				"reason", ctx.Err())
			return ctx.Err()
		}
	}

	e.log.Info("isis drain finished",
		"kind", input.Kind.String(),
		"elapsed", time.Since(started).String())
	return nil
}

// drainWaitDuration bounds the configured drain wait by the RPC deadline. A
// zero deadline leaves the configured wait unchanged; a deadline already in
// the past yields zero so the handler floods and replies at once.
func drainWaitDuration(configured time.Duration, deadline, now time.Time) time.Duration {
	if configured <= 0 {
		return 0
	}
	if deadline.IsZero() {
		return configured
	}
	remaining := deadline.Sub(now)
	if remaining <= 0 {
		return 0
	}
	return min(configured, remaining)
}

// drainEngines fans out stop/restart drain concurrently across every active
// IS-IS engine so all network instances set their overload bit and drain
// metrics in parallel and share the single RPC deadline.
func drainEngines(ctx context.Context, engines []*engine, input rpc.DrainInput) error {
	if len(engines) == 0 {
		return nil
	}
	if len(engines) == 1 {
		return engines[0].drain(ctx, input)
	}
	errs := make([]error, len(engines))
	var wg sync.WaitGroup
	for i, eng := range engines {
		wg.Go(func() {
			errs[i] = eng.drain(ctx, input)
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}
