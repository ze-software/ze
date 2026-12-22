// Design: docs/architecture/testing/interop.md -- the capture that runs before Ze asks for its first list.
// Related: prepare_registry.go -- the registered peer preparation hook this file populates.
// Related: check_filter_data_wait.go -- the checker that reads the capture.
package bgp

import (
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// prepareFilterDataWait starts the first capture before Ze, so Ze's first IRR
// query and its first dial are both in it.
func prepareFilterDataWait(peers []interoplab.PeerConfig, _ string) ([]interoplab.PeerConfig, error) {
	index := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == "ze" })
	if index < 0 {
		return nil, errors.New("the filter-data wait scenario has no prepared Ze role")
	}
	prestart, err := filterWaitFastCapture.prestart()
	if err != nil {
		return nil, err
	}
	peers[index].Prestart += prestart
	return peers, nil
}
