// Design: docs/architecture/fleet-interface.md -- live hub EventPart bridging ManagedChangeCollector to fleetui.Feed
// Related: register_fleet_ui_events.go -- registers hubEventPart when built with ze_web && ze_fleet_ui && !ze_fleet_ui_sample
//
// Linking this file joins managed/hub's ManagedChangeCollector and local
// device-scope visibility to fleetui without importing managed/hub from fleetui.

//go:build ze_web && ze_fleet_ui && !ze_fleet_ui_sample

package hub

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/aaa"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/web/fleetui"
	fleetuisettings "github.com/ze-software/ze/internal/component/web/fleetui/settings"
	"github.com/ze-software/ze/internal/core/opererr"
)

type hubViewerScope struct {
	identity plugin.CallerIdentity
}

func (v hubViewerScope) FleetScopeAuth() (aaa.Authorizer, string, bool) {
	if v.identity.Username == "" {
		return nil, "", false
	}
	return v.identity.Authorizer, v.identity.Username, true
}

// hubEventPart bridges the running hub's ManagedChangeCollector to fleetui.Feed
// and answers in-memory visibility queries (fleetui.EventVisibility) for
// connected SSE streams. Zero goroutines start until the first Subscribe call.
type hubEventPart struct {
	mu        sync.Mutex
	collector *managedhub.ManagedChangeCollector
	feed      *fleetui.Feed
}

func newHubEventPart() *hubEventPart {
	return &hubEventPart{}
}

// Subscribe opens a bounded, per-account and global-limited subscription over
// the running hub's live change collector.
func (p *hubEventPart) Subscribe(ctx context.Context) (*fleetui.Subscription, error) {
	viewer, err := fleetui.ViewerOf(ctx)
	if err != nil {
		return nil, err
	}

	col, err := managedhub.ManagedChanges()
	if err != nil {
		return nil, mapEventsError(err)
	}

	limit := fleetuisettings.LiveStreamsMax(viewer.AcceptedConfig())

	p.mu.Lock()
	if p.collector != col || p.feed == nil {
		colSub, subErr := col.Subscribe()
		if subErr != nil {
			p.mu.Unlock()
			return nil, mapEventsError(subErr)
		}
		if p.feed != nil {
			p.feed.Close()
		}
		feed := &fleetui.Feed{}
		p.collector = col
		p.feed = feed
		go p.forward(colSub, feed)
	}
	feed := p.feed
	p.mu.Unlock()

	return feed.SubscribeAccountWithLimit(viewer.Identity().Username, limit)
}

func (p *hubEventPart) forward(colSub *managedhub.ManagedChangeSub, feed *fleetui.Feed) {
	defer func() {
		feed.Close()
		p.mu.Lock()
		if p.feed == feed {
			p.feed = nil
			p.collector = nil
		}
		p.mu.Unlock()
	}()

	for ev := range colSub.Events() {
		feed.Publish(convertManagedChange(ev))
	}
}

// RegistryChangeSeq returns the running hub's in-memory device registry version.
func (p *hubEventPart) RegistryChangeSeq() (uint64, error) {
	return managedhub.ManagedRegistryChangeSeq()
}

// ReadableDevices evaluates the viewer's locally readable device set and
// hub-wide alarm scope directly against in-memory registry names without
// contacting any remote authorization server.
func (p *hubEventPart) ReadableDevices(identity plugin.CallerIdentity) (map[string]struct{}, bool, error) {
	if identity.Username == "" {
		return nil, false, opererr.Wrap(fleetui.ErrUnauthorized, "This fleet request carries no account.",
			"What the fleet interface shows depends on the account that asks, so it answers nothing without one.",
			"sign in at /login, then open /fleet/")
	}

	names, _, err := managedhub.ManagedDeviceNamesSnapshot()
	if err != nil {
		return nil, false, mapEventsError(err)
	}

	scope := managedhub.ResolveFleetDeviceScope(hubViewerScope{identity: identity})
	readable := make(map[string]struct{}, len(names))
	for _, name := range scope.FilterDeviceNames(names) {
		readable[name] = struct{}{}
	}

	hubScope, err := managedhub.ManagedAllowsHubAlarmScope(scope)
	if err != nil {
		return nil, false, mapEventsError(err)
	}

	return readable, hubScope, nil
}

// ReadNotifications returns bounded cursor-based toast transitions from the
// running hub's collector, lazily starting the collector if idle.
func (p *hubEventPart) ReadNotifications(ctx context.Context, req fleetui.NotificationRequest) (fleetui.NotificationBatch, error) {
	if _, err := fleetui.ViewerOf(ctx); err != nil {
		return fleetui.NotificationBatch{}, err
	}

	col, err := managedhub.ManagedChanges()
	if err != nil {
		return fleetui.NotificationBatch{}, mapEventsError(err)
	}

	read, err := col.ReadNotifications(req.Cursor, managedhub.NotificationFilter{
		Account:     req.Account,
		AllowAlarm:  req.AllowAlarm,
		AllowTask:   req.AllowTask,
		AllowHub:    req.AllowHub,
		AllowDevice: req.AllowDevice,
	})
	if err != nil {
		return fleetui.NotificationBatch{}, mapEventsError(err)
	}

	taskStore, _, storeErr := managedhub.ManagedTasks()
	items := make([]fleetui.NotificationItem, 0, len(read.Transitions))
	for i := range read.Transitions {
		tr := &read.Transitions[i]
		items = append(items, convertManagedTransition(tr, taskStore, storeErr == nil))
	}

	return fleetui.NotificationBatch{
		Items:      items,
		Missed:     read.Missed,
		NextCursor: read.NextCursor,
	}, nil
}

func convertManagedTransition(tr *managedhub.ManagedTransition, taskStore *managedhub.ManagedTaskStore, hasStore bool) fleetui.NotificationItem {
	var kind fleetui.NotificationKind
	switch tr.Kind {
	case managedhub.TransitionAlarmShown:
		kind = fleetui.NotificationAlarmShown
	case managedhub.TransitionTaskEnded:
		kind = fleetui.NotificationTaskEnded
	case managedhub.TransitionUnspecified:
		kind = fleetui.NotificationUnspecified
	}

	taskState, _ := fleetui.ParseTaskState(tr.TaskState)
	kindWords := tr.TaskKind
	if hasStore && taskStore != nil && tr.TaskKind != "" {
		if spec, ok := taskStore.LookupKind(tr.TaskKind); ok && spec.Label != "" {
			kindWords = spec.Label
		}
	}

	return fleetui.NotificationItem{
		ToastID:       tr.ToastID,
		Kind:          kind,
		At:            tr.At,
		AlarmID:       tr.AlarmID,
		AlarmKind:     tr.AlarmKind,
		Device:        tr.Device,
		HubScope:      tr.HubScope,
		Summary:       tr.Summary,
		Detail:        tr.Detail,
		TaskID:        tr.TaskID,
		TaskKind:      tr.TaskKind,
		TaskKindWords: kindWords,
		TaskState:     taskState,
		Actor:         tr.Actor,
		TargetWriters: maps.Clone(tr.TargetWriters),
		Devices:       slices.Clone(tr.Devices),
	}
}

func convertManagedChange(ev managedhub.ManagedChangeEvent) fleetui.Event {
	var kind fleetui.EventKind
	switch ev.Kind {
	case managedhub.ChangeDeviceChanged:
		kind = fleetui.EventDeviceChanged
	case managedhub.ChangeAlarmOpened:
		kind = fleetui.EventAlarmOpened
	case managedhub.ChangeAlarmCleared:
		kind = fleetui.EventAlarmCleared
	case managedhub.ChangeTaskCreated:
		kind = fleetui.EventTaskCreated
	case managedhub.ChangeTaskProgressed:
		kind = fleetui.EventTaskProgressed
	case managedhub.ChangeTaskEnded:
		kind = fleetui.EventTaskEnded
	case managedhub.ChangeRegistryChanged:
		kind = fleetui.EventRegistryChanged
	case managedhub.ChangeUnspecified:
		kind = fleetui.EventUnspecified
	}
	return fleetui.Event{
		Kind:       kind,
		At:         ev.At,
		Devices:    ev.Devices,
		AllDevices: ev.AllDevices,
		HubScope:   ev.HubScope,
		Subject:    ev.Subject,
	}
}

func mapEventsError(err error) error {
	if errors.Is(err, managedhub.ErrManagedNotServing) {
		return opererr.Wrap(err, "Live updates are not available.",
			"No managed hub listener is serving right now, so live events cannot start.",
			"ze show doctor")
	}
	return opererr.Wrap(err, "Live updates are not available.",
		"The hub's live event stream failed to open.",
		"ze show doctor")
}
