package sysrib

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// registerCandidatesDeclarations records what the system RIB declares at
// Stage 1 (commandDecls, candidatesPipeDecls) as plugin startup records it,
// after the same validation Stage 1 runs, and takes it back when the test ends.
func registerCandidatesDeclarations(t *testing.T) {
	t.Helper()
	commands := commandDecls()
	pipes := candidatesPipeDecls()
	if err := rpc.ValidateCommandDeclarations(commands, pipes); err != nil {
		t.Fatalf("Stage 1 refuses the system RIB's declarations: %v", err)
	}
	const owner = "sysrib-candidates-tail-test"
	t.Cleanup(func() { command.UnregisterPluginCommandDeclarations(owner) })
	t.Cleanup(func() { command.UnregisterPluginPipeFilters(owner) })
	if err := command.RegisterPluginCommandDeclarations(owner, command.PluginCommandDeclarationsFromDecls(commands)); err != nil {
		t.Fatalf("record the command declarations: %v", err)
	}
	names := make([]string, 0, len(commands))
	for i := range commands {
		names = append(names, commands[i].Name)
	}
	filters := make([]command.PluginPipeFilter, 0, len(pipes))
	for _, p := range pipes {
		kinds := make(map[string]string, len(p.KeyValues))
		for _, kv := range p.KeyValues {
			kinds[kv.Key] = kv.Kind
		}
		filters = append(filters, command.PluginPipeFilter{Command: p.Command, Filter: command.PipeFilter{
			Name: p.Name, Description: p.Description, Argument: command.ArgText, Keys: p.Keys, KeyKinds: kinds,
		}})
	}
	if err := command.RegisterPluginPipeFilters(owner, names, filters); err != nil {
		t.Fatalf("record the pipe declarations: %v", err)
	}
}

// TestShowRIBCandidatesTailJudged asks whether the words typed after
// `show rib candidates`, and its `| limit prefix` value, are judged by the
// dispatcher from the system RIB's declarations alone: one prefix runs as
// `| limit prefix`, the former `prefix <prefix>` words get the ordinary
// refusal of words the command does not take with the `| limit prefix` form
// as its fix, and a value that is not a prefix is refused with the kind's
// words.
//
// VALIDATES: AC-9 (default selector `prefix`), AC-10 (no former spelling
// keeps a refusal of its own, the 2026-12-13 row of
// docs/architecture/api/commands.md; a word its kind refuses never copied),
// AC-13.
// PREVENTS: a positional read in the handler, or `foo` copied into a fix.
func TestShowRIBCandidatesTailJudged(t *testing.T) {
	registerCandidatesDeclarations(t)
	for input, want := range map[string]string{
		"show rib candidates 10.0.0.1/24":                "show rib candidates | limit prefix 10.0.0.0/24",
		"show rib candidates | limit prefix 10.0.0.1/24": "show rib candidates | limit prefix 10.0.0.0/24",
		"show rib candidates | limit prefix 10.0.0.0/24": "show rib candidates | limit prefix 10.0.0.0/24",
	} {
		got, err := command.CanonicalLine(input)
		if err != nil {
			t.Errorf("CanonicalLine(%q) refused: %v", input, err)
			continue
		}
		if got != want {
			t.Errorf("CanonicalLine(%q) = %q, want %q", input, got, want)
		}
	}
	for input, wants := range map[string][]string{
		"show rib candidates prefix 10.0.0.0/24": {"show rib candidates declares no argument or view that takes them", "\nfix: show rib candidates | limit prefix 10.0.0.0/24"},
		"show rib candidates prefix foo":         {"show rib candidates declares no argument or view that takes them", "\nfix: show rib candidates | limit prefix 10.0.0.0/24"},
		"show rib candidates prefix":             {"A prefix is an IPv4 or IPv6 address", "\nfix: show rib candidates | limit prefix 10.0.0.0/24"},
		"show rib candidates 10.0.0.1":           {"A prefix is an IPv4 or IPv6 address", "\nfix: show rib candidates | limit prefix 10.0.0.0/24"},
		"show rib candidates | limit prefix 10.0.0.1": {
			"invalid IP prefix in | limit prefix", "\nfix: show rib candidates | limit prefix 10.0.0.0/24",
		},
	} {
		got, err := command.CanonicalLine(input)
		if err == nil {
			t.Errorf("CanonicalLine(%q) accepted it as %q", input, got)
			continue
		}
		for _, want := range wants {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("CanonicalLine(%q) refusal %q lacks %q", input, err, want)
			}
		}
		if _, fix, _ := strings.Cut(err.Error(), "\nfix: "); strings.Contains(fix, "foo") {
			t.Errorf("CanonicalLine(%q) copied a word no kind accepted into the fix %q", input, fix)
		}
	}
}

// TestNetworkPrefixAcceptsWhatTheHandlerAccepted pins the network-prefix kind
// to the parse candidatesPrefix made before the judgment moved: what
// netip.ParsePrefix accepts, answered masked.
//
// VALIDATES: AC-13, no widening and no narrowing.
// PREVENTS: the kind drifting from the handler it replaced.
func TestNetworkPrefixAcceptsWhatTheHandlerAccepted(t *testing.T) {
	for value, want := range map[string]string{
		"10.0.0.0/24":   "10.0.0.0/24",
		"10.0.0.1/24":   "10.0.0.0/24",
		"2001:db8::/32": "2001:db8::/32",
	} {
		got, verdict, _ := checkNetworkPrefix(value)
		if verdict != command.ValueAccepted || got != want {
			t.Errorf("checkNetworkPrefix(%q) = %q, %v; want %q accepted", value, got, verdict, want)
		}
	}
	for _, value := range []string{"10.0.0.1", "10.0.0.0/33", "foo", ""} {
		if _, verdict, _ := checkNetworkPrefix(value); verdict == command.ValueAccepted {
			t.Errorf("checkNetworkPrefix(%q) accepted a value the handler refused", value)
		}
	}
}
