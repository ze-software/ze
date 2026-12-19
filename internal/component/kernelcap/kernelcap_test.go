// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
//
// The enrolment's own behavior, driven with capabilities this test registers, so
// it holds whatever the host's kernel is and whichever subsystems ship.

package kernelcap

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/kernelrelease"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
)

// VALIDATES: only the current start owns the loader's verdict.
// PREVENTS: an inconclusive probe hiding a required module load failure,
// or stale loader results overriding doctor, reload or a successful probe.
func TestRequiredModuleLoadAtStart(t *testing.T) {
	for _, tc := range []struct {
		name     string
		state    State
		status   ModuleStatus
		degrades string
		want     string
	}{
		{"failed", StateUnknown, ModuleStatusFailed, "", "failed to load"},
		{"timeout", StateDenied, ModuleStatusTimedOut, "", "timed out"},
		{"blocked", StateUnknown, ModuleStatusNotAttempted, "", "CAP_SYS_MODULE"},
		{"present after failure", StatePresent, ModuleStatusFailed, "", ""},
		{"optional", StateUnknown, ModuleStatusFailed, "reduced throughput", ""},
		{"successful load", StateUnknown, ModuleStatusLoaded, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := capabilityFor("alpha", tc.state, errors.New("probe unavailable"))
			if tc.state == StatePresent {
				c.Probe = probing(StatePresent, nil)
			}
			c.ModuleSource = SourceModules
			c.Modules = []string{"alpha_mod"}
			c.Degrades = tc.degrades
			withEnrolment(t, c)
			record := &LoadRecord{
				KernelRelease: "vendor", KernelIdentity: kernelrelease.IdentityVendor,
				Precondition: PreconditionOK,
				Outcomes:     []ModuleOutcome{{Module: "alpha-mod", Status: tc.status}},
			}
			if tc.status == ModuleStatusNotAttempted {
				record.Precondition = PreconditionNoCapability
			}
			SetStartLoadRecord(record)
			tree := config.NewTree()
			err := RefuseForStart(tree, record)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || strings.Contains(err.Error(), "ze starts") {
				t.Fatalf("expected startup refusal, got %v", err)
			}
			for _, part := range []string{tc.want, "alpha block", "CONFIG_ALPHA", "alpha-mod", "probe unavailable"} {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("missing %q in %v", part, err)
				}
			}
			if err := RefuseForReload(tree); err != nil {
				t.Fatalf("reload used a stale module failure: %v", err)
			}
			if diags := Evaluate(tree); len(diags) != 1 || diags[0].Severity != diagnostic.SeverityWarning {
				t.Fatalf("doctor lost the independent probe result: %+v", diags)
			}
			record.Outcomes[0].Module = "unrelated"
			if err := RefuseForStart(tree, record); err != nil {
				t.Fatalf("unrelated module blocked start: %v", err)
			}
		})
	}
}

// withEnrolment replaces the enrolment for the duration of a test. Nothing else
// enrolls in this package's own test binary, because the owners that register the
// shipped capabilities are not imported here.
func withEnrolment(t *testing.T, capabilities ...Capability) {
	t.Helper()
	ResetForTest()
	ResetStartLoadRecordForTest()
	t.Cleanup(ResetForTest)
	t.Cleanup(ResetStartLoadRecordForTest)
	for i := range capabilities {
		EnrolForTest(capabilities[i])
	}
}

func probing(state State, reason error) func() Result {
	return func() Result { return Result{State: state, Reason: reason} }
}

func alwaysInUse(*config.Tree) bool { return true }

func neverInUse(*config.Tree) bool { return false }

func capabilityFor(subsystem string, state State, reason error) Capability {
	return Capability{
		Subsystem:    subsystem,
		Component:    subsystem,
		Kernel:       "CONFIG_" + strings.ToUpper(subsystem),
		ConfigLeaf:   subsystem + " block",
		ModuleSource: SourceBuiltIn,
		CodeAbsent:   "doctor-" + subsystem + "-unavailable",
		CodeUnknown:  "doctor-" + subsystem + "-unknown",
		InUse:        alwaysInUse,
		Probe:        probing(state, reason),
	}
}

// VALIDATES: AC-2 and AC-3. An absent capability is an ERROR naming the
// subsystem, the kernel feature and the configuration that asked, and Refuse
// turns it into the daemon's refusal.
// PREVENTS: a daemon that starts and does not work, and a refusal an operator
// cannot act on.
func TestAbsentCapabilityRefusesAndNamesTheCause(t *testing.T) {
	withEnrolment(t, capabilityFor("alpha", StateAbsent, errors.New("protocol not supported")))

	diags := Evaluate(config.NewTree())
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %+v", len(diags), diags)
	}
	if diags[0].Severity != diagnostic.SeverityError {
		t.Errorf("severity is %q, want error", diags[0].Severity)
	}
	if diags[0].Code != "doctor-alpha-unavailable" {
		t.Errorf("code is %q, want doctor-alpha-unavailable", diags[0].Code)
	}
	for _, want := range []string{"alpha", "CONFIG_ALPHA", "alpha block", "protocol not supported"} {
		if !strings.Contains(diags[0].Message, want) {
			t.Errorf("the message does not name %q: %s", want, diags[0].Message)
		}
	}

	err := Refuse(config.NewTree())
	if err == nil {
		t.Fatal("an absent capability did not refuse")
	}
	if !strings.Contains(err.Error(), "CONFIG_ALPHA") {
		t.Errorf("the refusal does not name the kernel feature: %v", err)
	}
}

// VALIDATES: the refusal names EVERY failing subsystem, not the first.
// PREVENTS: an operator who repairs one fault and restarts to meet the next
// paying a whole boot for each fault after the first. The sibling plugin setup
// gate names them all for the same reason (cmd/ze/hub/startup_gate.go).
func TestRefusalNamesEveryFailingSubsystem(t *testing.T) {
	withEnrolment(t,
		capabilityFor("alpha", StateAbsent, errors.New("protocol not supported")),
		capabilityFor("bravo", StateAbsent, errors.New("no such file")),
		capabilityFor("charlie", StatePresent, nil),
	)

	err := Refuse(config.NewTree())
	if err == nil {
		t.Fatal("two absent capabilities did not refuse")
	}
	for _, want := range []string{"alpha", "bravo", "CONFIG_ALPHA", "CONFIG_BRAVO"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not name %q: %v", want, err)
		}
	}
	if strings.Contains(err.Error(), "charlie") {
		t.Errorf("the refusal names a capability that is present: %v", err)
	}
}

// VALIDATES: AC-6. A capability that cannot be DETERMINED warns and never
// refuses, and the warning carries the reason the probe gave.
// PREVENTS: a working deployment turned into a dead one by an unreadable probe
// (R-1). The gate runs on every ze start on Linux, so this is the failure mode
// with the widest blast radius.
func TestUndeterminedCapabilityWarnsAndStarts(t *testing.T) {
	withEnrolment(t, capabilityFor("alpha", StateUnknown, errors.New("operation not permitted")))

	diags := Evaluate(config.NewTree())
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %+v", len(diags), diags)
	}
	if diags[0].Severity != diagnostic.SeverityWarning {
		t.Errorf("severity is %q, want warning", diags[0].Severity)
	}
	if diags[0].Code != "doctor-alpha-unknown" {
		t.Errorf("code is %q, want doctor-alpha-unknown", diags[0].Code)
	}
	if !strings.Contains(diags[0].Message, "operation not permitted") {
		t.Errorf("the warning does not name the reason: %s", diags[0].Message)
	}
	if err := Refuse(config.NewTree()); err != nil {
		t.Errorf("cannot-determine refused a start: %v", err)
	}
}

// VALIDATES: a degrading capability that cannot be determined warns with its
// unknown code and names what is lost without it, not a subsystem failure.
// PREVENTS: an unprivileged `ze doctor` telling an RSVP-TE operator the subsystem
// may not work, when only the transit MTU bound is in question.
func TestDegradingCapabilityUndeterminedNamesTheLoss(t *testing.T) {
	capability := capabilityFor("alpha", StateUnknown, errors.New("operation not permitted"))
	capability.Degrades = "alpha frames are not bounded"
	withEnrolment(t, capability)

	diags := Evaluate(config.NewTree())
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %+v", len(diags), diags)
	}
	if diags[0].Code != "doctor-alpha-unknown" {
		t.Errorf("code is %q, want doctor-alpha-unknown", diags[0].Code)
	}
	if !strings.Contains(diags[0].Message, "without it alpha frames are not bounded") {
		t.Errorf("the warning does not name the loss: %s", diags[0].Message)
	}
	if strings.Contains(diags[0].Message, "may not work") {
		t.Errorf("the warning claims a degrading subsystem may not work: %s", diags[0].Message)
	}
	if err := Refuse(config.NewTree()); err != nil {
		t.Errorf("cannot-determine refused a start: %v", err)
	}
}

// VALIDATES: a capability whose absence only DEGRADES its subsystem warns with
// its absent code, names what is lost, and never refuses a start.
// PREVENTS: a stock kernel without Ze's CONFIG_MPLS_IP_MTU patch stopping an
// RSVP-TE router that forwards correctly and only cannot enforce a transit MTU
// (owner decision, 2026-10-08), and the loss going unreported.
func TestDegradingCapabilityAbsentWarnsAndStarts(t *testing.T) {
	capability := capabilityFor("alpha", StateAbsent, errors.New("unknown attribute"))
	capability.Degrades = "alpha frames are not bounded"
	withEnrolment(t, capability)

	diags := Evaluate(config.NewTree())
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %+v", len(diags), diags)
	}
	if diags[0].Severity != diagnostic.SeverityWarning {
		t.Errorf("severity is %q, want warning", diags[0].Severity)
	}
	if diags[0].Code != "doctor-alpha-unavailable" {
		t.Errorf("code is %q, want doctor-alpha-unavailable", diags[0].Code)
	}
	for _, want := range []string{"CONFIG_ALPHA", "alpha block", "unknown attribute", "alpha frames are not bounded"} {
		if !strings.Contains(diags[0].Message, want) {
			t.Errorf("the warning does not name %q: %s", want, diags[0].Message)
		}
	}
	if err := Refuse(config.NewTree()); err != nil {
		t.Errorf("a degrading capability refused a start: %v", err)
	}
}

// VALIDATES: a probe that returns no verdict is reported as cannot-determine and
// carries a reason saying so. The zero State is never read as a pass.
// PREVENTS: the sharpest failure this repository records: a zero value that
// behaves correctly. A Result nobody wrote would otherwise mean "present", so a
// probe that forgot a branch would silently authorize every start
// (ai/rules/principles.md).
func TestProbeWithNoVerdictIsNeverAPass(t *testing.T) {
	withEnrolment(t, capabilityFor("alpha", StateUnspecified, nil))

	diags := Evaluate(config.NewTree())
	if len(diags) != 1 {
		t.Fatalf("a verdictless probe produced %d diagnostics, want 1: %+v", len(diags), diags)
	}
	if diags[0].Severity != diagnostic.SeverityWarning {
		t.Errorf("severity is %q, want warning", diags[0].Severity)
	}
	if !strings.Contains(diags[0].Message, "no verdict") {
		t.Errorf("the warning does not say the probe gave no verdict: %s", diags[0].Message)
	}
}

// VALIDATES: AC-5. A configuration that does not use the subsystem is never
// probed and never reported, whatever the host lacks.
// PREVENTS: an absent feature nobody asked for reading as a fault, which under a
// refusal stops a router that was working (R-3).
func TestUnusedSubsystemIsNeverProbed(t *testing.T) {
	probed := false
	capability := capabilityFor("alpha", StateAbsent, errors.New("protocol not supported"))
	capability.InUse = neverInUse
	capability.Probe = func() Result {
		probed = true
		return Result{State: StateAbsent}
	}
	withEnrolment(t, capability)

	if diags := Evaluate(config.NewTree()); len(diags) != 0 {
		t.Errorf("an unused subsystem produced %d diagnostics: %+v", len(diags), diags)
	}
	if probed {
		t.Error("an unused subsystem was probed; a false predicate must end the evaluation")
	}
	if err := Refuse(config.NewTree()); err != nil {
		t.Errorf("an unused subsystem refused a start: %v", err)
	}
}

// VALIDATES: a nil tree gates nothing. `ze doctor` reaches the runner before a
// config is parsed, and a nil tree there must not be read as a config that uses
// every subsystem.
// PREVENTS: a refusal produced by the absence of a configuration.
func TestNilTreeGatesNothing(t *testing.T) {
	withEnrolment(t, capabilityFor("alpha", StateAbsent, errors.New("protocol not supported")))

	if diags := Evaluate(nil); len(diags) != 0 {
		t.Errorf("a nil tree produced %d diagnostics: %+v", len(diags), diags)
	}
	if err := Refuse(nil); err != nil {
		t.Errorf("a nil tree refused a start: %v", err)
	}
}

// VALIDATES: an incomplete enrolment is refused at registration. Every field the
// message needs is present before the capability can decide a start.
// PREVENTS: a refusal whose message names no subsystem, no kernel feature and no
// configuration, which an operator cannot act on.
func TestIncompleteEnrolmentPanics(t *testing.T) {
	for name, capability := range map[string]Capability{
		"no subsystem":   {Component: "a", Kernel: "K", ConfigLeaf: "l", ModuleSource: SourceBuiltIn, CodeAbsent: "doctor-a", CodeUnknown: "doctor-b", InUse: alwaysInUse, Probe: probing(StatePresent, nil)},
		"no kernel":      {Subsystem: "a", Component: "a", ConfigLeaf: "l", ModuleSource: SourceBuiltIn, CodeAbsent: "doctor-a", CodeUnknown: "doctor-b", InUse: alwaysInUse, Probe: probing(StatePresent, nil)},
		"no predicate":   {Subsystem: "a", Component: "a", Kernel: "K", ConfigLeaf: "l", ModuleSource: SourceBuiltIn, CodeAbsent: "doctor-a", CodeUnknown: "doctor-b", Probe: probing(StatePresent, nil)},
		"no probe":       {Subsystem: "a", Component: "a", Kernel: "K", ConfigLeaf: "l", ModuleSource: SourceBuiltIn, CodeAbsent: "doctor-a", CodeUnknown: "doctor-b", InUse: alwaysInUse},
		"no codes":       {Subsystem: "a", Component: "a", Kernel: "K", ConfigLeaf: "l", ModuleSource: SourceBuiltIn, InUse: alwaysInUse, Probe: probing(StatePresent, nil)},
		"no config leaf": {Subsystem: "a", Component: "a", Kernel: "K", ModuleSource: SourceBuiltIn, CodeAbsent: "doctor-a", CodeUnknown: "doctor-b", InUse: alwaysInUse, Probe: probing(StatePresent, nil)},
	} {
		t.Run(name, func(t *testing.T) {
			if err := validate(capability); err == nil {
				t.Error("an incomplete enrolment was accepted")
			}
		})
	}
}

// VALIDATES: spec-ze-loads-kernel-modules-on-vendor-kernels explicit three-way
// ModuleSource contract. MustRegister and validate refuse SourceUnspecified,
// SourceModules with an empty or blank/whitespace module list, SourceBuiltIn
// or SourceZeKernelOnly carrying modules, and any unknown ModuleSource value;
// Capabilities returns a sorted defensive copy of enrolled capabilities.
// PREVENTS: an empty Modules slice silently meaning "no module" (zero value as
// an answer) or a caller mutating enrolled module names after registration.
func TestEnrolmentMustDeclareModuleSource(t *testing.T) {
	validBase := func() Capability {
		return Capability{
			Subsystem:   "alpha",
			Component:   "alpha",
			Kernel:      "CONFIG_ALPHA",
			ConfigLeaf:  "alpha block",
			CodeAbsent:  "doctor-alpha-unavailable",
			CodeUnknown: "doctor-alpha-unknown",
			InUse:       alwaysInUse,
			Probe:       probing(StatePresent, nil),
		}
	}

	rejected := map[string]func(Capability) Capability{
		"unspecified source": func(c Capability) Capability {
			c.ModuleSource = SourceUnspecified
			return c
		},
		"modules with empty list": func(c Capability) Capability {
			c.ModuleSource = SourceModules
			return c
		},
		"modules with empty element": func(c Capability) Capability {
			c.ModuleSource = SourceModules
			c.Modules = []string{"act_police", ""}
			return c
		},
		"modules with surrounding whitespace": func(c Capability) Capability {
			c.ModuleSource = SourceModules
			c.Modules = []string{" act_police "}
			return c
		},
		"modules with interior whitespace": func(c Capability) Capability {
			c.ModuleSource = SourceModules
			c.Modules = []string{"act police"}
			return c
		},
		"built-in with modules": func(c Capability) Capability {
			c.ModuleSource = SourceBuiltIn
			c.Modules = []string{"act_police"}
			return c
		},
		"ze-kernel-only with modules": func(c Capability) Capability {
			c.ModuleSource = SourceZeKernelOnly
			c.Modules = []string{"mpls_router"}
			return c
		},
		"unknown source value": func(c Capability) Capability {
			c.ModuleSource = ModuleSource(99)
			return c
		},
	}

	for name, build := range rejected {
		t.Run("reject/"+name, func(t *testing.T) {
			if err := validate(build(validBase())); err == nil {
				t.Errorf("%s: validate accepted invalid module source", name)
			}
		})
	}

	t.Run("MustRegister panics on SourceUnspecified", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Fatal("MustRegister did not panic on SourceUnspecified")
			}
		}()
		MustRegister(validBase())
	})

	accepted := map[string]func(Capability) Capability{
		"modules": func(c Capability) Capability {
			c.ModuleSource = SourceModules
			c.Modules = []string{"mpls_router", "mpls_iptunnel"}
			return c
		},
		"built-in": func(c Capability) Capability {
			c.ModuleSource = SourceBuiltIn
			return c
		},
		"ze-kernel-only": func(c Capability) Capability {
			c.ModuleSource = SourceZeKernelOnly
			return c
		},
	}

	for name, build := range accepted {
		t.Run("accept/"+name, func(t *testing.T) {
			if err := validate(build(validBase())); err != nil {
				t.Errorf("%s: validate refused valid module source: %v", name, err)
			}
		})
	}

	t.Run("Capabilities returns sorted defensive copy", func(t *testing.T) {
		b := capabilityFor("bravo", StatePresent, nil)
		b.ModuleSource = SourceModules
		b.Modules = []string{"mod_b"}
		a := capabilityFor("alpha", StatePresent, nil)
		a.ModuleSource = SourceZeKernelOnly
		withEnrolment(t, b, a)

		got := Capabilities()
		if len(got) != 2 || got[0].Subsystem != "alpha" || got[1].Subsystem != "bravo" {
			t.Fatalf("Capabilities() = %+v, want [alpha bravo]", got)
		}
		got[1].Modules[0] = "mutated"
		again := Capabilities()
		if again[1].Modules[0] != "mod_b" {
			t.Errorf("caller mutated Capabilities() copy and affected registry: %v", again[1].Modules)
		}
	})
}

// VALIDATES: docker-hosts spec AC-1. ProbeAll probes EVERY enrolment, whatever
// the configuration, and answers one row per enrolled subsystem; a probe that
// gave no verdict reads unknown, never present.
// PREVENTS: a Docker host passing because no config asked for a feature, and a
// row set that drifts from the enrolment.
// Method: enroll capabilities no configuration uses and read the rows back.
func TestDoctorAllCapabilitiesIgnoresConfig(t *testing.T) {
	absentCause := errors.New("no such family")
	present := capabilityFor("alpha", StatePresent, nil)
	absent := capabilityFor("bravo", StateAbsent, absentCause)
	silent := capabilityFor("charlie", StateUnspecified, nil)
	for _, capability := range []*Capability{&present, &absent, &silent} {
		capability.InUse = neverInUse
	}
	withEnrolment(t, silent, absent, present)

	rows := ProbeAll()
	enrolled := Enrolled()
	if len(rows) != len(enrolled) {
		t.Fatalf("%d rows for %d enrolled capabilities", len(rows), len(enrolled))
	}
	want := []Row{
		{Subsystem: "alpha", Kernel: "CONFIG_ALPHA", State: "present"},
		{Subsystem: "bravo", Kernel: "CONFIG_BRAVO", State: "absent", Reason: "no such family"},
		{Subsystem: "charlie", Kernel: "CONFIG_CHARLIE", State: "unknown", Reason: errProbeNoVerdict.Error()},
	}
	for i := range want {
		if rows[i].Subsystem != enrolled[i] {
			t.Errorf("row %d is %s, enrolment order says %s", i, rows[i].Subsystem, enrolled[i])
		}
		if rows[i] != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, rows[i], want[i])
		}
	}
}

func TestProbeSubsystemsSelectsExactAndPrefixAndRefusesUnknown(t *testing.T) {
	ipsec := capabilityFor("ipsec", StatePresent, nil)
	esp4 := capabilityFor("ipsec-esp-ipv4", StatePresent, nil)
	esp6 := capabilityFor("ipsec-esp-ipv6", StatePresent, nil)
	srv6 := capabilityFor("srv6-forward-frag", StateAbsent, errors.New("absent"))
	srv6.Probe = func() Result {
		t.Error("unselected srv6-forward-frag probe must not run")
		return Result{State: StateAbsent}
	}
	withEnrolment(t, srv6, esp6, ipsec, esp4)

	rows, err := ProbeSubsystems([]string{"ipsec", "ipsec-esp-*"})
	if err != nil {
		t.Fatalf("ProbeSubsystems failed: %v", err)
	}
	wantNames := []string{"ipsec", "ipsec-esp-ipv4", "ipsec-esp-ipv6"}
	if len(rows) != len(wantNames) {
		t.Fatalf("got %d rows (%+v), want %d", len(rows), rows, len(wantNames))
	}
	for i, name := range wantNames {
		if rows[i].Subsystem != name || rows[i].State != "present" {
			t.Errorf("row %d = %+v, want %s present", i, rows[i], name)
		}
	}

	for _, bad := range [][]string{nil, {""}, {"*"}, {"ipsec*foo"}, {"does-not-exist"}, {"nope-*"}} {
		if _, err := ProbeSubsystems(bad); err == nil {
			t.Errorf("ProbeSubsystems(%v) accepted invalid/unknown selector", bad)
		}
	}
}

// withForcedAnswers forces probe answers for the duration of a test, through the
// Go seam rather than the variable: a unit test binary is not a zetest build, so
// the variable is not read here (probe_force_shipped.go).
func withForcedAnswers(t *testing.T, value string) {
	t.Helper()
	t.Cleanup(ForceAnswersForTest(value))
}

// refusingProbe fails the test if the real probe is consulted, which is what a
// forced answer exists to prevent.
func refusingProbe(t *testing.T, subsystem string) func() Result {
	return func() Result {
		t.Errorf("the real %s probe was consulted under a forced answer", subsystem)
		return Result{State: StatePresent}
	}
}

// VALIDATES: a forced answer gives ANY enrolled capability the answer it names,
// through both readers (Evaluate for doctor, start and validate; ProbeAll for
// the Docker-host check), and the row and the diagnostic say the answer was
// injected, for a forced present as much as for a forced fault. A capability the variable does not name keeps its real probe.
// PREVENTS: a branch that a functional test can reach only on a host whose
// kernel happens to lack the feature, the vacuity trap of
// ai/rules/interop-and-goal-validation.md, for every enrolment rather than XFRM
// alone.
func TestForcedAnswerReplacesTheNamedProbe(t *testing.T) {
	for state, want := range map[string]State{
		"present": StatePresent,
		"absent":  StateAbsent,
		"unknown": StateUnknown,
	} {
		t.Run(state, func(t *testing.T) {
			forced := capabilityFor("alpha", StatePresent, nil)
			forced.Probe = refusingProbe(t, "alpha")
			unforced := capabilityFor("bravo", StateAbsent, errors.New("real bravo answer"))
			withEnrolment(t, forced, unforced)
			withForcedAnswers(t, "alpha="+state)

			rows := ProbeAll()
			if rows[0].Subsystem != "alpha" || rows[0].State != want.String() {
				t.Errorf("forced row = %+v, want alpha %v", rows[0], want)
			}
			if !strings.Contains(rows[0].Reason, forceEnv) {
				t.Errorf("forced row reason %q does not name %s", rows[0].Reason, forceEnv)
			}
			if rows[1].State != "absent" || rows[1].Reason != "real bravo answer" {
				t.Errorf("unforced row = %+v, want bravo's real answer", rows[1])
			}

			diags := Evaluate(config.NewTree())
			alphaCodes := 0
			for i := range diags {
				if !strings.HasPrefix(diags[i].Code, "doctor-alpha-") &&
					diags[i].Code != CodeDoctorKernelCapabilityForced {
					continue
				}
				alphaCodes++
				if !strings.Contains(diags[i].Message, forceEnv) {
					t.Errorf("forced diagnostic does not name %s: %s", forceEnv, diags[i].Message)
				}
			}
			// A forced present is still a forced answer: it warns under its
			// own code rather than passing in silence, so a forced verdict is
			// never read as the host's.
			if alphaCodes != 1 {
				t.Errorf("alpha produced %d diagnostics, want 1: %+v", alphaCodes, diags)
			}
			if want == StatePresent {
				assertForcedPresentDiagnostic(t, diags)
			}
		})
	}
}

// VALIDATES: AC-16 through the force. A forced denied reaches both readers as
// denied: the all-capabilities row (ProbeAll, which `ze doctor
// kernel-capabilities` prints) and the configuration diagnostic (Evaluate,
// which `ze doctor config` prints), and each names the forcing variable.
// METHOD: force alpha denied through the Go seam with a probe that fails the
// test if consulted, then read both.
// PREVENTS: the two doctor entry points disagreeing on one forced answer, so a
// functional test that forces denied proves one path and not the other.
// MUTATION: drop the "denied" arm of forcedState and both reads go red.
func TestForcedDeniedReachesBothReaders(t *testing.T) {
	forced := capabilityFor("alpha", StatePresent, nil)
	forced.Probe = refusingProbe(t, "alpha")
	withEnrolment(t, forced)
	withForcedAnswers(t, "alpha=denied")

	rows := ProbeAll()
	if len(rows) != 1 || rows[0].State != "denied" || !strings.Contains(rows[0].Reason, forceEnv) {
		t.Errorf("ProbeAll answered %+v, want one denied row naming %s", rows, forceEnv)
	}

	diags := Evaluate(config.NewTree())
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %+v", len(diags), diags)
	}
	if diags[0].Code != codeDoctorKernelCapabilityDenied {
		t.Errorf("code is %q, want %q", diags[0].Code, codeDoctorKernelCapabilityDenied)
	}
	if !strings.Contains(diags[0].Message, forceEnv) {
		t.Errorf("the diagnostic does not name %s: %s", forceEnv, diags[0].Message)
	}
}

// VALIDATES: the variable names several subsystems at once, and a misspelled
// state or an entry with no state leaves the real probe in charge.
// PREVENTS: a typo in a test variable deciding whether a daemon starts.
func TestForcedAnswerListAndMisspellings(t *testing.T) {
	alpha := capabilityFor("alpha", StatePresent, nil)
	alpha.Probe = refusingProbe(t, "alpha")
	bravo := capabilityFor("bravo", StatePresent, nil)
	bravo.Probe = refusingProbe(t, "bravo")
	charlie := capabilityFor("charlie", StatePresent, nil)
	delta := capabilityFor("delta", StatePresent, nil)
	withEnrolment(t, alpha, bravo, charlie, delta)
	withForcedAnswers(t, "alpha=absent, bravo=unknown,charlie=abcent,delta")

	want := []string{"absent", "unknown", "present", "present"}
	rows := ProbeAll()
	for i := range want {
		if rows[i].State != want[i] {
			t.Errorf("%s = %s, want %s", rows[i].Subsystem, rows[i].State, want[i])
		}
	}
}

// assertForcedPresentDiagnostic checks the one diagnostic a forced present
// produces: the forced code, at warning severity, so it never refuses a start.
func assertForcedPresentDiagnostic(t *testing.T, diags []diagnostic.Diagnostic) {
	t.Helper()
	for i := range diags {
		if diags[i].Code != CodeDoctorKernelCapabilityForced {
			continue
		}
		if diags[i].Severity != diagnostic.SeverityWarning {
			t.Errorf("forced present severity = %q, want warning", diags[i].Severity)
		}
		return
	}
	t.Errorf("a forced present produced no %s diagnostic: %+v", CodeDoctorKernelCapabilityForced, diags)
}

// VALIDATES: AC-15 and AC-16 (D-7). A probe the host's security policy denied
// is its own answer: doctor reports it under doctor-kernel-capability-denied at
// WARNING, naming the policy and the grant from the probe's reason, and the
// start is not refused, as for a probe that could not ask; the all-capabilities
// row spells it denied.
// PREVENTS: an AppArmor profile that blocks the probe read as "the kernel lacks
// the feature", or as a bare unknown that names no policy and no fix.
func TestDeniedCapabilityNamesThePolicyAndStarts(t *testing.T) {
	reason := errors.New("make the probe's mounts private: permission denied, by the AppArmor profile docker-default (enforce)")
	withEnrolment(t, capabilityFor("alpha", StateDenied, reason))

	diags := Evaluate(config.NewTree())
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %+v", len(diags), diags)
	}
	if diags[0].Code != codeDoctorKernelCapabilityDenied {
		t.Errorf("code is %q, want %q", diags[0].Code, codeDoctorKernelCapabilityDenied)
	}
	if diags[0].Severity != diagnostic.SeverityWarning {
		t.Errorf("severity is %q, want warning", diags[0].Severity)
	}
	for _, want := range []string{"alpha", "CONFIG_ALPHA", "security policy", "docker-default (enforce)"} {
		if !strings.Contains(diags[0].Message, want) {
			t.Errorf("the diagnostic does not name %q: %s", want, diags[0].Message)
		}
	}
	if err := Refuse(config.NewTree()); err != nil {
		t.Errorf("a denied probe refused a start: %v", err)
	}

	rows := ProbeAll()
	if len(rows) != 1 || rows[0].State != "denied" || !strings.Contains(rows[0].Reason, "docker-default") {
		t.Errorf("ProbeAll answered %+v, want one denied row carrying the reason", rows)
	}
}

// VALIDATES: NormalizeModuleName, ModuleLoaded, ParseLoadedModules,
// BuiltinModulesFromRoot, and DepModulesFromRoot handle "-", "_", ".ko",
// ".ko.xz", ".ko.zst", empty files, and missing files (nil vs empty map).
// PREVENTS: missing files collapsing into empty maps or compressed module
// suffixes failing to match declared module names.
func TestModuleListParsers(t *testing.T) {
	if got := NormalizeModuleName("nf-conntrack-ftp"); got != "nf_conntrack_ftp" {
		t.Errorf("NormalizeModuleName = %q, want nf_conntrack_ftp", got)
	}

	loaded := ParseLoadedModules([]byte("nf_conntrack_ftp 24576 0 - Live 0x0\nact-police 16384 0 - Live 0x0\n"))
	if !ModuleLoaded(loaded, "nf-conntrack-ftp") || !ModuleLoaded(loaded, "act_police") {
		t.Errorf("ModuleLoaded missed normalized names in %v", loaded)
	}
	if ModuleLoaded(nil, "act_police") {
		t.Error("ModuleLoaded(nil, ...) must be false")
	}

	dir := t.TempDir()
	if BuiltinModulesFromRoot(dir) != nil {
		t.Error("missing modules.builtin must return nil")
	}
	if DepModulesFromRoot(dir) != nil {
		t.Error("missing modules.dep must return nil")
	}

	builtinText := "kernel/net/sched/act_police.ko\nkernel/net/netfilter/nf-conntrack-ftp.ko.xz\nkernel/net/mpls/mpls_router.ko.zst\n"
	if err := os.WriteFile(filepath.Join(dir, "modules.builtin"), []byte(builtinText), 0o600); err != nil {
		t.Fatal(err)
	}
	builtins := BuiltinModulesFromRoot(dir)
	for _, want := range []string{"act_police", "nf_conntrack_ftp", "mpls_router"} {
		if !builtins[want] {
			t.Errorf("builtins missing %q: %v", want, builtins)
		}
	}

	depText := "kernel/net/sched/act_police.ko.xz: kernel/net/sched/cls_api.ko.xz\nkernel/net/l2tp/l2tp-ppp.ko.zst:\n"
	if err := os.WriteFile(filepath.Join(dir, "modules.dep"), []byte(depText), 0o600); err != nil {
		t.Fatal(err)
	}
	deps := DepModulesFromRoot(dir)
	if !deps["act_police"] || !deps["l2tp_ppp"] || deps["cls_api"] {
		t.Errorf("deps = %v, want act_police and l2tp_ppp only (left side of ':')", deps)
	}
}

// VALIDATES: spec-ze-loads-kernel-modules-on-vendor-kernels AC-1, AC-6, AC-7,
// AC-8, AC-9, AC-10, AC-11, AC-12, AC-13, and AC-20. Refuse, RefuseForReload,
// and Evaluate fold StartLoadRecord() into opererr refusals and warnings with
// exact per-condition fixes, while preserving Degrades capabilities at
// SeverityWarning.
// PREVENTS: refusals hiding modprobe stderr, losing the family fix line,
// dropping privilege.RestartRemedy/ServiceRemedy, or turning a Degrades
// Ze-kernel-only warning into a startup refusal.
func TestRefusalCarriesTheLoaderRecord(t *testing.T) {
	moduleCap := func(subsystem, leaf string, mods ...string) Capability {
		c := capabilityFor(subsystem, StateAbsent, errors.New("feature absent"))
		c.ConfigLeaf = leaf
		c.ModuleSource = SourceModules
		c.Modules = mods
		return c
	}

	t.Run("AC-1 Ze kernel says Ze builds symbol in and names kernel rebuild", func(t *testing.T) {
		withEnrolment(t, moduleCap("policer", "interface eth0 policer", "act_police"))
		SetStartLoadRecord(&LoadRecord{
			KernelRelease:  "7.3.0-ze",
			KernelIdentity: kernelrelease.IdentityZe,
			Precondition:   PreconditionZeKernel,
		})

		err := Refuse(config.NewTree())
		var opErr *opererr.Error
		if !errors.As(err, &opErr) {
			t.Fatalf("Refuse returned %T (%v), want *opererr.Error", err, err)
		}
		if !strings.Contains(opErr.Error(), "Ze's kernel builds CONFIG_POLICER in and this build lacks it") {
			t.Errorf("AC-1 message missing built-in explanation: %s", opErr.Error())
		}
		if !strings.Contains(opErr.Fix(), "appliance kernel --target runtime") {
			t.Errorf("AC-1 fix = %q, want runtime kernel rebuild command", opErr.Fix())
		}
	})

	t.Run("AC-6 failed modprobe renders stderr and per-family package fix", func(t *testing.T) {
		families := []struct {
			family  VendorFamily
			release string
			wantFix string
		}{
			{FamilyRHEL, "5.14.0-427.el9.x86_64", "sudo dnf install kernel-modules-extra-5.14.0-427.el9.x86_64"},
			{FamilyDebian, "6.12.48+deb13-amd64", "sudo apt install linux-image-6.12.48+deb13-amd64"},
			{FamilyArch, "6.11.5-arch1-1", "sudo pacman -S linux"},
			{FamilyAlpine, "6.6.58-0-lts", "sudo apk add linux-lts"},
		}
		for _, tc := range families {
			t.Run(string(tc.family), func(t *testing.T) {
				withEnrolment(t, moduleCap("mpls", "fib kernel + ldp", "mpls_router"))
				SetStartLoadRecord(&LoadRecord{
					KernelRelease:  tc.release,
					KernelIdentity: kernelrelease.IdentityVendor,
					VendorFamily:   string(tc.family),
					Precondition:   PreconditionOK,
					Outcomes: []ModuleOutcome{{
						Module:     "mpls_router",
						Subsystems: []string{"mpls"},
						ConfigLeaf: "fib kernel + ldp",
						Status:     ModuleStatusFailed,
						Stderr:     "modprobe: FATAL: Module mpls_router not found",
						Err:        "exit status 1",
					}},
				})

				err := Refuse(config.NewTree())
				var opErr *opererr.Error
				if !errors.As(err, &opErr) {
					t.Fatalf("Refuse returned %T, want *opererr.Error", err)
				}
				for _, want := range []string{"mpls", "fib kernel + ldp", "mpls_router", tc.release, "Module mpls_router not found"} {
					if !strings.Contains(opErr.Error(), want) {
						t.Errorf("AC-6 error missing %q: %s", want, opErr.Error())
					}
				}
				if opErr.Fix() != tc.wantFix {
					t.Errorf("AC-6 fix = %q, want %q", opErr.Fix(), tc.wantFix)
				}
			})
		}
	})

	t.Run("AC-6 timed-out modprobe renders timeout reason", func(t *testing.T) {
		withEnrolment(t, moduleCap("policer", "interface eth0 policer", "act_police"))
		SetStartLoadRecord(&LoadRecord{
			KernelRelease:  "6.12.48+deb13-amd64",
			KernelIdentity: kernelrelease.IdentityVendor,
			VendorFamily:   string(FamilyDebian),
			Precondition:   PreconditionOK,
			Outcomes: []ModuleOutcome{{
				Module: "act_police",
				Status: ModuleStatusTimedOut,
				Err:    "timed out after 10s",
			}},
		})

		err := Refuse(config.NewTree())
		if err == nil || !strings.Contains(err.Error(), "timed out after 10s") {
			t.Errorf("timeout refusal missing timeout detail: %v", err)
		}
	})

	t.Run("AC-7 no CAP_SYS_MODULE lists sudo modprobe lines and RestartRemedy", func(t *testing.T) {
		t.Cleanup(privilege.SetServiceMembershipForTest(privilege.MembershipZeService, nil))
		withEnrolment(t, moduleCap("flowtable", "firewall table inet filter flowtable fast", "nf_flow_table", "nf_flow_table_inet"))
		SetStartLoadRecord(&LoadRecord{
			KernelRelease:  "6.12.48+deb13-amd64",
			KernelIdentity: kernelrelease.IdentityVendor,
			VendorFamily:   string(FamilyDebian),
			Precondition:   PreconditionNoCapability,
			Outcomes: []ModuleOutcome{
				{Module: "nf_flow_table", Status: ModuleStatusNotAttempted},
				{Module: "nf_flow_table_inet", Status: ModuleStatusNotAttempted},
			},
		})

		err := Refuse(config.NewTree())
		var opErr *opererr.Error
		if !errors.As(err, &opErr) {
			t.Fatalf("Refuse returned %T, want *opererr.Error", err)
		}
		if !strings.Contains(opErr.Why(), "sudo modprobe -- nf_flow_table\nsudo modprobe -- nf_flow_table_inet") {
			t.Errorf("AC-7 why missing per-line modprobe commands: %s", opErr.Why())
		}
		if opErr.Fix() != "sudo systemctl restart ze" {
			t.Errorf("AC-7 fix = %q, want sudo systemctl restart ze", opErr.Fix())
		}
		lines := strings.Split(opErr.Error(), "\n")
		if lines[len(lines)-1] != "fix: sudo systemctl restart ze" {
			t.Errorf("AC-7 last line = %q, want fix: sudo systemctl restart ze", lines[len(lines)-1])
		}
	})

	t.Run("AC-8 modules_disabled=1 names reboot and /etc/modules-load.d/ze.conf", func(t *testing.T) {
		withEnrolment(t, moduleCap("policer", "interface eth0 policer", "act_police"))
		SetStartLoadRecord(&LoadRecord{
			KernelRelease:  "6.12.48+deb13-amd64",
			KernelIdentity: kernelrelease.IdentityVendor,
			VendorFamily:   string(FamilyDebian),
			Precondition:   PreconditionModulesDisabled,
			Outcomes:       []ModuleOutcome{{Module: "act_police", Status: ModuleStatusNotAttempted}},
		})

		err := Refuse(config.NewTree())
		if err == nil {
			t.Fatal("AC-8 did not refuse")
		}
		for _, want := range []string{"until reboot", "/etc/modules-load.d/ze.conf", "act_police"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("AC-8 error missing %q: %s", want, err.Error())
			}
		}
	})

	t.Run("AC-9 missing modprobe names family kmod install command", func(t *testing.T) {
		for fam, wantFix := range map[VendorFamily]string{
			FamilyDebian:       "sudo apt install kmod",
			FamilyRHEL:         "sudo dnf install kmod",
			FamilyArch:         "sudo pacman -S kmod",
			FamilyAlpine:       "sudo apk add kmod",
			FamilyUnrecognised: "install kmod (modprobe)",
		} {
			withEnrolment(t, moduleCap("policer", "interface eth0 policer", "act_police"))
			SetStartLoadRecord(&LoadRecord{
				KernelRelease:      "6.12.48+deb13-amd64",
				KernelIdentity:     kernelrelease.IdentityVendor,
				VendorFamily:       string(fam),
				Precondition:       PreconditionNoModprobe,
				PreconditionReason: "/sbin/modprobe: no such file or directory",
				Outcomes:           []ModuleOutcome{{Module: "act_police", Status: ModuleStatusNotAttempted}},
			})

			err := Refuse(config.NewTree())
			var opErr *opererr.Error
			if !errors.As(err, &opErr) {
				t.Fatalf("%s: Refuse returned %T, want *opererr.Error", fam, err)
			}
			if opErr.Fix() != wantFix {
				t.Errorf("AC-9 (%s) fix = %q, want %q", fam, opErr.Fix(), wantFix)
			}
		}
	})

	t.Run("AC-10 missing /lib/modules/<release> explains container and host modprobe", func(t *testing.T) {
		withEnrolment(t, moduleCap("policer", "interface eth0 policer", "act_police"))
		SetStartLoadRecord(&LoadRecord{
			KernelRelease:  "6.12.48+deb13-amd64",
			KernelIdentity: kernelrelease.IdentityVendor,
			VendorFamily:   string(FamilyDebian),
			Precondition:   PreconditionNoModulesDir,
			Outcomes:       []ModuleOutcome{{Module: "act_police", Status: ModuleStatusNotAttempted}},
		})

		err := Refuse(config.NewTree())
		if err == nil {
			t.Fatal("AC-10 did not refuse")
		}
		for _, want := range []string{"host modules are not visible", "container", "sudo modprobe -- act_police"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("AC-10 error missing %q: %s", want, err.Error())
			}
		}
	})

	t.Run("AC-11 unrecognized distribution renders neutral sudo modprobe fix", func(t *testing.T) {
		withEnrolment(t, moduleCap("policer", "interface eth0 policer", "act_police"))
		SetStartLoadRecord(&LoadRecord{
			KernelRelease:  "6.12.0-gentoo",
			KernelIdentity: kernelrelease.IdentityVendor,
			VendorFamily:   string(FamilyUnrecognised),
			VendorID:       "gentoo",
			Precondition:   PreconditionOK,
			Outcomes: []ModuleOutcome{{
				Module: "act_police",
				Status: ModuleStatusFailed,
				Stderr: "modprobe: FATAL: Module act_police not found",
				Err:    "exit status 1",
			}},
		})

		err := Refuse(config.NewTree())
		var opErr *opererr.Error
		if !errors.As(err, &opErr) {
			t.Fatalf("Refuse returned %T, want *opererr.Error", err)
		}
		if opErr.Fix() != "sudo modprobe -- act_police" {
			t.Errorf("AC-11 fix = %q, want %q", opErr.Fix(), "sudo modprobe -- act_police")
		}
	})

	t.Run("AC-12 disabled by config names leaf, env key, and sudo modprobe", func(t *testing.T) {
		withEnrolment(t, moduleCap("policer", "interface eth0 policer", "act_police"))
		SetStartLoadRecord(&LoadRecord{
			KernelRelease:  "6.12.48+deb13-amd64",
			KernelIdentity: kernelrelease.IdentityVendor,
			VendorFamily:   string(FamilyDebian),
			Precondition:   PreconditionDisabledByConfig,
			Outcomes:       []ModuleOutcome{{Module: "act_police", Status: ModuleStatusNotAttempted}},
		})

		err := Refuse(config.NewTree())
		if err == nil {
			t.Fatal("AC-12 did not refuse")
		}
		for _, want := range []string{"environment daemon load-kernel-modules", EnvKeyLoadKernelModules, "sudo modprobe -- act_police"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("AC-12 error missing %q: %s", want, err.Error())
			}
		}
	})

	t.Run("AC-13 RefuseForReload lists sudo modprobe and ServiceRemedy", func(t *testing.T) {
		withEnrolment(t, moduleCap("policer", "interface eth0 policer", "act_police"))
		SetStartLoadRecord(&LoadRecord{
			KernelRelease:  "6.12.48+deb13-amd64",
			KernelIdentity: kernelrelease.IdentityVendor,
			VendorFamily:   string(FamilyDebian),
			Precondition:   PreconditionOK,
		})

		restoreUnit := privilege.SetServiceMembershipForTest(privilege.MembershipZeService, nil)
		errUnit := RefuseForReload(config.NewTree())
		restoreUnit()

		var opUnit *opererr.Error
		if !errors.As(errUnit, &opUnit) {
			t.Fatalf("RefuseForReload returned %T, want *opererr.Error", errUnit)
		}
		if !strings.Contains(opUnit.Why(), "sudo modprobe -- act_police") {
			t.Errorf("AC-13 why missing sudo modprobe -- act_police: %s", opUnit.Why())
		}
		if opUnit.Fix() != "sudo systemctl reload ze" {
			t.Errorf("AC-13 ze.service fix = %q, want sudo systemctl reload ze", opUnit.Fix())
		}

		restoreOther := privilege.SetServiceMembershipForTest(privilege.MembershipOther, nil)
		errOther := RefuseForReload(config.NewTree())
		restoreOther()

		var opOther *opererr.Error
		if !errors.As(errOther, &opOther) {
			t.Fatalf("RefuseForReload (other) returned %T, want *opererr.Error", errOther)
		}
		if opOther.Fix() != "reload ze once the modules are loaded" {
			t.Errorf("AC-13 other fix = %q, want %q", opOther.Fix(), "reload ze once the modules are loaded")
		}
	})

	t.Run("AC-20 degrading Ze-kernel-only stays warning naming Ze kernel", func(t *testing.T) {
		c := capabilityFor("mpls-transit-mtu", StateAbsent, errors.New("unknown attribute"))
		c.Kernel = "CONFIG_MPLS_IP_MTU"
		c.ModuleSource = SourceZeKernelOnly
		c.Degrades = "transit MPLS path MTU is not enforced"
		withEnrolment(t, c)
		SetStartLoadRecord(&LoadRecord{
			KernelRelease:  "6.12.48+deb13-amd64",
			KernelIdentity: kernelrelease.IdentityVendor,
			VendorFamily:   string(FamilyDebian),
			Precondition:   PreconditionOK,
		})

		diags := Evaluate(config.NewTree())
		if len(diags) != 1 {
			t.Fatalf("got %d diagnostics, want 1", len(diags))
		}
		if diags[0].Severity != diagnostic.SeverityWarning {
			t.Errorf("AC-20 degrading severity = %q, want warning", diags[0].Severity)
		}
		if !strings.Contains(diags[0].Message, "only Ze's kernel provides CONFIG_MPLS_IP_MTU") {
			t.Errorf("AC-20 warning missing Ze-kernel explanation: %s", diags[0].Message)
		}
		if !strings.Contains(diags[0].Fix, "Ze's own kernel") {
			t.Errorf("AC-20 warning fix = %q, want Ze kernel fix", diags[0].Fix)
		}
		if err := Refuse(config.NewTree()); err != nil {
			t.Errorf("AC-20 degrading Ze-kernel-only capability refused start: %v", err)
		}
	})

	t.Run("AC-20 non-degrading Ze-kernel-only refuses naming Ze kernel", func(t *testing.T) {
		c := capabilityFor("ze-custom-only", StateAbsent, errors.New("not supported"))
		c.Kernel = "CONFIG_ZE_CUSTOM_ONLY"
		c.ModuleSource = SourceZeKernelOnly
		withEnrolment(t, c)
		SetStartLoadRecord(&LoadRecord{
			KernelRelease:  "6.12.48+deb13-amd64",
			KernelIdentity: kernelrelease.IdentityVendor,
			VendorFamily:   string(FamilyDebian),
			Precondition:   PreconditionOK,
		})

		err := Refuse(config.NewTree())
		var opErr *opererr.Error
		if !errors.As(err, &opErr) {
			t.Fatalf("AC-20 non-degrading Refuse returned %T, want *opererr.Error", err)
		}
		if !strings.Contains(opErr.Error(), "only Ze's kernel provides CONFIG_ZE_CUSTOM_ONLY") {
			t.Errorf("AC-20 refusal missing Ze-kernel explanation: %s", opErr.Error())
		}
		if !strings.Contains(opErr.Fix(), "Ze's own kernel") {
			t.Errorf("AC-20 refusal fix = %q, want Ze kernel fix", opErr.Fix())
		}
	})
}
