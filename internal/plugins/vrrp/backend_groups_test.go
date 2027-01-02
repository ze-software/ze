// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- a driver answers for each group
// Related: backend.go -- ApplyError, driverReport
// Related: groupkeeper.go -- the worker that tries a refused group again
//
// VALIDATES: spec-vrrp-follows-a-commit AC-11 and AC-15, from the receipt of the commit to
// the finding, over a fake driver.
// PREVENTS: a finding that names a group that runs, and a refused group that nobody tries
// again.

package vrrp

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/test/sim"
)

var errVPPRefused = errors.New("VPP refused the group")

// refusingDriver takes every group but those that it refuses, by name. It keeps a group
// of refused that the configuration removed.
type refusingDriver struct {
	fakeVRRPDriver
	refused map[string]bool
	running map[string]GroupSpec
}

func (d *refusingDriver) Apply(specs []GroupSpec) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.applied = append(d.applied, slices.Clone(specs))
	var failed ApplyError
	wanted := map[string]bool{}
	for i := range specs {
		wanted[specs[i].Name] = true
		if d.refused[specs[i].Name] {
			failed.NotApplied = append(failed.NotApplied, GroupFailure{Spec: specs[i], Err: errVPPRefused})
			continue
		}
		d.running[specs[i].Name] = specs[i]
	}
	for name := range d.running {
		if wanted[name] {
			continue
		}
		if d.refused[name] {
			failed.NotRemoved = append(failed.NotRemoved, GroupFailure{Spec: d.running[name], Err: errVPPRefused})
			continue
		}
		delete(d.running, name)
	}
	return failed.ErrorOrNil()
}

func (d *refusingDriver) refuse(name string, refused bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.refused[name] = refused
}

func (d *refusingDriver) applies() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.applied)
}

func lanGroup(name string, vrid uint8) GroupSpec {
	spec := testSpec()
	spec.Interface, spec.ParentDevice = "lan", "lan"
	spec.Name, spec.VRID = name, vrid
	return spec
}

// newDriverRig runs the worker over driver, with the first groups started.
func newDriverRig(t *testing.T, driver Driver, first ...GroupSpec) (*groupKeeper, *sim.FakeClock) {
	t.Helper()
	t.Cleanup(snapshotBackends())
	backendsMu.Lock()
	delete(registeredBackends, BackendVPP)
	backendsMu.Unlock()
	if err := RegisterBackend(BackendVPP, nil, func(BackendDeps) (Driver, error) { return driver, nil }); err != nil {
		t.Fatalf("register the driver: %v", err)
	}
	eng, _ := newTestEngine(t)
	host := newBackendHost(eng, BackendDeps{Logger: logger}, false)
	clk := sim.NewFakeClock(time.Unix(0, 0).UTC())
	groups := newGroupKeeper(host, clk)
	groups.startGroups(groupConfig{backend: BackendVPP, specs: first})
	done := make(chan struct{})
	go func() {
		defer close(done)
		groups.run()
	}()
	t.Cleanup(func() {
		groups.halt()
		<-done
		host.stop()
	})
	return groups, clk
}

func acceptCommit(groups *groupKeeper, id string, specs ...GroupSpec) {
	groups.checkCommit(groupConfig{backend: BackendVPP, specs: specs})
	groups.applyCommit()
	groups.commitApplied(id)
	groups.endCommit(id, true)
}

func awaitDriver(t *testing.T, what string, holds func() bool) {
	t.Helper()
	deadline := time.Now().Add(keeperDeadline)
	for !holds() {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not happen", what)
		}
		time.Sleep(time.Millisecond)
	}
}

// TestVRRPRetriesAGroupThatVPPRefused proves that a commit whose group VPP refuses is
// accepted, that the finding names this group alone, and that the worker asks again until
// VPP takes it.
//
// VALIDATES: AC-11.
func TestVRRPRetriesAGroupThatVPPRefused(t *testing.T) {
	driver := &refusingDriver{refused: map[string]bool{"cameras": true}, running: map[string]GroupSpec{}}
	guests, cameras := lanGroup("guests", 20), lanGroup("cameras", 40)
	groups, clk := newDriverRig(t, driver, guests)

	acceptCommit(groups, "tx-1", cameras, guests)
	awaitDriver(t, "the apply of the accepted groups", groups.settled)
	waiting := groups.status().waiting
	if len(waiting) != 1 {
		t.Fatalf("waiting groups = %+v, want cameras alone", waiting)
	}
	if waiting[0].spec.Name != "cameras" {
		t.Errorf("waiting group = %s, want cameras", waiting[0].spec.Name)
	}
	if !errors.Is(waiting[0].err, errVPPRefused) {
		t.Errorf("reason = %v, want the answer of VPP", waiting[0].err)
	}

	for i, delay := range []time.Duration{time.Second, 2 * time.Second} {
		if !clk.AwaitTimers(1, keeperDeadline) {
			t.Fatalf("attempt %d: the worker armed no timer", i)
		}
		if delay == 2*time.Second {
			driver.refuse("cameras", false)
		}
		before := driver.applies()
		clk.Add(delay)
		awaitDriver(t, "the next attempt", func() bool { return driver.applies() > before })
	}
	awaitDriver(t, "the end of the finding", func() bool { return len(groups.status().waiting) == 0 })
}

// TestVRRPNamesAGroupThatVPPDidNotRemove proves that a removal that VPP refuses is in the
// finding while every group of the configuration runs, and that the worker repeats it.
//
// VALIDATES: AC-15, and the removal that VPP refuses.
func TestVRRPNamesAGroupThatVPPDidNotRemove(t *testing.T) {
	driver := &refusingDriver{refused: map[string]bool{}, running: map[string]GroupSpec{}}
	gateway, guests := lanGroup("gateway", 10), lanGroup("guests", 20)
	groups, clk := newDriverRig(t, driver, gateway, guests)

	driver.refuse("gateway", true)
	acceptCommit(groups, "tx-1", guests)
	awaitDriver(t, "the apply of the accepted groups", groups.settled)
	status := groups.status()
	if len(status.waiting) != 0 {
		t.Errorf("waiting groups = %+v, want none: guests runs", status.waiting)
	}
	if len(status.removed) != 1 {
		t.Fatalf("groups not removed = %+v, want gateway", status.removed)
	}
	if status.removed[0].spec.Name != "gateway" {
		t.Errorf("group not removed = %s, want gateway", status.removed[0].spec.Name)
	}
	if !errors.Is(status.removed[0].err, errVPPRefused) {
		t.Fatalf("the finding has %v, want the answer of VPP for gateway", status.removed[0].err)
	}

	if !clk.AwaitTimers(1, keeperDeadline) {
		t.Fatal("the worker armed no timer")
	}
	driver.refuse("gateway", false)
	clk.Add(groupRetryFirst)
	awaitDriver(t, "the end of the finding", func() bool { return len(groups.status().removed) == 0 })
}

// TestDriverReportAnswersForEachGroup proves what backendHost makes of each answer of a
// driver.
func TestDriverReportAnswersForEachGroup(t *testing.T) {
	gateway, guests, cameras := lanGroup("gateway", 10), lanGroup("guests", 20), lanGroup("cameras", 40)
	errStray := errors.New("an unknown virtual router stays")
	specs := []GroupSpec{cameras, guests}
	for _, tc := range []struct {
		name   string
		answer error
		want   []groupOutcome
		err    error
	}{
		{"every group runs", nil, []groupOutcome{groupRuns, groupRuns}, nil},
		{"no answer for single groups", errVPPRefused, []groupOutcome{groupRefused, groupRefused}, errVPPRefused},
		{
			"one group refused",
			&ApplyError{NotApplied: []GroupFailure{{Spec: cameras, Err: errVPPRefused}}},
			[]groupOutcome{groupRefused, groupRuns},
			nil,
		},
		{
			"one group not removed",
			&ApplyError{NotRemoved: []GroupFailure{{Spec: gateway, Err: errVPPRefused}}},
			[]groupOutcome{groupRuns, groupRuns, groupNotRemoved},
			errVPPRefused,
		},
		{"a stray virtual router", &ApplyError{Stray: errStray}, []groupOutcome{groupRuns, groupRuns}, errStray},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report := driverReport(specs, tc.answer)
			if !errors.Is(report.err, tc.err) {
				t.Errorf("failure of the pass = %v, want %v", report.err, tc.err)
			}
			got := make([]groupOutcome, 0, len(report.groups))
			for i := range report.groups {
				result := &report.groups[i]
				got = append(got, result.outcome)
				if (result.err == nil) != (result.outcome == groupRuns) {
					t.Errorf("%s: outcome %d with error %v", result.spec.Name, result.outcome, result.err)
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("outcomes = %v, want %v", got, tc.want)
			}
		})
	}
}
