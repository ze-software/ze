package fleetui

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/core/opererr"
)

// The frames a stream writes for each set of regions the tests meet.
const (
	frameTree              = "event: stale\ndata: tree\n\n"
	frameTreeContent       = "event: stale\ndata: tree,content\n\n"
	frameTreeContentNotify = "event: stale\ndata: tree,content,notifications\n\n"
	frameTaskProgress      = "event: stale\ndata: tree,content,tasks,header\n\n"
	frameEverything        = "event: stale\ndata: tree,content,tasks,header,notifications\n\n"
)

// liveStream is one open event stream of a test: the source the events are
// published into, the tick that makes the stream write, and the frames it
// wrote. No test sleeps: a stream writes only when the test ticks.
type liveStream struct {
	source   *testSource
	ticks    chan time.Time
	server   *httptest.Server
	response *http.Response
	reader   *bufio.Reader
}

// openStream starts a server over the stream handler and opens the stream of
// the page at scope. It answers once the stream holds its subscription, which
// the stream's opening comment says.
func openStream(t *testing.T, scope string) *liveStream {
	t.Helper()

	live := &liveStream{source: newTestSource(), ticks: make(chan time.Time)}

	handler := newEventStream(partsOf(live.source))
	handler.ticker = func() (<-chan time.Time, func()) { return live.ticks, func() {} }
	wrapped := web.AccountMiddleware("operator", withViewer(web.RouteDeps{}, handler))
	live.server = httptest.NewServer(wrapped)
	t.Cleanup(live.close)

	// close ends the stream mid-test through live.response; the cleanup
	// closes the body even when a check below refuses the status. A second
	// Close of a client body answers nil.
	response := live.get(t, scope)
	t.Cleanup(func() { assert.NoError(t, response.Body.Close()) })
	live.response = response
	live.reader = bufio.NewReader(response.Body)
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.Equal(t, "text/event-stream", response.Header.Get("Content-Type"))
	require.Equal(t, frameOpen, live.frame(t), "the stream opens with a comment once it is subscribed")

	return live
}

// get asks the server for the stream of scope.
func (live *liveStream) get(t *testing.T, scope string) *http.Response {
	t.Helper()

	query := url.Values{}
	query.Set(scopeParam, scope)

	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet,
		live.server.URL+EventsPath+"?"+query.Encode(), http.NoBody)
	require.NoError(t, err)

	response, err := live.server.Client().Do(request)
	require.NoError(t, err)

	return response
}

// frame reads the next frame of the stream: every line up to the empty one.
func (live *liveStream) frame(t *testing.T) string {
	t.Helper()

	var frame strings.Builder
	for {
		line, err := live.reader.ReadString('\n')
		require.NoError(t, err, "the stream ended inside a frame: %q", frame.String())

		frame.WriteString(line)
		if line == "\n" {
			return frame.String()
		}
	}
}

// tick makes the stream write what went stale since the last tick.
func (live *liveStream) tick() {
	live.ticks <- time.Time{}
}

// close ends the stream from the browser's side and waits for its handler.
func (live *liveStream) close() {
	if live.response != nil {
		live.response.Body.Close() //nolint:errcheck // the test is over; nothing reads the stream again
	}
	live.server.Close()
}

// publish hands one event of kind about device to the source's feed.
func (live *liveStream) publish(kind EventKind, device string) {
	live.source.feed.Publish(Event{Kind: kind, At: testNow, Devices: []string{device}})
}

// TestEventStreamScopesTheContent publishes changes inside and outside the
// scope of a device page, a group page and the estate page.
//
// VALIDATES: a change of a device inside the scope names the content region
// and the tree; a change outside it names the tree only, which shows every
// device on every page, and leaves the content alone; a task event names
// every region.
// PREVENTS: a device page refetching its content for every change in the
// estate, and a tree that shows a stale state as live.
func TestEventStreamScopesTheContent(t *testing.T) {
	cases := []struct {
		name    string
		scope   string
		device  string
		expects string
	}{
		{"device page, the device itself", pathDevice, edgeLon01, frameTreeContent},
		{"device page, another device", pathDevice, coreAms01, frameTree},
		{"group page, a member", pathGroup, edgeLon02, frameTreeContent},
		{"group page, a device of another group", pathGroup, coreAms01, frameTree},
		{"estate page, any device", pathEstate, coreAms01, frameTreeContent},
		{"task list, any device", "/fleet/tasks/", coreAms01, frameTreeContent},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			live := openStream(t, test.scope)

			live.publish(EventDeviceChanged, test.device)
			live.tick()
			assert.Equal(t, test.expects, live.frame(t))

			live.publish(EventTaskProgressed, "")
			live.tick()
			assert.Equal(t, frameTaskProgress, live.frame(t))
		})
	}
}

// TestEventStreamCoalescesABurst publishes several changes between two
// ticks.
//
// VALIDATES: a burst of events inside one interval is one frame naming each
// stale region once.
// PREVENTS: one refetch per event, which a flapping device would turn into a
// request storm.
func TestEventStreamCoalescesABurst(t *testing.T) {
	live := openStream(t, pathDevice)

	for range 5 {
		live.publish(EventDeviceChanged, edgeLon01)
	}
	live.publish(EventAlarmOpened, coreAms01)
	live.tick()
	assert.Equal(t, frameTreeContent, live.frame(t))

	// Had the burst been written as more than one frame, the next frame
	// read here would be another of them.
	live.publish(EventTaskEnded, "")
	live.tick()
	assert.Equal(t, frameEverything, live.frame(t))
}

// TestEventStreamEndsWithItsBrowser closes a stream from the browser's side.
//
// VALIDATES: a stream whose browser left gives its subscription back.
// PREVENTS: closed pages holding the feed's subscriptions until it refuses
// new ones.
func TestEventStreamEndsWithItsBrowser(t *testing.T) {
	live := openStream(t, pathEstate)

	live.source.feed.mu.Lock()
	open := len(live.source.feed.subscriptions)
	live.source.feed.mu.Unlock()
	require.Equal(t, 1, open)

	// Closing the server waits for the handler, which returns once the
	// request's context ends.
	live.close()

	live.source.feed.mu.Lock()
	left := len(live.source.feed.subscriptions)
	live.source.feed.mu.Unlock()
	assert.Zero(t, left)
}

// TestEventStreamTellsAnEndedPageToFetchAgain ends a stream's subscription
// from the feed's side, which is what the feed does to a subscription that
// falls behind and to every subscription when the source stops.
//
// VALIDATES: a stream whose subscription the feed ended names every region
// before it ends, so the page fetches them again and subscribes anew.
// PREVENTS: a page that lost events showing what it holds as current.
func TestEventStreamTellsAnEndedPageToFetchAgain(t *testing.T) {
	live := openStream(t, pathEstate)

	live.source.feed.Close()

	assert.Equal(t, frameEverything, live.frame(t))

	_, err := live.reader.ReadString('\n')
	assert.ErrorIs(t, err, io.EOF, "the stream ends after it said so")
}

// TestEventStreamRefusals asks for streams that cannot start.
//
// VALIDATES: a scope that names no page answers 400, a group no device is in
// answers 404, and a feed that already serves its maximum answers 503 with
// the data layer's own operator error.
// PREVENTS: an unbounded number of open streams.
func TestEventStreamRefusals(t *testing.T) {
	source := newTestSource()
	stream := newEventStream(partsOf(source))

	bad := getFleet(t, stream, EventsPath+"?scope=/elsewhere/")
	assert.Equal(t, http.StatusBadRequest, bad.Code)

	none := getFleet(t, stream, EventsPath)
	assert.Equal(t, http.StatusBadRequest, none.Code)

	group := getFleet(t, stream, EventsPath+"?scope=/fleet/group/site=mars/dashboard/")
	assert.Equal(t, http.StatusNotFound, group.Code)

	for range EventSubscriptionsMax {
		_, err := source.feed.Subscribe()
		require.NoError(t, err)
	}
	full := getFleet(t, stream, EventsPath+"?scope="+pathEstate)
	assert.Equal(t, http.StatusServiceUnavailable, full.Code)
	requireRefusalText(t, full.Body.String())
}

// unreachableDevicesSource is the test estate whose device list the data
// layer cannot answer, with the error err.
type unreachableDevicesSource struct {
	*testSource
	err error
}

func (source *unreachableDevicesSource) Devices(context.Context) ([]Device, error) {
	return nil, source.err
}

// TestEventStreamScopeFailureIsNeverASuccess asks for the stream of a group
// while the data layer cannot list the devices.
//
// VALIDATES: a scope the data layer could not build answers 503 for every
// failure a page shows under a success status (offline, relay refused,
// unsupported, deadline), and 503 for a failed source, each with the
// operator error.
// PREVENTS: a text refusal under 200, which an EventSource reads as a stream
// that says nothing.
func TestEventStreamScopeFailureIsNeverASuccess(t *testing.T) {
	failures := []error{ErrDeviceOffline, ErrRelayRefused, ErrViewUnsupported, ErrDeadline, errors.New("the store is gone")}
	for _, failure := range failures {
		source := &unreachableDevicesSource{testSource: newTestSource(),
			err: opererr.Wrap(failure, "The device list is not available.", "The test source refuses it.", "ask again later")}
		stream := newEventStream(partsOf(source))

		refused := getFleet(t, stream, EventsPath+"?scope="+pathGroup)
		assert.Equal(t, http.StatusServiceUnavailable, refused.Code, "failure %v", failure)
		requireRefusalText(t, refused.Body.String())
	}
}

// requireRefusalText asserts that an answer is an operator error: it ends
// with the line that names the fix.
func requireRefusalText(t *testing.T, body string) {
	t.Helper()

	lines := strings.Split(strings.TrimSpace(body), "\n")
	require.NotEmpty(t, lines)
	assert.True(t, strings.HasPrefix(lines[len(lines)-1], "fix: "), "the last line names the fix, got %q", lines[len(lines)-1])
}

// TestEventScopeFollowsAGroupThatChanges changes which devices a group
// holds while a stream follows it.
//
// VALIDATES: a change of a device outside a group makes the group's content
// stale when the device joined the group since, and only then.
// PREVENTS: a group page that never learns of a device that moved into it.
func TestEventScopeFollowsAGroupThatChanges(t *testing.T) {
	ctx := context.Background()
	source := newTestSource()
	path := []GroupLevel{{Key: "site", Value: "lon"}}

	scope, err := newEventScope(ctx, partsOf(source), Address{Kind: ObjectGroup, Group: path, Tab: TabDashboard})
	require.NoError(t, err)

	assert.Equal(t, regionTree, scope.stale(Event{Kind: EventDeviceChanged, Devices: []string{coreAms01}}))
	assert.Zero(t, scope.settle(ctx, partsOf(source)), "the group holds the devices it held")
	assert.Zero(t, scope.settle(ctx, partsOf(source)), "with no change outside the group nothing is read again")

	// The stream believed the group smaller than it is: a device outside
	// its members changed, and reading the group again finds it inside.
	delete(scope.members, coreLon01)
	assert.Equal(t, regionTree, scope.stale(Event{Kind: EventDeviceChanged, Devices: []string{coreLon01}}))
	assert.Equal(t, regionContent, scope.settle(ctx, partsOf(source)))
	assert.Contains(t, scope.members, coreLon01)
}

// stepScript is a Stepper over a fixed script of events. Past its end it
// refuses, as a source that stopped does.
type stepScript struct {
	events []Event
	held   bool
}

func (script *stepScript) Hold() {
	script.held = true
}

func (script *stepScript) Step() (Event, error) {
	if len(script.events) == 0 {
		return Event{}, opererr.Wrap(ErrFeedClosed, "The script has stopped.",
			"It holds no more events, so nothing was published.", "restart the review build")
	}

	next := script.events[0]
	script.events = script.events[1:]

	return next, nil
}

// TestStepRouteAnswersHtmxAToast posts to the step and hold routes as htmx
// does, from the states page.
//
// VALIDATES: asked by htmx, the step route answers the event's line and an
// out-of-band toast naming it, and the hold route a toast saying the script
// is held.
// PREVENTS: a states page whose controls change the estate with nothing on
// the page saying so.
func TestStepRouteAnswersHtmxAToast(t *testing.T) {
	script := &stepScript{events: []Event{{Kind: EventDeviceChanged, Devices: []string{edgeLon01}}}}

	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, stepPath, http.NoBody)
	request.Header.Set(headerHTMXRequest, htmxTrue)
	stepped := httptest.NewRecorder()
	newStepHandler(script).ServeHTTP(stepped, request)

	assert.Equal(t, http.StatusOK, stepped.Code)
	assert.Contains(t, stepped.Header().Get("Content-Type"), "text/html")
	assert.Contains(t, stepped.Body.String(), "device-changed "+edgeLon01)
	assert.Contains(t, stepped.Body.String(), "hx-swap-oob")
	assert.Contains(t, stepped.Body.String(), "The sample script published device-changed "+edgeLon01+".")

	request = httptest.NewRequestWithContext(t.Context(), http.MethodPost, holdPath, http.NoBody)
	request.Header.Set(headerHTMXRequest, htmxTrue)
	held := httptest.NewRecorder()
	newHoldHandler(script).ServeHTTP(held, request)

	assert.Contains(t, held.Body.String(), "The sample script is held.")
	assert.True(t, script.held)
}

// TestStepRouteAdvancesTheScript posts to the prototype-only step route.
//
// VALIDATES: each step request advances the script by one event and names
// the event it published; a script that stopped answers its operator error;
// the hold request holds the script and changes nothing else.
// PREVENTS: a browser test that waits on the wall clock for the estate to
// change.
func TestStepRouteAdvancesTheScript(t *testing.T) {
	script := &stepScript{events: []Event{
		{Kind: EventDeviceChanged, Devices: []string{edgeLon01}},
		{Kind: EventTaskEnded},
	}}
	handler := newStepHandler(script)

	post := func() *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodPost, stepPath, http.NoBody))

		return recorder
	}

	first := post()
	assert.Equal(t, http.StatusOK, first.Code)
	assert.Equal(t, "device-changed "+edgeLon01+"\n", first.Body.String())

	second := post()
	assert.Equal(t, http.StatusOK, second.Code)
	assert.Equal(t, "task-ended\n", second.Body.String())

	stopped := post()
	assert.Equal(t, http.StatusServiceUnavailable, stopped.Code)
	requireRefusalText(t, stopped.Body.String())

	require.False(t, script.held)
	held := httptest.NewRecorder()
	newHoldHandler(script).ServeHTTP(held, httptest.NewRequestWithContext(t.Context(), http.MethodPost, holdPath, http.NoBody))
	assert.Equal(t, http.StatusOK, held.Code)
	assert.Equal(t, holdAnswer, held.Body.String())
	assert.True(t, script.held, "the hold route takes the script away from its timer")
}

// visibleTestSource wraps testSource with EventVisibility so stream filtering
// tests exercise visible-only, relabeled/revoked, and hub-scope rules.
type visibleTestSource struct {
	*testSource
	mu       sync.Mutex
	seq      uint64
	seqErr   error
	visErr   error
	readable map[string]map[string]struct{}
	hubScope map[string]bool
	visCalls atomic.Int64
}

func newVisibleTestSource() *visibleTestSource {
	return &visibleTestSource{
		testSource: newTestSource(),
		readable:   make(map[string]map[string]struct{}),
		hubScope:   make(map[string]bool),
	}
}

func (s *visibleTestSource) setReadable(user string, devices ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := make(map[string]struct{}, len(devices))
	for _, d := range devices {
		m[d] = struct{}{}
	}
	s.readable[user] = m
	s.seq++
}

func (s *visibleTestSource) setHubScope(user string, allow bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hubScope[user] = allow
	s.seq++
}

func (s *visibleTestSource) RegistryChangeSeq() (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seqErr != nil {
		return 0, s.seqErr
	}
	return s.seq, nil
}

func (s *visibleTestSource) ReadableDevices(identity plugin.CallerIdentity) (map[string]struct{}, bool, error) {
	s.visCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.visErr != nil {
		return nil, false, s.visErr
	}
	m := make(map[string]struct{}, len(s.readable[identity.Username]))
	for k := range s.readable[identity.Username] {
		m[k] = struct{}{}
	}
	return m, s.hubScope[identity.Username], nil
}

func openCustomStream(
	t *testing.T,
	parts *Parts,
	wrap func(http.Handler) http.Handler,
	clock func() time.Time,
) *liveStream {
	t.Helper()
	ticks := make(chan time.Time)
	handler := newEventStream(parts)
	handler.ticker = func() (<-chan time.Time, func()) { return ticks, func() {} }
	if clock != nil {
		handler.clock = clock
	}
	live := &liveStream{ticks: ticks}
	live.server = httptest.NewServer(wrap(handler))
	t.Cleanup(live.close)

	resp := live.get(t, pathEstate)
	t.Cleanup(func() { assert.NoError(t, resp.Body.Close()) })
	live.response = resp
	live.reader = bufio.NewReader(resp.Body)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, frameOpen, live.frame(t))
	return live
}

// TestEventStreamCarriesOnlyVisibleDevices validates AC-6: changes on a
// forbidden device or a task over forbidden devices emit no frame at all, while
// an allowed device change or task targeting an allowed device emits stale regions.
func TestEventStreamCarriesOnlyVisibleDevices(t *testing.T) {
	src := newVisibleTestSource()
	src.setReadable("west-op", edgeLon01)

	parts := partsOf(src.testSource)
	parts.EventPart = src
	wrap := func(next http.Handler) http.Handler {
		return web.AccountMiddleware("west-op", withViewer(web.RouteDeps{}, next))
	}

	live := openCustomStream(t, parts, wrap, nil)

	// Forbidden device and forbidden task produce no stale frame (only heartbeat after 20 ticks).
	src.feed.Publish(Event{Kind: EventDeviceChanged, At: testNow, Devices: []string{coreAms01}})
	src.feed.Publish(Event{Kind: EventTaskCreated, At: testNow, Devices: []string{coreAms01}, Subject: "T-1"})
	for range eventHeartbeatTicks {
		live.tick()
	}
	assert.Equal(t, frameHeartbeat, live.frame(t), "forbidden device and task events must never emit stale frames")

	// Allowed device emits tree,content; task targeting mixed allowed + forbidden emits all regions.
	src.feed.Publish(Event{Kind: EventDeviceChanged, At: testNow, Devices: []string{edgeLon01, coreAms01}})
	live.tick()
	assert.Equal(t, frameTreeContent, live.frame(t))

	src.feed.Publish(Event{Kind: EventTaskEnded, At: testNow, Devices: []string{coreAms01, edgeLon01}, Subject: "T-2"})
	live.tick()
	assert.Equal(t, frameEverything, live.frame(t))

	// Revoking right: the old readable set lets the final tick mark tree,content stale so the row leaves,
	// then subsequent events on edgeLon01 are dropped completely.
	src.setReadable("west-op")
	live.tick()
	assert.Equal(t, frameTreeContent, live.frame(t))

	src.feed.Publish(Event{Kind: EventDeviceChanged, At: testNow, Devices: []string{edgeLon01}})
	for range eventHeartbeatTicks {
		live.tick()
	}
	assert.Equal(t, frameHeartbeat, live.frame(t))
}

type streamTestAuthorizer struct {
	calls atomic.Int64
	allow func(command string) bool
}

func (a *streamTestAuthorizer) Authorize(_, _, command string, _ bool) bool {
	a.calls.Add(1)
	return a.allow(command)
}

// TestEventStreamFollowsRightsAndSession validates AC-21 and stream termination
// rules: revoked login validity ends the stream, uncheckable logins end after
// 15 minutes, revoked show fleet devices ends the stream, revoked show fleet
// alarm marks stale once and drops alarms while keeping the stream open.
func TestEventStreamFollowsRightsAndSession(t *testing.T) {
	// 1. Checkable login invalidated -> stream ends with EOF without sending a frame.
	src := newVisibleTestSource()
	src.setReadable("alice", edgeLon01)
	parts := partsOf(src.testSource)
	parts.EventPart = src

	var valid atomic.Bool
	valid.Store(true)
	wrapValid := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := web.WithLoginChecker(r.Context(), func() web.LoginValidity {
				if valid.Load() {
					return web.LoginValidityValid
				}
				return web.LoginValidityInvalid
			})
			web.AccountMiddleware("alice", withViewer(web.RouteDeps{}, next)).ServeHTTP(w, r.WithContext(ctx))
		})
	}
	live := openCustomStream(t, parts, wrapValid, nil)
	valid.Store(false)
	live.tick()
	_, err := live.reader.ReadString('\n')
	assert.ErrorIs(t, err, io.EOF, "invalidated login ends the stream")

	// 2. Uncheckable login ends after 15 minutes (eventUncheckableLifetime).
	now := testNow
	var clockMu sync.Mutex
	clock := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	wrapUncheckable := func(next http.Handler) http.Handler {
		return web.AccountMiddleware("alice", withViewer(web.RouteDeps{}, next))
	}
	liveUncheck := openCustomStream(t, parts, wrapUncheckable, clock)
	clockMu.Lock()
	now = now.Add(14*time.Minute + 59*time.Second)
	clockMu.Unlock()
	src.feed.Publish(Event{Kind: EventDeviceChanged, At: testNow, Devices: []string{edgeLon01}})
	liveUncheck.tick()
	assert.Equal(t, frameTreeContent, liveUncheck.frame(t))

	clockMu.Lock()
	now = now.Add(time.Second)
	clockMu.Unlock()
	liveUncheck.tick()
	_, err = liveUncheck.reader.ReadString('\n')
	assert.ErrorIs(t, err, io.EOF, "uncheckable stream ends at 15 minutes")

	// 3. Standing right to show fleet alarm refused -> marks stale once, drops alarms, keeps device events.
	//    Standing right to show fleet devices refused -> ends the stream.
	var allowDevices, allowAlarm atomic.Bool
	allowDevices.Store(true)
	allowAlarm.Store(true)
	auth := &streamTestAuthorizer{allow: func(cmd string) bool {
		if cmd == streamCmdDevices {
			return allowDevices.Load()
		}
		if cmd == streamCmdAlarm {
			return allowAlarm.Load()
		}
		return true
	}}

	now = testNow
	wrapAuth := func(next http.Handler) http.Handler {
		return web.AccountMiddleware("alice", withViewer(web.RouteDeps{Authorizer: auth}, next))
	}
	liveAuth := openCustomStream(t, parts, wrapAuth, clock)

	allowAlarm.Store(false)
	aaa.NotifyLoginChanged()
	liveAuth.tick()
	assert.Equal(t, frameTreeContent, liveAuth.frame(t), "alarm right refusal triggers one stale refresh")

	// Alarm event is now dropped; device event still arrives.
	src.feed.Publish(Event{Kind: EventAlarmOpened, At: testNow, Devices: []string{edgeLon01}, Subject: "A-1"})
	for range eventHeartbeatTicks {
		liveAuth.tick()
	}
	assert.Equal(t, frameHeartbeat, liveAuth.frame(t), "alarm events are dropped once alarm right is refused")

	src.feed.Publish(Event{Kind: EventDeviceChanged, At: testNow, Devices: []string{edgeLon01}})
	liveAuth.tick()
	assert.Equal(t, frameTreeContent, liveAuth.frame(t))

	// Refusing devices right ends stream.
	allowDevices.Store(false)
	aaa.NotifyLoginChanged()
	liveAuth.tick()
	_, err = liveAuth.reader.ReadString('\n')
	assert.ErrorIs(t, err, io.EOF)
}

// TestEventStreamAsksNoServerEachSecond validates AC-31: over ten simulated
// minutes of 600 one-second ticks, the stream checks the authorizer at open and
// at most once per 5 minutes for each of its two commands (6 calls total, zero
// ReadableDevices re-queries when neither LoginChangeCount nor RegistryChangeSeq
// changed), then ends immediately on the first check after access is revoked.
func TestEventStreamAsksNoServerEachSecond(t *testing.T) {
	src := newVisibleTestSource()
	src.setReadable("tacacs-op", edgeLon01)
	parts := partsOf(src.testSource)
	parts.EventPart = src

	var allow atomic.Bool
	allow.Store(true)
	auth := &streamTestAuthorizer{allow: func(string) bool {
		return allow.Load()
	}}

	now := testNow
	var clockMu sync.Mutex
	clock := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	wrap := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := web.WithLoginChecker(r.Context(), func() web.LoginValidity { return web.LoginValidityValid })
			web.AccountMiddleware("tacacs-op", withViewer(web.RouteDeps{Authorizer: auth}, next)).ServeHTTP(w, r.WithContext(ctx))
		})
	}
	live := openCustomStream(t, parts, wrap, clock)

	assert.Equal(t, int64(2), auth.calls.Load(), "asked both rights once on open")
	assert.Equal(t, int64(1), src.visCalls.Load(), "built readable set once on open")

	// Simulate 10 minutes with one event each second.
	for i := 1; i <= 600; i++ {
		clockMu.Lock()
		now = now.Add(time.Second)
		clockMu.Unlock()
		src.feed.Publish(Event{Kind: EventDeviceChanged, At: testNow, Devices: []string{edgeLon01}})
		live.tick()
		assert.Equal(t, frameTreeContent, live.frame(t), "tick %d", i)
	}

	assert.Equal(t, int64(6), auth.calls.Load(), "at most 2 checks at 0m, 5m, 10m = 6 total across 600s")
	assert.Equal(t, int64(1), src.visCalls.Load(), "readable devices never rebuilt while seq unchanged")

	// Revoke permission on remote server, advance to next 5m boundary -> ends immediately.
	allow.Store(false)
	clockMu.Lock()
	now = now.Add(aaa.StandingRightMaxAge)
	clockMu.Unlock()
	live.tick()
	_, err := live.reader.ReadString('\n')
	assert.ErrorIs(t, err, io.EOF, "stream ends on first check after 5-minute TTL")
	assert.Equal(t, int64(7), auth.calls.Load())
	var _ = authz.Allow
}

// TestHubAlarmsReachOnlyHubReaders validates AC-27 (stream frame cases): a
// hub-scope alarm event reaches a viewer with hubScope=true and is completely
// dropped (no frame emitted) for a viewer who can read every declared device
// but does not hold hubScope.
func TestHubAlarmsReachOnlyHubReaders(t *testing.T) {
	src := newVisibleTestSource()
	src.setReadable("hub-reader", edgeLon01)
	src.setHubScope("hub-reader", true)
	src.setReadable("dev-only-reader", edgeLon01)
	src.setHubScope("dev-only-reader", false)

	parts := partsOf(src.testSource)
	parts.EventPart = src

	hubLive := openCustomStream(t, parts, func(next http.Handler) http.Handler {
		return web.AccountMiddleware("hub-reader", withViewer(web.RouteDeps{}, next))
	}, nil)
	devLive := openCustomStream(t, parts, func(next http.Handler) http.Handler {
		return web.AccountMiddleware("dev-only-reader", withViewer(web.RouteDeps{}, next))
	}, nil)

	src.feed.Publish(Event{Kind: EventAlarmOpened, At: testNow, HubScope: true, Subject: "history-full"})
	hubLive.tick()
	assert.Equal(t, frameTreeContentNotify, hubLive.frame(t))

	for range eventHeartbeatTicks {
		devLive.tick()
	}
	assert.Equal(t, frameHeartbeat, devLive.frame(t), "device-only viewer gets no frame for hub-scope alarm")

	t.Run("toast", func(t *testing.T) {
		notifySrc := newNotifyVisibleTestSource(src)
		notifyParts := partsOf(src.testSource)
		notifyParts.EventPart = notifySrc
		notifyRoutes := NewRoutes(notifyParts, "hub-reader")

		cursor := extractCursor(t, notifyRoutes)
		notifySrc.push(NotificationItem{
			ToastID:   "toast-hub-1",
			Kind:      NotificationAlarmShown,
			At:        testNow,
			AlarmID:   "A-hub-1",
			AlarmKind: "history-full",
			HubScope:  true,
			Summary:   "History store full",
			Detail:    "Sample hub history reached capacity.",
		})

		hubRec := getFleet(t, notifyRoutes, "/fleet/fragment/notifications/estate/dashboard/?item="+url.QueryEscape(cursor))
		require.Equal(t, http.StatusOK, hubRec.Code)
		assert.Contains(t, hubRec.Body.String(), "History store full")

		devRoutes := NewRoutes(notifyParts, "dev-only-reader")
		devCursor := extractCursor(t, devRoutes)
		notifySrc.push(NotificationItem{
			ToastID:   "toast-hub-2",
			Kind:      NotificationAlarmShown,
			At:        testNow,
			AlarmID:   "A-hub-2",
			AlarmKind: "history-full",
			HubScope:  true,
			Summary:   "History store hidden from device reader",
		})
		devRec := getFleet(t, devRoutes, "/fleet/fragment/notifications/estate/dashboard/?item="+url.QueryEscape(devCursor))
		require.Equal(t, http.StatusOK, devRec.Code)
		assert.NotContains(t, devRec.Body.String(), "History store hidden from device reader")
		assert.NotContains(t, devRec.Body.String(), "data-fleet-toast")
	})

	t.Run("table and card", func(t *testing.T) {
		scopedSrc := &hubAlarmScopedSource{visibleTestSource: src}
		scopedParts := partsOf(src.testSource)
		scopedParts.ActivityPart = scopedSrc

		hubRoutes := NewRoutes(scopedParts, "hub-reader")
		estateTab := getFleet(t, hubRoutes, "/fleet/fragment/content/estate/alarms/")
		require.Equal(t, http.StatusOK, estateTab.Code)
		assert.Contains(t, estateTab.Body.String(), "History store full")
		assert.Contains(t, estateTab.Body.String(), "This hub")
		assert.Contains(t, estateTab.Body.String(), "2 open")

		estateCard := getFleet(t, hubRoutes, "/fleet/fragment/dashboard-card/estate/dashboard/?item=alarms")
		require.Equal(t, http.StatusOK, estateCard.Code)
		assert.Contains(t, estateCard.Body.String(), "History store full")
		assert.Contains(t, estateCard.Body.String(), "This hub")

		// Hub-wide alarms never appear on group or device Alarms tabs or cards.
		groupTab := getFleet(t, hubRoutes, "/fleet/fragment/content/group/site=lon/alarms/")
		require.Equal(t, http.StatusOK, groupTab.Code)
		assert.NotContains(t, groupTab.Body.String(), "History store full")
		assert.NotContains(t, groupTab.Body.String(), "This hub")

		deviceTab := getFleet(t, hubRoutes, "/fleet/fragment/content/device/"+edgeLon01+"/alarms/")
		require.Equal(t, http.StatusOK, deviceTab.Code)
		assert.NotContains(t, deviceTab.Body.String(), "History store full")
		assert.NotContains(t, deviceTab.Body.String(), "This hub")

		// Device-only viewer never sees the hub-wide alarm on estate Alarms tab or card.
		devRoutes := NewRoutes(scopedParts, "dev-only-reader")
		devEstateTab := getFleet(t, devRoutes, "/fleet/fragment/content/estate/alarms/")
		require.Equal(t, http.StatusOK, devEstateTab.Code)
		assert.NotContains(t, devEstateTab.Body.String(), "History store full")
		assert.NotContains(t, devEstateTab.Body.String(), "This hub")
		assert.Contains(t, devEstateTab.Body.String(), "1 open")

		devEstateCard := getFleet(t, devRoutes, "/fleet/fragment/dashboard-card/estate/dashboard/?item=alarms")
		require.Equal(t, http.StatusOK, devEstateCard.Code)
		assert.NotContains(t, devEstateCard.Body.String(), "History store full")
		assert.NotContains(t, devEstateCard.Body.String(), "This hub")
	})
}

type hubAlarmScopedSource struct {
	*visibleTestSource
}

func (s *hubAlarmScopedSource) Alarms(ctx context.Context, _ string) (AlarmPage, error) {
	viewer, err := ViewerOf(ctx)
	if err != nil {
		return AlarmPage{}, err
	}
	_, hubScope, err := s.ReadableDevices(viewer.Identity())
	if err != nil {
		return AlarmPage{}, err
	}
	alarms := []Alarm{
		{
			ID:       "A-dev-1",
			Kind:     "component-down",
			Severity: AlarmSeverityWarning,
			Device:   edgeLon01,
			Summary:  "Component bgp degraded",
			Since:    testNow.Add(-2 * time.Minute),
		},
	}
	if hubScope {
		alarms = append([]Alarm{{
			ID:       "A-hub-1",
			Kind:     "history-full",
			Severity: AlarmSeverityCritical,
			Summary:  "History store full",
			Since:    testNow.Add(-5 * time.Minute),
		}}, alarms...)
	}
	return AlarmPage{Alarms: alarms, Total: len(alarms), Shown: len(alarms)}, nil
}

// TestStreamMaximum validates AC-28 and live-streams limits: 0 refuses at once,
// maximum admits up to limit, one more refuses 503, lowering max leaves existing
// open streams running, and an account's 17th stream gets 503 while a second
// account still opens a stream.
func TestStreamMaximum(t *testing.T) {
	var feed Feed

	// 0 limit refuses immediately.
	_, err := feed.SubscribeAccountWithLimit("alice", 0)
	requireRefusal(t, err, ErrStreamsFull)

	// One account opens up to EventAccountSubscriptionsMax (16) streams; 17th gets ErrStreamsFull,
	// while bob can still open a stream because hub limit (64) is not reached.
	aliceSubs := make([]*Subscription, 0, EventAccountSubscriptionsMax)
	for range EventAccountSubscriptionsMax {
		sub, subErr := feed.SubscribeAccountWithLimit("alice", EventSubscriptionsMax)
		require.NoError(t, subErr)
		aliceSubs = append(aliceSubs, sub)
	}
	_, err = feed.SubscribeAccountWithLimit("alice", EventSubscriptionsMax)
	requireRefusal(t, err, ErrStreamsFull)

	bobSub, err := feed.SubscribeAccountWithLimit("bob", EventSubscriptionsMax)
	require.NoError(t, err)

	// Closing one of alice's streams lets alice open another; lowering hub limit
	// below active count keeps existing subscriptions open until closed.
	aliceSubs[0].Close()
	reopened, err := feed.SubscribeAccountWithLimit("alice", EventSubscriptionsMax)
	require.NoError(t, err)

	_, err = feed.SubscribeAccountWithLimit("carol", 4)
	requireRefusal(t, err, ErrStreamsFull)

	// Verify HTTP handler turns per-account 17th refusal into 503.
	handler := newEventStream(partsOf(&accountFeedSource{testSource: newTestSource(), feed: &feed}))
	wrapped := web.AccountMiddleware("alice", withViewer(web.RouteDeps{}, handler))
	resp := getFleet(t, wrapped, EventsPath+"?scope="+pathEstate)
	assert.Equal(t, http.StatusServiceUnavailable, resp.Code)
	requireRefusalText(t, resp.Body.String())

	reopened.Close()
	bobSub.Close()
	for _, s := range aliceSubs[1:] {
		s.Close()
	}
}

type accountFeedSource struct {
	*testSource
	feed *Feed
}

func (s *accountFeedSource) Subscribe(ctx context.Context) (*Subscription, error) {
	viewer, err := ViewerOf(ctx)
	if err != nil {
		return nil, err
	}
	return s.feed.SubscribeForAccount(viewer.Identity().Username)
}
