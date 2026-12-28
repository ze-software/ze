// Design: ai/rules/repo-maintenance.md -- doctor checks owned by the plugin that
// owns the runtime dependency
// Related: doctor.go -- checkVPPLCPPlugin and lcpEnabled under test

package ifacevpp

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"go.fd.io/govpp/api"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

var errLCPPluginMissing = &api.CompatibilityError{
	IncompatibleMessages: []string{"lcp_itf_pair_add_del"},
}

// fakeLCPProbe answers for the running VPP binary API and counts calls. A test
// can then assert that a skip opened NO probe and that configured sockets
// reach the probe.
type fakeLCPProbe struct {
	err      error
	calls    int
	sockPath string
}

func (f *fakeLCPProbe) run(_ context.Context, sockPath string) error {
	f.calls++
	f.sockPath = sockPath
	return f.err
}

// installLCPPluginProbe points checkVPPLCPPlugin at fake for one test and
// restores the real probe afterwards. A nil fake installs a nil probe, which is
// what every platform VPP does not run on carries (defaultLCPPluginProbe).
func installLCPPluginProbe(t *testing.T, fake *fakeLCPProbe) {
	t.Helper()
	saved := lcpPluginProbe
	t.Cleanup(func() { lcpPluginProbe = saved })
	if fake == nil {
		lcpPluginProbe = nil
		return
	}
	lcpPluginProbe = fake.run
}

// lcpTree builds a config tree with a vpp/lcp container, optionally setting the
// `enabled` leaf. Passing "" omits the leaf, which is the YANG-default (on) case.
func lcpTree(enabled string) *config.Tree {
	tree := config.NewTree()
	vpp := config.NewTree()
	lcp := config.NewTree()
	if enabled != "" {
		lcp.Set("enabled", enabled)
	}
	vpp.SetContainer("lcp", lcp)
	tree.SetContainer("vpp", vpp)
	return tree
}

// vppEnabledTree builds a config tree with a vpp container whose `enabled` leaf
// is set to enabled (or omitted when ""), and no lcp container.
func vppEnabledTree(enabled string) *config.Tree {
	tree := config.NewTree()
	vpp := config.NewTree()
	if enabled != "" {
		vpp.Set("enabled", enabled)
	}
	tree.SetContainer("vpp", vpp)
	return tree
}

// TestLCPEnabledTreatsAbsentLeafAsOn pins the gate the whole check hangs on.
//
// VALIDATES: fixit-vpp-lcp-reachability AC-11 -- the check skips when LCP is
// off, and engages when it is on.
//
// PREVENTS: reading a missing `lcp` container under `vpp { enabled true; }` or
// a missing `enabled` leaf as "off". The YANG default of vpp.lcp.enabled is on,
// so both `vpp { enabled true; }` and `vpp { lcp { } }` load linux_cp_plugin.so
// via startup.conf (component/vpp/startupconf.go); treating either as off would
// silently skip the diagnostic for the very config shapes most likely to be
// written by hand.
func TestLCPEnabledTreatsAbsentLeafAsOn(t *testing.T) {
	vppDisabledWithLCP := lcpTree("true")
	vppDisabledWithLCP.GetContainer("vpp").Set("enabled", "false")

	vppEnabledLCPDisabled := lcpTree("false")
	vppEnabledLCPDisabled.GetContainer("vpp").Set("enabled", "true")

	vppEnabledLCPDefault := lcpTree("")
	vppEnabledLCPDefault.GetContainer("vpp").Set("enabled", "true")

	for _, tt := range []struct {
		name string
		tree *config.Tree
		want bool
	}{
		{"no vpp container at all", config.NewTree(), false},
		{"empty vpp container (vpp.enabled defaults to false)", vppEnabledTree(""), false},
		{"vpp explicitly disabled, no lcp container", vppEnabledTree("false"), false},
		{"vpp explicitly disabled overrides lcp enabled", vppDisabledWithLCP, false},
		{"vpp enabled, lcp container omitted (YANG default on)", vppEnabledTree("true"), true},
		{"vpp enabled, lcp present, enabled omitted (YANG default on)", vppEnabledLCPDefault, true},
		{"vpp enabled, lcp explicitly disabled", vppEnabledLCPDisabled, false},
		{"lcp present, enabled omitted (YANG default on)", lcpTree(""), true},
		{"lcp explicitly enabled", lcpTree("true"), true},
		{"lcp explicitly disabled", lcpTree("false"), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := lcpEnabled(tt.tree); got != tt.want {
				t.Fatalf("lcpEnabled() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestCheckVPPLCPPluginSkipsWhenNotApplicable covers every no-probe path.
//
// VALIDATES: AC-11 -- with LCP disabled, or on a host VPP does not run on, the
// check returns nothing and opens NO probe.
//
// PREVENTS: an unconditional vppctl exec. Doctor runs on every `ze doctor`. An
// exec on a host that cannot run VPP warns about a dependency the operator never
// asked for. The call counter is what makes this assert the SKIP. A check that
// probed and then discarded the answer would also return nothing, and only
// fake.calls tells the two apart.
func TestCheckVPPLCPPluginSkipsWhenNotApplicable(t *testing.T) {
	t.Run("lcp disabled opens no probe", func(t *testing.T) {
		// The fake answers "plugin absent", so anything that probes reports.
		fake := &fakeLCPProbe{err: errLCPPluginMissing}
		installLCPPluginProbe(t, fake)
		got := checkVPPLCPPlugin(diagnostic.DoctorCheckContext{Tree: lcpTree("false")})
		if len(got) != 0 {
			t.Fatalf("expected no diagnostics with lcp disabled, got %v", got)
		}
		if fake.calls != 0 {
			t.Fatalf("lcp is disabled; expected no probe, got %d calls", fake.calls)
		}
	})

	t.Run("nil tree opens no probe", func(t *testing.T) {
		fake := &fakeLCPProbe{err: errLCPPluginMissing}
		installLCPPluginProbe(t, fake)
		if got := checkVPPLCPPlugin(diagnostic.DoctorCheckContext{}); len(got) != 0 {
			t.Fatalf("expected no diagnostics for a nil tree, got %v", got)
		}
		if fake.calls != 0 {
			t.Fatalf("there is no config to check; expected no probe, got %d calls", fake.calls)
		}
	})

	t.Run("platform without vpp yields nothing", func(t *testing.T) {
		// A nil probe is what defaultLCPPluginProbe returns off Linux. This
		// drives the non-Linux path on every platform, not only on the one the
		// test binary runs on.
		installLCPPluginProbe(t, nil)
		got := checkVPPLCPPlugin(diagnostic.DoctorCheckContext{Tree: lcpTree("true")})
		if len(got) != 0 {
			t.Fatalf("VPP is Linux-only; expected no diagnostics here, got %v", got)
		}
	})
}

// TestCheckVPPLCPPluginMissingIsAnError drives the case the check exists for.
//
// VALIDATES: AC-4 -- `lcp.enabled` is true and the running VPP does not load
// linux_cp_plugin.so, so `ze doctor` reports an actionable diagnostic BEFORE
// apply, naming the linux_cp API as unavailable on the running VPP.
//
// PREVENTS: the diagnostic going silent for a VPP that answered. The probe
// SUCCEEDED here, so the plugin set is known, and it is certain that no interface gets its Linux device.
// Severity is Error, not the Warning a failed probe earns, and `ze doctor` must
// then report the host as not ready (doctor.go, Run).
func TestCheckVPPLCPPluginMissingIsAnError(t *testing.T) {
	fake := &fakeLCPProbe{err: errLCPPluginMissing}
	installLCPPluginProbe(t, fake)

	got := checkVPPLCPPlugin(diagnostic.DoctorCheckContext{Tree: lcpTree("true")})
	if len(got) != 1 {
		t.Fatalf("expected exactly one diagnostic for a VPP without linux_cp, got %v", got)
	}
	if got[0].Code != "doctor-vpp-lcp-plugin" {
		t.Fatalf("diagnostic code = %q, want doctor-vpp-lcp-plugin", got[0].Code)
	}
	if got[0].Severity != diagnostic.SeverityError {
		t.Fatalf("severity = %q, want %q: the probe answered, so it is certain that no interface gets its Linux device", got[0].Severity, diagnostic.SeverityError)
	}
	if !strings.Contains(got[0].Message, lcpPluginSO) {
		t.Fatalf("message does not name %s, so it is not actionable: %q", lcpPluginSO, got[0].Message)
	}
	if !strings.Contains(got[0].Message, "linux_cp API") {
		t.Fatalf("message does not name the unavailable linux_cp API (AC-4): %q", got[0].Message)
	}
	if fake.calls != 1 {
		t.Fatalf("expected one probe of the running VPP, got %d", fake.calls)
	}
}

// TestCheckVPPLCPPluginMissingWhenLCPBlockOmitted proves the check fires when
// vpp.enabled is true and the lcp container is omitted (YANG default on).
//
// VALIDATES: spec-bgp-netns -- a VPP without linux_cp_plugin.so reports
// doctor-vpp-lcp-plugin even when the operator wrote `vpp { enabled true; }`
// without spelling out an explicit `lcp { }` block.
//
// PREVENTS: silent skip of doctor-vpp-lcp-plugin on the default VPP config.
func TestCheckVPPLCPPluginMissingWhenLCPBlockOmitted(t *testing.T) {
	fake := &fakeLCPProbe{err: errLCPPluginMissing}
	installLCPPluginProbe(t, fake)

	got := checkVPPLCPPlugin(diagnostic.DoctorCheckContext{Tree: vppEnabledTree("true")})
	if len(got) != 1 {
		t.Fatalf("expected one diagnostic for vpp { enabled true; } without linux_cp, got %v", got)
	}
	if got[0].Code != codeDoctorVPPLCPPlugin || got[0].Severity != diagnostic.SeverityError {
		t.Fatalf("got %+v, want error %s", got[0], codeDoctorVPPLCPPlugin)
	}
	if !strings.Contains(got[0].Message, lcpPluginSO) {
		t.Fatalf("message does not name %s: %q", lcpPluginSO, got[0].Message)
	}
}

// TestCheckVPPLCPPluginPresentSilent pins the other half of the same answer.
//
// VALIDATES: AC-5 -- `lcp.enabled` is true and the plugin IS present, so there
// is no diagnostic.
//
// PREVENTS: a check that reports on every VPP. LCP is on by YANG default
// (ze-vpp-conf.yang), so a false positive here would fire on every correct VPP
// deployment and, at Error severity, would call a healthy host not ready.
func TestCheckVPPLCPPluginPresentSilent(t *testing.T) {
	fake := &fakeLCPProbe{}
	installLCPPluginProbe(t, fake)

	if got := checkVPPLCPPlugin(diagnostic.DoctorCheckContext{Tree: lcpTree("true")}); len(got) != 0 {
		t.Fatalf("the running VPP loads %s; expected no diagnostics, got %v", lcpPluginSO, got)
	}
	if fake.calls != 1 {
		t.Fatalf("expected one probe of the running VPP, got %d", fake.calls)
	}
}

// TestCheckVPPLCPPluginProbeUnavailable covers the answer the check cannot give.
//
// VALIDATES: AC-6 -- VPP is unreachable at doctor time, so the check degrades
// to a warning ABOUT THE PROBE and never claims the plugin is missing.
//
// PREVENTS: reading a probe failure as evidence about the plugin set. vppctl
// exits non-zero for an absent binary, an absent socket and a wedged VPP alike;
// reporting an Error there would tell an operator to rebuild VPP when the real
// problem is that VPP is not running.
func TestCheckVPPLCPPluginProbeUnavailable(t *testing.T) {
	fake := &fakeLCPProbe{err: errors.New("dial unix /run/ze-vpp/api.sock: connect: connection refused")}
	installLCPPluginProbe(t, fake)

	got := checkVPPLCPPlugin(diagnostic.DoctorCheckContext{Tree: lcpTree("")})
	if len(got) != 1 {
		t.Fatalf("expected exactly one diagnostic when the probe fails, got %v", got)
	}
	if got[0].Severity != diagnostic.SeverityWarning {
		t.Fatalf("severity = %q, want %q: a failed probe is not evidence about the plugin set", got[0].Severity, diagnostic.SeverityWarning)
	}
	if !strings.Contains(got[0].Message, "could not be probed") {
		t.Fatalf("message does not say the probe failed: %q", got[0].Message)
	}
	if strings.Contains(got[0].Message, "does not load") {
		t.Fatalf("message claims the plugin is missing on a failed probe: %q", got[0].Message)
	}
	if !strings.Contains(got[0].Message, "connection refused") {
		t.Fatalf("message drops the probe error, leaving the operator nothing to act on: %q", got[0].Message)
	}
}

func TestCheckVPPLCPPluginUntrustedOutputWarns(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
	}{
		{"eof before reply", io.EOF},
		{"unexpected eof mid-message", io.ErrUnexpectedEOF},
		{"timeout waiting on api", context.DeadlineExceeded},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeLCPProbe{err: tt.err}
			installLCPPluginProbe(t, fake)

			got := checkVPPLCPPlugin(diagnostic.DoctorCheckContext{Tree: lcpTree("true")})
			if len(got) != 1 {
				t.Fatalf("expected exactly one diagnostic for an untrustworthy probe answer, got %v", got)
			}
			if got[0].Severity != diagnostic.SeverityWarning {
				t.Fatalf("severity = %q, want %q: a failed API read is not evidence about the plugin set", got[0].Severity, diagnostic.SeverityWarning)
			}
			if !strings.Contains(got[0].Message, "could not be probed") {
				t.Fatalf("message does not say the probe could not answer: %q", got[0].Message)
			}
			if strings.Contains(got[0].Message, "does not load") {
				t.Fatalf("message claims the plugin is missing on error that proves nothing: %q", got[0].Message)
			}
			if !strings.Contains(got[0].Message, tt.err.Error()) {
				t.Fatalf("message drops the API error %q: %q", tt.err.Error(), got[0].Message)
			}
			if got[0].Fix != fixLCPPluginCheck {
				t.Fatalf("fix = %q, want %q", got[0].Fix, fixLCPPluginCheck)
			}
		})
	}
}

// TestVPPLCPPluginCheckIsRegistered proves the check reaches BOTH registries
// `ze doctor` reads: the DOCTOR-CHECK registry that decides whether the check
// runs at all, and the diagnostic-CODE registry `ze show diagnostic` resolves against.
//
// VALIDATES: AC-7 -- the check is registered and its diagnostic code is known.
//
// PREVENTS: the shape ai/rules/repo-maintenance.md exists to stop: a check that is
// implemented and unit-tested but never runs, because nothing registered it.
// The code half alone does NOT prevent it. codes.go registers the code
// independently of registerDoctorChecks (doctor.go), so deleting the
// vpp-lcp-plugin entry there leaves every Lookup assertion green while nothing
// ever calls the check. The registry entry is also FETCHED AND CALLED, because
// a name in the registry proves something registered, not that
// checkVPPLCPPlugin is what `ze doctor` runs.
func TestVPPLCPPluginCheckIsRegistered(t *testing.T) {
	// Built-in codes are registered by the binary entry point, not by init(),
	// so a package-level test has to ask for them.
	diagnostic.RegisterBuiltinCodes()

	meta := diagnostic.Lookup("doctor-vpp-lcp-plugin")
	if meta == nil {
		t.Fatal("diagnostic code doctor-vpp-lcp-plugin is not registered; ze show diagnostic would not resolve it")
	}
	if meta.Description == "" {
		t.Fatal("registered code has no description; ze show diagnostic would print nothing useful")
	}

	// DoctorPhasePostConfig is the phase registerDoctorChecks declares, and the
	// phase is what the runner iterates: a check registered under another one
	// never runs for a parsed config.
	var entry diagnostic.DoctorCheck
	for _, check := range diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhasePostConfig) {
		if check.Name == "vpp-lcp-plugin" {
			entry = check
			break
		}
	}
	if entry.Name == "" {
		t.Fatalf("doctor check vpp-lcp-plugin is not registered for DoctorPhasePostConfig; ze doctor would never run it. Registered names: %v", diagnostic.DoctorCheckNames())
	}
	if !slices.Contains(entry.Codes, "doctor-vpp-lcp-plugin") {
		t.Fatalf("registered check declares codes %v, so ze doctor cannot map its diagnostic back to the check", entry.Codes)
	}
	if entry.Check == nil {
		t.Fatal("registered check carries no check function; ze doctor would execute nothing")
	}

	fake := &fakeLCPProbe{err: errLCPPluginMissing}
	installLCPPluginProbe(t, fake)
	got := entry.Check(diagnostic.DoctorCheckContext{Tree: lcpTree("true")})
	if len(got) != 1 {
		t.Fatalf("the registered entry does not dispatch to checkVPPLCPPlugin; expected one diagnostic, got %v", got)
	}
	if got[0].Code != "doctor-vpp-lcp-plugin" {
		t.Fatalf("the registered entry emitted code %q, so it is not checkVPPLCPPlugin", got[0].Code)
	}
	if got[0].Severity != diagnostic.SeverityError {
		t.Fatalf("the registered entry emitted severity %q for a VPP without linux_cp, want %q", got[0].Severity, diagnostic.SeverityError)
	}
}
