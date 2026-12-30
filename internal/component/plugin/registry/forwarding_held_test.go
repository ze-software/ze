// Design: docs/architecture/fib/README.md -- the routes the kernel still holds
// Related: forwarding_held.go -- ForwardingStateHeld

package registry

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// heldPlane is one forwarding plane of the test below: keeps is its answer to
// ForwardingStatePreserved and answer its answer about the routes. A nil answer
// is a plane that declares none.
type heldPlane struct {
	name   string
	keeps  bool
	answer func(routes []ForwardingRoute) ([]bool, error)
}

// Goal: a route is held only when every plane that preserves its routes holds
// it, and whatever cannot answer holds nothing and says so.
// Method: register planes whose answers are fixed, ask about two routes, and
// compare each answer and the error.
//
// VALIDATES: AC-9 (c), AC-16 -- ForwardingStateHeld.
// PREVENTS: a route that one plane lost being seeded because another holds it,
// and a plane that gives no answer being read as one that holds the route.
func TestForwardingStateHeldNeedsEveryPreservingPlane(t *testing.T) {
	routes := []ForwardingRoute{
		{Prefix: netip.MustParsePrefix("192.0.2.0/24"), Table: 254},
		{Prefix: netip.MustParsePrefix("192.0.2.0/24"), Table: 1001},
	}
	says := func(held ...bool) func([]ForwardingRoute) ([]bool, error) {
		return func(asked []ForwardingRoute) ([]bool, error) {
			if len(asked) != len(routes) {
				t.Errorf("the plane was asked about %d routes, want %d", len(asked), len(routes))
			}
			return held, nil
		}
	}
	neverAsked := func([]ForwardingRoute) ([]bool, error) {
		t.Error("a plane that flushes its routes was asked what it holds")
		return []bool{true, true}, nil
	}
	fails := func([]ForwardingRoute) ([]bool, error) { return nil, errors.New("listing refused") }

	for _, tc := range []struct {
		name    string
		planes  []heldPlane
		want    []bool
		wantErr string
	}{
		{name: "no plane preserves", planes: []heldPlane{{"flushes", false, neverAsked}}, want: []bool{false, false}},
		{name: "one plane answers for each route", planes: []heldPlane{{"kernel", true, says(true, false)}}, want: []bool{true, false}},
		{name: "every plane has to hold the route", planes: []heldPlane{
			{"kernel", true, says(true, true)}, {"second", true, says(false, true)},
		}, want: []bool{false, true}},
		{name: "a plane that flushes is not asked", planes: []heldPlane{
			{"kernel", true, says(true, true)}, {"flushes", false, neverAsked},
		}, want: []bool{true, true}},
		{name: "a plane with no answer holds nothing", planes: []heldPlane{
			{"kernel", true, says(true, true)}, {"silent", true, nil},
		}, want: []bool{false, false}, wantErr: `"silent"`},
		{name: "a failed listing holds nothing", planes: []heldPlane{
			{"kernel", true, says(true, true)}, {"second", true, fails},
		}, want: []bool{false, false}, wantErr: "listing refused"},
		{name: "an answer of another length holds nothing", planes: []heldPlane{
			{"kernel", true, says(true)},
		}, want: []bool{false, false}, wantErr: "1 answers for 2 routes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap := Snapshot()
			t.Cleanup(func() { Restore(snap) })
			Reset()
			tree := make(map[string]any)
			var writers []string
			for _, plane := range tc.planes {
				reg := preservingReg(plane.name, "plane-"+plane.name)
				reg.HoldsForwardingState = plane.answer
				if err := Register(reg); err != nil {
					t.Fatal(err)
				}
				keeps := "no"
				if plane.keeps {
					keeps = "yes"
				}
				writers = append(writers, plane.name)
				tree["plane-"+plane.name] = map[string]any{"keeps": keeps}
			}

			held, err := ForwardingStateHeld(tree, writers, routes)
			if !slices.Equal(held, tc.want) {
				t.Errorf("held = %v, want %v", held, tc.want)
			}
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("error = %v, want none", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("no error, want one that names %s", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error = %v, want it to name %s", err, tc.wantErr)
			}
		})
	}
}

// Goal: a plane that would keep its routes, and does not run, has no say.
// Method: register two preserving planes, hand over the name of one as the writer
// that runs, and make the other fail the test when it is asked.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects D16, "The writer that runs".
// PREVENTS: routes counted as lost because a plane that installs none does not hold
// them, and a reported failure of a plane the configuration does not run.
func TestForwardingStateHeldDoesNotAskAPlaneThatDoesNotRun(t *testing.T) {
	snap := Snapshot()
	t.Cleanup(func() { Restore(snap) })
	Reset()
	runs, idle := preservingReg("runs", "plane-a"), preservingReg("idle", "plane-b")
	runs.HoldsForwardingState = func([]ForwardingRoute) ([]bool, error) { return []bool{true}, nil }
	idle.HoldsForwardingState = func([]ForwardingRoute) ([]bool, error) {
		t.Error("a plane that does not run was asked what it holds")
		return nil, errors.New("not running")
	}
	for _, reg := range []Registration{runs, idle} {
		if err := Register(reg); err != nil {
			t.Fatal(err)
		}
	}
	tree := map[string]any{"plane-a": map[string]any{"keeps": "yes"}, "plane-b": map[string]any{"keeps": "yes"}}
	routes := []ForwardingRoute{{Prefix: netip.MustParsePrefix("192.0.2.0/24"), Table: 254}}
	for _, tc := range []struct {
		writers []string
		want    []bool
	}{
		{[]string{"runs"}, []bool{true}},
		{nil, []bool{false}},
	} {
		held, err := ForwardingStateHeld(tree, tc.writers, routes)
		if err != nil {
			t.Errorf("writers %v: error = %v, want none", tc.writers, err)
		}
		if !slices.Equal(held, tc.want) {
			t.Errorf("writers %v: held = %v, want %v", tc.writers, held, tc.want)
		}
	}
}
