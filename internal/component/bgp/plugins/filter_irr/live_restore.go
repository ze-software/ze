// Design: docs/architecture/bgp/filter-irr.md -- the retained evaluator snapshot for configuration restore.
// Related: stored.go -- an earlier native read cannot publish against the new generation.

package filter_irr

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type irrRestoreState struct {
	config   *irrConfig
	states   map[uint32]*asnState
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

func (plug *irrPlugin) prepareRestore(ctx context.Context, id string, cfg *irrConfig, reader store.StateReader) error {
	states := configuredASNStates(cfg)
	bySet := make(map[string]readOutcome)
	for _, asn := range slices.Sorted(maps.Keys(states)) {
		if err := ctx.Err(); err != nil {
			return err
		}
		state := states[asn]
		if state.keyErr != "" {
			return fmt.Errorf("BGP IRR AS%d: %s", asn, state.keyErr)
		}
		set := state.configured
		if set == "" {
			binding, err := store.ReadBinding(ctx, reader, asn)
			if err != nil {
				return fmt.Errorf("BGP IRR AS%d: %w", asn, err)
			}
			set = binding.ASSet
		}
		outcome, loaded := bySet[set]
		if !loaded {
			outcome = readSet(ctx, reader, set, readTarget{})
			if outcome.err != nil {
				return fmt.Errorf("BGP IRR AS%d, AS-SET %s: %w", asn, set, outcome.err)
			}
			if outcome.notStored {
				return fmt.Errorf("BGP IRR AS%d, AS-SET %s: %w", asn, set, store.ErrNotStored)
			}
			bySet[set] = outcome
		}
		recordStoredList(state, outcome)
	}
	return plug.restore.Prepare(ctx, id, irrRestoreState{config: cfg, states: states, snapshot: snapshotOf(states)})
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
			plug.retainReadmitOwners(cfg)
			plug.readmitAfterPublish()
		}
		plug.reader.readAll()
	}
	return err
}

func (plug *irrPlugin) swapRestoreState(next irrRestoreState) irrRestoreState {
	plug.mu.Lock()
	defer plug.mu.Unlock()
	prior := irrRestoreState{config: plug.config, states: plug.byASN, snapshot: plug.snapshot.Load()}
	plug.config, plug.byASN = next.config, next.states
	plug.snapshot.Store(next.snapshot)
	return prior
}

func (plug *irrPlugin) retainReadmitOwners(cfg *irrConfig) {
	if plug.readmit == nil {
		return
	}
	owners := make(map[heldOwner]struct{}, len(cfg.Peers))
	for i := range cfg.Peers {
		peer := &cfg.Peers[i]
		if peer.enrolled() && peer.RemoteIP.IsValid() {
			owners[heldOwner{peer: peer.RemoteIP, asn: peer.RemoteASN}] = struct{}{}
		}
	}
	plug.readmit.retain(owners)
}

func recordStoredList(state *asnState, outcome readOutcome) {
	dataset := outcome.stored.Dataset
	state.asSet = outcome.asSet
	state.list = outcome.list
	state.pointer = outcome.stored.Pointer
	state.checkedAt, state.refreshedAt = dataset.CheckedAt(), dataset.RefreshedAt()
	state.readErr = ""
	state.attempts++
	state.v4Count, state.v6Count = len(dataset.IPv4()), len(dataset.IPv6())
	if state.list != nil && len(state.list.entries) > 0 {
		if state.checkedAt.IsZero() {
			state.lastOK = time.Now().UTC()
		} else {
			state.lastOK = state.checkedAt
		}
	}
}
