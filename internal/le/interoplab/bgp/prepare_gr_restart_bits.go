// Design: docs/architecture/testing/interop.md -- the second configuration of the Ze that is restarted with other settings.
// Related: prepare_registry.go -- the registered peer preparation hook this file populates.
// Related: prepare_gr_marker_order.go -- superviseZe and the first capture.
// Related: check_gr_restart_bits.go -- the checker that puts the second configuration in place.
package bgp

import (
	"errors"
	"path/filepath"
	"slices"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	// grBitsKernelFile is the configuration with a FIB writer. It is mounted beside the
	// first one, and the checker copies it over the file that Ze reads.
	grBitsKernelFile    = "ze-kernel.conf"
	grBitsKernelMounted = "/etc/ze/kernel.conf"
)

// prepareGRRestartBits answers the preparation for the scenario whose helper is at host.
func prepareGRRestartBits(host uint8) peerPreparation {
	return func(peers []interoplab.PeerConfig, rendered string) ([]interoplab.PeerConfig, error) {
		peers, err := prepareGRMarkerOrder(host)(peers, rendered)
		if err != nil {
			return nil, err
		}
		second := filepath.Join(rendered, grBitsKernelFile)
		if !regularFile(second) {
			return nil, errors.New("the scenario is missing " + grBitsKernelFile)
		}
		// superviseZe refused a scenario with no Ze.
		ze := &peers[slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == "ze" })]
		ze.Mounts = append(slices.Clone(ze.Mounts), interoplab.Mount{Source: second, Target: grBitsKernelMounted, ReadOnly: true})
		return peers, nil
	}
}
