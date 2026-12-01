// Design: docs/architecture/firewall/firewall-domain-group.md -- live restore of saved answers.
// Related: restore_inputs.go -- the same selected references for offline and live restore.

package domain

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

var errRestoreHoldingRefresh = errors.New("firewall-domain: the configuration restore superseded this refresh or still holds publication")

// domainRestore retains the previous cache and configuration through the outer decision.
type domainRestore struct {
	id         string
	candidate  *domainConfig
	answers    map[nameKey]resolvedName
	prepared   map[nameKey]resolvedName
	configured map[nameKey]struct{}
	prior      *domainConfig
	entries    map[nameKey]resolvedName
	applying   bool
	committed  bool
}

func (r *domainRestore) matches(id string) bool {
	return r != nil && r.id == id
}

func (plug *domainPlugin) registerRestore(p *sdk.Plugin) {
	transaction.RegisterFilterRestoreOwner(p, transaction.FilterRestoreOwner{
		Prepare: func(ctx context.Context, id string, sections []rpc.ConfigSection, read transaction.FilterRestoreReader) error {
			cfg := parseDomainConfig(sections)
			answers, err := readRestoreAnswers(ctx, cfg, read)
			if err != nil {
				return err
			}
			return plug.prepareRestore(ctx, id, cfg, answers)
		},
		Apply:    plug.applyRestore,
		Commit:   plug.commitRestore,
		Rollback: plug.rollbackRestore,
		Complete: func(ctx context.Context, input rpc.ConfigCompleteInput) error {
			return plug.completeRestore(ctx, input.TransactionID, input.Accepted)
		},
	})
}

func buildRestoreTables(ctx context.Context, tree *config.Tree, read func(string) ([]byte, bool, error)) ([]firewall.Table, error) {
	if tree == nil {
		return nil, nil
	}
	sections, err := config.BuildPluginConfigSections(tree.ToPluginMap(), []string{configRoot})
	if err != nil {
		return nil, err
	}
	cfg := parseDomainConfig(sections)
	answers, err := readRestoreAnswers(ctx, cfg, func(_ context.Context, key string) ([]byte, bool, error) { return read(key) })
	if err != nil {
		return nil, err
	}
	cache := newStore(nil)
	cache.entries = answers
	return cache.tables(cfg), nil
}

func readRestoreAnswers(ctx context.Context, cfg *domainConfig, read transaction.FilterRestoreReader) (map[nameKey]resolvedName, error) {
	answers := make(map[nameKey]resolvedName)
	err := visitRestoreAnswers(ctx, cfg, func(unit nameKey) error {
		raw, found, err := read(ctx, storedAnswerKey(unit))
		if err != nil {
			return err
		}
		if !found {
			return errors.New("saved DNS answer is missing from the staged configuration")
		}
		answer, err := decodeSavedAnswer(raw, unit.family)
		if err != nil {
			return err
		}
		answers[unit] = answer
		return nil
	})
	return answers, err
}

func (plug *domainPlugin) prepareRestore(ctx context.Context, id string, cfg *domainConfig, answers map[nameKey]resolvedName) error {
	if err := plug.publication.LockContext(ctx); err != nil {
		return err
	}
	defer plug.publication.Unlock()
	if plug.restore != nil {
		if plug.restore.applying {
			return errors.New("firewall-domain: a previous restore still holds publication")
		}
	}
	plug.restore = &domainRestore{id: id, candidate: cfg, answers: answers}
	return nil
}

func (plug *domainPlugin) applyRestore(ctx context.Context, id string) error {
	if err := plug.publication.LockContext(ctx); err != nil {
		return err
	}
	defer plug.publication.Unlock()
	if !plug.restore.matches(id) {
		return errors.New("firewall-domain: no staged DNS answers for this restore")
	}
	if !plug.restore.applying {
		plug.refreshEpoch++
		plug.restore.applying = true
		plug.prepareCurrentCache(plug.restore)
		plug.nudge()
	}
	return nil
}

func (plug *domainPlugin) commitRestore(ctx context.Context, id string) error {
	if err := plug.publication.LockContext(ctx); err != nil {
		return err
	}
	defer plug.publication.Unlock()
	restore := plug.restore
	if !restore.matches(id) {
		return errors.New("firewall-domain: this restore has no prepared DNS snapshot")
	}
	if !restore.applying {
		return errors.New("firewall-domain: this restore has no publisher hold")
	}
	if restore.committed {
		return nil
	}
	plug.mu.Lock()
	plug.cache.mu.Lock()
	restore.prior = plug.config
	plug.config, plug.cache.entries = restore.candidate, restore.prepared
	plug.cache.mu.Unlock()
	plug.mu.Unlock()
	restore.committed = true
	return nil
}

// prepareCurrentCache merges untouched answers while refresh is fenced and
// before the coordinator drains peer admission for the kernel replacement.
func (plug *domainPlugin) prepareCurrentCache(restore *domainRestore) {
	plug.cache.mu.RLock()
	defer plug.cache.mu.RUnlock()
	restore.entries = plug.cache.entries
	entries := make(map[nameKey]resolvedName, len(restore.answers))
	configured := make(map[nameKey]struct{}, len(restore.answers))
	for _, group := range restore.candidate.groups {
		for _, name := range group.Names {
			for _, family := range families {
				unit := nameKey{group: group.Name, name: name, family: family}
				configured[unit] = struct{}{}
				if answer, found := restore.answers[unit]; found {
					entries[unit] = answer
				} else if previous, found := restore.entries[unit]; found {
					entries[unit] = previous
				}
			}
		}
	}
	restore.prepared = entries
	restore.configured = configured
}

func (plug *domainPlugin) rollbackRestore(ctx context.Context, id string) error {
	if err := plug.publication.LockContext(ctx); err != nil {
		return err
	}
	defer plug.publication.Unlock()
	if restore := plug.restore; restore.matches(id) {
		plug.restorePrior(restore)
	}
	return nil
}

func (plug *domainPlugin) restorePrior(restore *domainRestore) {
	if !restore.committed {
		return
	}
	plug.mu.Lock()
	plug.cache.mu.Lock()
	plug.config, plug.cache.entries = restore.prior, restore.entries
	plug.cache.mu.Unlock()
	plug.mu.Unlock()
	restore.committed = false
}

func (plug *domainPlugin) completeRestore(ctx context.Context, id string, accepted bool) error {
	if err := plug.publication.LockContext(ctx); err != nil {
		return err
	}
	defer plug.publication.Unlock()
	restore := plug.restore
	if !restore.matches(id) {
		return nil
	}
	if accepted {
		if !restore.committed {
			return fmt.Errorf("firewall-domain: restore %s has no committed snapshot", id)
		}
		plug.cache.mu.Lock()
		for unit := range restore.answers {
			plug.sched.remove(unit)
		}
		for unit := range plug.cache.unsaved {
			if restore.retiredFinding(unit) {
				delete(plug.cache.unsaved, unit)
			}
		}
		plug.cache.unreadable = slices.DeleteFunc(plug.cache.unreadable, func(unit nameKey) bool {
			return restore.retiredFinding(unit)
		})
		plug.cache.mu.Unlock()
		plug.rearmSchedule(restore.candidate)
		plug.updateMetricsGauges(restore.candidate)
		plug.privateStart = false
		plug.reportRestore = true
	} else {
		plug.restorePrior(restore)
	}
	plug.restore = nil
	plug.nudge()
	return nil
}

func (r *domainRestore) retiredFinding(unit nameKey) bool {
	_, restored := r.answers[unit]
	_, configured := r.configured[unit]
	return restored || !configured
}

// restoreHeld and refreshAllowed are checked while publication is acquired.
func (plug *domainPlugin) restoreHeld() bool {
	return plug.privateStart || (plug.restore != nil && plug.restore.applying)
}

func (plug *domainPlugin) refreshAllowed(epoch uint64) bool {
	return epoch == plug.refreshEpoch && !plug.restoreHeld()
}

func (plug *domainPlugin) applyRefreshTables(epoch uint64) error {
	plug.publication.Lock()
	defer plug.publication.Unlock()
	if !plug.refreshAllowed(epoch) {
		return errRestoreHoldingRefresh
	}
	return plug.applyTables()
}
