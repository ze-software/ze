// Design: docs/research/vpp-deployment-reference.md -- what lcp-sync copies, and when
// Related: startup_cli.go -- executeCLI, the request this command goes over
package vpp

import (
	"context"

	"github.com/ze-software/ze/internal/core/opererr"
)

// lcpSyncCommand turns lcp-sync on. VPP then copies the admin state, the MTU and every address of
// each interface that has a Linux device to that device, also when lcp-sync was on already.
const lcpSyncCommand = "lcp lcp-sync on"

// SyncLCPPairs makes VPP copy the state of every interface that has a Linux device to that
// device. A new Linux device has none of the addresses its interface had before, and VPP copies
// only later changes by itself.
//
// The caller MUST NOT call it when the config has `vpp lcp sync false`: it would turn the copy on
// against the operator's setting. ctx, connector and generation are those of ExecuteStartupCLI.
// The command can be sent again after an error, because it changes no setting. Safe for
// concurrent use.
func SyncLCPPairs(ctx context.Context, connector *Connector, generation uint64) error {
	if err := executeCLI(ctx, connector, generation, lcpSyncCommand); err != nil {
		return opererr.Wrap(err, "VPP did not copy the addresses of its interfaces to their Linux devices",
			"The command \""+lcpSyncCommand+"\" did not complete, so a Linux device can lack an address that its interface has",
			"ze doctor")
	}
	return nil
}
