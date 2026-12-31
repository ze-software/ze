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
	ScenarioFreezeShort  = "vpp-freeze-short"
	ScenarioFreezeAdopt  = "vpp-freeze-adopt"
	ScenarioPortAfterAPI = "vpp-port-after-api"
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
