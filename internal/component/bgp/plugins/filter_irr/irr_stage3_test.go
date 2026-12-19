// Design: docs/architecture/bgp/filter-irr.md — Stage 3 structured-tree verification for show bgp irr
// Related: cmd_irr.go, command.go, filter_irr.go, readmit_engine.go, register.go

package filter_irr

import (
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	// The BGP subsystem registers the nonzero-as-number and peer-selector
	// value kinds the `| limit` keys name, so the dispatcher can judge them.
	_ "github.com/ze-software/ze/internal/component/bgp/plugin"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func registerIRRPipesForTest(t *testing.T) {
	t.Helper()
	const owner = "test-bgp-filter-irr-stage3"
	var filters []command.PluginPipeFilter
	var aliases []command.PluginAlias
	for _, decl := range pipeDecls() {
		if decl.Argument == "" {
			aliases = append(aliases, command.PluginAlias{
				Command: decl.Command,
				Alias: command.Alias{
					Name:        decl.Name,
					Description: decl.Description,
					Expansion:   decl.Expansion,
				},
			})
			continue
		}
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
	decls := commandDecls()
	cmds := make([]string, 0, len(decls))
	for i := range decls {
		cmds = append(cmds, decls[i].Name)
	}
	if err := command.RegisterPluginPipeFilters(owner, cmds, filters); err != nil {
		t.Fatalf("RegisterPluginPipeFilters: %v", err)
	}
	if err := command.RegisterPluginAliases(owner, cmds, aliases); err != nil {
		command.UnregisterPluginPipeFilters(owner)
		t.Fatalf("RegisterPluginAliases: %v", err)
	}
	// The default selector, as Stage 1 records it,
	// so command.CanonicalLine judges the words typed after the command.
	if err := command.RegisterPluginCommandDeclarations(owner, command.PluginCommandDeclarationsFromDecls(decls)); err != nil {
		command.UnregisterPluginAliases(owner)
		command.UnregisterPluginPipeFilters(owner)
		t.Fatalf("RegisterPluginCommandDeclarations: %v", err)
	}
	t.Cleanup(func() {
		command.UnregisterPluginCommandDeclarations(owner)
		command.UnregisterPluginAliases(owner)
		command.UnregisterPluginPipeFilters(owner)
	})
}

// newStage3IRRPlugin enforces a list, one whose stored copy cannot be read, and
// has a peer no chain filters, so the three rows of `show bgp irr` hold between
// them every declared column: "reason" is written for the third alone.
func newStage3IRRPlugin() *irrPlugin {
	return enforcing(map[uint32]enrolledASN{
		65001: {asSet: "AS-DRY", unfiltered: true, peerAddrs: []string{"192.0.2.3"}},
		1: {
			asSet:       "AS-ONE",
			pointer:     store.Pointer{Server: "whois.example.net", Generation: 2},
			checkedAt:   time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC),
			refreshedAt: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC),
			v4Count:     1,
			peerAddrs:   []string{"192.0.2.1"},
			list: &irrPrefixList{entries: []prefixEntry{
				{prefix: netip.MustParsePrefix("198.51.100.0/24"), ge: 24, le: 24},
			}},
		},
		4294967295: {
			asSet:     "AS-MAX",
			readErr:   "irr dataset: digest mismatch",
			peerAddrs: []string{"192.0.2.2"},
		},
	})
}

// TestShowBGPIRRStructuredWiring verifies Stage 3 Choice C-1(a) consolidation:
// `show bgp irr prefix` retired into `show bgp irr | get prefixes | limit peer`,
// ASN boundaries (`1..4294967295`; `0`/`-1`/`4294967296` refused), lazy prefixes,
// `cli:show bgp peer` bus send declaration, the readmit worker reading the
// `show bgp peer` list of rows (`sessionFromPeerAnswer`),
// and payload contract compliance for `show bgp irr` and `show bgp irr check`.
//
// VALIDATES: AC-9, Choice C-1(a) for `filter_irr`.
// PREVENTS: `show bgp irr prefix` surviving, AS 0 accepted on `| limit asn`,
// bare `show bgp irr` dumping prefix lists, or a bus send wider than the
// `show bgp peer` subject the worker reads (`cli:show bgp`, which also admits
// every other `show bgp` child).
func TestShowBGPIRRStructuredWiring(t *testing.T) {
	registerIRRPipesForTest(t)

	// 1. `show bgp irr prefix` removed from commandDecls().
	decls := commandDecls()
	if len(decls) != 2 {
		t.Fatalf("commandDecls count = %d, want 2: %+v", len(decls), decls)
	}
	for i := range decls {
		if decls[i].Name == "show bgp irr prefix" {
			t.Errorf("retired command %q still declared", decls[i].Name)
		}
	}

	// 2. The bus send names the subject the readmit worker dispatches,
	// `show bgp peer` (docs/architecture/api/commands.md, Design decisions,
	// 2026-12-14), and nothing wider.
	hasShowBGPPeer := false
	for _, send := range filterIRRBusSends() {
		if send.Message == "cli:show bgp" {
			t.Errorf("filterIRRBusSends declares cli:show bgp, which admits every show bgp child")
		}
		if send.Message == "cli:show bgp peer" {
			hasShowBGPPeer = true
		}
	}
	if !hasShowBGPPeer {
		t.Errorf("filterIRRBusSends missing cli:show bgp peer")
	}

	// 3. The worker reads the rows `show bgp peer` answers, a bare list
	// (docs/architecture/api/commands.md, Design decisions, the second
	// 2026-12-14 row); the piped envelope is readmit_engine_test.go's.
	sess, err := sessionFromPeerAnswer(json.RawMessage(`[{"address":"192.0.2.1","state":"established","capabilities":{"route-refresh":true}}]`), netip.MustParseAddr("192.0.2.1"))
	if err != nil {
		t.Fatalf("sessionFromPeerAnswer(list of rows): %v", err)
	}
	if !sess.established || !sess.routeRefresh {
		t.Errorf("sessionFromPeerAnswer(list of rows) = %+v, want established with route-refresh", sess)
	}

	plug := newStage3IRRPlugin()

	// 4. Bare `show bgp irr` is lazy (no `prefixes` field on entries) and satisfies payload contract.
	st, data, err := plug.handleCommandWithPipes(cmdShowIRR, nil, nil)
	if err != nil || st != statusDone {
		t.Fatalf("bare show bgp irr failed: (%q, %v)", st, err)
	}
	bareRawMsg, ok := data.(json.RawMessage)
	if !ok {
		t.Fatalf("bare show bgp irr returned %T, want json.RawMessage", data)
	}
	bareRaw := []byte(bareRawMsg)
	commandtest.AssertCommandPayloadContract(t, cmdShowIRR, bareRaw)
	var bare map[string]any
	if err := json.Unmarshal(bareRaw, &bare); err != nil {
		t.Fatalf("unmarshal bare: %v", err)
	}
	entries, ok := bare["entries"].([]any)
	if !ok || len(entries) == 0 {
		t.Fatalf("entries = %#v, want non-empty slice", bare["entries"])
	}
	firstEntry, ok := entries[0].(map[string]any)
	if !ok {
		t.Fatalf("entry[0] = %T, want map[string]any", entries[0])
	}
	if _, leaked := firstEntry["prefixes"]; leaked {
		t.Errorf("bare show bgp irr leaked full prefixes array on entry[0]")
	}

	// 5. `show bgp irr check` satisfies payload contract. An accepted prefix has no
	// "reason" and a refused one has no "matched-entry", so each real answer is
	// judged on its own bytes and may miss that one declared column alone.
	for _, check := range []struct {
		prefix   string
		accepted bool
		absent   string
	}{
		{prefix: "198.51.100.0/24", accepted: true, absent: "reason"},
		{prefix: "203.0.113.0/24", accepted: false, absent: "matched-entry"},
	} {
		st, checkData, err := plug.handleCommandWithPipes(cmdShowIRRCheck, []string{"192.0.2.1", check.prefix}, nil)
		if err != nil || st != statusDone {
			t.Fatalf("show bgp irr check %s failed: (%q, %v)", check.prefix, st, err)
		}
		checkRawMsg, ok := checkData.(json.RawMessage)
		if !ok {
			t.Fatalf("show bgp irr check %s returned %T, want json.RawMessage", check.prefix, checkData)
		}
		if got := decodeIRR(t, string(checkRawMsg))["accepted"]; got != check.accepted {
			t.Fatalf("show bgp irr check %s accepted = %v, want %v", check.prefix, got, check.accepted)
		}
		want := []string{`declared column-orders key "` + check.absent + `" is not emitted in payload`}
		if got := commandtest.CheckCommandPayloadContract(cmdShowIRRCheck, []byte(checkRawMsg)); !slices.Equal(got, want) {
			t.Errorf("show bgp irr check %s payload contract findings = %q, want %q", check.prefix, got, want)
		}
	}

	// 6. Pipe partitioner accepts `| get prefixes | limit peer` and `| prefixes | limit asn`.
	for _, line := range []string{
		"show bgp irr | status",
		"show bgp irr | summary",
		"show bgp irr | get prefixes | limit peer 192.0.2.1",
		"show bgp irr | prefixes | limit asn 65001",
	} {
		if _, _, errMsg := command.ProcessPipesDefaultFormatChecked(line, ""); errMsg != "" {
			t.Errorf("pipe chain %q refused: %s", line, errMsg)
		}
	}

	// 7. `| get prefixes | limit peer 192.0.2.1` materializes matching prefixes.
	st, pfxData, err := plug.handleCommandWithPipes(cmdShowIRR, nil, []sdk.PipeOperation{
		{Name: "get", Args: []string{"prefixes"}},
		{Name: "limit", Args: []string{"peer", "192.0.2.1"}},
	})
	if err != nil || st != statusDone {
		t.Fatalf("| get prefixes | limit peer failed: (%q, %v)", st, err)
	}
	pfxRawMsg, ok := pfxData.(json.RawMessage)
	if !ok {
		t.Fatalf("| get prefixes returned %T, want json.RawMessage", pfxData)
	}
	var pfxObj map[string]any
	if err := json.Unmarshal(pfxRawMsg, &pfxObj); err != nil {
		t.Fatalf("unmarshal prefixes: %v", err)
	}
	pfxs, ok := pfxObj["prefixes"].([]any)
	if !ok || len(pfxs) != 1 {
		t.Fatalf("prefixes = %#v, want [198.51.100.0/24]", pfxObj["prefixes"])
	}
	firstPfx, ok := pfxs[0].(map[string]any)
	if !ok || firstPfx["prefix"] != "198.51.100.0/24" {
		t.Errorf("prefixes = %#v, want [198.51.100.0/24]", pfxs)
	}

	// 8. ASN boundaries: 1 and 4294967295 succeed; 0, -1, 4294967296 refuse.
	for _, validASN := range []string{"1", "4294967295"} {
		st, data, err := plug.handleCommandWithPipes(cmdShowIRR, nil, []sdk.PipeOperation{
			{Name: "limit", Args: []string{"asn", validASN}},
		})
		if err != nil || st != statusDone {
			t.Errorf("| limit asn %s failed: (%q, %v)", validASN, st, err)
			continue
		}
		rawMsg, ok := data.(json.RawMessage)
		if !ok {
			t.Fatalf("| limit asn %s returned %T, want json.RawMessage", validASN, data)
		}
		var obj map[string]any
		if err := json.Unmarshal(rawMsg, &obj); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		asnEntries, ok := obj["entries"].([]any)
		if !ok || len(asnEntries) != 1 {
			t.Errorf("| limit asn %s returned %v, want 1 entry", validASN, obj["entries"])
		}
	}
	for _, badASN := range []string{"0", "-1", "4294967296"} {
		st, _, err := plug.handleCommandWithPipes(cmdShowIRR, nil, []sdk.PipeOperation{
			{Name: "limit", Args: []string{"asn", badASN}},
		})
		if err == nil || st != statusError {
			t.Errorf("| limit asn %s succeeded (%q, %v); want error", badASN, st, err)
		}
	}

	// 9. The words typed after the command are judged by the dispatcher from
	// the declarations alone (spec-cli-command-rationalization-families AC-9,
	// AC-11, AC-119): views run, one word is the default selector's value
	// (`prefix` alone included: no former spelling is recognized), two words
	// get the leftover-word refusal, whose fix is the default selector's
	// `| limit` form with the kind's example and names no former spelling's
	// replacement, and a bad `| limit` value is refused by its kind.
	for _, tc := range []struct {
		line string
		want string
	}{
		{"show bgp irr status", "show bgp irr | status"},
		{"show bgp irr 192.0.2.1", "show bgp irr | limit peer 192.0.2.1"},
		{"show bgp irr prefix", "show bgp irr | limit peer prefix"},
	} {
		got, canonErr := command.CanonicalLine(tc.line)
		if canonErr != nil {
			t.Errorf("CanonicalLine(%q) refused: %v", tc.line, canonErr)
			continue
		}
		if got != tc.want {
			t.Errorf("CanonicalLine(%q) = %q, want %q", tc.line, got, tc.want)
		}
	}
	for _, tc := range []struct {
		line    string
		wantFix string
		absent  []string
	}{
		{"show bgp irr prefix 192.0.2.1", "fix: show bgp irr | limit peer 192.0.2.1", []string{"get prefixes"}},
		{"show bgp irr prefix as65001", "fix: show bgp irr | limit peer 192.0.2.1", []string{"get prefixes", "limit peer as65001"}},
		{"show bgp irr | get prefixes | limit peer as65001", "show bgp irr | get prefixes | limit peer 192.0.2.1", nil},
		{"show bgp irr | limit asn 0", "show bgp irr | limit asn", nil},
		{"show bgp irr | limit asn -1", "show bgp irr | limit asn", nil},
		{"show bgp irr | limit asn 4294967296", "show bgp irr | limit asn", nil},
	} {
		got, canonErr := command.CanonicalLine(tc.line)
		if canonErr == nil {
			t.Errorf("CanonicalLine(%q) = %q; want a refusal", tc.line, got)
			continue
		}
		if !strings.Contains(canonErr.Error(), tc.wantFix) {
			t.Errorf("CanonicalLine(%q) refusal = %q, want fix %q", tc.line, canonErr.Error(), tc.wantFix)
		}
		for _, absent := range tc.absent {
			if strings.Contains(canonErr.Error(), absent) {
				t.Errorf("CanonicalLine(%q) refusal = %q holds %q", tc.line, canonErr.Error(), absent)
			}
		}
	}
	if _, canonErr := command.CanonicalLine("show bgp irr | get prefixes | limit peer as65001"); canonErr == nil ||
		!strings.Contains(canonErr.Error(), "invalid peer in | limit peer") {
		t.Errorf("| limit peer as65001 refusal = %v, want the peer-selector kind's problem", canonErr)
	}

	// 10. A peer no enrolled ASN lists is refused by this plugin, naming the
	// enrolled peers, never answered with no rows (AC-11, AC-13).
	st, _, err = plug.handleCommandWithPipes(cmdShowIRR, nil, []sdk.PipeOperation{
		{Name: "get", Args: []string{"prefixes"}},
		{Name: "limit", Args: []string{"peer", "nosuchpeer"}},
	})
	if err == nil || st != statusError {
		t.Fatalf("| limit peer nosuchpeer succeeded (%q, %v); want the unknown-peer refusal", st, err)
	}
	for _, want := range []string{`"nosuchpeer"`, "192.0.2.1, 192.0.2.2", "show bgp irr | limit peer 192.0.2.1"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("unknown-peer refusal = %q, want it to hold %q", err.Error(), want)
		}
	}
}

// VALIDATES: the unknown-peer refusal of an empty enrollment says no peer is
// enrolled and points at the bare command, and an enrolled peer passes by
// address in any spelling netip reads as the same address.
// PREVENTS: an empty enrollment answering every `| limit peer` with no rows.
func TestIRRUnenrolledPeerRefusal(t *testing.T) {
	empty := &irrPlugin{}
	err := empty.unenrolledPeerRefusal([]string{"192.0.2.1"})
	if err == nil {
		t.Fatal("empty enrollment accepted a peer; want the refusal")
	}
	if !strings.Contains(err.Error(), "no peer is enrolled in IRR filtering") {
		t.Errorf("empty-enrollment refusal = %q, want it to say no peer is enrolled", err.Error())
	}

	plug := newStage3IRRPlugin()
	if refusal := plug.unenrolledPeerRefusal([]string{"192.0.2.2"}); refusal != nil {
		t.Errorf("enrolled peer 192.0.2.2 refused: %v", refusal)
	}
	if refusal := plug.unenrolledPeerRefusal(nil); refusal != nil {
		t.Errorf("no peer filter refused: %v", refusal)
	}
}
