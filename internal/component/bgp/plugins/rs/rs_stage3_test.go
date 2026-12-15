// Design: docs/architecture/core-design.md — Stage 3 structured-tree verification for show bgp rs
// Related: server.go, server_handlers.go, register.go

package rs

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	// The BGP subsystem registers the peer-selector value kind the
	// `| limit peer` key names, so the dispatcher can judge its value here.
	_ "github.com/ze-software/ze/internal/component/bgp/plugin"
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
		var keyKinds map[string]string
		for _, kv := range decl.KeyValues {
			if keyKinds == nil {
				keyKinds = make(map[string]string, len(decl.KeyValues))
			}
			keyKinds[kv.Key] = kv.Kind
		}
		filters = append(filters, command.PluginPipeFilter{
			Command: decl.Command,
			Filter: command.PipeFilter{
				Name:        decl.Name,
				Description: decl.Description,
				Argument:    kind,
				Keys:        decl.Keys,
				KeyKinds:    keyKinds,
			},
		})
	}
	if err := command.RegisterPluginPipeFilters(owner, []string{cmdShowBGPRS}, filters); err != nil {
		t.Fatalf("RegisterPluginPipeFilters: %v", err)
	}
	// The default selector, as Stage 1 records it,
	// so command.CanonicalLine judges the words typed after the command.
	if err := command.RegisterPluginCommandDeclarations(owner, command.PluginCommandDeclarationsFromDecls(commandDecls())); err != nil {
		command.UnregisterPluginPipeFilters(owner)
		t.Fatalf("RegisterPluginCommandDeclarations: %v", err)
	}
	t.Cleanup(func() {
		command.UnregisterPluginCommandDeclarations(owner)
		command.UnregisterPluginPipeFilters(owner)
	})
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
	st, data, err := rs.handleCommandWithPipes(cmdShowBGPRS, nil)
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
	if _, hasPeer := row0["peer"]; hasPeer {
		t.Errorf("peers[0] = %#v holds a peer field; the configured name is under name", row0)
	}
	if row0["name"] != "edge1" || row0["address"] != "192.0.2.1" {
		t.Errorf("peers[0] = %#v, want name=edge1 address=192.0.2.1", row0)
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
	st, data, err = rs.handleCommandWithPipes(cmdShowBGPRS, []sdk.PipeOperation{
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

	// A well-formed peer the route server does not hold is refused, naming the
	// peers it holds, rather than answered with no rows (AC-13); `| status`
	// counts over the same selection, so it is refused too.
	for _, pipes := range [][]sdk.PipeOperation{
		{{Name: "limit", Args: []string{"peer", "nosuchpeer"}}},
		{{Name: "limit", Args: []string{"peer", "nosuchpeer"}}, {Name: "status"}},
	} {
		st, _, err = rs.handleCommandWithPipes(cmdShowBGPRS, pipes)
		if err == nil || st != statusError {
			t.Fatalf("%v succeeded (%q, %v); want the unknown-peer refusal", pipes, st, err)
		}
		for _, want := range []string{`"nosuchpeer"`, "edge1, edge2", "show bgp rs | limit peer edge1"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("unknown-peer refusal = %q, want it to hold %q", err.Error(), want)
			}
		}
	}
	if refusal := (&routeServer{}).unknownPeerRefusal([]string{"edge1"}); refusal == nil ||
		!strings.Contains(refusal.Error(), "holds no peer yet") {
		t.Errorf("empty route server refusal = %v, want it to say no peer is held", refusal)
	}

	// `| status` and `| summary`.
	st, statusData, err := rs.handleCommandWithPipes(cmdShowBGPRS, []sdk.PipeOperation{{Name: "status"}})
	if err != nil || st != statusDone {
		t.Fatalf("| status failed: (%q, %v)", st, err)
	}
	statusMap, ok := statusData.(map[string]any)
	require.True(t, ok)
	if statusMap["peers-total"] != 2 || statusMap["peers-up"] != 1 || statusMap["peers-down"] != 1 {
		t.Errorf("| status counts = %#v, want total=2 up=1 down=1", statusMap)
	}

	st, sumData, err := rs.handleCommandWithPipes(cmdShowBGPRS, []sdk.PipeOperation{{Name: "summary"}})
	if err != nil || st != statusDone {
		t.Fatalf("| summary failed: (%q, %v)", st, err)
	}
	sumMap, ok := sumData.(map[string]any)
	require.True(t, ok)
	if _, hasLifecycle := sumMap["lifecycle"]; hasLifecycle {
		t.Errorf("| summary unexpectedly included lifecycle")
	}

	// The words typed after the command are judged by the dispatcher from the
	// declarations alone (spec-cli-command-rationalization-families AC-9,
	// AC-11): the view word runs as its pipe, one peer is the default
	// selector's value (the word `peers` included, which names no view), and
	// two words are refused.
	for _, tc := range []struct {
		line string
		want string
	}{
		{"show bgp rs status", "show bgp rs | status"},
		{"show bgp rs summary", "show bgp rs | summary"},
		{"show bgp rs edge1", "show bgp rs | limit peer edge1"},
		{"show bgp rs 192.0.2.1", "show bgp rs | limit peer 192.0.2.1"},
	} {
		got, err := command.CanonicalLine(tc.line)
		if err != nil {
			t.Errorf("CanonicalLine(%q) refused: %v", tc.line, err)
			continue
		}
		if got != tc.want {
			t.Errorf("CanonicalLine(%q) = %q, want %q", tc.line, got, tc.want)
		}
	}
	for _, tc := range []struct {
		line    string
		wantFix string
	}{
		{"show bgp rs edge1 edge2", "show bgp rs | limit peer"},
	} {
		got, err := command.CanonicalLine(tc.line)
		if err == nil {
			t.Errorf("CanonicalLine(%q) = %q; want a refusal", tc.line, got)
			continue
		}
		if !strings.Contains(err.Error(), tc.wantFix) {
			t.Errorf("CanonicalLine(%q) refusal = %q, want fix %q", tc.line, err.Error(), tc.wantFix)
		}
	}
	// A former subcommand word is no special case: `peers` names no view, so
	// it is the default selector's value like any peer name.
	if got, err := command.CanonicalLine("show bgp rs peers"); err != nil ||
		got != "show bgp rs | limit peer peers" {
		t.Errorf("show bgp rs peers = %q, %v, want show bgp rs | limit peer peers", got, err)
	}
	// The key is the one-peer peer-selector kind, because matchesRSPeerSelector
	// matches a name or an address alone: a selector of several peers is
	// refused by the dispatcher rather than answering no rows (AC-13).
	for _, line := range []string{
		"show bgp rs | limit peer as65001",
		"show bgp rs | limit peer 192.0.2.*",
		"show bgp rs | limit peer 192.0.2.1,192.0.2.2",
		"show bgp rs | limit peer !edge1",
		"show bgp rs | limit peer *",
	} {
		if got, err := command.CanonicalLine(line); err == nil ||
			!strings.Contains(err.Error(), "invalid peer in | limit peer") {
			t.Errorf("CanonicalLine(%q) = (%q, %v), want the peer-selector kind's refusal", line, got, err)
		}
	}
}
