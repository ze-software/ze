// Design: docs/architecture/diagnostics/path-mtu.md -- the run in a network instance

package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/probe"
)

// publishInstances makes these the instances of the running configuration for
// one test, with tables from 1001 up.
func publishInstances(t *testing.T, names ...string) {
	t.Helper()
	instances := make([]networkinstance.Instance, 0, len(names))
	table := uint32(1001)
	for _, name := range names {
		instances = append(instances, networkinstance.Instance{Name: name, TableID: table})
		table++
	}
	registry, err := networkinstance.NewRegistry(instances)
	if err != nil {
		t.Fatalf("the instances of the test: %v", err)
	}
	previous := networkinstance.GetRegistry()
	networkinstance.SetRegistry(registry)
	t.Cleanup(func() { networkinstance.SetRegistry(previous) })
}

// showMTUIn drives the registered handler as the dispatcher does for a line of
// the instance form.
func showMTUIn(t *testing.T, instance string, args ...string) *plugin.Response {
	t.Helper()
	resp, err := registeredShowMTU(t)(&plugindispatch.CommandContext{Instance: instance}, commandtest.Args(args...))
	if err != nil {
		t.Fatalf("show mtu %v in %q: %v", args, instance, err)
	}
	return resp
}

// requireFigures checks the three figures of a host run that belong to one
// instance: the measured and the cached path MTU, and the underlay interface.
func requireFigures(t *testing.T, doc map[string]any, measured, cached float64, underlay string) {
	t.Helper()
	rows := rowsOf(t, doc, fieldMeasurements)
	if len(rows) != 1 {
		t.Fatalf("%d measurements, want 1: %v", len(rows), doc)
	}
	if got := rows[0][fieldPathMTU]; got != measured {
		t.Errorf("%s over %s is %v, want %v: %v", fieldPathMTU, underlay, got, measured, noteTexts(t, doc))
	}
	if got := rows[0][fieldCachedPathMTU]; got != cached {
		t.Errorf("%s over %s is %v, want %v", fieldCachedPathMTU, underlay, got, cached)
	}
	row, ok := doc[fieldUnderlay].(map[string]any)
	if !ok {
		t.Fatalf("the payload carries no %s: %v", fieldUnderlay, doc)
	}
	if got := row[fieldInterface]; got != underlay {
		t.Errorf("the underlay is %v, want %s", got, underlay)
	}
}

// VALIDATES: spec-vrf-4a AC-12: `show network instance red mtu host <address>`
// takes the prober, the kernel's estimate and the route from the instance red
// and names it. The bare command and the default instance answer as before. The
// command declares the instance form.
// PREVENTS: a figure of the default instance under the name of red.
//
// MUTATION: mtu.go, handleShowMTU: hand &liveDeps to the run of a named
// instance. path-mtu is then 1400.
func TestShowMTUHostAnswersForTheInstance(t *testing.T) {
	publishInstances(t, "red")
	f := newFakeDeps()
	f.paths[peerA] = clampedAt(1400)
	f.cached[peerA] = 1400
	f.install(t)
	var asked []string
	liveDeps.inInstance = func(deps mtuDeps, instance networkinstance.Ref) mtuDeps {
		asked = append(asked, instance.Device())
		deps.openProber = func(context.Context, netip.Addr, netip.Addr, probe.DFMode) (targetProber, error) {
			return &fakeProber{fakePath: clampedAt(1300)}, nil
		}
		deps.kernelPathMTU = func(context.Context, netip.Addr) (uint32, error) { return 1300, nil }
		deps.routeInterface = func(netip.Addr) (string, error) { return "eth7", nil }
		return deps
	}

	if !command.AnswersInInstance(commandPathShowMTU) {
		t.Errorf("%s does not declare that it answers in an instance", commandPathShowMTU)
	}

	resp := showMTUIn(t, "red", argHost, peerA.String())
	if resp.Status != plugin.StatusDone {
		t.Fatalf("status %q, error %q", resp.Status, resp.Error)
	}
	doc := payloadOf(t, resp)
	if got := text(t, doc, fieldNetworkInstance); got != "red" {
		t.Errorf("%s is %q, want red", fieldNetworkInstance, got)
	}
	requireFigures(t, doc, 1300, 1300, "eth7")

	for _, instance := range []string{"", networkinstance.DefaultName} {
		doc := payloadOf(t, showMTUIn(t, instance, argHost, peerA.String()))
		if _, present := doc[fieldNetworkInstance]; present {
			t.Errorf("instance %q: the answer of the default instance carries %s", instance, fieldNetworkInstance)
		}
		requireFigures(t, doc, 1400, 1400, f.underlay)
	}
	if !slices.Equal(asked, []string{"red"}) {
		t.Errorf("the reads were made for the devices %q, want red once", asked)
	}
}

// VALIDATES: spec-vrf-4a step 8: without `host` the instance form is refused
// with the problem, the reason and the fix, and nothing is probed. A name no
// instance has is refused too.
// PREVENTS: the tunnels of the default instance shown as those of red.
//
// MUTATION: mtu.go, handleShowMTU: remove the call of refuseTunnelsInInstance.
func TestShowMTUInInstanceNeedsAHost(t *testing.T) {
	publishInstances(t, "red")
	f := newFakeDeps()
	f.install(t)
	liveDeps.inInstance = func(deps mtuDeps, _ networkinstance.Ref) mtuDeps { return deps }
	for _, args := range [][]string{nil, {argExhaustive}} {
		resp := showMTUIn(t, "red", args...)
		if resp.Status != plugin.StatusError {
			t.Fatalf("show mtu %v in red answered %q, want a refusal", args, resp.Status)
		}
		for _, want := range []string{
			"show mtu measures the tunnels of the default instance only",
			"the tunnels send their outer packets from the default instance",
		} {
			if !strings.Contains(resp.Error, want) {
				t.Errorf("refusal %q does not say %q", resp.Error, want)
			}
		}
		if !strings.HasSuffix(resp.Error, "fix: show network instance red mtu host <address>") {
			t.Errorf("refusal %q does not end with its fix", resp.Error)
		}
	}
	resp := showMTUIn(t, "green", argHost, peerA.String())
	if resp.Status != plugin.StatusError {
		t.Fatalf("an unknown instance answered %q, want a refusal", resp.Status)
	}
	if !strings.Contains(resp.Error, `"green"`) {
		t.Errorf("refusal %q does not name the instance", resp.Error)
	}
	if len(f.probers) != 0 {
		t.Errorf("%d probers were opened by refused lines", len(f.probers))
	}
}

// VALIDATES: spec-vrf-4a K-12 for the production reads: the kernel's estimate is
// asked through the device of the instance, so an instance with no device is an
// error that names it.
// PREVENTS: liveDepsIn dropping the instance. The prober and the route are
// proven by TestShowMTUInInstanceUsesItsTable, which needs the kernel.
//
// MUTATION: run.go, liveDepsIn: hand "" to probe.KernelPathMTU.
func TestLiveEstimateIsAskedInTheInstance(t *testing.T) {
	const absent = "zenored"
	publishInstances(t, absent)
	instance, err := networkinstance.GetRegistry().Ref(absent)
	if err != nil {
		t.Fatal(err)
	}
	mtu, err := liveDepsIn(mtuDeps{}, instance).kernelPathMTU(context.Background(), netip.MustParseAddr("127.0.0.1"))
	if err == nil {
		t.Fatalf("an instance with no device answered the estimate %d", mtu)
	}
	if !strings.Contains(err.Error(), absent) {
		t.Errorf("error %q does not name the instance", err)
	}
}

// VALIDATES: spec-vrf-4a K-12: a run in red sends no probe and asks no estimate when the
// route read finds no route in red, or fails. No route is a refusal; a failed read is an
// answer that measured nothing and names red. A route that is lost during the run takes the
// figures with it.
// PREVENTS: a path MTU of the main table under the name of red, when the unreachable
// default route of red is missing.
//
// MUTATION: instance.go, runMTUInInstance: remove the first test of ErrNoRouteInInstance
// ("no route"), the call of sendNothing ("unreadable"), or the second read of the route
// ("lost" and "device gone").
func TestShowMTUInInstanceNeedsARoute(t *testing.T) {
	publishInstances(t, "red")
	noRoute := fmt.Errorf("no route to the host in red: %w", iface.ErrNoRouteInInstance)
	gone := errors.New("link not found")
	for _, tc := range []struct {
		name    string
		before  error
		after   error
		refusal string // "" wants an answer that measured nothing
		probed  bool
	}{
		{name: "no route", before: noRoute, after: noRoute, refusal: noRoute.Error()},
		{name: "unreadable", before: gone, after: gone},
		{name: "lost", after: noRoute, refusal: noRoute.Error(), probed: true},
		{name: "device gone", after: gone, refusal: "fix: show network instance red route", probed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeDeps()
			f.paths[peerA] = clampedAt(1400)
			f.install(t)
			estimates := 0
			liveDeps.inInstance = func(deps mtuDeps, _ networkinstance.Ref) mtuDeps {
				deps.kernelPathMTU = func(context.Context, netip.Addr) (uint32, error) {
					estimates++
					return 1400, nil
				}
				deps.routeInterface = func(netip.Addr) (string, error) {
					err := tc.before
					if len(f.probers) > 0 {
						err = tc.after
					}
					if err != nil {
						return "", err
					}
					return f.underlay, nil
				}
				return deps
			}

			resp := showMTUIn(t, "red", argHost, peerA.String())
			if probed := len(f.probers) > 0; probed != tc.probed {
				t.Errorf("a prober was opened = %v, want %v", probed, tc.probed)
			}
			if asked := estimates > 0; asked != tc.probed {
				t.Errorf("the estimate was asked = %v, want %v", asked, tc.probed)
			}
			if tc.refusal != "" {
				if resp.Status != plugin.StatusError {
					t.Fatalf("status %q, want a refusal", resp.Status)
				}
				if !strings.Contains(resp.Error, tc.refusal) {
					t.Errorf("refusal %q does not say %q", resp.Error, tc.refusal)
				}
				return
			}
			doc := payloadOf(t, resp)
			if got := text(t, doc, fieldStatus); got != runStatusNothingMeasured.String() {
				t.Errorf("status %q, want %q", got, runStatusNothingMeasured)
			}
			if !hasNoteContaining(t, doc, `no probe was sent in network instance "red"`) {
				t.Errorf("no note says that nothing was sent: %v", noteTexts(t, doc))
			}
		})
	}
}
