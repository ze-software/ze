//go:build linux

// Design: docs/architecture/fib/README.md -- what the kernel does with the routes of the last run
// Related: ldp_restart_refresh_linux.go -- counts the routes a restart deletes
// Related: gr_restart_kernel_linux.go -- requires that a restart changes no retained route

package fixture

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// kernelRouteFence is a route the watch adds and deletes itself. Its deletion is
	// the last one the kernel reports.
	kernelRouteFence = "198.51.109.0/24"

	kernelRouteReceiveOctets = 8 << 20
)

// kernelRouteKey names a prefix in one route table.
type kernelRouteKey struct {
	table  int
	prefix string
}

// kernelRouteReport is one change of a route that the kernel reported. The kernel
// reports a replaced route as an added one, and an identical replacement not at all.
type kernelRouteReport struct {
	deleted  bool
	gateway  string // empty for a route without one
	priority int
}

func (r kernelRouteReport) String() string {
	var text textbuf.Buffer
	if r.deleted {
		text.Str("deleted")
	} else {
		text.Str("added")
	}
	return text.Str(" via ").Quoted(r.gateway).Str(" priority ").Int(int64(r.priority)).String()
}

// kernelRouteWatch records every route change the kernel reports in the network
// namespace it was opened in. Its one worker, collect, runs until close. The caller
// MUST call close, once. Safe for concurrent use.
type kernelRouteWatch struct {
	done  chan struct{} // closed by close: ends the subscription
	ended chan struct{} // closed by collect when the subscription ended

	mu      sync.Mutex
	reports map[kernelRouteKey][]kernelRouteReport
	failure error
}

func watchKernelRoutes() (*kernelRouteWatch, error) {
	w := &kernelRouteWatch{
		done: make(chan struct{}), ended: make(chan struct{}),
		reports: make(map[kernelRouteKey][]kernelRouteReport),
	}
	updates := make(chan netlink.RouteUpdate, 1024)
	if err := netlink.RouteSubscribeWithOptions(updates, w.done, netlink.RouteSubscribeOptions{
		ReceiveBufferSize:      kernelRouteReceiveOctets,
		ReceiveBufferForceSize: true,
		ErrorCallback:          w.fail,
	}); err != nil {
		close(w.done)
		return nil, fmt.Errorf("watch the kernel routes: %w", err)
	}
	go w.collect(updates)
	return w, nil
}

// collect ends when the subscription closes updates, which it does after close.
func (w *kernelRouteWatch) collect(updates <-chan netlink.RouteUpdate) {
	defer close(w.ended)
	for update := range updates {
		if update.Dst == nil {
			continue // the default route, which no scenario touches
		}
		report := kernelRouteReport{deleted: update.Type == unix.RTM_DELROUTE, priority: update.Priority}
		if update.Gw != nil {
			report.gateway = update.Gw.String()
		}
		key := kernelRouteKey{table: update.Table, prefix: update.Dst.String()}
		w.mu.Lock()
		w.reports[key] = append(w.reports[key], report)
		w.mu.Unlock()
	}
}

func (w *kernelRouteWatch) close() {
	close(w.done)
	<-w.ended
}

// fail keeps an error of the subscription, except the one that close causes.
func (w *kernelRouteWatch) fail(err error) {
	select {
	case <-w.done:
		return
	default:
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.failure = errors.Join(w.failure, err)
}

// changes answers every reported change of the prefix, in order. It fails when a
// report of the kernel was lost, because an empty answer is then no proof.
func (w *kernelRouteWatch) changes(table int, prefix string) ([]kernelRouteReport, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.failure != nil {
		return nil, fmt.Errorf("the kernel lost a route report: %w", w.failure)
	}
	return slices.Clone(w.reports[kernelRouteKey{table: table, prefix: prefix}]), nil
}

// deletions answers how often the kernel deleted the prefix from the main table.
func (w *kernelRouteWatch) deletions(prefix string) (int, error) {
	changes, err := w.changes(unix.RT_TABLE_MAIN, prefix)
	if err != nil {
		return 0, err
	}
	deleted := 0
	for _, change := range changes {
		if change.deleted {
			deleted++
		}
	}
	return deleted, nil
}

// fence returns once every change before the call is recorded. gateway MUST be on a
// link of the main table.
func (w *kernelRouteWatch) fence(ctx context.Context, gateway string) error {
	before, err := w.deletions(kernelRouteFence)
	if err != nil {
		return err
	}
	_, destination, err := net.ParseCIDR(kernelRouteFence)
	if err != nil {
		return err
	}
	route := &netlink.Route{
		Dst: destination, Gw: net.ParseIP(gateway), Table: unix.RT_TABLE_MAIN, Protocol: unix.RTPROT_STATIC,
	}
	if err := netlink.RouteAdd(route); err != nil {
		return fmt.Errorf("add the fence route: %w", err)
	}
	if err := netlink.RouteDel(route); err != nil {
		return fmt.Errorf("delete the fence route: %w", err)
	}
	var watchErr error
	const delay, attemptsMin = 50 * time.Millisecond, 100
	reached := Poll(ctx, max(attemptsMin, WaitAttempts(20, delay, attemptsMin)), delay, func() bool {
		var seen int
		seen, watchErr = w.deletions(kernelRouteFence)
		return watchErr != nil || seen > before
	})
	if watchErr != nil {
		return watchErr
	}
	if !reached {
		return errors.New("the kernel never reported the deletion of the fence route")
	}
	return nil
}
