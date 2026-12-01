// Design: docs/architecture/bgp/filter-irr.md -- the peer references configuration restore captures.
// Related: filter_irr.go -- configuredASNStates is shared with runtime configuration.

package filter_irr

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func selectIRRRestoreInputs(ctx context.Context, sections []rpc.ConfigSection, source *storage.RestoreInputCapture) error {
	parse := configjson.BGPSectionParser(pluginName, errFilterIrrInvalidBgpConfigJson, parseIRRDelivery)
	delivery, found, err := parse(sections)
	if err != nil {
		return err
	}
	// refuse-by-default: guards parseIRRConfig -- a config without a BGP root has no peer references to parse
	if !found {
		return nil
	}
	cfg := parseIRRConfig(delivery.bgp)
	states := configuredASNStates(cfg)
	for _, peer := range cfg.Peers {
		if !peer.enrolled() {
			continue
		}
		if peer.ASSet == "" {
			continue
		}
		set, err := store.ASSetName(peer.ASSet)
		if err != nil {
			return fmt.Errorf("peer %s: %w", peer.PeerAddr, err)
		}
		if selected := states[peer.RemoteASN].configured; set != selected {
			return fmt.Errorf("ASN %d has competing configured AS-SETs %s and %s", peer.RemoteASN, selected, set)
		}
	}
	reader, err := store.NewRestoreReader(source, sections)
	if err != nil {
		return err
	}
	for _, asn := range slices.Sorted(maps.Keys(states)) {
		if _, err := reader.Capture(ctx, states[asn].configured, asn); err != nil {
			return fmt.Errorf("peer ASN %d: %w", asn, err)
		}
	}
	return nil
}
