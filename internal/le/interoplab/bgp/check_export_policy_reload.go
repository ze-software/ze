// Design: docs/architecture/testing/interop.md -- committed export-policy reload reconciliation judged by FRR.
// Related: check_export_policy_reload_predicate.go -- the pure FRR JSON predicates this checker calls.
// Related: register_export_policy_reload.go -- the registration of this checker.
// Related: check_rpki_reload.go -- applyZeReload, the SIGHUP generation barrier this checker drives.
// Related: test/interop/scenarios/bgp-export-policy-reload-readvertise-frr/ze.conf -- startup export policy and static updates.
package bgp

import (
	"context"
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// The bgp-export-policy-reload-readvertise-frr scenario. Peer frr in
// test/interop/scenarios/bgp-export-policy-reload-readvertise-frr/ze.conf
// originates two peer-configured static routes (exportPolicyReloadKeepPrefix
// and exportPolicyReloadWithdrawPrefix) toward FRR 10.7.1 through export chain
// [ EXPORT-PREFIX modify:EXPORT-ATTRS next-hop:self ]. Both update blocks stay
// byte-identical in ze-reload.conf; ONLY policy changes on SIGHUP:
// modify EXPORT-ATTRS updates MED 100 -> 200 and community 65001:1 -> 65001:2,
// and prefix-list EXPORT-ALLOW tightens to reject exportPolicyReloadWithdrawPrefix.
const (
	exportPolicyReloadScenario       = "bgp-export-policy-reload-readvertise-frr"
	exportPolicyReloadKeepPrefix     = "10.85.1.0/24"
	exportPolicyReloadWithdrawPrefix = "10.85.2.0/24"
	exportPolicyReloadASPath         = zeGlobalASN

	exportPolicyReloadInitialMED       uint32 = 100
	exportPolicyReloadUpdatedMED       uint32 = 200
	exportPolicyReloadInitialCommunity        = "65001:1"
	exportPolicyReloadUpdatedCommunity        = "65001:2"

	frrShowExportReloadKeepJSON     = "show bgp ipv4 unicast " + exportPolicyReloadKeepPrefix + " json"
	frrShowExportReloadWithdrawJSON = "show bgp ipv4 unicast " + exportPolicyReloadWithdrawPrefix + " json"
)

// checkExportPolicyReloadFRR proves that a committed export-policy reload
// reconciles previously advertised routes on FRR 10.7.1 without restarting the
// BGP session (RFC 4271 Sections 3.1 and 9.1.3;
// spec-bgp-export-policy-reload-readvertise AC-2, AC-3).
//
// Assertions 1 to 3 confirm the session is Established and FRR holds both
// prefixes at the startup export policy (MED 100, community 65001:1, AS_PATH
// 65001). Assertion 4 snapshots FRR's neighbor state (connectionsEstablished,
// connectionsDropped, opensRecv, bgpTimerUpMsec, updatesRecv). Assertion 5
// commits ze-reload.conf via SIGHUP and waits for `show system reload status`
// to report generation+1 / applied. Assertions 6 and 7 poll FRR until
// 10.85.1.0/24 carries the updated MED 200 and community 65001:2 and
// 10.85.2.0/24 is absent from `show bgp ipv4 unicast json` beside the surviving
// 10.85.1.0/24. Assertion 8 confirms FRR's BGP session stayed continuously
// Established with zero drops, unchanged establishment and OPEN counts,
// non-decreasing uptime, and strictly more UPDATE messages received.
func checkExportPolicyReloadFRR(ctx context.Context, check *interoplab.CheckContext) error {
	if !check.Network.IPv4.IsValid() {
		return errors.New("assertion 1: export-policy reload lab has no selected IPv4 network")
	}
	ze := labIPv4(check.Network, zeHostNumber)
	session := operation{kind: opFRRSession, argument: ze}
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return fmt.Errorf("assertion 1: %w", err)
	}
	initialWant := exportPolicyReloadRouteWant{
		prefix:    exportPolicyReloadKeepPrefix,
		asPath:    exportPolicyReloadASPath,
		med:       exportPolicyReloadInitialMED,
		community: exportPolicyReloadInitialCommunity,
	}
	if err := waitFRRVerdict(ctx, check.Lab, frrShowExportReloadKeepJSON, "FRR initial route 10.85.1.0/24", func(output string) error {
		return exportPolicyReloadRouteVerdict(output, initialWant)
	}); err != nil {
		return fmt.Errorf("assertion 2: %w", err)
	}
	initialWithdrawWant := exportPolicyReloadRouteWant{
		prefix:    exportPolicyReloadWithdrawPrefix,
		asPath:    exportPolicyReloadASPath,
		med:       exportPolicyReloadInitialMED,
		community: exportPolicyReloadInitialCommunity,
	}
	if err := waitFRRVerdict(ctx, check.Lab, frrShowExportReloadWithdrawJSON, "FRR initial route 10.85.2.0/24", func(output string) error {
		return exportPolicyReloadRouteVerdict(output, initialWithdrawWant)
	}); err != nil {
		return fmt.Errorf("assertion 3: %w", err)
	}
	before, err := waitExportPolicyReloadNeighbor(ctx, check.Lab, ze, func(now exportPolicyReloadNeighbor) error {
		if now.established != 1 {
			return fmt.Errorf("initial connectionsEstablished = %d, want 1", now.established)
		}
		if now.dropped != 0 {
			return fmt.Errorf("initial connectionsDropped = %d, want 0", now.dropped)
		}
		if now.opensReceived != 1 {
			return fmt.Errorf("initial opensRecv = %d, want 1", now.opensReceived)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("assertion 4: %w", err)
	}
	if err := applyZeReload(ctx, check.Lab, zeMountedReloadConfig); err != nil {
		return fmt.Errorf("assertion 5: apply ze-reload.conf: %w", err)
	}
	updatedWant := exportPolicyReloadRouteWant{
		prefix:    exportPolicyReloadKeepPrefix,
		asPath:    exportPolicyReloadASPath,
		med:       exportPolicyReloadUpdatedMED,
		community: exportPolicyReloadUpdatedCommunity,
	}
	if err := waitFRRVerdict(ctx, check.Lab, frrShowExportReloadKeepJSON, "FRR updated attributes for 10.85.1.0/24", func(output string) error {
		return exportPolicyReloadRouteVerdict(output, updatedWant)
	}); err != nil {
		return fmt.Errorf("assertion 6: %w", err)
	}
	if err := waitFRRVerdict(ctx, check.Lab, showTableJSON, "FRR withdrawal of 10.85.2.0/24 beside surviving 10.85.1.0/24", func(output string) error {
		return exportPolicyReloadTableVerdict(output, exportPolicyReloadKeepPrefix, exportPolicyReloadWithdrawPrefix)
	}); err != nil {
		return fmt.Errorf("assertion 7: %w", err)
	}
	if _, err := waitExportPolicyReloadNeighbor(ctx, check.Lab, ze, func(after exportPolicyReloadNeighbor) error {
		return exportPolicyReloadSessionKept(before, after)
	}); err != nil {
		return fmt.Errorf("assertion 8: %w", err)
	}
	return nil
}

// waitExportPolicyReloadNeighbor polls FRR's `show bgp neighbors <ze> json`
// until it decodes cleanly and ready accepts the snapshot.
func waitExportPolicyReloadNeighbor(ctx context.Context, lab interoplab.CheckerLab, ze string, ready func(exportPolicyReloadNeighbor) error) (exportPolicyReloadNeighbor, error) {
	var snapshot exportPolicyReloadNeighbor
	err := waitFRRVerdict(ctx, lab, "show bgp neighbors "+ze+" json", "FRR neighbor state for ze", func(output string) error {
		decoded, err := decodeExportPolicyReloadNeighbor(output, ze)
		if err != nil {
			return err
		}
		if err := ready(decoded); err != nil {
			return err
		}
		snapshot = decoded
		return nil
	})
	return snapshot, err
}
