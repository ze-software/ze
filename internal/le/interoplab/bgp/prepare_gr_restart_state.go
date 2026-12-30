// Design: docs/architecture/testing/interop.md -- the preparation of the scenarios that restart Ze beside FRR and BIRD.
// Related: prepare_gr_marker_order.go -- superviseZe and the first capture.
// Related: prepare_gr_retention_bird.go -- startBIRDInRecovery, the start of BIRD after a restart.
// Related: check_gr_restart_state.go -- the checker that restarts both sides.
// Related: check_gr_default_deferral.go -- the checker with two neighbors.
package bgp

import (
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// prepareGRStatePlannedBIRD prepares Ze as the marker scenario does, and lets the checker
// start BIRD with -R. FRR needs nothing of the kind: the `daemons` file of its scenario
// starts bgpd with -K every time.
func prepareGRStatePlannedBIRD(peers []interoplab.PeerConfig, rendered string) ([]interoplab.PeerConfig, error) {
	index := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == peerBIRD })
	if index < 0 {
		return nil, errors.New(scenarioGRStatePlannedBIRD + " has no prepared BIRD role")
	}
	startBIRDInRecovery(&peers[index])
	return prepareGRMarkerOrder(grRetentionBIRDHost)(peers, rendered)
}

// prepareGRDefaultDeferral runs Ze under the supervisor. Its first start is not captured.
func prepareGRDefaultDeferral(peers []interoplab.PeerConfig, _ string) ([]interoplab.PeerConfig, error) {
	if err := superviseZe(peers, ""); err != nil {
		return nil, err
	}
	return peers, nil
}
