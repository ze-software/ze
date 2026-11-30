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
// "<plugin>:<filter>" for each of filters; none sends nothing. The reactor's
// engine subscriber runs inside the emit, so a nil answer means every matching
// peer's export watermark already moved. The emit's delivered count is about
// plugin processes and is not read.
func NotifyDefinitionsChanged(ctx context.Context, notifier DefinitionNotifier, plugin string, filters []string) error {
	if len(filters) == 0 {
		return nil
	}
	notice := bgpevents.FilterDefinitionChanged{Refs: make([]string, len(filters))}
	for i, filter := range filters {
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

// DefinitionPublisher installs a filter plugin's definitions (C, its whole
// config) and tells the reactor which of its export filters each install
// changed, so a peer whose export chain runs one re-judges its stale routes.
// One publisher serves one sdk.ConfigTx, whose installer calls Publish.
//
// NOT safe for concurrent use: the config transaction serializes its installs
// (Configure, Apply and Rollback hold its lock), and Publish MUST only be
// called from that installer.
type DefinitionPublisher[C any] struct {
	notifier DefinitionNotifier
	plugin   string
	// changed answers the export filters whose decisions differ between two
	// configs; each is named without the plugin prefix.
	changed func(before, after C) []string
	// publish makes a config what every later filter call reads. It MUST NOT
	// fail and MUST NOT call back into the plugin's transaction.
	publish func(C)
	// published is what the last Publish left installed, nil before the first.
	published *C
	// owed names the filters whose change a lost notice still owes the
	// reactor: the repair install tells them whatever it changes itself.
	owed []string
}

// NewDefinitionPublisher returns the publisher of plugin's definitions.
// notifier is the plugin's SDK handle; changed and publish are as the fields
// of DefinitionPublisher say.
func NewDefinitionPublisher[C any](notifier DefinitionNotifier, plugin string,
	changed func(before, after C) []string, publish func(C),
) *DefinitionPublisher[C] {
	return &DefinitionPublisher[C]{notifier: notifier, plugin: plugin, changed: changed, publish: publish}
}

// Publish makes after the definitions every later filter call reads, then
// tells the reactor which export filters changed from the published ones. The
// first install (the Stage 2 boot delivery) tells nothing: no peer was judged
// by a definition this plugin published.
//
// When the notice fails, the published definitions are put back and the same
// filters are told again, because a filter call may already have read after;
// the notice's error is answered and the running config is the old one. When
// that second notice fails too, the answer is sdk.RunningConfigLost wrapping
// ErrDefinitionNoticeLost, and the filters stay owed to the next Publish,
// which the transaction's repair (its rollback reinstalling the running
// config) makes.
func (d *DefinitionPublisher[C]) Publish(ctx context.Context, after C) error {
	d.publish(after)
	if d.published == nil {
		d.published = &after
		return nil
	}
	before := *d.published
	filters := slices.Concat(d.owed, d.changed(before, after))
	slices.Sort(filters)
	filters = slices.Compact(filters)
	err := NotifyDefinitionsChanged(ctx, d.notifier, d.plugin, filters)
	if err == nil {
		d.published, d.owed = &after, nil
		return nil
	}
	d.publish(before)
	if restoreErr := NotifyDefinitionsChanged(ctx, d.notifier, d.plugin, filters); restoreErr != nil {
		d.owed = filters
		return sdk.RunningConfigLost(fmt.Errorf("%w: %w; restoring: %w", ErrDefinitionNoticeLost, err, restoreErr),
			d.plugin+" could not tell the BGP reactor its filter definitions changed, and could not put them back", "")
	}
	d.owed = nil
	return err
}
