// Design: docs/architecture/policyroute/policy-routing.md -- a ze_pr that is queued, uncertain or gone
// Related: installer.go -- policyState, and the install, settle and withdraw that call these
// Related: marks.go -- numbers.over

package policyroute

import (
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// setUnsettled makes next the installed configuration while the kernel can still hold the
// ze_pr of the one before it, for the given reason. next is nil when nothing is installed.
// The caller MUST hold mu.
func (s *policyState) setUnsettled(reason error, next *policyInstall) {
	if s.current != nil {
		s.outgoing = s.current.result.numbers.over(s.outgoing)
	}
	s.current = next
	s.unsettled = reason
}

// markSettled says that the kernel holds the ze_pr of the installed configuration and no
// other. The caller MUST hold mu.
func (s *policyState) markSettled() {
	s.unsettled = nil
	s.outgoing = numbers{}
	s.removalFailure = nil
}

// putTableBack asks the firewall for ze_pr again when the kernel has none. The caller MUST
// hold mu, and calls it after it registered changed tables.
//
// A stop of the firewall plugin alone flushes every table, and the next start of it gives
// back those of each owner that did not register since. When no other owner is left, that
// start asks for nothing, so ze_pr would stay out. When the daemon stops, the flush is
// meant, and ze_pr stays out.
func (s *policyState) putTableBack(kernel policyKernel) error {
	held, err := kernel.policyTableHeld()
	if err != nil {
		return fmt.Errorf("look for the nftables table %s: %w", policyRoutingTable, err)
	}
	if held {
		return nil
	}
	if registry.DaemonStopping() {
		return nil
	}
	err = s.reconcile()
	if err == nil {
		return nil
	}
	if errors.Is(err, errTablesQueued) {
		return nil // The filter restore asks for the registered tables when it ends.
	}
	return fmt.Errorf("put the nftables table %s back: %w", policyRoutingTable, err)
}

// daemonStopping reports whether nothing can be tried again later. A restart of this
// plugin alone is no daemon stop.
func daemonStopping() bool { return registry.DaemonStopping() }
