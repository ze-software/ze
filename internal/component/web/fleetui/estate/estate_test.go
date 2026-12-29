package estate

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/component/web/fleetui"
	"github.com/ze-software/ze/internal/core/opererr"
)

// The keys of a row the tests change, and the devices they name.
const (
	keyName           = "name"
	keyConnected      = "connected"
	keyConfigState    = "config-state"
	keyLabels         = "labels"
	keyConnectedSince = "connected-since"
	keyLastSeen       = "last-seen"
	keyLastFetch      = "last-fetch"
	keySourceAddress  = "source-address"
	keyEverConnected  = "ever-connected"
	keyRemoved        = "removed"
	keyDeviceVersion  = "device-version"
	keyRunningVersion = "running-version"
	keyUnreadable     = "unreadable"

	deviceEdge   = "edge-01"
	deviceCore   = "core-01"
	deviceAbsent = "edge-99"

	fleetPrefix = "/fleet/"
	devicesPage = "/fleet/estate/devices/"
)

// The times of the connected device.
const (
	textSince = "2026-12-20T08:00:00.000000001Z"
	textFetch = "2026-12-20T08:00:05Z"
	textSeen  = "2026-12-19T23:00:00Z"
)

// row is one row of show fleet devices, as JSON holds it.
type row map[string]any

// with answers a copy of the row with key set to value.
func (held row) with(key string, value any) row {
	changed := maps.Clone(held)
	changed[key] = value

	return changed
}

// without answers a copy of the row that lacks key.
func (held row) without(key string) row {
	changed := maps.Clone(held)
	delete(changed, key)

	return changed
}

// neverConnected is the row of a device the hub declares and never saw.
func neverConnected(name string) row {
	return row{
		keyName: name, keyConnected: false, keyConfigState: "never-fetched", keyLabels: map[string]string{},
		"hub-version": "v-hub", keyDeviceVersion: "", keyRunningVersion: "", keyLastFetch: "", "last-fetch-result": "",
		keyConnectedSince: "", keyLastSeen: "", keySourceAddress: "", keyEverConnected: false,
		"diverged": false, keyRemoved: false, keyUnreadable: false,
	}
}

// connected is the row of a connected device that fetched a configuration and
// then applied it, so it runs another version than it presented on the fetch.
func connected(name string) row {
	held := neverConnected(name)
	held[keyConnected] = true
	held[keyEverConnected] = true
	held[keyConfigState] = "in-sync"
	held[keyLabels] = map[string]string{"site": "lon", "role": "edge"}
	held[keyDeviceVersion] = "v-before"
	held[keyRunningVersion] = "v-device"
	held[keyLastFetch] = textFetch
	held["last-fetch-result"] = "served"
	held[keyConnectedSince] = textSince
	held[keyLastSeen] = textSeen
	held[keySourceAddress] = "2001:db8::7"

	return held
}

// jsonAnswer is the answer of a command that answered value.
func jsonAnswer(t *testing.T, value any) *plugin.Response {
	t.Helper()
	text, err := json.Marshal(value)
	require.NoError(t, err)

	return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(text))
}

// refusedAnswer is how a command answers an operator error: with its text, and
// no Go error.
func refusedAnswer(problem string) *plugin.Response {
	return plugin.OperatorErrorResponse(opererr.New(problem, "the hub said why", "show fleet devices"))
}

// hubAnswer is what the hub of a test answers one line.
type hubAnswer struct {
	response *plugin.Response
	err      error
}

// scriptedHub answers each line it was given an answer for, and keeps the
// lines it was asked. Any other line is an error.
type scriptedHub struct {
	answers map[string]hubAnswer
	asked   []string
}

func (hub *scriptedHub) Dispatch(_ context.Context, line string) (*plugin.Response, error) {
	hub.asked = append(hub.asked, line)
	answer, known := hub.answers[line]
	if !known {
		return nil, errors.New("the test gave no answer for " + line)
	}

	return answer.response, answer.err
}

// listing is a hub whose device list holds rows.
func listing(t *testing.T, rows ...row) *scriptedHub {
	t.Helper()

	// The command answers an empty list, never null, when it holds no device.
	held := append([]row{}, rows...)

	return &scriptedHub{answers: map[string]hubAnswer{devicesCommand: {response: jsonAnswer(t, held)}}}
}

// at reads one of the times above.
func at(t *testing.T, text string) time.Time {
	t.Helper()
	read, err := time.Parse(time.RFC3339Nano, text)
	require.NoError(t, err)

	return read
}

// requireOperatorError requires a complete operator error and answers it.
func requireOperatorError(t *testing.T, err error) *opererr.Error {
	t.Helper()
	require.Error(t, err)
	refusal, held := errors.AsType[*opererr.Error](err)
	require.True(t, held, "%v is no operator error", err)

	return refusal
}

// TestEstatePartMapsRowsToDevices reads a connected device, one that was
// connected before, and one the hub never saw.
//
// VALIDATES: each fact of a row stands in its field of the device, the labels
// are ordered by key, and the fields of the device-fact parts stay zero.
// PREVENTS: a time or an address the command does not hold read as a value, and
// the version a device presented on its last fetch shown as the one it runs.
// MUTATION: reading device-version for the version the device runs.
func TestEstatePartMapsRowsToDevices(t *testing.T) {
	offline := connected(deviceCore).with(keyConnected, false).with(keyConnectedSince, textSeen).with(keyLastSeen, textSince)

	devices, err := declaredDevices(t.Context(), listing(t, connected(deviceEdge), offline, neverConnected(deviceAbsent)))
	require.NoError(t, err)

	labels := []fleetui.Label{{Key: "role", Value: "edge"}, {Key: "site", Value: "lon"}}
	config := fleetui.ConfigFacts{
		State: fleetui.ConfigStateInSync, HubVersion: "v-hub", DeviceVersion: "v-device",
		Fetched: true, LastFetch: at(t, textFetch), LastFetchResult: "served",
	}
	source := netip.MustParseAddr("2001:db8::7")
	assert.Equal(t, []fleetui.Device{
		{
			Name: deviceEdge, Labels: labels, SecretSet: true, Config: config,
			Connection: fleetui.Connection{Connected: true, Since: at(t, textSince), EverConnected: true, SourceAddr: source},
		},
		{
			Name: deviceCore, Labels: labels, SecretSet: true, Config: config,
			Connection: fleetui.Connection{EverConnected: true, LastSeen: at(t, textSince), SourceAddr: source},
		},
		{
			Name: deviceAbsent, Labels: []fleetui.Label{}, SecretSet: true,
			Config: fleetui.ConfigFacts{State: fleetui.ConfigStateNeverFetched, HubVersion: "v-hub"},
		},
	}, devices)
}

// TestEstatePartReadsEveryConfigState reads one row for each state the
// interface knows.
//
// VALIDATES: the words of the command and those of the interface are the same.
func TestEstatePartReadsEveryConfigState(t *testing.T) {
	for word, want := range map[string]fleetui.ConfigState{
		"in-sync": fleetui.ConfigStateInSync, "pending": fleetui.ConfigStatePending,
		"rejected": fleetui.ConfigStateRejected, "diverged": fleetui.ConfigStateDiverged,
		"never-fetched": fleetui.ConfigStateNeverFetched,
	} {
		devices, err := declaredDevices(t.Context(), listing(t, connected(deviceEdge).with(keyConfigState, word)))
		require.NoError(t, err, word)
		require.Len(t, devices, 1)
		assert.Equal(t, want, devices[0].Config.State, word)
	}
}

// TestEstatePartLastSeenAfterHubCrash reads a disconnected device whose last
// connection a stopped hub never ended.
//
// VALIDATES: the device was last seen when that connection started, when the
// hub holds no later time.
// PREVENTS: a page that says the device was last seen in the year 1, or before
// its last connection.
func TestEstatePartLastSeenAfterHubCrash(t *testing.T) {
	for name, seen := range map[string]string{"no last-seen": "", "an older last-seen": textSeen} {
		t.Run(name, func(t *testing.T) {
			crashed := connected(deviceEdge).with(keyConnected, false).with(keyLastSeen, seen)
			devices, err := declaredDevices(t.Context(), listing(t, crashed))
			require.NoError(t, err)
			require.Len(t, devices, 1)
			assert.Equal(t, at(t, textSince), devices[0].Connection.LastSeen)
			assert.True(t, devices[0].Connection.Since.IsZero(), "a disconnected device has no present connection")
		})
	}
}

// TestEstatePartDispatchErrorIsOperatorError asks for the devices while the hub
// refuses, fails, and answers what this release cannot read.
//
// VALIDATES: each is a complete operator error and no device. A refusal keeps
// the hub's own words, and an unreadable answer names what is wrong with it.
// PREVENTS: an empty or a shorter estate in the place of a failure.
func TestEstatePartDispatchErrorIsOperatorError(t *testing.T) {
	plain := errors.New("the server is not ready")
	manyLabels := map[string]string{}
	for index := range fleetui.LabelsMax + 1 {
		manyLabels["label-"+strconv.Itoa(index)] = "x"
	}
	rows := func(held row) hubAnswer {
		return hubAnswer{response: jsonAnswer(t, []row{connected(deviceCore), held})}
	}
	raw := func(text string) hubAnswer {
		return hubAnswer{response: plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(text))}
	}

	for _, tc := range []struct {
		name   string
		answer hubAnswer
		words  string
	}{
		{"a refusal in the hub's words", hubAnswer{response: refusedAnswer("the registry is closed")}, "the registry is closed"},
		{"a refusal with no fix", hubAnswer{response: &plugin.Response{Status: plugin.StatusError, Error: "broken"}}, "broken"},
		{"an operator error", hubAnswer{err: opererr.New("no dispatcher", "none was given", "open /fleet/")}, "no dispatcher"},
		{"a plain error", hubAnswer{err: plain}, plain.Error()},
		{"no answer", hubAnswer{}, "the hub gave no answer"},
		{"an answer with no data", hubAnswer{response: &plugin.Response{Status: plugin.StatusDone}}, "cannot read the answer"},
		{"a null list", raw("null"), "the answer holds no list"},
		{"a document in place of the list", raw(`{"name":"edge-01"}`), "cannot read the answer"},
		{"a null row", raw("[null]"), `no "name"`},
		{"an empty name", rows(connected("")), "empty name"},
		{"a null value", rows(connected(deviceEdge).with(keyConnected, nil)), `no "connected"`},
		{"a value of another type", rows(connected(deviceEdge).with(keyConnected, "yes")), "cannot read the answer"},
		{"an unknown state", rows(connected(deviceEdge).with(keyConfigState, "sideways")), "sideways"},
		{"the invalid state", rows(connected(deviceEdge).with(keyConfigState, "unspecified")), "unspecified"},
		{"a bad time", rows(connected(deviceEdge).with(keyLastFetch, "yesterday")), keyLastFetch},
		{"a bad address", rows(connected(deviceEdge).with(keySourceAddress, "lon")), keySourceAddress},
		{"connected since no time", rows(connected(deviceEdge).with(keyConnectedSince, "")), keyConnectedSince},
		{
			"seen at no time",
			rows(neverConnected(deviceEdge).with(keyEverConnected, true)), keyLastSeen,
		},
		{"too many labels", rows(connected(deviceEdge).with(keyLabels, manyLabels)), "33 labels"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hub := &scriptedHub{answers: map[string]hubAnswer{devicesCommand: tc.answer}}
			devices, err := declaredDevices(t.Context(), hub)
			assert.Contains(t, requireOperatorError(t, err).Error(), tc.words)
			assert.Nil(t, devices)
		})
	}

	t.Run("the cause stays", func(t *testing.T) {
		_, err := declaredDevices(t.Context(), &scriptedHub{answers: map[string]hubAnswer{devicesCommand: {err: plain}}})
		assert.ErrorIs(t, err, plain)
	})
}

// TestEstatePartRequiresEveryKey leaves out each key the part reads, in turn.
//
// VALIDATES: the answer is refused, and the refusal names the key and the
// device. Only a row without a name cannot name its device.
// PREVENTS: a renamed key read as "not connected", or a removed device listed,
// and an operator who must search the whole list for the row that is wrong.
// MUTATION: a refusal that names the key alone.
func TestEstatePartRequiresEveryKey(t *testing.T) {
	// The part reads the divergence from config-state, and the version the
	// device runs from running-version.
	unread := []string{"diverged", keyDeviceVersion}
	for key := range connected(deviceEdge) {
		if slices.Contains(unread, key) {
			continue
		}
		_, err := declaredDevices(t.Context(), listing(t, connected(deviceEdge).without(key)))
		words := requireOperatorError(t, err).Error()
		if key == keyName {
			assert.Contains(t, words, `a device has no "name"`)
			continue
		}
		assert.Contains(t, words, `the device "edge-01" has no `+strconv.Quote(key))
	}

	more := connected(deviceEdge).with("a-later-key", "x")
	for _, key := range unread {
		more = more.without(key)
	}
	devices, err := declaredDevices(t.Context(), listing(t, more))
	require.NoError(t, err, "a key the part does not read changes nothing")
	assert.Len(t, devices, 1)
}

// TestEstatePartBoundsTheDevices lists as many devices as the interface shows,
// then one more.
//
// VALIDATES: the bound itself is served, and removed devices do not count. One
// declared device more is an operator error.
// PREVENTS: an estate cut short with nothing said.
func TestEstatePartBoundsTheDevices(t *testing.T) {
	rows := make([]row, 0, fleetui.DevicesMax+2)
	for index := range fleetui.DevicesMax {
		rows = append(rows, neverConnected("device-"+strconv.Itoa(index)))
	}
	rows = append(rows, neverConnected("gone").with(keyRemoved, true))

	devices, err := declaredDevices(t.Context(), listing(t, rows...))
	require.NoError(t, err)
	assert.Len(t, devices, fleetui.DevicesMax)

	devices, err = declaredDevices(t.Context(), listing(t, append(rows, neverConnected("one-more"))...))
	assert.Contains(t, requireOperatorError(t, err).Problem(), "more than 4096 devices")
	assert.Nil(t, devices)
}

// TestEstatePartDropsRemovedDevices lists a device the configuration no longer
// declares, and asks for it by name.
//
// VALIDATES: the list leaves it out, and the question about it answers that the
// estate holds no such device. An empty list is an estate with no device.
func TestEstatePartDropsRemovedDevices(t *testing.T) {
	gone := connected(deviceCore).with(keyRemoved, true)
	hub := listing(t, connected(deviceEdge), gone)
	hub.answers[deviceCommandStart+deviceCore] = hubAnswer{response: jsonAnswer(t, gone)}

	devices, err := declaredDevices(t.Context(), hub)
	require.NoError(t, err)
	require.Len(t, devices, 1)
	assert.Equal(t, deviceEdge, devices[0].Name)

	device, err := declaredDevice(t.Context(), hub, deviceCore)
	require.ErrorIs(t, err, fleetui.ErrObjectUnknown)
	assert.Equal(t, fleetui.DeviceUnknownError(deviceCore).Error(), err.Error())
	assert.Empty(t, device.Name)

	none, err := declaredDevices(t.Context(), listing(t, gone))
	require.NoError(t, err)
	assert.NotNil(t, none)
	assert.Empty(t, none)

	empty, err := declaredDevices(t.Context(), &scriptedHub{answers: map[string]hubAnswer{
		devicesCommand: {response: plugin.NewResponse(plugin.StatusDone, plugin.RawJSON("[]"))},
	}})
	require.NoError(t, err)
	assert.Empty(t, empty)
}

// TestEstatePartReadsOneDevice asks for one device by name: one the hub holds,
// one it does not, and one whose command fails.
//
// VALIDATES: the device is the one the list answers. An unknown name wraps
// ErrObjectUnknown, whatever the words of the hub's refusal. A command that
// fails for a device the list holds, or while the list cannot be read, keeps
// its own error. A name with spaces and a pipe stays one word of the command.
// PREVENTS: a registry that is closed shown as "no such device", and a name in
// an address that adds a command of its own.
func TestEstatePartReadsOneDevice(t *testing.T) {
	const line = deviceCommandStart + deviceEdge

	t.Run("a device the hub holds", func(t *testing.T) {
		hub := listing(t, connected(deviceEdge))
		// The one device answers more keys than the list.
		hub.answers[line] = hubAnswer{response: jsonAnswer(t, connected(deviceEdge).with("first-connected", textSeen))}
		listed, err := declaredDevices(t.Context(), hub)
		require.NoError(t, err)
		device, err := declaredDevice(t.Context(), hub, deviceEdge)
		require.NoError(t, err)
		assert.Equal(t, listed[0], device)
	})

	t.Run("an unknown name", func(t *testing.T) {
		hub := listing(t, connected(deviceEdge))
		hub.answers[deviceCommandStart+deviceAbsent] = hubAnswer{response: refusedAnswer("any words at all")}
		_, err := declaredDevice(t.Context(), hub, deviceAbsent)
		require.ErrorIs(t, err, fleetui.ErrObjectUnknown)
		assert.Contains(t, err.Error(), deviceAbsent)
	})

	t.Run("a failure for a device the list holds", func(t *testing.T) {
		hub := listing(t, connected(deviceEdge))
		hub.answers[line] = hubAnswer{response: refusedAnswer("the record cannot be read")}
		_, err := declaredDevice(t.Context(), hub, deviceEdge)
		require.NotErrorIs(t, err, fleetui.ErrObjectUnknown)
		assert.Equal(t, "the record cannot be read", requireOperatorError(t, err).Problem())
	})

	t.Run("a list that fails too", func(t *testing.T) {
		hub := &scriptedHub{answers: map[string]hubAnswer{
			line:           {response: refusedAnswer("the registry is closed")},
			devicesCommand: {response: refusedAnswer("the list is closed")},
		}}
		_, err := declaredDevice(t.Context(), hub, deviceEdge)
		require.NotErrorIs(t, err, fleetui.ErrObjectUnknown)
		assert.Equal(t, "the registry is closed", requireOperatorError(t, err).Problem())
	})

	t.Run("a refusal by the profile", func(t *testing.T) {
		denied := opererr.Wrap(fleetui.ErrUnauthorized, "denied", "the profile", "ask")
		hub := listing(t)
		hub.answers[line] = hubAnswer{err: denied}
		_, err := declaredDevice(t.Context(), hub, deviceEdge)
		require.ErrorIs(t, err, fleetui.ErrUnauthorized)
		assert.Equal(t, []string{line}, hub.asked, "the list is not asked for a device the profile hides")
	})

	t.Run("an answer that cannot be read", func(t *testing.T) {
		hub := listing(t, connected(deviceEdge))
		hub.answers[line] = hubAnswer{response: jsonAnswer(t, connected(deviceEdge).without(keyConnected))}
		_, err := declaredDevice(t.Context(), hub, deviceEdge)
		assert.Contains(t, requireOperatorError(t, err).Error(), `no "connected"`)
	})

	t.Run("a name that is no bare word", func(t *testing.T) {
		hub := listing(t)
		_, err := declaredDevice(t.Context(), hub, "a | b c")
		require.ErrorIs(t, err, fleetui.ErrObjectUnknown)
		assert.Equal(t, deviceCommandStart+`"a | b c"`, hub.asked[0])
	})
}

// TestEstatePartAnswersHubClock asks the part for the clock and for the name of
// the estate.
//
// VALIDATES: both are those of this process and its host. A host name that
// cannot be read, or that is blank, is an operator error and no name.
func TestEstatePartAnswersHubClock(t *testing.T) {
	const host = "hub-lon"
	now := at(t, textSince)
	part := Part{now: func() time.Time { return now }, hostname: func() (string, error) { return host, nil }}

	read, err := part.Now(t.Context())
	require.NoError(t, err)
	assert.Equal(t, now, read)
	estate, err := part.Estate(t.Context())
	require.NoError(t, err)
	assert.Equal(t, fleetui.Estate{Name: host}, estate)

	before := time.Now()
	read, err = New().Now(t.Context())
	require.NoError(t, err)
	assert.False(t, read.Before(before), "the part of a hub reads the clock of its process")

	unreadable := errors.New("no such file")
	part.hostname = func() (string, error) { return host, unreadable }
	estate, err = part.Estate(t.Context())
	require.ErrorIs(t, err, unreadable)
	_ = requireOperatorError(t, err)
	assert.Empty(t, estate.Name)

	part.hostname = func() (string, error) { return " ", nil }
	estate, err = part.Estate(t.Context())
	_ = requireOperatorError(t, err)
	assert.Empty(t, estate.Name)
}

// TestEstatePartWithoutViewerRefuses asks for the devices with a context that
// belongs to no request.
//
// VALIDATES: the part refuses in place of asking the hub under no account.
func TestEstatePartWithoutViewerRefuses(t *testing.T) {
	devices, err := New().Devices(t.Context())
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)
	assert.Nil(t, devices)

	_, err = New().Device(t.Context(), deviceEdge)
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)
}

// servedFleet mounts the fleet routes this build registers over dispatch, as
// the hub does: a route whose Enabled answers false is left out.
func servedFleet(t *testing.T, dispatch web.CommandDispatcher) http.Handler {
	t.Helper()
	mux := http.NewServeMux()
	mounted := 0
	for _, route := range web.RegisteredWebRoutes() {
		_, path, _ := strings.Cut(route.Pattern, " ")
		if !strings.HasPrefix(path, fleetPrefix) {
			continue
		}
		if !route.Enabled() {
			continue
		}
		mux.Handle(route.Pattern, route.Build(web.RouteDeps{Dispatch: dispatch}))
		mounted++
	}
	require.NotZero(t, mounted, "this package registers the estate part, so the routes mount")

	return mux
}

// getPage asks handler for target as account.
func getPage(t *testing.T, handler http.Handler, account, target string) *httptest.ResponseRecorder {
	t.Helper()
	answer := httptest.NewRecorder()
	web.AccountMiddleware(account, handler).
		ServeHTTP(answer, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody))

	return answer
}

// TestEstatePartServesThePages opens pages of a build with the parts of this
// package alone, for two accounts that may each read one device.
//
// VALIDATES: AC-8. The devices table lists the device of the account that asks
// and not that of the other. The dashboard says that the alarms are not
// available. The page of a device the account may not read is not found.
// PREVENTS: a page that fails without the other parts, and one account that
// reads what another may.
func TestEstatePartServesThePages(t *testing.T) {
	const first, second = "first-operator", "second-operator"
	owned := map[string]string{first: deviceEdge, second: deviceCore}
	handler := servedFleet(t, func(_ context.Context, caller plugin.CallerIdentity, line string) (*plugin.Response, error) {
		if line != devicesCommand {
			return refusedAnswer("unknown device"), nil
		}

		return jsonAnswer(t, []row{connected(owned[caller.Username])}), nil
	})

	for account, other := range map[string]string{first: second, second: first} {
		table := getPage(t, handler, account, devicesPage)
		require.Equal(t, http.StatusOK, table.Code, table.Body.String())
		assert.Contains(t, table.Body.String(), owned[account])
		assert.NotContains(t, table.Body.String(), owned[other])

		dashboard := getPage(t, handler, account, fleetPrefix)
		require.Equal(t, http.StatusOK, dashboard.Code, dashboard.Body.String())
		assert.Contains(t, dashboard.Body.String(), "fleet-not-available-activity")
		assert.Contains(t, dashboard.Body.String(), "Not available on this hub yet.")

		hidden := getPage(t, handler, account, fleetPrefix+"device/"+owned[other]+"/dashboard/")
		assert.Equal(t, http.StatusNotFound, hidden.Code)
	}
}

// TestEstatePartKeepsAccountsApartInParallel opens the devices table many times
// at once over one handler, for two accounts that may each read one device. The
// hub holds each question back until both accounts have one open, so a request
// of each is inside the part at the same time.
//
// VALIDATES: AC-8 under the race detector. Every page lists the device of its
// own account and never that of the other.
// PREVENTS: a viewer, a snapshot or an answer kept beside the request, where a
// second account finds it.
// MUTATION: the part keeping the dispatcher of the last request in a field.
func TestEstatePartKeepsAccountsApartInParallel(t *testing.T) {
	const (
		first, second = "first-operator", "second-operator"
		rounds        = 16
	)
	owned := map[string]string{first: deviceEdge, second: deviceCore}
	other := map[string]string{first: deviceCore, second: deviceEdge}
	answers := map[string]*plugin.Response{}
	asking := map[string]chan struct{}{first: make(chan struct{}), second: make(chan struct{})}
	arrived := map[string]*sync.Once{first: {}, second: {}}
	for account, device := range owned {
		answers[account] = jsonAnswer(t, []row{connected(device)})
	}
	handler := servedFleet(t, func(ctx context.Context, caller plugin.CallerIdentity, line string) (*plugin.Response, error) {
		once, known := arrived[caller.Username]
		if !known {
			return nil, errors.New("the hub was asked as " + strconv.Quote(caller.Username))
		}
		once.Do(func() { close(asking[caller.Username]) })
		for _, asked := range asking {
			select {
			case <-asked:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if line != devicesCommand {
			return refusedAnswer("unknown device"), nil
		}
		// Each question gets an answer of its own, as the hub gives.
		answer := *answers[caller.Username]

		return &answer, nil
	})

	var pages sync.WaitGroup
	for range rounds {
		for account := range owned {
			pages.Go(func() {
				table := getPage(t, handler, account, devicesPage)
				// An account that never asked releases the other one here, so
				// the test fails in place of waiting for ever.
				arrived[account].Do(func() { close(asking[account]) })
				assert.Equal(t, http.StatusOK, table.Code, account)
				assert.Contains(t, table.Body.String(), owned[account], account)
				assert.NotContains(t, table.Body.String(), other[account], account)
			})
		}
	}
	pages.Wait()
}

// TestEstatePartServesAnUnreadableRecord opens the pages of an estate where the
// hub cannot read its record of one device, beside a device it never saw.
//
// VALIDATES: the row is served and not refused, and the page of the device says
// that its record cannot be read. The device the hub never saw is still said to
// have never connected.
// PREVENTS: "The hub has never seen it" about a device the hub lost the history
// of, and one damaged record that takes the whole estate away.
// MUTATION: the part leaving unreadable out of the device.
func TestEstatePartServesAnUnreadableRecord(t *testing.T) {
	rows := []row{neverConnected(deviceEdge).with(keyUnreadable, true), neverConnected(deviceCore)}
	devices, err := declaredDevices(t.Context(), listing(t, rows...))
	require.NoError(t, err)
	require.Len(t, devices, 2)
	assert.True(t, devices[0].RecordUnreadable)
	assert.False(t, devices[1].RecordUnreadable)

	handler := servedFleet(t, func(context.Context, plugin.CallerIdentity, string) (*plugin.Response, error) {
		return jsonAnswer(t, rows), nil
	})
	const never, unreadable = "It has never connected", "The hub cannot read its record of this device"
	lost := getPage(t, handler, "operator", fleetPrefix+"device/"+deviceEdge+"/dashboard/")
	require.Equal(t, http.StatusOK, lost.Code, lost.Body.String())
	assert.Contains(t, lost.Body.String(), unreadable)
	assert.NotContains(t, lost.Body.String(), never)

	unseen := getPage(t, handler, "operator", fleetPrefix+"device/"+deviceCore+"/dashboard/")
	require.Equal(t, http.StatusOK, unseen.Code, unseen.Body.String())
	assert.Contains(t, unseen.Body.String(), never)
	assert.NotContains(t, unseen.Body.String(), unreadable)
}

// TestConnectedDeviceWithoutHealthIsUnknown derives the display state of a
// connected device this part answers.
//
// VALIDATES: AC-9. With no health report the state is Unknown.
// PREVENTS: a device nobody judged shown as Healthy.
func TestConnectedDeviceWithoutHealthIsUnknown(t *testing.T) {
	devices, err := declaredDevices(t.Context(), listing(t, connected(deviceEdge)))
	require.NoError(t, err)
	require.Len(t, devices, 1)
	assert.Equal(t, fleetui.DisplayStateUnknown, fleetui.DeviceDisplayState(&devices[0]))
}

// TestEstatePartRefusalReachesThePage opens the devices table while the hub
// denies the command to the account, and while it cannot answer it.
//
// VALIDATES: a denied command is 403 and names the command. A failure is 503 in
// the hub's words. Neither page says that the hub declares no device.
// PREVENTS: a refusal drawn as an empty estate.
func TestEstatePartRefusalReachesThePage(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer hubAnswer
		status int
		words  string
	}{
		{
			"denied by the profile",
			hubAnswer{&plugin.Response{Status: plugin.StatusError, Error: plugindispatch.UnauthorizedError(devicesCommand)}, plugindispatch.ErrUnauthorized},
			http.StatusForbidden, "Your authorization profile does not allow the command " + devicesCommand,
		},
		{
			"a registry that cannot be read",
			hubAnswer{response: refusedAnswer("the registry is closed")},
			http.StatusServiceUnavailable, "the registry is closed",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler := servedFleet(t, func(context.Context, plugin.CallerIdentity, string) (*plugin.Response, error) {
				return tc.answer.response, tc.answer.err
			})
			answer := getPage(t, handler, "operator", devicesPage)
			assert.Equal(t, tc.status, answer.Code)
			assert.Contains(t, answer.Body.String(), tc.words)
			assert.NotContains(t, answer.Body.String(), "No devices are declared on this hub")
		})
	}
}

func stagedRolloutSchema() *config.Schema {
	schema := config.NewSchema()
	groupList := config.List(config.TypeString, config.Field("rollout", config.Container()))
	groupList.KeyName = "name"
	schema.Define("bus", config.Container(
		config.Field("hub", config.Container(
			config.Field("group", groupList),
		)),
	))

	return schema
}

type stagedTestViewer struct {
	*scriptedHub
	tree *config.Tree
}

func (v stagedTestViewer) AcceptedConfig() *config.Tree { return v.tree }

// TestEstatePartAnswersStagedGroups checks staged group discovery across active
// and empty rollout blocks, schemas lacking bus/hub/group/rollout, and hidden
// group member checks.
func TestEstatePartAnswersStagedGroups(t *testing.T) {
	_, err := New().StagedGroups(t.Context())
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)
	_, err = New().GroupHasHiddenDevices(t.Context(), "edge")
	require.ErrorIs(t, err, fleetui.ErrUnauthorized)

	newViewer := func(t *testing.T, tree *config.Tree, visibleRows ...row) stagedTestViewer {
		t.Helper()

		return stagedTestViewer{scriptedHub: listing(t, visibleRows...), tree: tree}
	}

	buildTree := func() *config.Tree {
		tree := config.NewTree()
		bus := config.NewTree()
		hub := config.NewTree()

		edge := config.NewTree()
		edge.SetContainer("rollout", config.NewTree())

		branch := config.NewTree()
		rolloutWithField := config.NewTree()
		rolloutWithField.Set("batch-percent", "25")
		branch.SetContainer("rollout", rolloutWithField)

		inactiveRolloutGroup := config.NewTree()
		inactiveRollout := config.NewTree()
		inactiveRollout.SetInactive(true)
		inactiveRolloutGroup.SetContainer("rollout", inactiveRollout)

		inactiveGroup := config.NewTree()
		inactiveGroup.SetInactive(true)
		inactiveGroup.SetContainer("rollout", config.NewTree())

		unstaged := config.NewTree()

		groups := []struct {
			name  string
			entry *config.Tree
		}{
			{"edge", edge},
			{"branch", branch},
			{"inactive-rollout-group", inactiveRolloutGroup},
			{"inactive-group", inactiveGroup},
			{"unstaged", unstaged},
		}
		for _, g := range groups {
			hub.AddListEntry("group", g.name, g.entry)
		}

		srv := config.NewTree()
		c1 := config.NewTree()
		c1.Set("group", "edge")
		c2 := config.NewTree()
		c2.Set("group", "edge")
		c3 := config.NewTree()
		c3.Set("group", "Edge")
		c4 := config.NewTree()
		c4.Set("group", "branch")
		srv.AddListEntry("client", deviceEdge, c1)
		srv.AddListEntry("client", "edge-02", c2)
		srv.AddListEntry("client", "Edge-01", c3)
		srv.AddListEntry("client", deviceCore, c4)
		hub.AddListEntry("server", "main", srv)

		bus.SetContainer("hub", hub)
		tree.SetContainer("bus", bus)
		return tree
	}

	t.Run("active and empty rollout blocks are staged", func(t *testing.T) {
		part := Part{schema: func() (*config.Schema, error) { return stagedRolloutSchema(), nil }}
		v := newViewer(t, buildTree(), connected(deviceEdge))

		got, err := part.stagedGroupsFor(v)
		require.NoError(t, err)
		assert.Equal(t, []string{"edge", "branch"}, got)
	})

	t.Run("schema without rollout block returns unsupported error", func(t *testing.T) {
		part := Part{schema: func() (*config.Schema, error) { return config.NewSchema(), nil }}
		v := newViewer(t, buildTree(), connected(deviceEdge))

		got, err := part.stagedGroupsFor(v)
		require.Nil(t, got)
		require.ErrorIs(t, err, fleetui.ErrStagedRolloutsUnsupported)
		assert.NotContains(t, err.Error(), "bus hub group")
	})

	t.Run("real YANG schema reports support or explicit unsupported error", func(t *testing.T) {
		part := New()
		v := newViewer(t, buildTree(), connected(deviceEdge))

		_, err := part.stagedGroupsFor(v)
		if err != nil {
			require.ErrorIs(t, err, fleetui.ErrStagedRolloutsUnsupported)
		}
	})

	t.Run("GroupHasHiddenDevices detects partial visibility without leaking hidden groups", func(t *testing.T) {
		tree := buildTree()

		// edge has edge-01 (visible) and edge-02 (hidden) -> true; Edge has Edge-01 (hidden) and 0 visible -> false.
		partialViewer := newViewer(t, tree, connected(deviceEdge), connected(deviceCore))
		hidden, err := groupHasHiddenDevicesFor(t.Context(), partialViewer, "edge")
		require.NoError(t, err)
		assert.True(t, hidden)

		// branch has core-01 (visible) and no hidden members -> false.
		fullBranch, err := groupHasHiddenDevicesFor(t.Context(), partialViewer, "branch")
		require.NoError(t, err)
		assert.False(t, fullBranch)

		// Edge has 0 visible members to viewer -> false (must not leak group existence).
		noneVisible, err := groupHasHiddenDevicesFor(t.Context(), partialViewer, "Edge")
		require.NoError(t, err)
		assert.False(t, noneVisible)

		// Seeing all declared members of edge -> false.
		allEdgeViewer := newViewer(t, tree, connected(deviceEdge), connected("edge-02"))
		allEdge, err := groupHasHiddenDevicesFor(t.Context(), allEdgeViewer, "edge")
		require.NoError(t, err)
		assert.False(t, allEdge)
	})
}
