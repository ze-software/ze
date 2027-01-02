// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- Filter restore coordination for sourced policy address-group tables
// Related: sourced_reader.go -- runtime sourced-group reader fenced during live restore
// Related: restore.go -- firewall table restore writer reservation
// Related: device_worker.go -- deviceWorker, which the end of a commit wakes

package firewall

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

type sourcedRestore struct {
	id        string
	candidate *firewallConfig
	prior     sourcedSnapshot
	priorCfg  *firewallConfig
	applying  bool
	committed bool
}

func (s *sourcedRestore) matches(id string) bool {
	if s == nil {
		return false
	}
	return s.id == id
}

// selectSourcedGroupRestoreInputs captures the active pointer and dataset keys
// for every sourced policy address-group referenced by the candidate firewall
// configuration so a configuration restore can stage and lower the exact rules.
func selectSourcedGroupRestoreInputs(ctx context.Context, sections []rpc.ConfigSection, source *storage.RestoreInputCapture) error {
	cfg, err := parseConfigSections(sections, nil)
	if err != nil {
		return err
	}
	if len(cfg.AllSourcedGroups) == 0 {
		return nil
	}

	datasets := make(map[string]policygroup.StoredDataset, len(cfg.AllSourcedGroups))
	for _, group := range cfg.AllSourcedGroups {
		if err := ctx.Err(); err != nil {
			return err
		}
		expectedID, ok := cfg.SourcedIdentities[group]
		if !ok {
			return missingSourcedDatasetError(group)
		}
		ptrKey := policygroup.PointerKey(group)
		ptrRaw, err := source.ReadKey(ptrKey)
		if err != nil {
			return sourcedGroupNotStoredError(group)
		}
		ptr, err := policygroup.DecodePointer(ptrRaw)
		if err != nil {
			return sourcedGroupUnreadableError(group, err)
		}
		if ptr.Removed {
			return sourcedGroupNotStoredError(group)
		}
		if ptr.Group != group {
			return sourcedGroupUnreadableError(group, policygroup.ErrPointerMalformed)
		}
		if !policygroup.PointerMatchesSource(group, &ptr, expectedID, policygroup.MatchModeStrict) {
			return sourcedGroupSourceChangedError(group)
		}
		if err := source.Keep(ptrKey, ptrRaw); err != nil {
			return err
		}
		dsKey := ptr.DatasetKey()
		if dsKey == "" {
			return sourcedGroupNotStoredError(group)
		}
		dsRaw, err := source.ReadKey(dsKey)
		if err != nil {
			return sourcedGroupNotStoredError(group)
		}
		ds, err := policygroup.DecodeDataset(dsKey, dsRaw)
		if err != nil {
			return sourcedGroupUnreadableError(group, err)
		}
		if ds.SourceKind() != ptr.Source.Kind {
			return sourcedGroupUnreadableError(group, policygroup.ErrDatasetIdentity)
		}
		if ds.SourceKey() != ptr.Source.CanonicalKey() {
			return sourcedGroupUnreadableError(group, policygroup.ErrDatasetIdentity)
		}
		if err := source.Keep(dsKey, dsRaw); err != nil {
			return err
		}
		datasets[group] = policygroup.StoredDataset{Pointer: ptr, Dataset: ds}
	}

	parsed, err := ParseFirewallConfigWithDatasets(cfg.RawData, cfg.policyLookup(), sourcedDatasetMap(datasets))
	if err != nil {
		return err
	}
	candidate := *cfg
	candidate.Tables = attachTopologyToTables(parsed.Tables, cfg.Topology)
	if err := validateConfiguredFirewallTables(&candidate); err != nil {
		return err
	}
	if candidate.Backend != "" {
		if err := RunVerifier(candidate.Backend, candidate.desiredTables()); err != nil {
			return err
		}
	}
	return nil
}

// buildRestoredFirewallTables lowers the candidate firewall tables using only
// the captured restore keys for any sourced policy address-group references.
func buildRestoredFirewallTables(ctx context.Context, tree *config.Tree, read func(string) ([]byte, bool, error)) ([]Table, error) {
	if tree == nil {
		return nil, nil
	}
	sections, err := config.BuildPluginConfigSections(tree.ToPluginMap(), RestoreConfigRoots())
	if err != nil {
		return nil, err
	}
	cfg, err := parseConfigSections(sections, nil)
	if err != nil {
		return nil, err
	}
	if !cfg.Configured {
		return nil, nil
	}
	if len(cfg.AllSourcedGroups) == 0 {
		return cfg.Tables, nil
	}
	datasets, err := readSourcedRestoreDatasets(ctx, cfg, func(_ context.Context, key string) ([]byte, bool, error) {
		return read(key)
	})
	if err != nil {
		return nil, err
	}
	parsed, err := ParseFirewallConfigWithDatasets(cfg.RawData, cfg.policyLookup(), sourcedDatasetMap(datasets))
	if err != nil {
		return nil, err
	}
	candidate := *cfg
	candidate.Tables = attachTopologyToTables(parsed.Tables, cfg.Topology)
	if err := validateConfiguredFirewallTables(&candidate); err != nil {
		return nil, err
	}
	return candidate.Tables, nil
}

func readSourcedRestoreDatasets(ctx context.Context, cfg *firewallConfig, read transaction.FilterRestoreReader) (map[string]policygroup.StoredDataset, error) {
	datasets := make(map[string]policygroup.StoredDataset, len(cfg.AllSourcedGroups))
	for _, group := range cfg.AllSourcedGroups {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		expectedID, ok := cfg.SourcedIdentities[group]
		if !ok {
			return nil, missingSourcedDatasetError(group)
		}
		ptrRaw, found, err := read(ctx, policygroup.PointerKey(group))
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, sourcedGroupNotStoredError(group)
		}
		ptr, err := policygroup.DecodePointer(ptrRaw)
		if err != nil {
			return nil, sourcedGroupUnreadableError(group, err)
		}
		if ptr.Removed {
			return nil, sourcedGroupNotStoredError(group)
		}
		if ptr.Group != group {
			return nil, sourcedGroupUnreadableError(group, policygroup.ErrPointerMalformed)
		}
		if !policygroup.PointerMatchesSource(group, &ptr, expectedID, policygroup.MatchModeStrict) {
			return nil, sourcedGroupSourceChangedError(group)
		}
		dsKey := ptr.DatasetKey()
		if dsKey == "" {
			return nil, sourcedGroupNotStoredError(group)
		}
		dsRaw, found, err := read(ctx, dsKey)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, sourcedGroupNotStoredError(group)
		}
		ds, err := policygroup.DecodeDataset(dsKey, dsRaw)
		if err != nil {
			return nil, sourcedGroupUnreadableError(group, err)
		}
		if ds.SourceKind() != ptr.Source.Kind {
			return nil, sourcedGroupUnreadableError(group, policygroup.ErrDatasetIdentity)
		}
		if ds.SourceKey() != ptr.Source.CanonicalKey() {
			return nil, sourcedGroupUnreadableError(group, policygroup.ErrDatasetIdentity)
		}
		datasets[group] = policygroup.StoredDataset{Pointer: ptr, Dataset: ds}
	}
	return datasets, nil
}

// registerRestore installs the callbacks of a filter restore, and calls commitEnded at the end
// of every commit that the firewall took part in, accepted or refused. A plugin has one handler
// for that end, so both are here.
func (r *sourcedReader) registerRestore(p *sdk.Plugin, activeCfg *atomic.Pointer[firewallConfig], commitEnded func()) {
	transaction.RegisterFilterRestoreOwner(p, transaction.FilterRestoreOwner{
		Prepare: func(ctx context.Context, id string, sections []rpc.ConfigSection, read transaction.FilterRestoreReader) error {
			cfg, err := parseConfigSections(sections, nil)
			if err != nil {
				return err
			}
			if len(cfg.AllSourcedGroups) > 0 {
				datasets, err := readSourcedRestoreDatasets(ctx, cfg, read)
				if err != nil {
					return err
				}
				parsed, err := ParseFirewallConfigWithDatasets(cfg.RawData, cfg.policyLookup(), sourcedDatasetMap(datasets))
				if err != nil {
					return err
				}
				cfg.attachLoweredSourced(parsed, datasets)
			}
			return r.prepareRestore(id, cfg)
		},
		Apply: func(_ context.Context, id string) error {
			return r.applyRestore(id)
		},
		Commit: func(ctx context.Context, id string) error {
			return r.commitRestore(ctx, id, activeCfg)
		},
		Rollback: func(ctx context.Context, id string) error {
			return r.rollbackRestore(ctx, id, activeCfg)
		},
		Complete: func(ctx context.Context, input rpc.ConfigCompleteInput) error {
			// The firewall can have applied before the interfaces had the selectors of this
			// commit, or those of before when it was refused, so a rule can have the device of
			// another card until now. An OnConfigComplete handler matches the transaction, so
			// that an old end does not release what a newer one holds. This call does not: it
			// releases nothing, and a look at the wrong time finds what the interfaces say
			// then. It comes first, because completeRestore can wait and can fail.
			commitEnded()
			return r.completeRestore(ctx, input.TransactionID, input.Accepted, activeCfg)
		},
	})
}

func (r *sourcedReader) prepareRestore(id string, cfg *firewallConfig) error {
	r.passMu.Lock()
	defer r.passMu.Unlock()
	if r.restore != nil && r.restore.applying {
		return errors.New("firewall: a previous restore still holds sourced-group publication")
	}
	r.restore = &sourcedRestore{id: id, candidate: cfg}
	return nil
}

func (r *sourcedReader) applyRestore(id string) error {
	r.passMu.Lock()
	defer r.passMu.Unlock()
	if !r.restore.matches(id) {
		return errors.New("firewall: no staged sourced-group snapshot for this restore")
	}
	r.restore.applying = true
	r.stateMu.Lock()
	r.restoreFenced = true
	r.stateMu.Unlock()
	return nil
}

func (r *sourcedReader) commitRestore(ctx context.Context, id string, activeCfg *atomic.Pointer[firewallConfig]) error {
	r.passMu.Lock()
	defer r.passMu.Unlock()
	restore := r.restore
	if !restore.matches(id) {
		return errors.New("firewall: this restore has no prepared sourced-group snapshot")
	}
	if !restore.applying {
		return errors.New("firewall: this restore has no publication fence")
	}
	if restore.committed {
		return nil
	}

	restore.prior = r.captureSnapshot()
	restore.priorCfg = activeCfg.Load()

	cfg := restore.candidate
	nextDatasets := maps.Clone(cfg.VerifiedDatasets)
	if nextDatasets == nil {
		nextDatasets = make(map[string]policygroup.StoredDataset)
	}
	nextSourcedTables := maps.Clone(cfg.SourcedByTable)
	if nextSourcedTables == nil {
		nextSourcedTables = make(map[string]Table)
	}
	nextDestTerms := make(map[string][]AppliedDestTerm, len(cfg.DestTermsByTable))
	for k, v := range cfg.DestTermsByTable {
		nextDestTerms[k] = slices.Clone(v)
	}
	nextGen := restore.prior.appliedGen
	for k := range nextDatasets {
		if gen := nextDatasets[k].Pointer.Generation; gen > nextGen {
			nextGen = gen
		}
	}

	r.stateMu.Lock()
	r.cfg = cfg
	r.enforcedDatasets = nextDatasets
	r.enforcedSourcedTables = nextSourcedTables
	r.heldTables = make(map[string][]string)
	r.unreadableGroups = make(map[string]string)
	r.applyErrors = make(map[string]string)
	r.destTermsByTable = nextDestTerms
	r.appliedGen = nextGen
	r.stateMu.Unlock()

	activeCfg.Store(cfg)
	setFlushOnShutdown(cfg.FlushOnShutdown)
	restore.committed = true
	r.syncReportIssues(ctx)
	return nil
}

func (r *sourcedReader) rollbackRestore(ctx context.Context, id string, activeCfg *atomic.Pointer[firewallConfig]) error {
	r.passMu.Lock()
	defer r.passMu.Unlock()
	if restore := r.restore; restore.matches(id) {
		r.restorePriorLocked(ctx, restore, activeCfg)
	}
	return nil
}

func (r *sourcedReader) completeRestore(ctx context.Context, id string, accepted bool, activeCfg *atomic.Pointer[firewallConfig]) error {
	r.passMu.Lock()
	defer r.passMu.Unlock()
	restore := r.restore
	if !restore.matches(id) {
		return nil
	}
	if accepted {
		if !restore.committed {
			var tb textbuf.Buffer
			return opererr.New(
				tb.Str("firewall: restore ").Str(id).Str(" has no committed snapshot").String(),
				"A restore cannot complete as accepted before its snapshot has been committed.",
				"show firewall ruleset",
			)
		}
	} else {
		r.restorePriorLocked(ctx, restore, activeCfg)
	}
	r.restore = nil
	r.stateMu.Lock()
	r.restoreFenced = false
	r.stateMu.Unlock()
	r.requestReadAll()
	return nil
}

func (r *sourcedReader) restorePriorLocked(ctx context.Context, restore *sourcedRestore, activeCfg *atomic.Pointer[firewallConfig]) {
	if !restore.committed {
		return
	}
	r.stateMu.Lock()
	r.cfg = restore.prior.cfg
	r.enforcedDatasets = restore.prior.enforcedDatasets
	r.enforcedSourcedTables = restore.prior.enforcedSourcedTables
	r.heldTables = restore.prior.heldTables
	r.unreadableGroups = restore.prior.unreadableGroups
	r.applyErrors = restore.prior.applyErrors
	r.destTermsByTable = restore.prior.destTermsByTable
	r.appliedGen = restore.prior.appliedGen
	r.stateMu.Unlock()

	if restore.priorCfg != nil {
		activeCfg.Store(restore.priorCfg)
		setFlushOnShutdown(restore.priorCfg.FlushOnShutdown)
	}
	restore.committed = false
	r.syncReportIssues(ctx)
}
