// Design: docs/architecture/core-design.md -- FIB kernel route monitoring
// Overview: fibkernel.go -- FIB kernel plugin
// Related: backend.go -- backend abstraction
// Related: monitor_linux.go -- Linux netlink route monitor
// Related: monitor_other.go -- noop monitor for non-Linux platforms
//
// Platform-independent external route change handling.
// When the kernel route monitor detects an external change on a Ze-managed
// prefix, handleExternalChange attempts an ownership-checked reassertion and
// reports the result through (fib, external-change).
package fibkernel

import (
	"encoding/json"
	"errors"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/routewatch"
	"github.com/ze-software/ze/internal/core/rtproto"
	fibevents "github.com/ze-software/ze/internal/plugins/fib/kernel/events"
)

// rtprotKernel is Linux's RTPROT_KERNEL (connected/subnet routes installed by
// the kernel when an interface comes up or acquires an address).
const rtprotKernel = 2

// externalChangeEvent is the JSON payload for (fib, external-change).
type externalChangeEvent struct {
	Prefix           string `json:"prefix"`
	TableID          uint32 `json:"table-id"`
	Action           string `json:"action"`
	ExternalProtocol int    `json:"external-protocol"`
	ExternalNextHop  string `json:"external-next-hop"`
	ZeNextHop        string `json:"ze-next-hop"`
	Resolved         string `json:"resolved"`
}

// handleExternalChange restores a currently owned route after a matching kernel
// event. processEvent holds the same lock through the write and cache update,
// so notifications for withdrawn or superseded routes see the retired ownership.
// The kernel names the table on every event, so a change in one table never
// touches the route Ze holds for the same prefix in another.
func (f *fibKernel) handleExternalChange(ev routewatch.RouteEvent) {
	if rtproto.IsZe(ev.Protocol) {
		if ev.Protocol != rtproto.FIBKernel || ev.Action != routewatch.ActionRemove {
			return
		}
	}
	// When an interface comes back up, Linux re-adds its kernel connected route
	// (RTPROT_KERNEL). Wake recovery promptly even if the interface plugin is
	// not loaded.
	if ev.Action == routewatch.ActionAdd {
		if ev.Protocol == rtprotKernel {
			f.wakeRecovery()
		}
	}
	key := routeKey{prefix: ev.Prefix.String(), table: ev.TableID}
	f.mu.Lock()
	zeNextHop, managed := f.installed[key]
	if !managed {
		f.mu.Unlock()
		return
	}
	if f.stopped.Load() {
		f.mu.Unlock()
		return
	}
	change := f.forwarding[key]
	if change.Action.Verb() == routeaction.VerbRemove {
		f.mu.Unlock()
		return
	}
	if ev.Metric != kernelRoutePriority(&change) {
		f.mu.Unlock()
		return
	}

	// Reassert all accepted forwarding metadata. The backend checks the current
	// kernel owner before replacement, including a foreign replacement.
	reassertErr := f.replaceChange(&change, key, f.asRichBackend())
	if reassertErr == nil {
		delete(f.supersededRoutes, key)
		f.markForwardingMutatedLocked(key)
	}
	if partial, ok := errors.AsType[*supersededDeleteError](reassertErr); ok {
		f.recordSupersededLocked(key, partial.count)
	}
	f.mu.Unlock()

	resolved := "reasserted"
	if reassertErr != nil {
		logger().Error("fib-kernel: re-assert failed", "prefix", key.prefix, "table", key.table,
			"error", reassertErr, "fix", routeRecoveryInspect, "code", reportCodeFIBSyncFailure)
		resolved = "failed"
	}
	var externalNextHop string
	if ev.NextHop.IsValid() {
		externalNextHop = ev.NextHop.String()
	}

	publishExternalChange(externalChangeEvent{
		Prefix:           key.prefix,
		TableID:          key.table,
		Action:           "overwritten",
		ExternalProtocol: ev.Protocol,
		ExternalNextHop:  externalNextHop,
		ZeNextHop:        zeNextHop,
		Resolved:         resolved,
	})
}

// publishExternalChange emits a (fib, external-change) event on the EventBus.
func publishExternalChange(change externalChangeEvent) {
	eb := getEventBus()
	if eb == nil {
		return
	}

	payload, err := json.Marshal(change)
	if err != nil {
		logger().Warn("fib-kernel: marshal external change failed", "error", err)
		return
	}
	if _, err := eb.Emit(fibevents.Namespace, fibevents.EventExternalChange, string(payload)); err != nil {
		logger().Warn("fib-kernel: external-change emit failed", "error", err)
	}
}
