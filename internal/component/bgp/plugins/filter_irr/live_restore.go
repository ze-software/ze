// Design: docs/architecture/bgp/filter-irr.md -- the retained evaluator snapshot for configuration restore.
// Related: stored.go -- an earlier native read cannot publish against the new generation.

package filter_irr

import (
	"context"
	"fmt"

	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// irrRestoreState is everything a restore swaps: the policies of every session,
// the lists they enforce, and the snapshot built from both.
type irrRestoreState struct {
	config   *irrConfig
	datasets map[datasetRef]*datasetState
	snapshot *irrSnapshot
}

func (plug *irrPlugin) registerRestore(p *sdk.Plugin, cfgTx *sdk.ConfigTx[irrDelivery]) {
	var preparedID string
	var preparedSections []rpc.ConfigSection
	transaction.RegisterFilterRestoreOwner(p, transaction.FilterRestoreOwner{
		Prepare: func(ctx context.Context, id string, sections []rpc.ConfigSection, read transaction.FilterRestoreReader) error {
			delivery, found, err := parseIRRSections(sections)
			if err != nil {
				return err
			}
			if err := plug.prepareRestore(ctx, id, parseIRRConfig(delivery.bgp), read); err != nil {
				return err
			}
			if !found {
				sections = []rpc.ConfigSection{{Root: configRootBGP, Data: "{}"}}
			}
			preparedID, preparedSections = id, sections
			return nil
		},
		Apply:  plug.applyRestore,
		Commit: plug.commitRestore,
		Rollback: func(ctx context.Context, id string) error {
			return plug.restore.Rollback(ctx, id, plug.swapRestoreState)
		},
		Complete: func(ctx context.Context, input rpc.ConfigCompleteInput) error {
			if input.Accepted && preparedID == input.TransactionID {
				// Adopt the accepted config for the next ordinary transaction's
				// rollback. The closed gate suppresses its normal install.
				if err := cfgTx.Configure(preparedSections); err != nil {
					return err
				}
			}
			if err := plug.completeRestore(ctx, input.TransactionID, input.Accepted); err != nil {
				return err
			}
			if preparedID == input.TransactionID {
				preparedID, preparedSections = "", nil
			}
			return nil
		},
	})
}

// prepareRestore reads every list cfg enforces from the staged store, and
// refuses the restore when one is missing: a restored session never runs with a
// list the backup did not hold.
func (plug *irrPlugin) prepareRestore(ctx context.Context, id string, cfg *irrConfig, reader store.StateReader) error {
	states := newDatasets(cfg)
	bySet := make(map[string]readOutcome)
	for _, ref := range sortedRefs(states) {
		if err := ctx.Err(); err != nil {
			return err
		}
		state := states[ref]
		if state.keyErr != "" {
			return fmt.Errorf("BGP IRR list of %s: %s", ref, state.keyErr)
		}
		set, unconfirmed := ref.asSet, false
		if set == "" {
			binding, err := store.ReadBinding(ctx, reader, ref.asn)
			if err != nil {
				return fmt.Errorf("BGP IRR list of %s: %w", ref, err)
			}
			set, unconfirmed = binding.ASSet, binding.Unconfirmed
		}
		outcome, loaded := bySet[set]
		if !loaded {
			outcome = readSet(ctx, reader, set, nil)
			if outcome.err != nil {
				return fmt.Errorf("BGP IRR list of %s, AS-SET %s: %w", ref, set, outcome.err)
			}
			if outcome.notStored {
				return fmt.Errorf("BGP IRR list of %s, AS-SET %s: %w", ref, set, store.ErrNotStored)
			}
			bySet[set] = outcome
		}
		state.enforce(set, unconfirmed, outcome.stored)
	}
	return plug.restore.Prepare(ctx, id, irrRestoreState{config: cfg, datasets: states, snapshot: snapshotOf(cfg, states)})
}

func (plug *irrPlugin) applyRestore(ctx context.Context, id string) error {
	return plug.restore.Apply(ctx, id)
}

func (plug *irrPlugin) commitRestore(ctx context.Context, id string) error {
	return plug.restore.Commit(ctx, id, plug.swapRestoreState)
}

func (plug *irrPlugin) completeRestore(ctx context.Context, id string, accepted bool) error {
	settled, err := plug.restore.Complete(ctx, id, accepted, plug.swapRestoreState, nil)
	if settled {
		if accepted {
			plug.mu.RLock()
			cfg := plug.config
			plug.mu.RUnlock()
			plug.retainHeld(cfg)
			plug.readmitAfterPublish()
		}
		plug.reader.readAll()
	}
	return err
}

func (plug *irrPlugin) swapRestoreState(next irrRestoreState) irrRestoreState {
	plug.mu.Lock()
	defer plug.mu.Unlock()
	prior := irrRestoreState{config: plug.config, datasets: plug.datasets, snapshot: plug.snapshot.Load()}
	plug.config, plug.datasets = next.config, next.datasets
	plug.snapshot.Store(next.snapshot)
	return prior
}
