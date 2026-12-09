// Design: docs/architecture/bgp/healthcheck-plugin.md — Stage 3 structured-tree verification for show bgp healthcheck
// Related: healthcheck.go, register.go

package healthcheck

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func registerHealthcheckPipesForTest(t *testing.T) {
	t.Helper()
	const owner = "test-bgp-healthcheck-stage3"
	var filters []command.PluginPipeFilter
	for _, decl := range pipeDecls() {
		kind, ok := command.PipeArgKindNamed(decl.Argument)
		if !ok {
			t.Fatalf("unknown pipe arg kind %q", decl.Argument)
		}
		filters = append(filters, command.PluginPipeFilter{
			Command: decl.Command,
			Filter: command.PipeFilter{
				Name:        decl.Name,
				Description: decl.Description,
				Argument:    kind,
				Keys:        decl.Keys,
			},
		})
	}
	decls := commandDecls()
	cmds := make([]string, 0, len(decls))
	for i := range decls {
		cmds = append(cmds, decls[i].Name)
	}
	if err := command.RegisterPluginPipeFilters(owner, cmds, filters); err != nil {
		t.Fatalf("RegisterPluginPipeFilters: %v", err)
	}
	t.Cleanup(func() { command.UnregisterPluginPipeFilters(owner) })
}

// TestShowBGPSubSubjectsStructuredWiring verifies Stage 3 structured-tree
// compliance for `show bgp healthcheck`: `{"probes": [...]}` named envelope,
// `ShapeTab` with declared `Columns`, `| limit name <name>`, `| status`,
// `| summary`, positional argument refusal, and payload contract compliance.
//
// VALIDATES: AC-10, AC-11 for `show bgp healthcheck`.
// PREVENTS: bare JSON array responses, undeclared positional `<name>` arguments,
// or missing `ShapeTab` / `Columns` declarations.
func TestShowBGPSubSubjectsStructuredWiring(t *testing.T) {
	registerHealthcheckPipesForTest(t)

	// 1. Verify ShapeTab and Columns on commandDecls().
	decls := commandDecls()
	if decls[0].Name != cmdShowHealthcheck || decls[0].Shape != "tab" || len(decls[0].Columns) != 10 {
		t.Fatalf("show bgp healthcheck decl = %+v, want Shape=tab with 10 columns", decls[0])
	}

	mgr := newProbeManager(nil, true)
	p1 := &runningProbe{
		config: ProbeConfig{
			Name:           "api",
			Group:          "web-vip",
			Command:        "/bin/true",
			Interval:       5,
			Rise:           3,
			Fall:           2,
			UpMetric:       100,
			DownMetric:     1000,
			DisabledMetric: 500,
		},
	}
	p1.fsmState.Store(int32(StateUp))
	p2 := &runningProbe{
		config: ProbeConfig{
			Name:           "dns",
			Group:          "dns-vip",
			Command:        "/bin/false",
			Interval:       10,
			Rise:           2,
			Fall:           3,
			UpMetric:       50,
			DownMetric:     900,
			DisabledMetric: 400,
		},
	}
	p2.fsmState.Store(int32(StateDown))
	mgr.probes["api"] = p1
	mgr.probes["dns"] = p2

	// 2. Bare `show bgp healthcheck` returns `{"probes": [...]}` (never a bare array) and passes contract.
	st, data, err := mgr.handleCommandWithPipes(cmdShowHealthcheck, nil, nil)
	if err != nil || st != statusDone {
		t.Fatalf("bare show bgp healthcheck failed: (%q, %v)", st, err)
	}
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	commandtest.AssertCommandPayloadContract(t, cmdShowHealthcheck, raw)

	var bare map[string]any
	if err := json.Unmarshal(raw, &bare); err != nil {
		t.Fatalf("unmarshal bare: %v", err)
	}
	probes, ok := bare["probes"].([]any)
	if !ok || len(probes) != 2 {
		t.Fatalf("probes = %#v, want 2 rows", bare["probes"])
	}
	row0, ok0 := probes[0].(map[string]any)
	row1, ok1 := probes[1].(map[string]any)
	if !ok0 || !ok1 || row0["name"] != "api" || row1["name"] != "dns" {
		t.Errorf("probes order = %#v, want ascending [api, dns]", probes)
	}

	// 3. Pipe partitioner accepts `| limit name`, `| status`, `| summary`.
	for _, line := range []string{
		"show bgp healthcheck | limit name api",
		"show bgp healthcheck | status",
		"show bgp healthcheck | summary",
	} {
		if _, _, errMsg := command.ProcessPipesDefaultFormatChecked(line, ""); errMsg != "" {
			t.Errorf("pipe chain %q refused: %s", line, errMsg)
		}
	}

	// 4. `| limit name dns` narrows server-side inside `{"probes": [...]}`.
	st, limitedData, err := mgr.handleCommandWithPipes(cmdShowHealthcheck, nil, []sdk.PipeOperation{
		{Name: "limit", Args: []string{"name", "dns"}},
	})
	if err != nil || st != statusDone {
		t.Fatalf("| limit name dns failed: (%q, %v)", st, err)
	}
	limitedRaw, err := json.Marshal(limitedData)
	if err != nil {
		t.Fatalf("marshal limited: %v", err)
	}
	commandtest.AssertCommandPayloadContract(t, cmdShowHealthcheck, limitedRaw)
	var limited map[string]any
	if err := json.Unmarshal(limitedRaw, &limited); err != nil {
		t.Fatalf("unmarshal limited: %v", err)
	}
	limitedRows, ok := limited["probes"].([]any)
	if !ok || len(limitedRows) != 1 {
		t.Fatalf("| limit name dns = %#v, want [dns]", limited["probes"])
	}
	limitedRow, ok := limitedRows[0].(map[string]any)
	if !ok || limitedRow["name"] != "dns" {
		t.Errorf("| limit name dns = %#v, want [dns]", limitedRows)
	}

	// 5. `| status` and `| summary`.
	st, statusData, err := mgr.handleCommandWithPipes(cmdShowHealthcheck, nil, []sdk.PipeOperation{{Name: "status"}})
	if err != nil || st != statusDone {
		t.Fatalf("| status failed: (%q, %v)", st, err)
	}
	statusMap, ok := statusData.(map[string]any)
	if !ok {
		t.Fatalf("| status returned %T, want map[string]any", statusData)
	}
	if statusMap["probes-total"] != 2 || statusMap["probes-up"] != 1 || statusMap["probes-down"] != 1 || statusMap["healthy"] != false {
		t.Errorf("| status = %#v, want total=2 up=1 down=1 healthy=false", statusMap)
	}

	st, sumData, err := mgr.handleCommandWithPipes(cmdShowHealthcheck, nil, []sdk.PipeOperation{{Name: "summary"}})
	if err != nil || st != statusDone {
		t.Fatalf("| summary failed: (%q, %v)", st, err)
	}
	sumMap, ok := sumData.(map[string]any)
	if !ok {
		t.Fatalf("| summary returned %T, want map[string]any", sumData)
	}
	if _, hasProbes := sumMap["probes"]; hasProbes {
		t.Errorf("| summary unexpectedly included probes list")
	}

	// 6. Positional `<name>` argument is refused with `show bgp healthcheck | limit name <name>`.
	st, _, err = mgr.handleCommandWithPipes(cmdShowHealthcheck, []string{"dns"}, nil)
	if err == nil || st != statusError {
		t.Fatalf("positional arg succeeded; want error")
	}
	if !strings.Contains(err.Error(), "show bgp healthcheck | limit name dns") {
		t.Errorf("positional refusal = %q, want fix naming | limit name dns", err.Error())
	}
}
