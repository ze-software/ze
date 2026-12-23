// Design: docs/architecture/firewall/firewall-irr.md -- live restore stages complete IRR contributions.
// Related: stored.go -- ordinary background publication is gated during the cutover.

package irr

import (
	"context"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type irrRestoreState struct {
	config *irrConfig
	refs   map[string]*refState
}

func buildRestoreTables(ctx context.Context, tree *config.Tree, read func(string) ([]byte, bool, error)) ([]firewall.Table, error) {
	if tree == nil {
		return nil, nil
	}
	sections, err := config.BuildPluginConfigSections(tree.ToPluginMap(), []string{configRoot})
	if err != nil {
		return nil, err
	}
	cfg := parseIRRConfig(sections)
	state := transaction.FilterRestoreReader(func(_ context.Context, key string) ([]byte, bool, error) { return read(key) })
	refs, err := readVerifiedIRRRefs(ctx, state, cfg.allRefs())
	if err != nil {
		return nil, err
	}
	lists := make(enforcedLists, len(refs))
	for name, reference := range refs {
		lists[name] = reference.copy.entry
	}
	tables := buildIRRTables(lists, cfg.termRefs())
	return append(tables, buildIfaceTables(lists, cfg.ifaceBindings)...), nil
}

func (plug *irrPlugin) registerRestore(p *sdk.Plugin) {
	transaction.RegisterFilterRestoreOwner(p, transaction.FilterRestoreOwner{
		Prepare: func(ctx context.Context, id string, sections []rpc.ConfigSection, read transaction.FilterRestoreReader) error {
			return plug.prepareRestore(ctx, id, parseIRRConfig(sections), read)
		},
		Apply:    plug.applyRestore,
		Commit:   plug.commitRestore,
		Rollback: plug.rollbackRestore,
		Complete: func(ctx context.Context, input rpc.ConfigCompleteInput) error {
			return plug.completeRestore(ctx, input.TransactionID, input.Accepted)
		},
	})
}

func (plug *irrPlugin) prepareRestore(ctx context.Context, id string, cfg *irrConfig, state store.StateReader) error {
	refs, err := readVerifiedIRRRefs(ctx, state, cfg.allRefs())
	if err != nil {
		return err
	}
	return plug.restore.Prepare(ctx, id, irrRestoreState{config: cfg, refs: refs})
}

func (plug *irrPlugin) applyRestore(ctx context.Context, id string) error {
	return plug.restore.Apply(ctx, id)
}

func (plug *irrPlugin) commitRestore(ctx context.Context, id string) error {
	return plug.restore.Commit(ctx, id, plug.swapRestoreState)
}

func (plug *irrPlugin) rollbackRestore(ctx context.Context, id string) error {
	return plug.restore.Rollback(ctx, id, plug.swapRestoreState)
}

func (plug *irrPlugin) completeRestore(ctx context.Context, id string, accepted bool) error {
	settled, err := plug.restore.Complete(ctx, id, accepted, plug.swapRestoreState, func() {
		if accepted {
			plug.reader.programmed = true
			plug.applyErr.Store(nil)
		}
	})
	if settled {
		// The restore registered tables that no pass of this plugin did.
		plug.reader.passMu.Lock()
		plug.withdrawn = false
		plug.reader.passMu.Unlock()
		plug.reader.readAll()
	}
	return err
}

func (plug *irrPlugin) swapRestoreState(next irrRestoreState) irrRestoreState {
	plug.mu.Lock()
	defer plug.mu.Unlock()
	prior := irrRestoreState{config: plug.config, refs: plug.refs}
	plug.config, plug.refs = next.config, next.refs
	return prior
}
