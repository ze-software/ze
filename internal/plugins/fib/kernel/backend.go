// Design: docs/architecture/fib/README.md -- FIB backend abstraction
// Overview: fibkernel.go -- FIB kernel plugin
// Related: backend_linux.go -- Linux kernel backend
// Related: backend_other.go -- noop backend for non-Linux platforms
// Related: monitor.go -- external route change handling
//
// Platform-independent backend helpers and the showInstalled method.
// OS-specific backends provide newBackend() via build tags.
// Caller MUST call close() on the returned backend when done.
package fibkernel

import (
	"errors"
	"maps"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// nexthopSweepBackend optionally tracks and cleans up kernel nexthop objects
// and groups owned by fib-kernel across startup sweep and shutdown flush.
type nexthopSweepBackend interface {
	startupNexthopSweep() error
	sweepStaleNexthops() error
	flushNexthops() error
}

// supersededDeleteError reports that replaceOwnedRoute installed the new route
// in table, but deleting one or more superseded Ze routes at other priorities
// in that same table failed. The caller MUST record the newly installed route
// and retain the count of superseded entries for retry and flush.
type supersededDeleteError struct {
	table uint32 // the kernel's table number (254 for main)
	count int    // number of superseded Ze routes whose delete failed
	err   error
}

func (e *supersededDeleteError) Error() string {
	if e.err != nil {
		return e.err.Error()
	}
	var tb textbuf.Buffer
	tb.Str("remove ").Int(int64(e.count)).Str(" superseded route(s) in table ").Uint(uint64(e.table))
	return tb.String()
}

func (e *supersededDeleteError) Unwrap() error {
	return e.err
}

// isMissingTableOrDevice reports whether err says the target kernel routing
// table or VRF/egress device no longer exists.
func isMissingTableOrDevice(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, iface.ErrInterfaceNotFound) {
		return true
	}
	if errors.Is(err, syscall.ESRCH) {
		return true
	}
	if errors.Is(err, syscall.ENODEV) {
		return true
	}
	if errors.Is(err, syscall.ENXIO) {
		return true
	}
	return isPlatformMissingTableOrDevice(err)
}

// sweepDelay is the time to wait before sweeping stale routes after startup.
// Allows BGP reconvergence to refresh matching routes.
const sweepDelay = 30 * time.Second

// showInstalled returns the currently installed routes as JSON, one row for
// each table a prefix is in, by prefix and then by table.
func (f *fibKernel) showInstalled() any {
	f.mu.RLock()
	installed := maps.Clone(f.installed)
	f.mu.RUnlock()

	type entry struct {
		Prefix  string `json:"prefix"`
		TableID uint32 `json:"table-id"`
		NextHop string `json:"next-hop"`
	}

	entries := make([]entry, 0, len(installed))
	for _, key := range sortedRouteKeys(installed) {
		entries = append(entries, entry{Prefix: key.prefix, TableID: key.table, NextHop: installed[key]})
	}

	return entries
}
