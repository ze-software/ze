// Design: docs/architecture/core-design.md -- Policy Filter Chain, external filter definition change
// Related: policy.go -- Policy.NamesExternalFilter, the match the reactor runs on each notice

package filterapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"

	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// ErrDefinitionNoticeLost reports that a filter plugin published a definition,
// could not tell the reactor, put the previous one back, and could not tell the
// reactor that either: what the peers judged by is unknown.
// DefinitionPublisher.Publish wraps it in sdk.RunningConfigLost, so the
// transaction's native repair runs.
var ErrDefinitionNoticeLost = errors.New("the reactor was told neither the new filter definition nor its restoration")

// DefinitionNotifier is the call a filter plugin's SDK handle (*sdk.Plugin)
// answers, over DirectBridge and the emit-event RPC alike.
type DefinitionNotifier interface {
	EmitEvent(ctx context.Context, namespace, eventType, direction, peerAddress, event string) (int, error)
}

// DefinitionChange describes the export filter definitions whose decisions
// differed between two configs, and optionally the peers or dynamic groups
// whose decisions were affected.
//
// Filters names each changed export filter without the plugin prefix. When
// both Peers and Groups are empty, commit-phase reconciliation matches every
// peer running a named filter; when either is non-empty, reconciliation narrows
// to peers matching one of those peer identifiers or group names.
type DefinitionChange struct {
	Filters []string
	Peers   []string
	Groups  []string
}

// DefinitionPublisher installs a filter plugin's definitions (C, its whole
// config) and tells the reactor which of its export filters each install
// changed: synchronously with phase "apply" or "rollback" during Apply and
// Rollback (advancing export watermarks before acknowledgement), and with
// phase "commit" plus any peer or group scope from Committed once the
// transaction commits.
//
// NOT safe for concurrent use: callers MUST serialize Publish,
// PublishRollback, ApplyWith, RollbackWith, DiscardPending, and Committed
// (DefinitionTx enforces that serialization).
type DefinitionPublisher[C any] struct {
	notifier DefinitionNotifier
	plugin   string
	// changed answers the export filters (and optional peer/group scopes)
	// whose decisions differ between two configs; each filter is named without
	// the plugin prefix.
	changed func(before, after C) DefinitionChange
	// publish makes a config what every later filter call reads. It MUST NOT
	// fail and MUST NOT call back into the plugin's transaction.
	publish func(C)
	// published is what the last accepted install left active, nil before the
	// first.
	published *C
	// owed names the filters whose change a lost notice still owes the
	// reactor: the repair install tells them whatever it changes itself.
	owed []string
	// pendingCommit holds the changed filters and optional peer/group scope
	// from the last accepted tentative Apply, drained on Committed and cleared
	// on Rollback or a subsequent Apply.
	pendingCommit DefinitionChange
	// inRollback is true while RollbackWith executes a rollback install so
	// Publish emits phase "rollback" and clears pendingCommit.
	inRollback bool
}

// DefinitionTx binds a plugin's sdk.ConfigTx to its DefinitionPublisher so
// Configure, Apply, Rollback, and Committed keep the publisher's phase and
// pending commit notice aligned with every transaction transition.
//
// Safe for concurrent use.
type DefinitionTx[C any] struct {
	mu        sync.Mutex
	tx        *sdk.ConfigTx[C]
	publisher *DefinitionPublisher[C]
}

// DefinitionSends is the Sends grant a filter plugin whose export definitions
// can change declares, in its compiled registry.Registration and its Stage 1
// sdk.Registration alike: the bus refuses an undeclared emit.
func DefinitionSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{{Message: bgpevents.Namespace + ":" + bgpevents.EventFilterDefinitionChanged}}
}

// ChangedDefinitions answers, sorted, the names whose definition differs
// between before and after: added, removed, or not deeply equal. It is the
// comparison of a plugin whose export filters are its named definitions.
func ChangedDefinitions[V any](before, after map[string]V) []string {
	var changed []string
	for name, was := range before {
		now, kept := after[name]
		if !kept {
			changed = append(changed, name)
			continue
		}
		if !reflect.DeepEqual(was, now) {
			changed = append(changed, name)
		}
	}
	for name := range after {
		if _, had := before[name]; !had {
			changed = append(changed, name)
		}
	}
	slices.Sort(changed)
	return changed
}

// NotifyDefinitionsChanged emits one bgp:filter-definition-changed naming
// "<plugin>:<filter>" for each of filters with an empty phase; none sends
// nothing. The reactor's engine subscriber runs inside the emit, so a nil
// answer means every matching peer's export watermark already moved. The
// emit's delivered count is about plugin processes and is not read.
func NotifyDefinitionsChanged(ctx context.Context, notifier DefinitionNotifier, plugin string, filters []string) error {
	return NotifyDefinitionChange(ctx, notifier, plugin, "", DefinitionChange{Filters: filters})
}

// NotifyDefinitionChange emits one bgp:filter-definition-changed carrying the
// given phase and scoped DefinitionChange; empty change.Filters sends nothing.
// The reactor's engine subscriber runs synchronously inside the emit.
func NotifyDefinitionChange(ctx context.Context, notifier DefinitionNotifier, plugin, phase string, change DefinitionChange) error {
	if len(change.Filters) == 0 {
		return nil
	}
	notice := bgpevents.FilterDefinitionChanged{
		Refs:   make([]string, len(change.Filters)),
		Phase:  phase,
		Peers:  change.Peers,
		Groups: change.Groups,
	}
	for i, filter := range change.Filters {
		notice.Refs[i] = plugin + ":" + filter
	}
	payload, err := json.Marshal(notice)
	if err != nil {
		return fmt.Errorf("encode the definition notice: %w", err)
	}
	if _, err := notifier.EmitEvent(ctx, bgpevents.Namespace, bgpevents.EventFilterDefinitionChanged, "", "", string(payload)); err != nil {
		return fmt.Errorf("tell the reactor that %s changed: %w", strings.Join(notice.Refs, ", "), err)
	}
	return nil
}

// NewDefinitionPublisher returns the publisher of plugin's definitions.
// notifier is the plugin's SDK handle; changed and publish are as the fields
// of DefinitionPublisher say.
func NewDefinitionPublisher[C any](notifier DefinitionNotifier, plugin string,
	changed func(before, after C) []string, publish func(C),
) *DefinitionPublisher[C] {
	return NewScopedDefinitionPublisher(notifier, plugin, func(before, after C) DefinitionChange {
		return DefinitionChange{Filters: changed(before, after)}
	}, publish)
}

// NewScopedDefinitionPublisher returns a publisher whose changed callback
// returns both the changed export filters and optional peer or dynamic-group
// scopes for commit-phase reconciliation.
func NewScopedDefinitionPublisher[C any](notifier DefinitionNotifier, plugin string,
	changed func(before, after C) DefinitionChange, publish func(C),
) *DefinitionPublisher[C] {
	return &DefinitionPublisher[C]{notifier: notifier, plugin: plugin, changed: changed, publish: publish}
}

// Publish makes after the definitions every later filter call reads, then
// synchronously tells the reactor which export filters changed from the
// published ones. The first install (the Stage 2 boot delivery) tells nothing
// and records no pending commit notice: no peer was judged by a definition
// this plugin published.
//
// During a tentative Apply, Publish emits phase "apply" and records the
// changed filters (with any peer or group scope) for Committed. When called
// inside RollbackWith, Publish emits phase "rollback" and clears any pending
// commit notice.
//
// When the notice fails, the published definitions are put back, any pending
// commit notice is cleared, and the same filters are told again with phase
// "rollback", because a filter call may already have read after; the notice's
// error is answered and the running config is the old one. When that second
// notice fails too, the answer is sdk.RunningConfigLost wrapping
// ErrDefinitionNoticeLost, and the filters stay owed to the next Publish,
// which the transaction's repair (its rollback reinstalling the running
// config) makes.
func (d *DefinitionPublisher[C]) Publish(ctx context.Context, after C) error {
	return d.publishConfig(ctx, after, d.inRollback)
}

// PublishRollback restores restored as the active definitions, emits phase
// "rollback" synchronously for any changed or owed filters, and clears any
// pending commit notice so a rolled-back reload never emits phase "commit".
func (d *DefinitionPublisher[C]) PublishRollback(ctx context.Context, restored C) error {
	return d.publishConfig(ctx, restored, true)
}

// Committed drains the pending commit notice recorded by the last tentative
// Apply and emits one bgp:filter-definition-changed with phase "commit" (and
// any recorded peer or group scope). If nothing changed, or the transaction
// was rolled back, it emits nothing.
func (d *DefinitionPublisher[C]) Committed(ctx context.Context) error {
	pending := d.pendingCommit
	d.pendingCommit = DefinitionChange{}
	if len(pending.Filters) == 0 {
		return nil
	}
	return NotifyDefinitionChange(ctx, d.notifier, d.plugin, bgpevents.FilterDefinitionPhaseCommit, pending)
}

// DiscardPending clears any pending commit notice without emitting.
func (d *DefinitionPublisher[C]) DiscardPending() {
	d.pendingCommit = DefinitionChange{}
}

// ApplyWith clears any stale pending commit notice and runs fn (typically
// (*sdk.ConfigTx[C]).Apply). If fn installs nothing because the candidate was
// unchanged, no pending commit notice remains for Committed.
func (d *DefinitionPublisher[C]) ApplyWith(fn func() error) error {
	d.pendingCommit = DefinitionChange{}
	return fn()
}

// RollbackWith runs fn (typically (*sdk.ConfigTx[C]).Rollback) in rollback
// mode so any reinstall it triggers emits phase "rollback" and clears any
// pending commit notice, even when fn performs no reinstall.
func (d *DefinitionPublisher[C]) RollbackWith(fn func() error) error {
	d.inRollback = true
	defer func() {
		d.inRollback = false
		d.pendingCommit = DefinitionChange{}
	}()
	return fn()
}

func (d *DefinitionPublisher[C]) publishConfig(ctx context.Context, after C, rollback bool) error {
	d.publish(after)
	if d.published == nil {
		d.published = &after
		d.pendingCommit = DefinitionChange{}
		return nil
	}
	before := *d.published
	diff := d.changed(before, after)
	filters := uniqueSortedStrings(slices.Concat(d.owed, diff.Filters))
	phase := bgpevents.FilterDefinitionPhaseApply
	if rollback {
		phase = bgpevents.FilterDefinitionPhaseRollback
	}
	err := NotifyDefinitionChange(ctx, d.notifier, d.plugin, phase, DefinitionChange{Filters: filters})
	if err == nil {
		d.published = &after
		owedBefore := len(d.owed) > 0
		d.owed = nil
		if rollback {
			d.pendingCommit = DefinitionChange{}
			return nil
		}
		if len(filters) == 0 {
			d.pendingCommit = DefinitionChange{}
			return nil
		}
		if owedBefore {
			// Owed filters came from an earlier lost notice without scope, so
			// keep the committed reconciliation unscoped.
			d.pendingCommit = DefinitionChange{Filters: filters}
			return nil
		}
		d.pendingCommit = normalizeDefinitionChange(diff)
		return nil
	}
	d.publish(before)
	d.pendingCommit = DefinitionChange{}
	restoreErr := NotifyDefinitionChange(ctx, d.notifier, d.plugin, bgpevents.FilterDefinitionPhaseRollback, DefinitionChange{Filters: filters})
	if restoreErr != nil {
		d.owed = filters
		return sdk.RunningConfigLost(fmt.Errorf("%w: %w; restoring: %w", ErrDefinitionNoticeLost, err, restoreErr),
			d.plugin+" could not tell the BGP reactor its filter definitions changed, and could not put them back", "")
	}
	d.owed = nil
	return err
}

// NewDefinitionTx wraps an sdk.ConfigTx built over publisher so Configure,
// Apply, Rollback, and Committed keep publisher's phase and pending commit
// state aligned. install MUST call publisher.Publish to install cfg.
func NewDefinitionTx[C any](unconfigured C, parse sdk.ConfigParser[C],
	publisher *DefinitionPublisher[C], install sdk.ConfigInstaller[C],
) *DefinitionTx[C] {
	return &DefinitionTx[C]{
		tx:        sdk.NewConfigTx(unconfigured, parse, install),
		publisher: publisher,
	}
}

// Register binds the transaction to the plugin's Stage 2 configure and its
// reload verify, apply, rollback, and committed callbacks. It MUST be called
// before Run.
func (t *DefinitionTx[C]) Register(p *sdk.Plugin) {
	p.OnConfigure(t.Configure)
	p.OnConfigVerify(t.Verify)
	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error { return t.Apply() })
	p.OnConfigRollback(func(_ string) error { return t.Rollback() })
	p.OnConfigCommitted(func(_ string) error { return t.Committed(context.Background()) })
}

// Configure is the Stage 2 boot delivery.
func (t *DefinitionTx[C]) Configure(sections []sdk.ConfigSection) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.tx.Configure(sections)
}

// Verify parses a reload candidate and holds it for Apply.
func (t *DefinitionTx[C]) Verify(sections []sdk.ConfigSection) error {
	return t.tx.Verify(sections)
}

// Apply installs the verified candidate and emits phase "apply" when export
// filter definitions changed, queuing a phase "commit" notice for Committed.
func (t *DefinitionTx[C]) Apply() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.publisher.ApplyWith(t.tx.Apply)
}

// Rollback restores the previous config (or repairs a lost running config),
// emits phase "rollback", and discards any pending commit notice.
func (t *DefinitionTx[C]) Rollback() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.publisher.RollbackWith(t.tx.Rollback)
}

// Committed emits phase "commit" with any pending changed filters and scopes
// from the last Apply.
func (t *DefinitionTx[C]) Committed(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.publisher.Committed(ctx)
}

func normalizeDefinitionChange(change DefinitionChange) DefinitionChange {
	return DefinitionChange{
		Filters: uniqueSortedStrings(change.Filters),
		Peers:   uniqueSortedStrings(change.Peers),
		Groups:  uniqueSortedStrings(change.Groups),
	}
}

func uniqueSortedStrings(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	out := slices.Clone(items)
	slices.Sort(out)
	return slices.Compact(out)
}
