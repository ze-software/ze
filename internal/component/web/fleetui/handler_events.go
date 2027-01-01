// Design: docs/architecture/fleet-interface.md -- the live event stream of one page
// Related: source_events.go -- Feed and Subscription, which this stream reads
// Related: assets/fleet.js -- the client, which fetches again the regions an event names
// Related: register.go -- the route, and the prototype-only step route
//
// The prototype-only routes at the end of this file advance a scripted source
// one event at a time, so a browser test decides when the estate changes.
//
// GET /fleet/events?scope=<page path> is a server-sent stream for one open
// page. It carries no data of the estate: each event names the regions of
// the page that are stale, and the script fetches their fragments again.
//
// The stream runs on the goroutine of its request and starts none. It holds
// one subscription, whose buffer the feed bounds, and it ends when the
// browser leaves, when a write does not complete in time, and when the feed
// ends the subscription.

package fleetui

import (
	"context"
	"errors"
	"html"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The bounds of one stream.
const (
	// eventFlushInterval is how often a stream writes what went stale. A
	// burst of events inside one interval is one event on the stream.
	eventFlushInterval = time.Second
	// eventHeartbeatTicks is how many intervals with nothing stale pass
	// before the stream writes a comment line, so a proxy keeps it open and
	// a browser that left is noticed.
	eventHeartbeatTicks = 20
	// eventWriteTimeout is how long one write to the browser may take. A
	// browser that does not read for this long loses its stream.
	eventWriteTimeout = 10 * time.Second
	// eventUncheckableLifetime caps a stream whose login has no source that can
	// be re-asked (--insecure-web, or remote Basic Auth without a login set).
	eventUncheckableLifetime = 15 * time.Minute
	// eventScopeMax is the longest scope a stream address may carry.
	eventScopeMax = 2048

	streamCmdDevices = "show fleet devices"
	streamCmdAlarm   = "show fleet alarm"
)

// The parts of the stream's wire format.
const (
	scopeParam     = "scope"
	eventStaleName = "stale"
	frameOpen      = ": open\n\n"
	frameHeartbeat = ": heartbeat\n\n"
)

// regionSet is a set of regions of a page. The zero value is the empty set.
type regionSet uint8

// The regions an event can make stale, in the order a frame names them.
const (
	regionTree regionSet = 1 << iota
	regionContent
	regionTasks
	regionHeader
	regionNotifications

	regionsTaskProgress = regionTree | regionContent | regionTasks | regionHeader
	regionsAll          = regionTree | regionContent | regionTasks | regionHeader | regionNotifications
)

// regionNames pairs each region with its name on the stream, in the order a
// frame names them.
var regionNames = []struct {
	region regionSet
	name   string
}{
	{regionTree, fragmentTree},
	{regionContent, fragmentContent},
	{regionTasks, fragmentTasks},
	{regionHeader, fragmentHeader},
	{regionNotifications, fragmentNotifications},
}

// frame answers the server-sent event that names the regions of the set. The
// set MUST NOT be empty.
func (regions regionSet) frame() string {
	names := make([]string, 0, len(regionNames))
	for _, pair := range regionNames {
		if regions&pair.region != 0 {
			names = append(names, pair.name)
		}
	}

	return textbuf.New().Str("event: ").Str(eventStaleName).Str("\ndata: ").Join(names, ",").Str("\n\n").Slice()
}

// eventScope is the devices whose changes make the content of one page
// stale: every device for the estate, the task list and the administration,
// the devices of the node for a group, the device itself for a device.
//
// The tree, the task panel and the header show the whole estate on every
// page, so their staleness does not depend on the scope: only the content
// region's does.
type eventScope struct {
	kind   ObjectKind
	device string
	group  []GroupLevel
	// members holds the names of the devices of a group scope. It is empty after
	// a read that answered none, so the next read that answers some differs from
	// it.
	members map[string]struct{}
	// untold reports that nobody can tell the members, because the part of a
	// level of the group gave no answer. members is then empty, and any event has
	// the group read again, so the page learns that the part answers.
	untold bool
	// recheck reports that an event arrived since the members of a group were
	// read, so they are read again before the next write. A device outside
	// members may have joined the group. A change of a member, or a task, makes
	// the page fetch its content again, which then shows the state of a part
	// that stopped answering, so the scope has to learn of that too.
	recheck bool
}

// scopeRefused is the refusal for a stream address whose scope names no page.
func scopeRefused(scope string) error {
	problem := textbuf.New().Str("The live event stream was asked for the page ").Quoted(scope).
		Str(", which is no fleet page.").Slice()

	return opererr.Wrap(ErrAddressUnknown, problem,
		"A stream follows one page, so it cannot start without the address of one, and this page stays as it was read.",
		"reload the page")
}

// parseScope reads the scope of a stream address: the path of the page the
// stream follows.
func parseScope(text string) (Address, error) {
	if len(text) > eventScopeMax {
		return Address{}, scopeRefused(text[:eventScopeMax])
	}

	target, err := url.Parse(text)
	if err != nil {
		return Address{}, scopeRefused(text)
	}

	address, err := ParseAddress(target)
	if err != nil {
		return Address{}, scopeRefused(text)
	}

	return address, nil
}

// groupMembers answers the names of the devices of the group node at path,
// as the source holds them now.
func groupMembers(ctx context.Context, source *Parts, path []GroupLevel) (map[string]struct{}, error) {
	now, err := source.Now(ctx)
	if err != nil {
		return nil, err
	}

	devices, err := source.Devices(ctx)
	if err != nil {
		return nil, err
	}

	// Membership reads labels and the facts of a device only, so the views
	// need neither the alarms nor the tasks.
	members, err := GroupDevices(DeriveDevices(devices, Fact[[]Alarm]{}, Fact[[]Task]{}, now), path)
	if err != nil {
		return nil, err
	}

	return viewNames(members), nil
}

// newEventScope builds the scope of the page at address. It refuses a group
// no device is in, with the data layer's own error. A group whose members nobody
// can tell has a page, so it has a scope.
func newEventScope(ctx context.Context, source *Parts, address Address) (*eventScope, error) {
	scope := &eventScope{kind: address.Kind, device: address.Device, group: address.Group}
	if address.Kind != ObjectGroup {
		return scope, nil
	}

	members, err := groupMembers(ctx, source, address.Group)
	if errors.Is(err, errGroupUntold) {
		scope.untold = true
		return scope, nil
	}
	if err != nil {
		return nil, err
	}
	scope.members = members

	return scope, nil
}

// holds reports whether a change of the device named name is inside the
// scope. For a group scope it answers from the members last read: settle finds a
// device that joined since.
func (scope *eventScope) holds(name string) bool {
	switch scope.kind {
	case ObjectEstate, ObjectTasks, ObjectAdmin:
		return true
	case ObjectDevice:
		return name == scope.device
	case ObjectGroup:
		_, member := scope.members[name]

		return member
	case ObjectUnspecified:
		panic(bugAddressKind)
	default:
		panic(bugAddressKind)
	}
}

// stale answers the regions one event makes stale for a page of this scope. Any
// event has the members of a group read again (recheck).
func (scope *eventScope) stale(event Event) regionSet {
	if scope.kind == ObjectGroup {
		scope.recheck = true
	}

	switch event.Kind {
	case EventDeviceChanged:
		// The tree shows every device's state and alarm count.
		if event.AllDevices {
			return regionTree | regionContent
		}
		if event.HubScope && scope.kind != ObjectDevice {
			return regionTree | regionContent
		}
		if slices.ContainsFunc(event.Devices, scope.holds) {
			return regionTree | regionContent
		}

		return regionTree
	case EventAlarmOpened, EventAlarmCleared:
		if event.AllDevices {
			return regionTree | regionContent | regionNotifications
		}
		if event.HubScope && scope.kind != ObjectDevice {
			return regionTree | regionContent | regionNotifications
		}
		if slices.ContainsFunc(event.Devices, scope.holds) {
			return regionTree | regionContent | regionNotifications
		}

		return regionTree
	case EventTaskCreated, EventTaskProgressed:
		return regionsTaskProgress
	case EventTaskEnded:
		// A task event names its task and no device, so every page that
		// may show the task, or a spinner for it, is stale; an ended task may
		// also raise a notification toast for the actor or push writers.
		return regionsAll
	case EventRegistryChanged:
		// A device was added, removed or relabeled: any group may have
		// changed, and the header's counts do not depend on it.
		return regionTree | regionContent
	case EventUnspecified:
		// A source defect. What changed is not known, so everything is
		// fetched again.
		return regionsAll
	default:
		// The set is open to a source built against a later version of this
		// package. What changed is not known, so everything is fetched again.
		return regionsAll
	}
}

// settle reads the members of a group scope again when an event arrived since
// they were read, and answers the regions that makes stale: the content, when the
// members differ or cannot be read, and when the hub starts or stops being able
// to tell them.
func (scope *eventScope) settle(ctx context.Context, source *Parts) regionSet {
	if !scope.recheck {
		return 0
	}
	scope.recheck = false

	members, err := groupMembers(ctx, source, scope.group)
	if errors.Is(err, errGroupUntold) {
		if scope.untold {
			return 0
		}
		scope.untold, scope.members = true, nil

		return regionContent
	}
	if err == nil && scope.untold {
		scope.untold, scope.members = false, members
		return regionContent
	}
	if err != nil {
		// The group cannot be read, or holds no device now. Either way
		// what the page shows is no longer known to be current. The page then
		// shows the failure, so the read that answers the same members again
		// must differ from the ones held.
		scope.untold, scope.members = false, nil

		return regionContent
	}

	same := len(members) == len(scope.members)
	for name := range members {
		if _, held := scope.members[name]; !held {
			same = false
		}
	}
	scope.members = members

	if same {
		return 0
	}

	return regionContent
}

// eventTicker answers a channel that delivers once per flush interval, and
// the function that stops it. The caller MUST call stop when it stops
// reading.
type eventTicker func() (ticks <-chan time.Time, stop func())

// wallTicker is the ticker a served stream uses.
func wallTicker() (<-chan time.Time, func()) {
	ticker := time.NewTicker(eventFlushInterval)

	return ticker.C, ticker.Stop
}

// eventStream is the handler of the live event stream. Safe for concurrent
// use: each request holds its own subscription and scope.
type eventStream struct {
	source *Parts
	// ticker paces the writes. A test supplies its own, so it decides when
	// a stream writes.
	ticker eventTicker
	// clock defaults to time.Now; tests inject a fake clock for 5m / 15m bounds.
	clock func() time.Time
}

// newEventStream builds the stream handler over source.
func newEventStream(source *Parts) *eventStream {
	return &eventStream{source: source, ticker: wallTicker, clock: time.Now}
}

func (stream *eventStream) now() time.Time {
	if stream.clock != nil {
		return stream.clock()
	}
	return time.Now()
}

type streamGuard struct {
	uncheckable  bool
	openedAt     time.Time
	id           plugin.CallerIdentity
	devicesRight *aaa.StandingRight
	alarmsRight  *aaa.StandingRight
	allowAlarms  bool
	vis          EventVisibility
	lastLoginSeq uint64
	lastRegSeq   uint64
	currReadable map[string]struct{}
	prevReadable map[string]struct{}
	hubScope     bool
}

func newStreamGuard(
	ctx context.Context,
	nowFn func() time.Time,
	source *Parts,
	address Address,
) (*streamGuard, int, error) {
	now := nowFn()
	guard := &streamGuard{
		openedAt:    now,
		allowAlarms: true,
	}

	vis, hasVis := source.EventPart.(EventVisibility)
	if hasVis {
		guard.vis = vis
	}

	viewer, viewerErr := ViewerOf(ctx)
	if hasVis && viewerErr != nil {
		return nil, refusalStatus(viewerErr), viewerErr
	}
	if viewer != nil {
		guard.id = viewer.Identity()
		validity := web.RequestLoginValidity(ctx)
		if validity == web.LoginValidityInvalid {
			return nil, http.StatusForbidden, viewerAbsent()
		}
		guard.uncheckable = validity == web.LoginValidityUncheckable
		guard.devicesRight = aaa.NewStandingRightWithClock(
			guard.id.Authorizer, guard.id.Username, guard.id.RemoteAddr, streamCmdDevices, true, nowFn)
		guard.alarmsRight = aaa.NewStandingRightWithClock(
			guard.id.Authorizer, guard.id.Username, guard.id.RemoteAddr, streamCmdAlarm, true, nowFn)
		if !guard.devicesRight.Check() {
			return nil, http.StatusForbidden, commandDenied(streamCmdDevices, ErrUnauthorized)
		}
		guard.allowAlarms = guard.alarmsRight.Check()
	}

	if hasVis {
		guard.lastLoginSeq = aaa.LoginChangeCount()
		regSeq, err := vis.RegistryChangeSeq()
		if err != nil {
			return nil, refusalStatus(err), err
		}
		guard.lastRegSeq = regSeq
		readable, hubScope, err := vis.ReadableDevices(guard.id)
		if err != nil {
			return nil, refusalStatus(err), err
		}
		guard.currReadable = readable
		guard.prevReadable = readable
		guard.hubScope = hubScope
		if address.Kind == ObjectDevice {
			if _, ok := readable[address.Device]; !ok {
				return nil, http.StatusForbidden, commandDenied(streamCmdDevices, ErrUnauthorized)
			}
		}
	}

	return guard, http.StatusOK, nil
}

func (g *streamGuard) loginValid(ctx context.Context, now time.Time) bool {
	if g.devicesRight == nil {
		return true
	}
	if g.uncheckable {
		return now.Sub(g.openedAt) < eventUncheckableLifetime
	}
	return web.RequestLoginValidity(ctx) == web.LoginValidityValid
}

func (g *streamGuard) tick(ctx context.Context, now time.Time, scope *eventScope) (bool, regionSet) {
	if !g.loginValid(ctx, now) {
		return false, 0
	}
	if g.devicesRight != nil && !g.devicesRight.Check() {
		return false, 0
	}
	var extra regionSet
	if g.alarmsRight != nil && g.allowAlarms && !g.alarmsRight.Check() {
		g.allowAlarms = false
		extra |= regionTree | regionContent
	}
	if g.vis != nil {
		curLogin := aaa.LoginChangeCount()
		curReg, err := g.vis.RegistryChangeSeq()
		if err != nil {
			return false, 0
		}
		if curLogin != g.lastLoginSeq || curReg != g.lastRegSeq {
			nextReadable, nextHubScope, err := g.vis.ReadableDevices(g.id)
			if err != nil {
				return false, 0
			}
			if !maps.Equal(nextReadable, g.currReadable) || nextHubScope != g.hubScope {
				extra |= regionTree | regionContent
				if scope.kind == ObjectGroup {
					scope.recheck = true
				}
			}
			g.currReadable = nextReadable
			g.hubScope = nextHubScope
			g.lastLoginSeq = curLogin
			g.lastRegSeq = curReg
		}
	}
	return true, extra
}

func (g *streamGuard) deviceReadable(name string) bool {
	if _, ok := g.currReadable[name]; ok {
		return true
	}
	_, ok := g.prevReadable[name]
	return ok
}

func (g *streamGuard) filterEvent(event Event) (Event, bool) {
	if !g.allowAlarms && (event.Kind == EventAlarmOpened || event.Kind == EventAlarmCleared) {
		return Event{}, false
	}
	if g.vis == nil {
		return event, true
	}
	// One event can merge a change of the hub with changes of devices. A viewer
	// who may not read the whole hub still gets the part about the devices he may
	// read, and nothing tells him of the rest.
	event.HubScope = event.HubScope && g.hubScope
	if event.AllDevices {
		return event, true
	}
	if event.HubScope {
		return event, true
	}
	visible := make([]string, 0, len(event.Devices))
	for _, dev := range event.Devices {
		if g.deviceReadable(dev) {
			visible = append(visible, dev)
		}
	}
	if len(visible) == 0 {
		return Event{}, false
	}
	event.Devices = visible
	return event, true
}

// writeFrame writes one frame to the browser and flushes it, under the write
// deadline of a stream.
func writeFrame(w io.Writer, controller *http.ResponseController, frame string) error {
	if err := controller.SetWriteDeadline(time.Now().Add(eventWriteTimeout)); err != nil {
		// A connection that takes no deadline is still written to: the
		// feed ends the subscription of a stream that falls behind.
		if !errors.Is(err, http.ErrNotSupported) {
			return err
		}
	}

	if _, err := io.WriteString(w, frame); err != nil {
		return err
	}

	return controller.Flush()
}

// ServeHTTP runs one stream until the browser leaves. A scope that names no
// page answers 400. A scope that cannot be built and a subscription the source
// refuses answer refusalStatus with the source's own operator error, which is
// 503 for a source that already serves its maximum of streams: the page then
// works without live updates. A hub with no event part answers 503 too.
func (stream *eventStream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	address, err := parseScope(r.URL.Query().Get(scopeParam))
	if err != nil {
		answerRefusal(w, err, http.StatusBadRequest)
		return
	}

	if stream.source.EventPart == nil {
		missing := partNotAvailable("The live update of a page")
		answerRefusal(w, missing, refusalStatus(missing))
		return
	}

	guard, status, err := newStreamGuard(ctx, stream.now, stream.source, address)
	if err != nil {
		answerRefusal(w, err, status)
		return
	}

	scope, err := newEventScope(ctx, stream.source, address)
	if err != nil {
		answerRefusal(w, err, refusalStatus(err))
		return
	}

	subscription, err := stream.source.Subscribe(ctx)
	if err != nil {
		answerRefusal(w, err, refusalStatus(err))
		return
	}
	defer subscription.Close()

	leaveStream := enterFleetStream()
	defer leaveStream()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	controller := http.NewResponseController(w)
	if writeFrame(w, controller, frameOpen) != nil {
		return
	}

	ticks, stop := stream.ticker()
	defer stop()

	stream.run(ctx, w, controller, subscription, scope, guard, ticks)
}

// run is the loop of one stream. It collects the regions the events make
// stale and writes them once per tick, so a burst is one event per region
// per interval. It never ends on its own account: it returns when the
// request's context ends, when login/rights expire or fail, when a write
// fails, and when the feed ends the subscription.
func (stream *eventStream) run(
	ctx context.Context, w io.Writer, controller *http.ResponseController,
	subscription *Subscription, scope *eventScope, guard *streamGuard, ticks <-chan time.Time,
) {
	var pending regionSet
	var buffered []Event
	idle := 0

	for {
		select {
		case <-ctx.Done():
			return

		case event, open := <-subscription.Events():
			if !open {
				if guard.loginValid(ctx, stream.now()) {
					finishStream(w, controller)
				}
				return
			}
			buffered = append(buffered, event)

		case <-ticks:
			// Drain already queued events and evaluate security/visibility checks
			// before turning any buffered event into stale regions.
			drained, open := drainBufferedEvents(subscription, buffered)
			buffered = drained

			ok, extra := guard.tick(ctx, stream.now(), scope)
			if !ok {
				return
			}
			pending |= extra
			for _, ev := range buffered {
				if filtered, keep := guard.filterEvent(ev); keep {
					pending |= scope.stale(filtered)
				}
			}
			buffered = buffered[:0]
			guard.prevReadable = guard.currReadable
			pending |= scope.settle(ctx, stream.source)

			if !open {
				finishStream(w, controller)
				return
			}

			if pending == 0 {
				idle++
				if idle < eventHeartbeatTicks {
					continue
				}
				idle = 0
				if writeFrame(w, controller, frameHeartbeat) != nil {
					return
				}

				continue
			}

			if writeFrame(w, controller, pending.frame()) != nil {
				return
			}
			pending = 0
			idle = 0
		}
	}
}

// drainBufferedEvents reads any events already sitting in subscription.Events(),
// appending them to dst. open is false when the feed ended the subscription.
func drainBufferedEvents(subscription *Subscription, dst []Event) ([]Event, bool) {
	for range EventBufferSize {
		select {
		case event, more := <-subscription.Events():
			if !more {
				return dst, false
			}
			dst = append(dst, event)
		default:
			return dst, true
		}
	}

	return dst, true
}

// finishStream ends a stream whose subscription the feed ended. Events may have
// been lost, or the hub stopped sending them, so the page is told that every
// region is stale: it fetches them again and subscribes anew.
func finishStream(w io.Writer, controller *http.ResponseController) {
	writeFrame(w, controller, regionsAll.frame()) //nolint:errcheck // the stream ends here whether or not the browser still reads
}

// Stepper is implemented by an event part whose events follow a script that
// can be advanced one event at a time, which the sample source's do. It lets
// a browser test decide when the estate changes.
type Stepper interface {
	// Step applies the next event of the script, publishes it to the
	// source's subscribers and answers it. It refuses, with an operator
	// error, once the source has stopped.
	Step() (Event, error)
	// Hold stops the source from advancing its script on its own, for good.
	// A browser test calls it before it opens a page, so no event arrives
	// that it did not step.
	Hold()
}

// holdAnswer is what the hold route answers.
const holdAnswer = "held\n"

// newHoldHandler answers POST /fleet/prototype/hold: it takes the script of
// stepper away from its timer, and changes nothing of the estate. Asked by
// htmx, from the states page, it answers the line and a toast saying so.
func newHoldHandler(stepper Stepper) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stepper.Hold()

		if r.Header.Get(headerHTMXRequest) == htmxTrue {
			renderAnswer(r.Context(), w, http.StatusOK, scriptAnswer(holdAnswer, ToastView{
				Level:   ToastInformational,
				Message: "The sample script is held.",
				Detail:  "The estate changes only when Step is pressed, one event at a time.",
			}))

			return
		}

		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		io.WriteString(w, holdAnswer) //nolint:errcheck // the answer is committed; a failed write means the browser left
	})
}

// newStepHandler answers POST /fleet/prototype/step: it advances the script
// of stepper by one event and names the event it published, as its kind and
// the device it is about, on one line.
func newStepHandler(stepper Stepper) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		event, err := stepper.Step()
		if err != nil {
			answerRefusal(w, err, refusalStatus(err))
			return
		}

		answer := textbuf.New().Str(event.Kind.String())
		if len(event.Devices) > 0 {
			answer.Byte(' ').Str(strings.Join(event.Devices, ","))
		} else if event.AllDevices {
			answer.Str(" all")
		}

		// Asked by htmx, from the states page, the line goes in the page and
		// a toast names the event published.
		// String empties the buffer, so the line is read once.
		if r.Header.Get(headerHTMXRequest) == htmxTrue {
			line := answer.String()
			renderAnswer(r.Context(), w, http.StatusOK, scriptAnswer(line, ToastView{
				Level:   ToastInformational,
				Message: "The sample script published " + line + ".",
				Detail:  "Every page showing what the event changed fetches it again.",
			}))

			return
		}

		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		io.WriteString(w, answer.Byte('\n').Slice()) //nolint:errcheck // the answer is committed; a failed write means the browser left
	})
}

// scriptAnswer answers what the step and hold routes send to htmx: the line,
// as text, for the region the control targets, then the toast out of band.
func scriptAnswer(line string, toast ToastView) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		if _, err := io.WriteString(w, html.EscapeString(strings.TrimSpace(line))); err != nil {
			return err
		}

		return ToastOOB(toast).Render(ctx, w)
	})
}
