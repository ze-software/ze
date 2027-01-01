package fleetui

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/core/opererr"
)

// The two accounts of the tests, and the one command their parts run.
const (
	viewerFirst   = "first-operator"
	viewerSecond  = "second-operator"
	viewerCommand = "show fleet devices"
	// viewerDeviceField is where viewerHub answers the caller's device.
	viewerDeviceField = "device"
	// viewerDevicePrefix opens the name of every device viewerHub answers.
	viewerDevicePrefix = "only-for-"
)

// viewerDevice is the name of the one device account may read.
func viewerDevice(account string) string {
	return viewerDevicePrefix + account
}

// viewerAddr is the remote address the tests give account.
func viewerAddr(account string) string {
	return account + ".example:4242"
}

// namedAuthorizer is an authorizer the tests tell from another by its name.
type namedAuthorizer string

func (namedAuthorizer) Authorize(_, _, _ string, _ bool) bool { return true }

// viewerCall is one command the hub of a test was asked to run.
type viewerCall struct {
	caller plugin.CallerIdentity
	line   string
}

// viewerHub stands in for the hub's dispatcher: it answers the caller the one
// device their account may read, and keeps what it was asked. Safe for
// concurrent use.
type viewerHub struct {
	mu    sync.Mutex
	calls []viewerCall
}

func (hub *viewerHub) dispatch(_ context.Context, caller plugin.CallerIdentity, line string) (*plugin.Response, error) {
	hub.mu.Lock()
	hub.calls = append(hub.calls, viewerCall{caller: caller, line: line})
	hub.mu.Unlock()

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{viewerDeviceField: viewerDevice(caller.Username)},
	}, nil
}

// taken answers the calls so far, and forgets them.
func (hub *viewerHub) taken() []viewerCall {
	hub.mu.Lock()
	defer hub.mu.Unlock()

	calls := hub.calls
	hub.calls = nil

	return calls
}

// viewerSource is a source whose devices, audit trail, console and event
// stream belong to the viewer, as those of a real part do. It holds no account
// and no dispatcher. It is a Stepper, so every fleet route mounts over it.
type viewerSource struct {
	*dashboardTestSource
}

// device asks the hub, as the viewer, for the one device they may read.
func (viewerSource) device(ctx context.Context) (string, error) {
	viewer, err := ViewerOf(ctx)
	if err != nil {
		return "", err
	}

	response, err := viewer.Dispatch(ctx, viewerCommand)
	if err != nil {
		return "", err
	}

	// A failed command can arrive with no error, so the status is judged too.
	if response.Status == plugin.StatusError {
		return "", opererr.Wrap(errors.New(response.Error), "The hub could not list the devices.",
			"The command behind this view failed, so no device is shown.", "ze show doctor")
	}

	rows, held := response.Data.(plugin.Map)
	if !held {
		return "", errors.New("the test hub answered no map")
	}
	name, held := rows[viewerDeviceField].(string)
	if !held {
		return "", errors.New("the test hub answered no device")
	}

	return name, nil
}

func (source viewerSource) Devices(ctx context.Context) ([]Device, error) {
	name, err := source.device(ctx)
	if err != nil {
		return nil, err
	}

	return []Device{testConnected(name, "1.4.2", 10, 10, "site=lon", "role=edge")}, nil
}

func (source viewerSource) AuditEntries(ctx context.Context, _ AuditQuery) (AuditPage, error) {
	name, err := source.device(ctx)
	if err != nil {
		return AuditPage{}, err
	}

	return AuditPage{Entries: []AuditEntry{{ID: "e1", At: testNow, Actor: "hub", Event: "label", Target: name, Devices: 1}}}, nil
}

func (source viewerSource) Console(ctx context.Context, _, _ string) (ConsoleAnswer, error) {
	name, err := source.device(ctx)
	if err != nil {
		return ConsoleAnswer{}, err
	}

	return ConsoleAnswer{Output: "answered by " + name}, nil
}

// Subscribe answers a subscription its feed has already ended, so a stream
// opens, says that every region is stale, and returns.
func (source viewerSource) Subscribe(ctx context.Context) (*Subscription, error) {
	if _, err := source.device(ctx); err != nil {
		return nil, err
	}

	feed := &Feed{}
	subscription, err := feed.Subscribe()
	feed.Close()

	return subscription, err
}

func (viewerSource) Step() (Event, error) { return Event{Kind: EventRegistryChanged}, nil }

func (viewerSource) Hold() {}

// viewerRequest answers the request a test sends to the fleet route pattern as
// account: one that is answered when the account may read its own device.
func viewerRequest(t *testing.T, pattern, account string) *http.Request {
	t.Helper()

	table := Address{Kind: ObjectEstate, Tab: devicesTab}
	form := url.Values{}
	var target string

	switch pattern {
	case shellPattern:
		target = table.String()
	case fragmentPattern:
		target = FragmentLink(fragmentContent, table, "")
	case eventsPattern:
		target = EventsPath + "?" + url.Values{scopeParam: {pathDashboardGroup}}.Encode()
	case auditExportPattern:
		target = AuditExportPath + "?" + url.Values{paramFormat: {auditFormatCSV}}.Encode()
	case actionPattern:
		target = devicesActionAddress(table)
		form.Set(devicesFieldAction, devicesActionDiagnostic)
		form.Set(devicesFieldTool, "system-version")
	case consolePattern:
		target = consolePath + viewerDevice(account) + "/"
		form.Set(consoleField, "show version")
	case assetsPattern:
		target = fleetAssetsPath + "fleet.js"
	case stepPattern:
		target = stepPath
	case holdPattern:
		target = holdPath
	default:
		require.Fail(t, "a fleet route has no request here", "%s: add one, so its viewer is tested", pattern)
	}

	method, _, _ := strings.Cut(pattern, " ")
	request := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(form.Encode()))
	request.RemoteAddr = viewerAddr(account)
	if method == http.MethodPost {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	return request
}

// requireViewerRefusal fails the test unless err is the operator error of a
// request with no account.
func requireViewerRefusal(t *testing.T, err error) {
	t.Helper()

	require.ErrorIs(t, err, ErrUnauthorized)
	var refusal *opererr.Error
	require.ErrorAs(t, err, &refusal)
	require.Equal(t, FailureUnauthorized, FailureOf(err))
}

// builtRoutes registers source as every part of the build and answers the
// handler of each fleet route, built once over deps as the hub builds it. The
// test MUST NOT run in parallel with another that uses the build's slots.
func builtRoutes(t *testing.T, source everyPart, deps web.RouteDeps) map[string]http.Handler {
	t.Helper()

	borrowBuildParts(t)
	for _, register := range partRegistrations {
		register(source)
	}

	handlers := make(map[string]http.Handler, len(fleetPatterns))
	for _, route := range fleetRoutes() {
		require.True(t, route.Enabled(), "%s must mount over every part", route.Pattern)
		handlers[route.Pattern] = route.Build(deps)
	}
	require.Len(t, handlers, len(fleetPatterns))

	return handlers
}

// TestPartWithoutViewerRefuses asks a part directly with a context that holds
// no viewer. Then it asks every fleet route the hub builds, with no account and
// with an empty one, and every route of NewRoutes with an empty one.
//
// VALIDATES: a part asked without a viewer answers an operator error wrapping
// ErrUnauthorized and no device. Every fleet route refuses a request with no
// account with 403, and neither a part nor the hub is asked.
// PREVENTS: an answer under an empty identity, which the hub could judge as a
// caller who may read every device.
func TestPartWithoutViewerRefuses(t *testing.T) {
	hub := &viewerHub{}
	source := viewerSource{dashboardTestSource: newDashboardSource()}

	t.Run("a part asked with no viewer", func(t *testing.T) {
		viewer, err := ViewerOf(t.Context())
		requireViewerRefusal(t, err)
		assert.Nil(t, viewer)

		devices, err := source.Devices(t.Context())
		requireViewerRefusal(t, err)
		assert.Empty(t, devices)
	})

	refused := func(t *testing.T, pattern string, handler http.Handler) {
		t.Helper()

		answer := httptest.NewRecorder()
		handler.ServeHTTP(answer, viewerRequest(t, pattern, ""))

		assert.Equal(t, http.StatusForbidden, answer.Code, "%s", pattern)
		assert.Contains(t, answer.Body.String(), "This fleet request carries no account.", "%s", pattern)
		assert.NotContains(t, answer.Body.String(), viewerDevicePrefix, "%s", pattern)
	}

	t.Run("the routes of the hub", func(t *testing.T) {
		deps := web.RouteDeps{Dispatch: hub.dispatch, Authorizer: namedAuthorizer("hub")}
		for pattern, handler := range builtRoutes(t, source, deps) {
			refused(t, pattern, handler)
			refused(t, pattern, web.AccountMiddleware("", handler))
		}
	})

	t.Run("NewRoutes", func(t *testing.T) {
		routes := NewRoutes(partsOf(source), "")
		for _, pattern := range fleetPatterns {
			refused(t, pattern, routes)
		}
	})

	assert.Empty(t, hub.taken(), "a refused request must not reach the hub")
}

// TestOnePartServesTwoAccounts builds the fleet routes once, as the hub does,
// and asks each one for two accounts at the same time. One account brings the
// authorizer of its session, the other falls back to the hub's.
//
// VALIDATES: through a page, a fragment, the event stream of a group, an
// action, the console and the audit export, one registered part answers each
// account its own device. The hub is asked under the account, the address and
// the authorizer of the request that asks, and never under another's.
// PREVENTS: a viewer fixed when the route is built, which would answer every
// account with what the first one may read.
func TestOnePartServesTwoAccounts(t *testing.T) {
	const (
		session = namedAuthorizer("session")
		live    = namedAuthorizer("hub")
		rounds  = 8
	)
	authorizers := map[string]plugin.Authorizer{viewerFirst: session, viewerSecond: live}
	others := map[string]string{viewerFirst: viewerSecond, viewerSecond: viewerFirst}

	hub := &viewerHub{}
	handlers := builtRoutes(t, viewerSource{dashboardTestSource: newDashboardSource()},
		web.RouteDeps{Dispatch: hub.dispatch, Authorizer: live})

	// The routes whose answer carries the account's own device by name. The
	// stream names regions only, and the action's toast its targets.
	named := []string{shellPattern, fragmentPattern, consolePattern, auditExportPattern}

	for _, pattern := range append([]string{eventsPattern, actionPattern}, named...) {
		t.Run(pattern, func(t *testing.T) {
			type exchange struct {
				account string
				request *http.Request
				answer  *httptest.ResponseRecorder
			}
			var exchanges []exchange
			for range rounds {
				for account := range authorizers {
					request := viewerRequest(t, pattern, account)
					if account == viewerFirst {
						request = request.WithContext(plugin.WithCallerAuthorizer(request.Context(), session))
					}
					exchanges = append(exchanges, exchange{account, request, httptest.NewRecorder()})
				}
			}

			var wg sync.WaitGroup
			for _, each := range exchanges {
				wg.Go(func() {
					web.AccountMiddleware(each.account, handlers[pattern]).ServeHTTP(each.answer, each.request)
				})
			}
			wg.Wait()

			for _, each := range exchanges {
				body := each.answer.Body.String()
				require.Equal(t, http.StatusOK, each.answer.Code, "%s: %s", each.account, body)
				assert.NotContains(t, body, viewerDevice(others[each.account]), "%s reads another account's device", each.account)
			}
			for _, each := range exchanges {
				if pattern == eventsPattern || pattern == actionPattern {
					continue
				}
				assert.Contains(t, each.answer.Body.String(), viewerDevice(each.account))
			}

			asked := map[string]int{}
			for _, call := range hub.taken() {
				account := call.caller.Username
				require.Contains(t, authorizers, account, "the hub was asked as nobody the test sent")
				assert.Equal(t, viewerAddr(account), call.caller.RemoteAddr)
				assert.Equal(t, authorizers[account], call.caller.Authorizer, "the authorizer of %s", account)
				assert.Equal(t, viewerCommand, call.line)
				asked[account]++
			}
			assert.GreaterOrEqual(t, asked[viewerFirst], rounds)
			assert.Equal(t, asked[viewerFirst], asked[viewerSecond])
		})
	}
}

// denyCommand answers what Dispatcher.Dispatch answers for a command the
// caller's profile denies.
func denyCommand(_ context.Context, _ plugin.CallerIdentity, line string) (*plugin.Response, error) {
	return &plugin.Response{
		Status: plugin.StatusError, Error: plugindispatch.UnauthorizedError(line),
	}, plugindispatch.ErrUnauthorized
}

// TestRequestRefusedToTheViewer asks for a page, a fragment, an action and the
// audit export for an account whose read of the devices the hub refuses.
//
// VALIDATES: each one answers 403 with the reason and the fix of the operator
// error, and names no device.
// PREVENTS: a denied command answered as a fault of the hub (503).
func TestRequestRefusedToTheViewer(t *testing.T) {
	handlers := builtRoutes(t, viewerSource{dashboardTestSource: newDashboardSource()}, web.RouteDeps{Dispatch: denyCommand})

	for _, pattern := range []string{shellPattern, fragmentPattern, actionPattern, auditExportPattern} {
		t.Run(pattern, func(t *testing.T) {
			answer := httptest.NewRecorder()
			web.AccountMiddleware(viewerFirst, handlers[pattern]).
				ServeHTTP(answer, viewerRequest(t, pattern, viewerFirst))

			body := answer.Body.String()
			assert.Equal(t, http.StatusForbidden, answer.Code)
			assert.Contains(t, body, "Your authorization profile does not allow the command "+viewerCommand+".")
			assert.Contains(t, body, "ask an administrator for a profile that allows "+viewerCommand)
			assert.NotContains(t, body, viewerDevicePrefix)
		})
	}
}

// TestEventStreamRefusedToTheViewer opens the event stream of a group for an
// account whose read of the devices the hub refuses.
//
// VALIDATES: the stream reads the members of its group as the viewer, and the
// refusal the hub's dispatcher answers for a denied command is a 403 that names
// the command, and no stream opens.
// PREVENTS: a live stream for an account that may not read the devices, and a
// denied command shown as a fault of the hub.
func TestEventStreamRefusedToTheViewer(t *testing.T) {
	handlers := builtRoutes(t, viewerSource{dashboardTestSource: newDashboardSource()}, web.RouteDeps{Dispatch: denyCommand})

	answer := httptest.NewRecorder()
	web.AccountMiddleware(viewerFirst, handlers[eventsPattern]).
		ServeHTTP(answer, viewerRequest(t, eventsPattern, viewerFirst))

	assert.Equal(t, http.StatusForbidden, answer.Code)
	assert.NotContains(t, answer.Body.String(), "event:")
	assert.Contains(t, answer.Body.String(), viewerCommand, "the refusal names the command to allow")
}

// editRight is an authorizer that allows every read and one edit permission.
type editRight string

func (right editRight) Authorize(_, _, command string, isReadOnly bool) bool {
	return isReadOnly || command == string(right)
}

// TestViewerHoldsWhatTheHubGives reads the viewer a route hands its handler,
// with everything a hub gives and with nothing.
//
// VALIDATES: the viewer holds the request's caller, the hub's editor manager
// and the reader of the running configuration, which it asks each time. Without
// a dispatcher, as under NewRoutes, a command is refused with
// an operator error.
// PREVENTS: a part that crashes the request when the pages are served without
// a hub.
func TestViewerHoldsWhatTheHubGives(t *testing.T) {
	viewerUnder := func(deps web.RouteDeps) *Viewer {
		var found *Viewer
		next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			viewer, err := ViewerOf(r.Context())
			assert.NoError(t, err)
			found = viewer
		})
		web.AccountMiddleware(viewerFirst, withViewer(deps, next)).
			ServeHTTP(httptest.NewRecorder(), viewerRequest(t, shellPattern, viewerFirst))
		require.NotNil(t, found, "the handler was not reached")

		return found
	}

	editors := &web.EditorManager{}
	full := viewerUnder(web.RouteDeps{EditorManager: editors, Authorizer: namedAuthorizer("hub")})
	assert.Same(t, editors, full.Editors())
	assert.Equal(t, plugin.CallerIdentity{
		Username: viewerFirst, RemoteAddr: viewerAddr(viewerFirst), Authorizer: namedAuthorizer("hub"),
	}, full.Identity())

	// MUTATION: a viewer that keeps the answer of the reader, and not the
	// reader, still answers the first tree after a commit.
	before, after := config.NewTree(), config.NewTree()
	running := before
	reading := viewerUnder(web.RouteDeps{AcceptedConfig: func() *config.Tree { return running }})
	assert.Same(t, before, reading.AcceptedConfig())
	running = after
	assert.Same(t, after, reading.AcceptedConfig())

	bare := viewerUnder(web.RouteDeps{})
	assert.Nil(t, bare.Editors())

	// MUTATION: MayEdit answering false for a nil authorizer, or asking for a
	// read, which every profile allows.
	assert.True(t, bare.MayEdit(plugin.ConfigAuthSet), "with no authorization the web editor allows too")
	setter := viewerUnder(web.RouteDeps{Authorizer: editRight(plugin.ConfigAuthSet)})
	assert.True(t, setter.MayEdit(plugin.ConfigAuthSet))
	assert.False(t, setter.MayEdit(plugin.ConfigAuthDelete))
	assert.Nil(t, bare.AcceptedConfig(), "a viewer with no reader answers that Ze runs no configuration")
	response, err := bare.Dispatch(t.Context(), viewerCommand)
	assert.Nil(t, response)
	var refusal *opererr.Error
	require.ErrorAs(t, err, &refusal)
}
