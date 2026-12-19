// Design: docs/architecture/bgp/filter-irr.md -- the retained lists and members for configuration restore.
// Related: stored.go -- an earlier native read cannot publish against the new generation.
// Related: window.go -- the restored configuration judges alone from its commit on.

package filter_irr

import (
	"context"
	"fmt"
	"maps"
	"net/netip"

	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// irrRestoreState is what a restore swaps. Prepared, it is the restored config and
// its lists. Retained for a rollback, it is the lists and the members replaced: the
// window still holds the configurations under the restored one.
type irrRestoreState struct {
	config   *irrConfig
	datasets map[datasetRef]*datasetState
	members  map[session]netip.Addr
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
			return plug.restore.Rollback(ctx, id, plug.leaveRestore(id))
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
			// An ordinary commit completes here. The restore's own id is decided by
			// now, so it changes nothing.
			plug.completeTransaction(input.TransactionID, input.Accepted)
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
	return plug.restore.Prepare(ctx, id, irrRestoreState{config: cfg, datasets: states})
}

func (plug *irrPlugin) applyRestore(ctx context.Context, id string) error {
	if err := plug.restore.Apply(ctx, id); err != nil {
		return err
	}
	if plug.reader != nil {
		plug.reader.closeFirstRead()
	}
	return nil
}

func (plug *irrPlugin) commitRestore(ctx context.Context, id string) error {
	if err := plug.restore.Commit(ctx, id, plug.enterRestore(id)); err != nil {
		return err
	}
	if plug.reader != nil {
		plug.reader.closeFirstRead()
	}
	return nil
}

func (plug *irrPlugin) completeRestore(ctx context.Context, id string, accepted bool) error {
	settled, err := plug.restore.Complete(ctx, id, accepted, plug.leaveRestore(id), nil)
	if settled {
		// Accepted, this drops the configurations the restore replaced. Refused,
		// leaveRestore dropped the restored one already.
		plug.completeTransaction(id, accepted)
		plug.mu.RLock()
		judging := plug.judgingLocked()
		plug.mu.RUnlock()
		plug.retainHeld(judging)
		plug.readmitAfterCommit()
		plug.reader.readAll()
	}
	return err
}

// enterRestore answers the swap that puts the prepared config and lists in force,
// alone, and retains what they replace. The configurations under it stay in the
// window, so another transaction can still complete. A member's list is not in the
// backup: the member waits for the reader, which the completion wakes.
func (plug *irrPlugin) enterRestore(id string) func(irrRestoreState) irrRestoreState {
	return func(next irrRestoreState) irrRestoreState {
		plug.mu.Lock()
		defer plug.mu.Unlock()
		prior := irrRestoreState{datasets: plug.datasets, members: maps.Clone(plug.members)}
		plug.window.enter(id, next.config, plug.config)
		plug.config, plug.datasets = plug.window.running(), next.datasets
		plug.followLocked()
		return prior
	}
}

// leaveRestore answers the swap that undoes enterRestore.
func (plug *irrPlugin) leaveRestore(id string) func(irrRestoreState) irrRestoreState {
	return func(prior irrRestoreState) irrRestoreState {
		plug.mu.Lock()
		defer plug.mu.Unlock()
		plug.window.complete(id, false)
		plug.config, plug.datasets, plug.members = plug.window.running(), prior.datasets, prior.members
		plug.followLocked()
		return irrRestoreState{}
	}
}
