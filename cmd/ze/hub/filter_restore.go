// Design: docs/architecture/storage-backends.md -- live restore selects a configuration and its filter inputs together.

package hub

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/kernelcap"
	zepki "github.com/ze-software/ze/internal/component/pki"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

const (
	liveRestoreApplyBudget   = 5 * time.Second
	liveRestoreRecoveryGrace = time.Second
)

type liveFilterRestoreKey struct{}

type filterRestoreStorage interface {
	CheckCandidate() error
	Stamp() string
	FirewallReceipt() string
	Lookup(owner, digest string) (string, []byte, bool, error)
	KeysPage(owner string, page int) ([]byte, bool, error)
	Read(owner, original string) ([]byte, bool, error)
	Rebase() error
	Publish() (storage.RestoreDurableState, error)
	Resolve() (storage.RestoreDurableState, error)
	Settle() error
}

type liveFilterRestore struct {
	stage           filterRestoreStorage
	config          *zeconfig.LoadConfigResult
	owners          map[string]string
	statePublishers []string
	bgpOwners       []string
	builders        []string
	tables          *firewall.TableRestore
	replacements    map[string][]firewall.Table
	admission       *pluginserver.RestoreBGPAdmission
	applyEnd        time.Time
	completeEnd     time.Time
	stopCommit      context.CancelFunc
	watch           *time.Timer
	outcome         firewall.TableRestoreOutcome
	durable         storage.RestoreDurableState
	publication     <-chan restorePublicationResult
	retained        atomic.Bool
	settled         bool
	recovery        context.Context
	reloads         *sync.Mutex
	workers         sync.WaitGroup
}

type restorePublicationResult struct {
	state storage.RestoreDurableState
	err   error
}

func liveFilterRestoreFrom(ctx context.Context) *liveFilterRestore {
	restore, _ := ctx.Value(liveFilterRestoreKey{}).(*liveFilterRestore)
	return restore
}

func newLiveFilterRestoreFunc(s *pluginserver.Server, store storage.Storage, path string, plugins []string, started []zePlugin.PluginConfig, mutations *configMutationOwner, signalReloads *sync.Mutex, bootCA zepki.LocalCASource) func(context.Context, storage.RestoreSelection) (string, error) {
	return func(ctx context.Context, selection storage.RestoreSelection) (string, error) {
		ctx, leave, admitted := mutations.gate.admit(ctx)
		if !admitted {
			return "", errDaemonStopping
		}
		var restore *liveFilterRestore
		defer func() {
			if restore == nil {
				leave()
			}
		}()
		startupCtx, cancelStartup := context.WithTimeout(ctx, 30*time.Second)
		startupErr := s.WaitForStartupComplete(startupCtx)
		cancelStartup()
		if startupErr != nil {
			return "", stoodDownAnswer(ctx, fmt.Errorf("wait for filter restore participants: %w", startupErr))
		}
		if !signalReloads.TryLock() {
			return "", pluginserver.ErrReloadInProgress
		}
		defer signalReloads.Unlock()
		runtime := mutations.runtime.Load()
		if runtime == nil {
			return "", errConfigRuntimeStarting
		}
		previous := s.Reactor().GetConfigTree()
		candidate, err := parseReloadConfigText(string(selection.Data()), path, plugins, started, previous, bootCA)
		if err != nil {
			return "", err
		}
		if err := kernelcap.Refuse(candidate.Tree); err != nil {
			return "", err
		}
		restore, err = stageLiveFilterRestore(ctx, s, store, path, selection, previous, candidate)
		if err != nil {
			return "", err
		}
		restore.reloads = signalReloads
		recovery, stop := transaction.RecoveryContext(ctx)
		restore.recovery = recovery
		defer restore.joinWorkers(stop, leave)
		err = stoodDownAnswer(ctx, runtime.reload(context.WithValue(ctx, liveFilterRestoreKey{}, restore)))
		if err != nil && !restore.retained.Load() {
			err = errors.Join(err, restore.abort(recovery, err))
		}
		if err != nil {
			return "", err
		}
		return restore.stage.Stamp(), nil
	}
}

func (r *liveFilterRestore) joinWorkers(stop, leave func()) {
	go r.finishWorkers(stop, leave)
}

func (r *liveFilterRestore) finishWorkers(stop, leave func()) {
	r.workers.Wait()
	stop()
	leave()
}

func stageLiveFilterRestore(ctx context.Context, s *pluginserver.Server, store storage.Storage, path string, selection storage.RestoreSelection, previous map[string]any, candidate *zeconfig.LoadConfigResult) (*liveFilterRestore, error) {
	registrations, err := selection.FilterOwners()
	if err != nil {
		return nil, err
	}
	current := candidate.Tree.ToRunningMap()
	running := runningRestoreOwners(s)
	var firewallChanged bool
	for _, root := range firewall.RestoreConfigRoots() {
		firewallChanged = firewallChanged || restoreRootChanged(previous, current, root)
	}
	var builders []string
	for _, owner := range firewall.RestoreTableBuilderOwners() {
		if slices.Contains(registrations, owner) || (firewallChanged && running[owner]) {
			builders = append(builders, owner)
			if !slices.Contains(registrations, owner) {
				registrations = append(registrations, owner)
			}
		}
	}
	registrations = addChangedRestoreIncumbents(registrations, running, previous, current)
	bindings, bgpOwners, err := bindLiveRestoreOwners(s, registrations, candidate.CandidateSelection)
	if err != nil {
		return nil, err
	}
	r := &liveFilterRestore{
		config: candidate, owners: bindings, bgpOwners: bgpOwners, builders: builders,
		statePublishers: selection.FilterPublishers(),
	}
	var backend string
	if firewallChanged || len(builders) != 0 {
		name, replacements, err := firewall.RestoreConfigTables(candidate.Tree)
		if err != nil {
			return nil, err
		}
		backend = name
		r.replacements = replacements
		owners := slices.Clone(builders)
		for owner := range replacements {
			owners = append(owners, owner)
		}
		r.tables, err = firewall.StageTableRestoreForBackend(ctx, owners, name)
		if err != nil {
			return nil, err
		}
	}
	if err := context.Cause(ctx); err != nil {
		return nil, errors.Join(err, r.discardStaging())
	}
	r.stage, err = storage.StageLiveFilterRestore(store, path, selection, backend)
	if err != nil {
		return nil, errors.Join(err, r.discardStaging())
	}
	return r, nil
}

func restoreRootChanged(previous, candidate map[string]any, root string) bool {
	return !reflect.DeepEqual(zeconfig.ExtractConfigSubtree(previous, root), zeconfig.ExtractConfigSubtree(candidate, root))
}

func runningRestoreOwners(s *pluginserver.Server) map[string]bool {
	owners := make(map[string]bool)
	if pm := s.ProcessManager(); pm != nil {
		for _, proc := range pm.AllProcesses() {
			owners[proc.RegistrationName()] = true
		}
	}
	return owners
}

func addChangedRestoreIncumbents(registrations []string, running map[string]bool, previous, candidate map[string]any) []string {
	for _, owner := range slices.Sorted(maps.Keys(running)) {
		participant, found := transaction.FilterRestoreParticipantFor(owner)
		if found && participant.EnrollOnRootChange && restoreRootChanged(previous, candidate, participant.Root) {
			if !slices.Contains(registrations, owner) {
				registrations = append(registrations, owner)
			}
		}
	}
	return registrations
}

func bindLiveRestoreOwners(s *pluginserver.Server, registrations []string, candidate []zePlugin.PluginConfig) (map[string]string, []string, error) {
	roots := make(map[string]string, len(registrations))
	var bgpOwners []string
	for _, registration := range registrations {
		participant, found := transaction.FilterRestoreParticipantFor(registration)
		if !found {
			return nil, nil, fmt.Errorf("saved filter owner %q has no unique configuration operation root", registration)
		}
		root := participant.Root
		var names []string
		for _, endpoint := range candidate {
			if endpoint.CompiledIdentity() == registration && !slices.Contains(names, endpoint.Name) {
				names = append(names, endpoint.Name)
			}
		}
		if pm := s.ProcessManager(); pm != nil {
			for _, proc := range pm.AllProcesses() {
				if proc.RegistrationName() == registration && !slices.Contains(names, proc.Name()) {
					names = append(names, proc.Name())
				}
			}
		}
		if len(names) > 1 {
			return nil, nil, fmt.Errorf("saved filter owner %q has ambiguous endpoints %v", registration, names)
		}
		owner := registration
		if len(names) == 1 {
			owner = names[0]
		}
		if _, exists := roots[owner]; exists {
			return nil, nil, fmt.Errorf("filter endpoint %q matches more than one saved owner", owner)
		}
		if pm := s.ProcessManager(); pm != nil {
			// The default instance, until the saved record has one (spec-vrf-4e-1, Phase 6).
			if proc := pm.Get(zePlugin.DefaultKey(owner)); proc != nil && proc.Registration() != nil {
				supported := slices.ContainsFunc(proc.Registration().ConfigOperations, func(declaration transaction.ConfigOperationDecl) bool {
					return declaration.Root == root && slices.Contains(declaration.Operations, transaction.OperationRestoreFilterInputs)
				})
				if proc.RegistrationName() != registration {
					return nil, nil, fmt.Errorf("filter endpoint %q belongs to %q instead of %q", owner, proc.RegistrationName(), registration)
				}
				if !supported {
					return nil, nil, fmt.Errorf("filter endpoint %q cannot prepare saved inputs", owner)
				}
			}
		}
		roots[owner] = root
		if participant.HoldBGPImports {
			bgpOwners = append(bgpOwners, owner)
		}
	}
	return roots, bgpOwners, nil
}

func (r *liveFilterRestore) prepare(ctx context.Context) error {
	if err := r.stage.Rebase(); err != nil {
		return err
	}
	if r.tables == nil {
		return nil
	}
	for _, owner := range r.builders {
		builder, _ := firewall.RestoreTableBuilderFor(owner)
		tables, err := builder(ctx, r.config.Tree, func(original string) ([]byte, bool, error) {
			return r.stage.Read(owner, original)
		})
		if err != nil {
			return fmt.Errorf("prepare %s tables: %w", owner, err)
		}
		r.replacements[owner] = tables
	}
	return r.tables.Prepare(ctx, r.replacements, r.stage.FirewallReceipt())
}

func (r *liveFilterRestore) cutover(ctx context.Context, admission *pluginserver.RestoreBGPAdmission) (context.Context, error) {
	r.admission = admission
	r.applyEnd, r.completeEnd = admission.Deadlines()
	if r.applyEnd.IsZero() {
		r.applyEnd = time.Now().Add(liveRestoreApplyBudget)
	}
	if r.completeEnd.IsZero() {
		r.completeEnd = r.applyEnd.Add(liveRestoreRecoveryGrace)
	}
	if !r.applyEnd.IsZero() {
		ctx, r.stopCommit = context.WithDeadline(ctx, r.applyEnd)
	}
	if err := context.Cause(ctx); err != nil {
		return nil, err
	}
	if !r.completeEnd.IsZero() {
		r.watch = time.AfterFunc(time.Until(r.completeEnd), func() { admission.Finish(true) })
	}
	if r.tables != nil {
		var err error
		r.outcome, err = r.tables.Select(ctx, true)
		if r.outcome != firewall.TableRestoreCandidate {
			return nil, errors.Join(errors.New("candidate firewall rules were not confirmed"), err)
		}
	}
	return ctx, nil
}

func (r *liveFilterRestore) publish(ctx context.Context) error {
	if !r.applyEnd.IsZero() {
		bounded, cancel := context.WithDeadline(ctx, r.applyEnd)
		defer cancel()
		ctx = bounded
	}
	if err := context.Cause(ctx); err != nil {
		r.durable = storage.RestoreDurablePrevious
		return err
	}
	result := make(chan restorePublicationResult, 1)
	r.publication = result
	r.workers.Go(func() {
		state, err := r.stage.Publish()
		result <- restorePublicationResult{state: state, err: err}
	})
	select {
	case completed := <-result:
		r.publication = nil
		r.durable = completed.state
		return completed.err
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

func (r *liveFilterRestore) releaseFirewall() error {
	if r.tables == nil {
		return nil
	}
	return r.tables.Settle()
}

func (r *liveFilterRestore) discardStaging() error {
	if err := r.releaseFirewall(); err != nil {
		return err
	}
	r.reconcileDeferred()
	return nil
}

func (r *liveFilterRestore) settle() error {
	if err := r.settleCore(); err != nil {
		return err
	}
	r.reconcileDeferred()
	return nil
}

func (r *liveFilterRestore) settleBackground() error {
	if r.reloads != nil {
		r.reloads.Lock()
	}
	err := r.settleCore()
	if r.reloads != nil {
		r.reloads.Unlock()
	}
	if err != nil {
		return err
	}
	r.reconcileDeferred()
	return nil
}

func (r *liveFilterRestore) settleCore() error {
	// Release the firewall writer before retiring KeyConfigRestoreIntent so
	// a firewall settlement error can never leave the daemon retained
	// fail-closed with its on-disk recovery intent already deleted.
	if err := r.releaseFirewall(); err != nil {
		return r.retain(err)
	}
	if err := r.stage.Settle(); err != nil {
		return r.retain(err)
	}
	r.settled = true
	if r.watch != nil {
		r.watch.Stop()
	}
	if r.stopCommit != nil {
		r.stopCommit()
	}
	if r.admission != nil {
		r.admission.Finish(false)
	}
	return nil
}

func (r *liveFilterRestore) reconcileDeferred() {
	if r.tables != nil && r.tables.NeedsReconcile() {
		if err := firewall.ApplyAll(); err != nil {
			reportFilterRestoreDeferredFirewallFailure(err)
		}
	}
}

func (r *liveFilterRestore) retain(err error) error {
	r.retained.Store(true)
	if r.admission != nil {
		r.admission.Finish(true)
	}
	return errors.Join(storage.ErrRestoreRecoveryRequired, err)
}

func (r *liveFilterRestore) complete(ctx, lifetime context.Context, accept func() error) error {
	if !r.completeEnd.IsZero() {
		bounded, cancel := context.WithDeadline(ctx, r.completeEnd)
		defer cancel()
		ctx = bounded
	}
	result := make(chan error, 1)
	r.workers.Go(func() { result <- accept() })
	finish := func(err error) error {
		if err != nil {
			return r.retain(err)
		}
		return r.settle()
	}
	select {
	case err := <-result:
		return finish(err)
	case <-ctx.Done():
		failure := r.retain(context.Cause(ctx))
		r.workers.Go(func() {
			select {
			case err := <-result:
				var finishErr error
				if err != nil {
					finishErr = r.retain(err)
				} else {
					finishErr = r.settleBackground()
				}
				if finishErr != nil {
					reportFilterRestoreSettlementFailure("owner completion", "Ze could not confirm that the filter owners finished the restore.", finishErr)
				}
			case <-lifetime.Done():
			}
		})
		return failure
	}
}

func (r *liveFilterRestore) abort(lifetime context.Context, reloadErr error) error {
	return r.abortWith(lifetime, reloadErr, false)
}

func (r *liveFilterRestore) abortBackground(lifetime context.Context, reloadErr error) error {
	return r.abortWith(lifetime, reloadErr, true)
}

func (r *liveFilterRestore) abortWith(lifetime context.Context, reloadErr error, background bool) error {
	if r.settled {
		return nil
	}
	if _, incomplete := errors.AsType[*transaction.IncompleteRollbackError](reloadErr); incomplete {
		return r.retain(reloadErr)
	}
	if r.tables != nil && r.outcome != firewall.TableRestorePrevious {
		if lifetime == nil {
			lifetime = context.Background()
		}
		end := r.completeEnd
		if end.IsZero() {
			end = time.Now().Add(time.Second)
		}
		ctx, cancel := context.WithDeadline(lifetime, end)
		defer cancel()
		outcome, err := r.tables.Select(ctx, false)
		if outcome != firewall.TableRestorePrevious {
			failure := r.retain(errors.Join(errors.New("previous firewall rules were not confirmed"), err))
			r.workers.Go(func() { r.recoverPrevious(lifetime) })
			return failure
		}
	}
	if background {
		return r.settleBackground()
	}
	return r.settle()
}

func (r *liveFilterRestore) recoverPrevious(lifetime context.Context) {
	timer := time.NewTicker(time.Second)
	defer timer.Stop()
	for {
		select {
		case <-lifetime.Done():
			return
		case <-timer.C:
		}
		ctx, cancel := context.WithTimeout(lifetime, time.Second)
		outcome, _ := r.tables.Select(ctx, false)
		cancel()
		if outcome != firewall.TableRestorePrevious {
			continue
		}
		if err := r.settleBackground(); err != nil {
			reportFilterRestoreSettlementFailure("previous filter policy", "Ze could not finish returning to the previous filter policy.", err)
			continue
		}
		return
	}
}

func (r *liveFilterRestore) recoverSelection(lifetime context.Context, cause error, accept, reject func() error) error {
	if lifetime == nil {
		lifetime = context.Background()
	}
	failure := r.retain(cause)
	r.workers.Go(func() {
		// Canceling the waiter does not cancel rename or directory sync. Let
		// the original publisher settle before reopening the backing pointer.
		if r.publication != nil {
			select {
			case <-r.publication:
				r.publication = nil
			case <-lifetime.Done():
				return
			}
		}
		timer := time.NewTicker(time.Second)
		defer timer.Stop()
		for lifetime.Err() == nil {
			decision, err := r.stage.Resolve()
			if err == nil {
				r.durable = decision
				if decision == storage.RestoreDurableCandidate {
					err = accept()
				} else {
					err = reject()
				}
				if err != nil {
					reportFilterRestoreSettlementFailure("recovered filter selection", "Ze recovered the selected version but could not confirm its running filter policy.", err)
				}
				return
			}
			select {
			case <-lifetime.Done():
				return
			case <-timer.C:
			}
		}
	})
	return failure
}
