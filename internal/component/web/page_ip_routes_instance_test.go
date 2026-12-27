package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/test/instanceroutes"
)

// routesPageAs asks the workbench for the routes page as username. The authorizer is
// the live one of the server, as for a trusted identity.
func routesPageAs(t *testing.T, authorizer aaa.Authorizer, username, query string) string {
	t.Helper()
	return routesPageOfSession(t, authorizer, nil, username, query)
}

// routesPageOfSession is routesPageAs for a login that brought an authorizer of its own.
// A nil session brings none.
func routesPageOfSession(t *testing.T, authorizer, session aaa.Authorizer, username, query string) string {
	t.Helper()
	renderer, err := newHubRenderer()
	if err != nil {
		t.Fatal(err)
	}
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatal(err)
	}
	handler := HandleWorkbench(renderer, schema, config.NewTree(), nil, false, WithAuthorizer(authorizer))
	ctx := plugin.WithCallerAuthorizer(context.WithValue(t.Context(), ctxKeyUsername, username), session)
	request := httptest.NewRequestWithContext(ctx, http.MethodGet, "/show/ip/routes/"+query, http.NoBody)
	request.Header.Set("HX-Request", htmxRequestTrue) // The table alone, without the menu around it.
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("%s as %s: status %d", query, username, recorder.Code)
	}
	return recorder.Body.String()
}

// loadRoutePageInstances gives the page two instances, and an authorizer with a user
// for each right: root has all, nored is denied the line of red, nolist cannot list the
// instances, and noroute cannot run `show route`.
func loadRoutePageInstances(t *testing.T) (*instanceroutes.Backend, aaa.Authorizer) {
	t.Helper()
	backend := &instanceroutes.Backend{
		Routes: map[string][]iface.KernelRoute{
			networkinstance.DefaultName: {{Destination: "198.51.100.0/24", Device: "main0"}},
			"red":                       {{Destination: "198.51.100.0/24", Device: "red0"}},
			"blue":                      {{Destination: "198.51.100.0/24", Device: "blue0"}},
		},
		Fail: map[string]error{},
	}
	instanceroutes.Load(t, backend, "red", "blue")

	store := authz.NewStore()
	for username, denied := range map[string]string{
		"root": "", "nored": "show network instance red", "nolist": "show network instance", "noroute": "show route",
	} {
		profile := authz.Profile{Name: username, Run: authz.Section{Default: authz.Allow}}
		if denied != "" {
			profile.Run.Entries = []authz.Entry{{Number: 10, Action: authz.Deny, Match: denied}}
		}
		store.AddProfile(profile)
		store.AssignProfiles(username, []string{username})
	}
	return backend, authz.StoreAuthorizer{Store: store}
}

// VALIDATES: spec-vrf-4a AC-12 -- the routes page has a choice of instance and shows the
// routes of the one taken.
// PREVENTS: a choice that changes the label and not the table.
//
// MUTATION: pass networkinstance.Ref{} to ListKernelRoutes in HandleRoutesPage, or take
// v.Choice out of component_workbench_table.templ.
func TestRoutesPageChoiceOfInstance(t *testing.T) {
	_, authorizer := loadRoutePageInstances(t)
	bare := routesPageAs(t, authorizer, "root", "")
	if !strings.Contains(bare, "main0") || strings.Contains(bare, "red0") {
		t.Errorf("the page of the default instance: %s", bare)
	}
	for _, want := range []string{`name="instance"`, `value="red"`, `value="blue"`, `value="` + networkinstance.DefaultName + `" selected`} {
		if !strings.Contains(bare, want) {
			t.Errorf("the choice lacks %s: %s", want, bare)
		}
	}
	red := routesPageAs(t, authorizer, "root", "?instance=red&prefix=198.51.100.0/24")
	if !strings.Contains(red, "red0") || strings.Contains(red, "main0") {
		t.Errorf("the page of red: %s", red)
	}
	for _, want := range []string{`value="red" selected`, `name="prefix" value="198.51.100.0/24"`} {
		if !strings.Contains(red, want) {
			t.Errorf("the choice on the page of red lacks %s: %s", want, red)
		}
	}
}

// VALIDATES: the page names an instance, and shows its routes, to a user who can run
// `show network instance <name> route` and list the instances, and to no other. The
// answer for a name the user may not read is that for a name no instance has.
// PREVENTS: the name of a customer, or its routes, shown to a user whose profile denies
// them, or to anyone when no authorizer can say yes.
//
// MUTATION: take any one of the three questions, or the test of the nil authorizer, out
// of readableInstances.
func TestRoutesPageInstanceNeedsTheRight(t *testing.T) {
	backend, authorizer := loadRoutePageInstances(t)
	for _, user := range []struct {
		name       string
		authorizer aaa.Authorizer
		seesBlue   bool
	}{
		{"nored", authorizer, true},
		{"nolist", authorizer, false},
		{"noroute", authorizer, false},
		{"root", nil, false},
	} {
		bare := routesPageAs(t, user.authorizer, user.name, "")
		if strings.Contains(bare, `value="red"`) {
			t.Errorf("%s sees the name red: %s", user.name, bare)
		}
		if got := strings.Contains(bare, `value="blue"`); got != user.seesBlue {
			t.Errorf("%s sees the name blue = %v, want %v", user.name, got, user.seesBlue)
		}
		backend.Asked = nil
		denied := routesPageAs(t, user.authorizer, user.name, "?instance=red")
		if len(backend.Asked) != 0 {
			t.Errorf("%s made the page read %v", user.name, backend.Asked)
		}
		if unknown := routesPageAs(t, user.authorizer, user.name, "?instance=green"); denied != unknown {
			t.Errorf("%s can tell a denied instance from an unknown one:\n%s\n%s", user.name, denied, unknown)
		}
		if !strings.Contains(denied, "cannot show the routes") {
			t.Errorf("%s was not told that the page is refused: %s", user.name, denied)
		}
	}
}

// VALIDATES: the authorizer of the login decides, not the live one of the server.
// PREVENTS: a login whose profiles deny an instance that sees its name or its routes,
// because the server would allow them now.
//
// MUTATION: put cfg.authorizer in place of authorizerForRequest(r, cfg.authorizer) in
// HandleWorkbench.
func TestRoutesPageAsksTheAuthorizerOfTheLogin(t *testing.T) {
	backend, server := loadRoutePageInstances(t)
	store := authz.NewStore()
	store.AddProfile(authz.Profile{Name: "root", Run: authz.Section{Default: authz.Deny}})
	store.AssignProfiles("root", []string{"root"})
	session := authz.StoreAuthorizer{Store: store}

	bare := routesPageOfSession(t, server, session, "root", "")
	for _, name := range []string{"red", "blue"} {
		if strings.Contains(bare, `value="`+name+`"`) {
			t.Errorf("the page names %s, which the login denies: %s", name, bare)
		}
	}
	backend.Asked = nil
	red := routesPageOfSession(t, server, session, "root", "?instance=red")
	if len(backend.Asked) != 0 {
		t.Errorf("the page read %v for a login that denies it", backend.Asked)
	}
	if strings.Contains(red, "red0") {
		t.Errorf("the page shows the routes of red: %s", red)
	}
	if allowed := routesPageAs(t, server, "root", ""); !strings.Contains(allowed, `value="red"`) {
		t.Errorf("the server itself denies red, so this test proves nothing: %s", allowed)
	}
}

// countingAuthorizer allows all, and keeps each command it was asked for.
type countingAuthorizer struct{ asked []string }

func (a *countingAuthorizer) Authorize(_, _, command string, _ bool) bool {
	a.asked = append(a.asked, command)
	return true
}

// VALIDATES: a router with no named instance asks for no right to read one.
// PREVENTS: two more requests to a TACACS+ server for each load of the page.
//
// MUTATION: take the test of len(named) out of readableInstances.
func TestRoutesPageWithoutInstancesAsksNoRight(t *testing.T) {
	instanceroutes.Load(t, &instanceroutes.Backend{})
	authorizer := &countingAuthorizer{}
	routesPageAs(t, authorizer, "root", "")
	for _, command := range []string{"show network instance", "show route"} {
		if slices.Contains(authorizer.asked, command) {
			t.Errorf("the page asked for %q: %v", command, authorizer.asked)
		}
	}
	instanceroutes.Load(t, &instanceroutes.Backend{}, "red")
	routesPageAs(t, authorizer, "root", "")
	if !slices.Contains(authorizer.asked, "show network instance") {
		t.Errorf("the page with an instance asked for no right: %v", authorizer.asked)
	}
}

// VALIDATES: a read that fails is on the page with its cause, why it matters and a command
// to run. An error that has its own cause and command keeps them, once.
// PREVENTS: an empty table, which says that the router has no route, and a bare Go error.
//
// MUTATION: take the test of err out of HandleRoutesPage, or the test of the operator
// error out of routeReadFailure.
func TestRoutesPageShowsFailedRead(t *testing.T) {
	backend, authorizer := loadRoutePageInstances(t)
	for _, failure := range []struct {
		err  error
		want []string
	}{
		{errors.New("netlink dump interrupted"), []string{
			"The routes could not be read: netlink dump interrupted",
			"Ze cannot tell which routes the router has. To fix it: ze doctor",
		}},
		{opererr.Wrap(errors.New("connection refused"), "VPP does not answer", "the FIB is in VPP", "ze show vpp"), []string{
			"The routes could not be read: VPP does not answer<",
			"the FIB is in VPP: connection refused. To fix it: ze show vpp",
		}},
	} {
		backend.Fail[networkinstance.DefaultName] = failure.err
		page := routesPageAs(t, authorizer, "root", "")
		for _, want := range failure.want {
			if !strings.Contains(page, want) {
				t.Errorf("the page lacks %q: %s", want, page)
			}
		}
		if strings.Contains(page, "No routes found") {
			t.Errorf("the page of a failed read says that there is no route: %s", page)
		}
	}
}
