// Design: docs/architecture/testing/interop.md -- scenario registry and structured proof reports for vpp-lifecycle.

package vpplifecycle

import (
	"context"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Scenario names for spec-vpp-failure-lifecycle Phase 8.
const (
	ScenarioFreezeShort      = "vpp-freeze-short"
	ScenarioFreezeAdopt      = "vpp-freeze-adopt"
	ScenarioFullTableDump    = "vpp-full-table-dump"
	ScenarioPortAfterAPI     = "vpp-port-after-api"
	ScenarioIGPAdjacencyFRR  = "vpp-igp-adjacency-frr"
	ScenarioRestartLDPBFDFRR = "vpp-restart-ldp-bfd-frr"
	ScenarioFreezeRestartFRR = "vpp-freeze-restart-frr"
	ScenarioCrashRebindFRR   = "vpp-crash-rebind-frr"
	ScenarioFreezeTimersFRR  = "vpp-freeze-timers-frr"
	ScenarioWithdrawFRR      = "vpp-withdraw-frr"
	ScenarioSystemdBoot      = "vpp-systemd-boot"
	ScenarioSystemdRestart   = "vpp-systemd-restart"
	ScenarioSystemdOutside   = "vpp-systemd-outside-unit"
	ScenarioSystemdNotOurs   = "vpp-systemd-not-ours"
	ScenarioSystemdRights    = "vpp-systemd-rights"
	ScenarioCapIPCLock       = "vpp-cap-ipc-lock"
)

// CheckVerdict records whether a single scenario check passed or failed.
type CheckVerdict string

const (
	VerdictPass CheckVerdict = "PASS"
	VerdictFail CheckVerdict = "FAIL"
)

// ScenarioSpec defines one selectable Phase 8 lifecycle proof scenario.
type ScenarioSpec struct {
	Name        string
	Description string
	Run         func(ctx context.Context, root string, progressFn func(string)) (ScenarioReport, error)
}

// CheckReport records one verified invariant inside a scenario.
type CheckReport struct {
	Name     string       `json:"name"`
	Verdict  CheckVerdict `json:"verdict"`
	Detail   string       `json:"detail"`
	Evidence []string     `json:"evidence,omitempty"`
}

// ScenarioReport records the outcome of one real-VPP lifecycle scenario.
type ScenarioReport struct {
	Scenario     string        `json:"scenario"`
	Passed       bool          `json:"passed"`
	Checks       []CheckReport `json:"checks,omitempty"`
	Detail       string        `json:"detail,omitempty"`
	Error        string        `json:"error,omitempty"`
	CleanupError string        `json:"cleanup-error,omitempty"`
}

// Report summarizes an entire `le test deployment vpp-lifecycle run` invocation.
type Report struct {
	Image       string           `json:"image"`
	BundleKey   string           `json:"bundle-key,omitempty"`
	Version     string           `json:"version,omitempty"`
	Interrupted bool             `json:"interrupted,omitempty"`
	Error       string           `json:"error,omitempty"`
	Passed      bool             `json:"passed"`
	Scenarios   []ScenarioReport `json:"scenarios,omitempty"`
}

// HasCleanupError reports whether any scenario left container or network teardown incomplete.
func (r *Report) HasCleanupError() bool {
	for i := range r.Scenarios {
		if r.Scenarios[i].CleanupError != "" {
			return true
		}
	}
	return false
}

// AllScenarios returns the declared Phase 8 scenarios in declaration order.
func AllScenarios() []ScenarioSpec {
	return []ScenarioSpec{
		{
			Name:        ScenarioFreezeShort,
			Description: "SIGSTOP shorter than alive-time keeps the same VPP process and declares no loss",
			Run:         runFreezeShortScenario,
		},
		{
			Name:        ScenarioFreezeAdopt,
			Description: "SIGSTOP between alive-time and verify-time adopts same VPP with continuous forwarding and no route dump",
			Run:         runFreezeAdoptScenario,
		},
		{
			Name:        ScenarioPortAfterAPI,
			Description: "Ports appearing after VPP API readiness at initial start and after crash are bound and forward with no commit",
			Run:         runPortAfterAPIScenario,
		},
		{
			Name:        ScenarioIGPAdjacencyFRR,
			Description: "OSPFv2, OSPFv3, IS-IS, LDP, and BFD establish over real VPP LCP TAP interfaces against FRR 10.7.1 (AC-36)",
			Run:         runIGPAdjacencyFRRScenario,
		},
		{
			Name:        ScenarioRestartLDPBFDFRR,
			Description: "Fast (<15s) VPP restart keeps FRR LDP operational while bouncing BFD; slow (>15s) loss drops both and restores LDP bindings (AC-38, AC-39)",
			Run:         runRestartLDPBFDFRRScenario,
		},
		{
			Name:        ScenarioFreezeRestartFRR,
			Description: "30s VPP SIGSTOP lets FRR timers drop IGPs/BGP without Ze down/addr-removed, then restart restores adjacencies, routes, and BGP OPEN F-bit 0 (AC-10, AC-11, AC-23)",
			Run:         runFreezeRestartFRRScenario,
		},
		{
			Name:        ScenarioCrashRebindFRR,
			Description: "Fast VPP crash restart rebinds IGPs without FRR adjacency loss, preserves OSPFv3 Interface ID and IS-IS Circuit ID, and keeps routes (AC-32)",
			Run:         runCrashRebindFRRScenario,
		},
		{
			Name:        ScenarioFreezeTimersFRR,
			Description: "VPP SIGSTOP below recovery deadline lets FRR expire BFD at detection time and BGP at hold time without VPP withdrawal (AC-12)",
			Run:         runFreezeTimersFRRScenario,
		},
		{
			Name:        ScenarioWithdrawFRR,
			Description: "Failed VPP restart deadline withdraws VPP connected/redistributed and VPP-session routes from outside FRR peer, then crash-loop recovery restores them (AC-19, AC-21)",
			Run:         runWithdrawFRRScenario,
		},
		{
			Name:        ScenarioFullTableDump,
			Description: "Ze restarts beside a VPP holding a full route table so the mark dump outlasts alive-time and VPP is not killed (AC-9, A-1)",
			Run:         runFullTableDumpScenario,
		},
		{
			Name:        ScenarioSystemdBoot,
			Description: "In Debian 13 systemd guest: inactive unit starts, running unit with matching digest adopts unchanged, different-release unit runs planned upgrade restart without vpp/lost, and stopping Ze leaves unit active (AC-25, AC-26, AC-27, AC-45, AC-46)",
			Run:         runSystemdBootScenario,
		},
		{
			Name:        ScenarioSystemdRestart,
			Description: "In Debian 13 systemd guest: Restart=no, Restart=always, and start-limit-hit each end in a reconfigured VPP with unit setting changes observed live without restarting Ze (AC-13, AC-14, AC-15)",
			Run:         runSystemdRestartScenario,
		},
		{
			Name:        ScenarioSystemdOutside,
			Description: "In Debian 13 systemd guest: outside-unit Ze VPP reports doctor-vpp-outside-unit and yields to unit on freeze; root-started VPP is not signaled and withdraws past deadline (AC-16, AC-17, AC-33)",
			Run:         runSystemdOutsideScenario,
		},
		{
			Name:        ScenarioSystemdNotOurs,
			Description: "In Debian 13 systemd guest: foreign VPP on api.sock receives no programming or signals, reports doctor-vpp-not-ours, and starts ze-vpp@<release>.service once exited (AC-18, AC-34)",
			Run:         runSystemdNotOursScenario,
		},
		{
			Name:        ScenarioSystemdRights,
			Description: "In Debian 13 systemd guest: user ze without CAP_KILL refuses commit without polkit rule or wrong unit User, and completes start-record verification, unit start, and pidfd kill when configured (AC-24, A-5, A-15)",
			Run:         runSystemdRightsScenario,
		},
		{
			Name:        ScenarioCapIPCLock,
			Description: "In Debian 13 KVM guest under exec as user ze with raised RLIMIT_MEMLOCK and zero CAP_IPC_LOCK: VPP starts and forwards once with 2M hugepages and once with emulated IOMMU vfio-pci card (A-19)",
			Run:         runCapIPCLockScenario,
		},
	}
}

// SelectScenarios resolves requested scenario names in declaration order or
// refuses an unknown scenario name with an operator error.
func SelectScenarios(names []string) ([]ScenarioSpec, error) {
	all := AllScenarios()
	if len(names) == 0 {
		return all, nil
	}
	valid := make(map[string]struct{}, len(all))
	validList := make([]string, 0, len(all))
	for i := range all {
		valid[all[i].Name] = struct{}{}
		validList = append(validList, all[i].Name)
	}
	wanted := make(map[string]struct{}, len(names))
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if _, ok := valid[name]; !ok {
			var tb textbuf.Buffer
			return nil, opererr.New(
				tb.Str("unknown vpp-lifecycle scenario ").Quoted(name).String(),
				tb.Reset().Str("valid scenarios are: ").Join(validList, ", ").String(),
				"./le test deployment vpp-lifecycle run scenario "+validList[0],
			)
		}
		wanted[name] = struct{}{}
	}
	if len(wanted) == 0 {
		return all, nil
	}
	selected := make([]ScenarioSpec, 0, len(wanted))
	for i := range all {
		if _, ok := wanted[all[i].Name]; ok {
			selected = append(selected, all[i])
		}
	}
	return selected, nil
}

// Text formats the report for CLI display. Interrupted or operating-error
// runs omit OK:/FAIL: verdict lines except for non-empty container cleanup failures.
func (r *Report) Text() string {
	var tb textbuf.Buffer
	tb.Str("vpp-lifecycle (image=").Str(r.Image)
	if r.BundleKey != "" {
		tb.Str(", bundle=").Str(r.BundleKey)
	}
	if r.Version != "" {
		tb.Str(", vpp=").Str(r.Version)
	}
	tb.Str(")\n")

	for i := range r.Scenarios {
		s := &r.Scenarios[i]
		if !r.Interrupted && s.Error == "" {
			prefix := "FAIL: "
			if s.Passed {
				prefix = "OK: "
			}
			tb.Str("  ").Str(prefix).Str(s.Scenario)
			if s.Detail != "" {
				tb.Str(" — ").Str(s.Detail)
			}
			tb.Byte('\n')
		} else {
			tb.Str("  ").Str(s.Scenario)
			if s.Error != "" {
				tb.Str(" (error: ").Str(s.Error).Byte(')')
			}
			tb.Byte('\n')
		}
		for j := range s.Checks {
			c := &s.Checks[j]
			tb.Str("    ").Str(string(c.Verdict)).Str("  ").Str(c.Name)
			if c.Detail != "" {
				tb.Str(": ").Str(c.Detail)
			}
			tb.Byte('\n')
			for _, line := range c.Evidence {
				tb.Str("      ").Str(line).Byte('\n')
			}
		}
		if s.CleanupError != "" {
			tb.Str("  FAIL: cleanup failed: ").Str(s.CleanupError).Byte('\n')
		}
	}
	if r.Error != "" {
		tb.Str("error: ").Str(r.Error).Byte('\n')
	}
	return tb.String()
}

func passCheck(name, detail string) CheckReport {
	return CheckReport{
		Name:    name,
		Verdict: VerdictPass,
		Detail:  detail,
	}
}

func failCheck(name, detail string, evidence ...string) CheckReport {
	return CheckReport{
		Name:     name,
		Verdict:  VerdictFail,
		Detail:   detail,
		Evidence: evidence,
	}
}

func finishScenario(name string, checks []CheckReport, detail string) ScenarioReport {
	out := ScenarioReport{
		Scenario: name,
		Checks:   checks,
		Detail:   detail,
	}
	if len(checks) == 0 {
		return out
	}
	allPass := true
	for i := range checks {
		if checks[i].Verdict != VerdictPass {
			allPass = false
			if out.Detail == "" {
				out.Detail = checks[i].Name + ": " + checks[i].Detail
			}
		}
	}
	out.Passed = allPass
	return out
}
