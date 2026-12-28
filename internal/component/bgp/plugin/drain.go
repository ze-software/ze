// Design: docs/architecture/update-building.md — BGP plugin OnDrain handler and budget bound
// RFC: standards/rfc/short/rfc4724.md — Graceful Restart Mechanism for BGP (Sections 4, 5)
// RFC: standards/rfc/short/rfc8326.md — Graceful BGP Session Shutdown (Section 4.3)
// Related: register.go — OnDrain registration and Stage 1 DrainBudget

package plugin

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// bgpDrainBudgetSeconds is the Stage 1 DrainBudget BGP declares and the upper
// bound commit verification enforces on `bgp drain-on-shutdown`.
const bgpDrainBudgetSeconds = rpc.DrainCeilingSeconds

// bgpDrainReactor is the narrow drain surface the BGP plugin invokes on its
// reactor handle without importing bgp/reactor. Kept in sync with
// *reactor.Reactor by the compile-time assertion in bgp/config/register.go.
type bgpDrainReactor interface {
	DrainOnShutdown() time.Duration
	RunStopDrain(ctx context.Context, generation uint64, waitDuration time.Duration, deadline time.Time) error
}

// bgpInstanceDrainReactor is the instance-scoped drain surface invoked when
// rpc.DrainInput names removed or rebound network instances.
type bgpInstanceDrainReactor interface {
	RunInstanceDrain(ctx context.Context, instances []string, generation uint64, waitDuration time.Duration, deadline time.Time) error
}

// handleBGPDrain executes the BGP plugin's response to rpc.MethodDrain.
//
// On DrainKindRestart BGP replies at once without sending GRACEFUL_SHUTDOWN or
// waiting, because Graceful Restart preserves forwarding across a restart.
// On DrainKindStop, when bgp drain-on-shutdown is above 0, BGP delegates either
// scoped instance drain (when NetworkInstances is non-empty) or whole-daemon
// stop drain to the reactor.
func handleBGPDrain(ctx context.Context, input rpc.DrainInput, handle registry.BGPReactorHandle) error {
	// DrainKind is open on the wire; refuse an unspecified or unknown kind
	// instead of silently guessing how to stop.
	switch input.Kind {
	case rpc.DrainKindRestart:
		// RFC 4724 Section 4: "It is noted that the normal BGP procedures MUST be followed when the TCP session terminates due to the sending or receiving of a BGP NOTIFICATION message."
		// RFC 4724 Section 5: "If the local system receives a NOTIFICATION message (Event 24 or Event 25), or if the local system receives a TcpConnectionFails (Event 18) from the underlying TCP and the Graceful Restart capability with one or more AFIs/SAFIs has not been received for the session, the local system:"
		// Restart uses Graceful Restart rather than RFC 8326 stop-drain.
		return nil
	case rpc.DrainKindStop:
		if handle == nil {
			return nil
		}
		drainer, ok := handle.(bgpDrainReactor)
		if !ok {
			return errors.New("bgp drain: reactor handle does not implement stop drain")
		}
		wait := drainer.DrainOnShutdown()
		if wait <= 0 {
			return nil
		}
		if input.IsInstanceScoped() {
			instDrainer, ok := handle.(bgpInstanceDrainReactor)
			if !ok {
				return errors.New("bgp drain: reactor handle does not implement instance-scoped stop drain")
			}
			return instDrainer.RunInstanceDrain(ctx, input.NetworkInstances, 0, wait, input.Deadline)
		}
		return drainer.RunStopDrain(ctx, 0, wait, input.Deadline)
	case rpc.DrainKindUnspecified:
		return errors.New("bgp drain: unspecified drain kind")
	default:
		return fmt.Errorf("bgp drain: unknown drain kind %q", input.Kind)
	}
}

// verifyBGPDrainOnShutdown refuses a configured `bgp drain-on-shutdown` wait
// above bgpDrainBudgetSeconds during OnConfigVerify (AC-5), even before a
// reactor is attached.
// RFC 8326 Section 4.3: "BGP Implementers SHOULD provide configuration knobs that utilize the GRACEFUL_SHUTDOWN community to inform BGP neighbors in preparation for an impending neighbor shutdown."
func verifyBGPDrainOnShutdown(bgpTree map[string]any) error {
	if bgpTree == nil {
		return nil
	}
	raw, present := bgpTree["drain-on-shutdown"]
	// refuse-by-default: guards runBGPEngine -- omitted drain-on-shutdown uses YANG default 0 (disabled)
	if !present {
		return nil
	}
	val, ok := parseDrainUint32(raw)
	if !ok {
		var tb textbuf.Buffer
		return opererr.New(
			"bgp drain-on-shutdown must be a whole number of seconds between 0 and 4294967295",
			"An out-of-range or non-numeric wait cannot bound the shutdown drain.",
			tb.Str("set bgp drain-on-shutdown ").Int(bgpDrainBudgetSeconds).String(),
		)
	}
	if val > uint32(bgpDrainBudgetSeconds) {
		var tb textbuf.Buffer
		what := tb.Str("bgp drain-on-shutdown ").Uint32(val).
			Str(" exceeds the BGP drain budget of ").Int(bgpDrainBudgetSeconds).Str(" seconds").String()
		why := tb.Reset().Str("The daemon bounds the stop drain to ").Int(bgpDrainBudgetSeconds).
			Str(" seconds so the supervisor does not kill Ze before teardown finishes.").String()
		fix := tb.Reset().Str("set bgp drain-on-shutdown ").Int(bgpDrainBudgetSeconds).String()
		return opererr.New(what, why, fix)
	}
	return nil
}

func parseDrainUint32(raw any) (uint32, bool) {
	switch v := raw.(type) {
	case string:
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return 0, false
		}
		return uint32(n), true
	case uint32:
		return v, true
	case uint64:
		if v > math.MaxUint32 {
			return 0, false
		}
		return uint32(v), true
	case int:
		if v < 0 {
			return 0, false
		}
		if int64(v) > math.MaxUint32 {
			return 0, false
		}
		return uint32(v), true
	case int64:
		if v < 0 {
			return 0, false
		}
		if v > math.MaxUint32 {
			return 0, false
		}
		return uint32(v), true
	case float64:
		if math.IsNaN(v) {
			return 0, false
		}
		if math.IsInf(v, 0) {
			return 0, false
		}
		if v < 0 {
			return 0, false
		}
		if v > math.MaxUint32 {
			return 0, false
		}
		if math.Trunc(v) != v {
			return 0, false
		}
		return uint32(v), true
	default:
		return 0, false
	}
}
