package fleetui

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/core/opererr"
)

// borrowServedQuestion lends the empty slot of the question to one test. The
// test MUST NOT run in parallel with another.
func borrowServedQuestion(t *testing.T) {
	t.Helper()
	require.Nil(t, buildServed.ask, "this test binary must register no question")
	t.Cleanup(func() { buildServed.ask = nil })
}

// TestEveryFleetRouteAsksWhetherItIsServed builds each route once, as the hub
// does, and sends each the same request while the interface is refused, and
// again once it is served.
//
// VALIDATES: AC-20 -- every route in the registry asks at each request, so a new
// one cannot forget to. A refused request gets 404 with the reason and reaches
// neither a part nor the hub. The portal entry follows the same answer. A request
// with no account is refused for that and does not learn the reason.
// PREVENTS: a route mounted past the question, and an answer read once at start.
// MUTATION: build a route in mustRegisterRoute without whileServed; put
// whileServed outside withViewer; call the question once in whileServed, before
// the handler it answers.
func TestEveryFleetRouteAsksWhetherItIsServed(t *testing.T) {
	const problem = "This probe serves no fleet page."
	borrowServedQuestion(t)
	refusal := opererr.New(problem, "The test says so.", "end the test")
	var answer error = refusal
	MustRegisterServedQuestion(func() error { return answer })

	hub := &viewerHub{}
	source := viewerSource{dashboardTestSource: newDashboardSource()}
	handlers := builtRoutes(t, source, web.RouteDeps{Dispatch: hub.dispatch})

	ask := func(pattern, account string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		web.AccountMiddleware(account, handlers[pattern]).ServeHTTP(recorder, viewerRequest(t, pattern, account))
		return recorder
	}

	for _, pattern := range fleetPatterns {
		refused := ask(pattern, "alice")
		assert.Equal(t, http.StatusNotFound, refused.Code, pattern)
		assert.Contains(t, refused.Body.String(), problem, pattern)

		nobody := ask(pattern, "")
		assert.Equal(t, http.StatusForbidden, nobody.Code, pattern)
		assert.NotContains(t, nobody.Body.String(), problem, pattern)
	}
	assert.Empty(t, hub.taken(), "a refused request must not reach the hub")

	entry := fleetPortalEntry(t)
	require.NotNil(t, entry.Available)
	assert.False(t, entry.Available())

	answer = nil
	for _, pattern := range fleetPatterns {
		served := ask(pattern, "alice")
		assert.Equal(t, http.StatusOK, served.Code, "%s: %s", pattern, served.Body.String())
	}
	assert.True(t, entry.Available())
}

// fleetPortalEntry answers the portal entry the fleet routes carry.
func fleetPortalEntry(t *testing.T) *web.PortalService {
	t.Helper()
	for _, route := range fleetRoutes() {
		if route.Portal != nil {
			return route.Portal
		}
	}
	require.Fail(t, "no fleet route carries a portal entry")

	return nil
}

// TestServedQuestionRegistersOnce drives the registration through an empty slot.
//
// VALIDATES: with no question the interface is served, as in a build with the
// sample estate. A nil question and a second one panic, and the first stays.
// PREVENTS: a second registration that silently replaces the answer of the hub.
// MUTATION: leave either check out of MustRegisterServedQuestion.
func TestServedQuestionRegistersOnce(t *testing.T) {
	borrowServedQuestion(t)
	assert.True(t, servedNow())
	assert.Panics(t, func() { MustRegisterServedQuestion(nil) })
	assert.True(t, servedNow())

	MustRegisterServedQuestion(func() error { return opererr.New("No.", "The test says so.", "end the test") })
	assert.False(t, servedNow())
	assert.Panics(t, func() { MustRegisterServedQuestion(func() error { return nil }) })
	assert.False(t, servedNow())
}
