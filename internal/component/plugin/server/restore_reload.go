// Design: docs/architecture/config/transaction-protocol.md -- the journaled filter restore cutover.

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type serverFilterRestoreKey struct{}

type restoreImportHolder interface {
	HoldRestoreImports(context.Context, map[string]any, []string) (RestoreImportHold, error)
}

// FilterRestorePlan supplies the staged configuration's immutable input
// reader and coordinates the cutover after the owner Apply receipts.
type FilterRestorePlan struct {
	OwnerRoots      map[string]string
	BGPFilterOwners []string
	StatePublishers []string
	Lookup          func(owner, digest string) (original string, data []byte, found bool, err error)
	KeysPage        func(owner string, page int) ([]byte, bool, error)
	Prepare         func(context.Context) error
	Cutover         func(context.Context, *RestoreBGPAdmission) (context.Context, error)
}

type serverFilterRestore struct {
	plan              FilterRestorePlan
	ctx               context.Context
	candidate         map[string]any
	admission         RestoreBGPAdmission
	cutover           bool
	transactionActive atomic.Bool
	releaseState      func()
}

// RestoreBGPAdmission collects both incumbent and newly attached reactors'
// receipts. It is released only when the transaction's policy is settled.
type RestoreBGPAdmission struct {
	mu         sync.Mutex
	holders    map[restoreImportHolder]RestoreImportHold
	finished   bool
	failClosed bool
	onRelease  func()
	attachEnd  time.Time
}

func restoreReloadFrom(ctx context.Context) *serverFilterRestore {
	restore, _ := ctx.Value(serverFilterRestoreKey{}).(*serverFilterRestore)
	return restore
}

// ReloadConfigWithFilterRestore runs a validated candidate through the normal
// reload, enrolling each affected owner even for equal configuration maps.
func (s *Server) ReloadConfigWithFilterRestore(ctx context.Context, newTree map[string]any, selection []plugin.PluginConfig, plan FilterRestorePlan) error {
	if len(plan.OwnerRoots) == 0 {
		return errors.New("filter input restore needs owners")
	}
	if plan.Lookup == nil {
		return errors.New("filter input restore needs an input view")
	}
	if plan.Cutover == nil {
		return errors.New("filter input restore needs a cutover")
	}
	plan.OwnerRoots = maps.Clone(plan.OwnerRoots)
	restore := &serverFilterRestore{plan: plan, ctx: ctx, candidate: newTree}
	ctx = context.WithValue(ctx, serverFilterRestoreKey{}, restore)
	return s.reloadConfig(ctx, newTree, selection, true, nil)
}

func (r *serverFilterRestore) operations(schema *yang.Resolved) ([]transaction.ConfigOperation, error) {
	operations := make([]transaction.ConfigOperation, 0, len(r.plan.OwnerRoots))
	for _, owner := range slices.Sorted(maps.Keys(r.plan.OwnerRoots)) {
		root := r.plan.OwnerRoots[owner]
		roots := []string{root}
		for _, extra := range registry.ConfigSectionRootsOf(owner) {
			if !slices.Contains(roots, extra) {
				roots = append(roots, extra)
			}
		}
		sections, err := config.BuildEndpointSections(schema.Projection(owner), nil, r.candidate, roots)
		if err != nil {
			return nil, err
		}
		hasPrimary := false
		for _, sec := range sections {
			if sec.Root == root {
				hasPrimary = true
				break
			}
		}
		if !hasPrimary {
			// A staged input owner always gets a replacement, even when
			// neither snapshot contains its section.
			clear := rpc.ConfigSection{Root: root, Data: "{}"}
			if plan := schema.Projection(owner); plan != nil {
				clear.Resolved, err = plan.Project(root, nil)
				if err != nil {
					return nil, err
				}
			}
			sections = append([]rpc.ConfigSection{clear}, sections...)
		}
		data, err := json.Marshal(sections)
		if err != nil {
			return nil, err
		}
		operations = append(operations, transaction.ConfigOperation{
			ID: "restore-filter-inputs/" + owner, Owner: owner, Root: root,
			Type: transaction.OperationRestoreFilterInputs, Verb: rpc.VerbModify,
			Target: rpc.ResourceRef{Kind: "filter-restore", Name: owner},
			Params: transaction.ConfigOperationParams{Config: data},
		})
	}
	return operations, nil
}

// JoinRestoreImports enlists a native BGP reactor before its first startup
// admits UPDATEs. An incumbent joins later, after owner preparation.
func (s *Server) JoinRestoreImports(reactor any) error {
	r := s.filterRestore.Load()
	if r == nil {
		return nil
	}
	if len(r.plan.BGPFilterOwners) == 0 {
		return nil
	}
	return r.joinImports(r.ctx, reactor)
}

func (r *serverFilterRestore) joinImports(ctx context.Context, reactor any) error {
	holder, ok := reactor.(restoreImportHolder)
	if !ok {
		return errors.New("BGP reactor cannot hold affected restore imports")
	}
	a := &r.admission
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.finished {
		if a.failClosed {
			return errors.New("BGP import admission is unavailable until filter restore recovery")
		}
		return nil
	}
	if _, joined := a.holders[holder]; joined {
		return nil
	}
	if !a.attachEnd.IsZero() {
		bounded, cancel := context.WithDeadline(ctx, a.attachEnd)
		defer cancel()
		ctx = bounded
	}
	hold, err := holder.HoldRestoreImports(ctx, r.candidate, r.plan.BGPFilterOwners)
	if err != nil {
		return fmt.Errorf("hold affected BGP restore imports: %w", err)
	}
	if a.holders == nil {
		a.holders = make(map[restoreImportHolder]RestoreImportHold)
	}
	a.holders[holder] = hold
	return nil
}

// Deadlines returns the earliest apply and completion deadlines observed by
// any affected incarnation. A zero instant means there is no affected peer.
func (a *RestoreBGPAdmission) Deadlines() (apply, completion time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, hold := range a.holders {
		if end := hold.Deadline(); !end.IsZero() && (apply.IsZero() || end.Before(apply)) {
			apply = end
		}
		if end := hold.CompletionDeadline(); !end.IsZero() && (completion.IsZero() || end.Before(completion)) {
			completion = end
		}
	}
	return apply, completion
}

// Finish releases known admission, or stops affected admissions under an
// uncertain decision. Recovery may later release a previously failed hold.
func (a *RestoreBGPAdmission) Finish(failClosed bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.finished {
		if !a.failClosed {
			return
		}
		if failClosed {
			return
		}
	}
	for _, hold := range a.holders {
		if failClosed {
			hold.FailClosed()
		} else {
			hold.Release()
		}
	}
	a.finished, a.failClosed = true, failClosed
	if !failClosed && a.onRelease != nil {
		a.onRelease()
	}
}

func (s *Server) restoreCutover(r *serverFilterRestore, ctx context.Context) (context.Context, error) {
	if len(r.plan.StatePublishers) != 0 {
		release, err := s.stateWrites.freeze(ctx, r.plan.StatePublishers)
		if err != nil {
			return nil, err
		}
		r.releaseState = release
	}
	if r.plan.Prepare != nil {
		if err := r.plan.Prepare(ctx); err != nil {
			return nil, err
		}
	}
	if len(r.plan.BGPFilterOwners) != 0 {
		if err := r.joinImports(ctx, s.Reactor()); err != nil {
			return nil, err
		}
	}
	r.cutover = true
	_, completion := r.admission.Deadlines()
	r.admission.mu.Lock()
	r.admission.attachEnd = completion
	r.admission.mu.Unlock()
	return r.plan.Cutover(ctx, &r.admission)
}
