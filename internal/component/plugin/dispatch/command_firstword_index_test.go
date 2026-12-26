// Design: docs/architecture/api/commands.md -- first-word builtin command indexing.
// Related: command.go, rfc8907_command_test.go.

package dispatch

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// TestMatchBuiltinTokensFirstWordIndexParity verifies that the first-word
// indexed matchBuiltinTokens returns the exact same command, arguments, and
// inline selectors as a linear scan over sortedKeys across literal, anchored,
// explicit-keyword, implicit-selector, case-insensitive, and longer-path cases.
//
// VALIDATES: Dispatcher.matchBuiltinTokens matches linear sortedKeys semantics
// for every command shape including inline selectors and plugin subtree guards.
// PREVENTS: first-word bucketing or window pre-filtering from dropping valid
// matches or changing longest-prefix precedence.
func TestMatchBuiltinTokensFirstWordIndexParity(t *testing.T) {
	d := NewDispatcher()
	noop := func(*CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}

	anchoredSelector := commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{
		Mandatory: true,
		Anchor:    "bgp",
	}))
	prefixArg := commandtest.Must(command.NewStringArg("prefix", nil, nil, command.ArgOptions{Mandatory: true}))
	peerKeywordArg := commandtest.Must(command.NewStringArg("peer", nil, nil, command.ArgOptions{Mandatory: true}))
	implicitSelector := commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{Mandatory: true}))
	macPattern := regexp.MustCompile(`^[0-9a-fA-F]{2}(:[0-9a-fA-F]{2}){5}$`)
	ifaceNameArg := commandtest.Must(command.NewStringArg("name", nil, nil, command.ArgOptions{Mandatory: true, Anchor: "interface"}))
	macArg := commandtest.Must(command.NewStringArg("address", nil, []*regexp.Regexp{macPattern}, command.ArgOptions{Mandatory: true}))

	require.NoError(t, d.Register("show bgp", noop, "show bgp summary"))
	// A literal child of show bgp. Not "summary": that word is a view of show
	// bgp (its pipe operation), so a child named like it is refused.
	require.NoError(t, d.Register("show bgp decode", noop, "show bgp decode"))
	require.NoError(t, d.RegisterWithOptions("show bgp peer detail", noop, "show peer detail", RegisterOptions{
		ArgDefs: []command.ArgDef{peerKeywordArg},
	}))
	require.NoError(t, d.RegisterWithOptions("send bgp update", noop, "send bgp update", RegisterOptions{
		ArgDefs: []command.ArgDef{anchoredSelector},
	}))
	require.NoError(t, d.RegisterWithOptions("send bgp unicast", noop, "send bgp unicast", RegisterOptions{
		ArgDefs: []command.ArgDef{anchoredSelector, prefixArg},
	}))
	require.NoError(t, d.RegisterWithOptions("request interface mac", noop, "set interface mac", RegisterOptions{
		ArgDefs: []command.ArgDef{ifaceNameArg, macArg},
	}))
	require.NoError(t, d.Register("clear bgp neighbor", noop, "clear bgp neighbor"))
	require.NoError(t, d.RegisterWithOptions("clear bgp rib in", noop, "clear bgp rib in", RegisterOptions{
		ArgDefs: []command.ArgDef{implicitSelector},
	}))

	// Register a deeper plugin command under "show bgp" to exercise longerCommandPath.
	proc := process.NewProcess(plugin.PluginConfig{Name: "rpki-test"})
	regResults := d.Registry().Register(proc, []CommandDef{{Name: "show bgp rpki status"}})
	require.Len(t, regResults, 1)
	require.Empty(t, regResults[0].Error)

	inputs := [][]string{
		nil,
		{"unknown", "command"},
		{"show", "bgp"},
		{"SHOW", "BGP", "ipv4"},
		{"show", "bgp", "decode"},
		{"show", "bgp", "rpki", "status"},
		{"show", "bgp", "peer", "192.0.2.1", "detail"},
		{"send", "bgp", "192.0.2.1", "update", "text", "nlri", "del", "prefix", "10.0.0.0/24"},
		{"SEND", "BGP", "192.0.2.1", "UNICAST", "10.0.0.0/24"},
		{"request", "interface", "eth0", "mac", "02:de:ad:be:ef:01"},
		{"clear", "bgp", "neighbor", "192.0.2.1"},
		{"clear", "bgp"},
		{"clear", "edge1", "bgp", "rib", "in"},
		{"CLEAR", "bgp", "edge1", "rib", "in"},
	}

	linearMatch := func(tokens []string) (*Command, []string, map[string]string, bool) {
		for _, key := range d.sortedKeys {
			cmd := d.commands[key]
			if cmd == nil {
				continue
			}
			args, selectors, ok := MatchCommandTokens(tokens, key, cmd.ArgDefs)
			if !ok {
				continue
			}
			if d.LongerCommandPath(tokens, len(tokens)-len(args)) {
				return nil, nil, nil, false
			}
			return cmd, args, selectors, true
		}
		return nil, nil, nil, false
	}

	for _, tokens := range inputs {
		wantCmd, wantArgs, wantSel, wantOK := linearMatch(tokens)
		gotCmd, gotArgs, gotSel, gotOK := d.MatchBuiltinTokens(tokens)
		require.Equal(t, wantOK, gotOK, "tokens=%v", tokens)
		require.Equal(t, wantCmd, gotCmd, "tokens=%v", tokens)
		require.Equal(t, wantArgs, gotArgs, "tokens=%v", tokens)
		require.Equal(t, wantSel, gotSel, "tokens=%v", tokens)
	}

	// The two readings agree on a refusal as well, so the selector typed between two
	// words is asserted to be read.
	_, _, selectors, matched := d.MatchBuiltinTokens([]string{"clear", "edge1", "bgp", "rib", "in"})
	require.True(t, matched)
	require.Equal(t, map[string]string{"selector": "edge1"}, selectors)
}

// TestMatchBuiltinTokensLiteralFastPathZeroAlloc verifies that matching a
// literal builtin command skips unrelated verb buckets and allocates nothing,
// even with hundreds of unrelated commands registered.
//
// VALIDATES: matchBuiltinTokens does zero allocations for literal commands and
// isolates lookups to the matching first-word bucket.
// PREVENTS: scanning every registered command key with strings.Fields on every
// dispatched command.
func TestMatchBuiltinTokensLiteralFastPathZeroAlloc(t *testing.T) {
	d := NewDispatcher()
	noop := func(*CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}

	var tb textbuf.Buffer
	for i := range 120 {
		name := tb.Reset().Str("show item-").Int(int64(i)).Str(" detail").String()
		require.NoError(t, d.Register(name, noop, "show item"))
	}
	const cmdSendBGPUpdate = "send bgp update"
	require.NoError(t, d.Register(cmdSendBGPUpdate, noop, cmdSendBGPUpdate))

	tokens := strings.Fields("send bgp update text nlri del prefix 10.0.0.0/24")
	allocs := testing.AllocsPerRun(50, func() {
		cmd, args, sel, ok := d.MatchBuiltinTokens(tokens)
		if !ok {
			t.Fatal("expected literal builtin match")
		}
		if cmd == nil {
			t.Fatal("expected non-nil command")
		}
		if cmd.Name != cmdSendBGPUpdate {
			t.Fatalf("got command %q, want %q", cmd.Name, cmdSendBGPUpdate)
		}
		if len(args) != 5 {
			t.Fatalf("got %d args, want 5", len(args))
		}
		if sel != nil {
			t.Fatalf("unexpected selectors: %v", sel)
		}
	})
	require.Zero(t, allocs, "literal builtin match must allocate zero objects")
}
