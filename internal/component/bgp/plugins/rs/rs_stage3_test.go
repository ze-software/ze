// Design: docs/architecture/core-design.md — Stage 3 structured-tree verification for show bgp rs
// Related: server.go, server_handlers.go, register.go

package rs

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func registerRSPipesForTest(t *testing.T) {
	t.Helper()
	const owner = "test-bgp-rs-stage3"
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
	if err := command.RegisterPluginPipeFilters(owner, []string{cmdShowBGPRS}, filters); err != nil {
		t.Fatalf("RegisterPluginPipeFilters: %v", err)
	}
	t.Cleanup(func() { command.UnregisterPluginPipeFilters(owner) })
}

// TestShowBGPRSStructuredWiring verifies Stage 3 unification of `show bgp rs`
// with `peers[]` carrying both `peer` and `address`, `| limit peer`, `| status`,
// `| summary`, retired subcommand refusals, and payload contract compliance.
//
// VALIDATES: AC-9, AC-11 for `show bgp rs`.
// PREVENTS: retired `show bgp rs peers`/`status` remaining declared or peer
// rows dropping configured peer name or IP address.
func TestShowBGPRSStructuredWiring(t *testing.T) {
	registerRSPipesForTest(t)

	decls := commandDecls()
	if len(decls) != 1 || decls[0].Name != cmdShowBGPRS {
		t.Fatalf("commandDecls = %+v, want single %q", decls, cmdShowBGPRS)
	}

	rs := &routeServer{
		peers: map[workerKey]*PeerState{
			rsFixtureKey("192.0.2.1", 1, 101): {
				Address:  "192.0.2.1",
				Name:     "edge1",
				ASN:      65001,
				Up:       true,
				RSClient: true,
			},
			rsFixtureKey("2001:db8::2", 2, 102): {
				Address:  "2001:db8::2",
				Name:     "edge2",
				ASN:      65002,
				Up:       false,
				RSClient: true,
			},
		},
	}

	// Bare `show bgp rs` returns running, lifecycle, and peers[] with peer+address.
	st, data, err := rs.handleCommandWithPipes(cmdShowBGPRS, nil, nil)
	if err != nil || st != statusDone {
		t.Fatalf("bare show bgp rs failed: (%q, %v)", st, err)
	}
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	commandtest.AssertCommandPayloadContract(t, cmdShowBGPRS, raw)

	var bare map[string]any
	if err := json.Unmarshal(raw, &bare); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if bare["running"] != true {
		t.Errorf("running = %v, want true", bare["running"])
	}
	if _, hasLifecycle := bare["lifecycle"]; !hasLifecycle {
		t.Errorf("bare show bgp rs missing lifecycle")
	}
	peers, ok := bare["peers"].([]any)
	if !ok || len(peers) != 2 {
		t.Fatalf("peers = %#v, want 2 rows", bare["peers"])
	}
	row0, ok := peers[0].(map[string]any)
	require.True(t, ok)
	if row0["peer"] != "edge1" || row0["address"] != "192.0.2.1" {
		t.Errorf("peers[0] = %#v, want peer=edge1 address=192.0.2.1", row0)
	}

	// Pipe partitioner accepts `| limit peer`, `| status`, `| summary`.
	for _, line := range []string{
		"show bgp rs | limit peer edge1",
		"show bgp rs | status",
		"show bgp rs | summary",
	} {
		if _, _, errMsg := command.ProcessPipesDefaultFormatChecked(line, ""); errMsg != "" {
			t.Errorf("pipe chain %q refused: %s", line, errMsg)
		}
	}

	// `| limit peer edge2` narrows server-side by configured name.
	st, data, err = rs.handleCommandWithPipes(cmdShowBGPRS, nil, []sdk.PipeOperation{
		{Name: "limit", Args: []string{"peer", "edge2"}},
	})
	if err != nil || st != statusDone {
		t.Fatalf("| limit peer edge2 failed: (%q, %v)", st, err)
	}
	limitedDoc, ok := data.(map[string]any)
	require.True(t, ok)
	limited, ok := limitedDoc["peers"].([]map[string]any)
	require.True(t, ok)
	if len(limited) != 1 || limited[0]["address"] != "2001:db8::2" {
		t.Errorf("| limit peer edge2 peers = %#v, want 1 row for 2001:db8::2", limited)
	}

	// `| status` and `| summary`.
	st, statusData, err := rs.handleCommandWithPipes(cmdShowBGPRS, nil, []sdk.PipeOperation{{Name: "status"}})
	if err != nil || st != statusDone {
		t.Fatalf("| status failed: (%q, %v)", st, err)
	}
	statusMap, ok := statusData.(map[string]any)
	require.True(t, ok)
	if statusMap["peers-total"] != 2 || statusMap["peers-up"] != 1 || statusMap["peers-down"] != 1 {
		t.Errorf("| status counts = %#v, want total=2 up=1 down=1", statusMap)
	}

	st, sumData, err := rs.handleCommandWithPipes(cmdShowBGPRS, nil, []sdk.PipeOperation{{Name: "summary"}})
	if err != nil || st != statusDone {
		t.Fatalf("| summary failed: (%q, %v)", st, err)
	}
	sumMap, ok := sumData.(map[string]any)
	require.True(t, ok)
	if _, hasLifecycle := sumMap["lifecycle"]; hasLifecycle {
		t.Errorf("| summary unexpectedly included lifecycle")
	}

	// Retired paths refuse cleanly with Stage 3 fixes.
	for _, tc := range []struct {
		args    []string
		wantFix string
	}{
		{[]string{"peers"}, "show bgp rs"},
		{[]string{"status"}, "show bgp rs | status"},
	} {
		st, _, err = rs.handleCommandWithPipes(cmdShowBGPRS, tc.args, nil)
		if err == nil || st != statusError {
			t.Fatalf("retired args %v succeeded; want error", tc.args)
		}
		if !strings.Contains(err.Error(), tc.wantFix) {
			t.Errorf("retired args %v error = %q, want fix %q", tc.args, err.Error(), tc.wantFix)
		}
	}
}
