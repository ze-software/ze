// Design: docs/architecture/bgp/filter-irr.md -- the peer references configuration restore captures.
// Related: dataset.go -- newDatasets is shared with runtime configuration.

package filter_irr

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// selectIRRRestoreInputs captures the stored copy of every list the saved
// config's policies enforce. Sessions of one AS number may enforce several.
func selectIRRRestoreInputs(ctx context.Context, sections []rpc.ConfigSection, source *storage.RestoreInputCapture) error {
	delivery, found, err := parseIRRSections(sections)
	if err != nil {
		return err
	}
	// refuse-by-default: guards parseIRRConfig -- a config without a BGP root has no peer references to parse
	if !found {
		return nil
	}
	configs := make([]*irrConfig, 0, 1+len(delivery.instances))
	configs = append(configs, parseIRRConfig(delivery.bgp))
	for _, bgpMap := range delivery.instances {
		configs = append(configs, parseIRRConfig(bgpMap))
	}
	states := newDatasets(configs...)
	reader, err := store.NewRestoreReader(source, sections)
	if err != nil {
		return err
	}
	for _, ref := range sortedRefs(states) {
		if _, err := reader.Capture(ctx, ref.asSet, ref.asn); err != nil {
			return fmt.Errorf("BGP IRR list of %s: %w", ref, err)
		}
	}
	return nil
}

// sortedRefs answers the references of states in one fixed order, so a restore
// that cannot read two lists always names the same one.
func sortedRefs(states map[datasetRef]*datasetState) []datasetRef {
	return slices.SortedFunc(maps.Keys(states), compareRefs)
}
