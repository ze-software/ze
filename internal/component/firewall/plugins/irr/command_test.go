package irr

// VALIDATES: show firewall irr answers a JSON object whose entry list is an
// array, and an unknown command is refused.
// PREVENTS: CLI commands returning wrong status or malformed JSON.
// The stored copies the show reports are TestShowReportsTheStoredCopy
// (stored_test.go); fetching and clearing moved to the irr plugin.

import (
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/internal/core/opererr"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: with no reference configured, show firewall irr answers done and
// an empty entry array, never null and never an error.
// METHOD: run the command on a plugin holding no reference and decode the raw
// answer.
// PREVENTS: a script reading `"entries":null` as a malformed answer.
func TestShowIRRCommandEmpty(t *testing.T) {
	plug := &irrPlugin{refs: make(map[string]*refState)}
	status, data, err := plug.handleCommand(cmdShowIRR, nil, nil)
	if err != nil {
		t.Fatalf("show firewall irr error: %v", err)
	}
	if status != statusDone {
		t.Errorf("status = %q, want %q", status, statusDone)
	}
	raw, ok := data.(json.RawMessage)
	if !ok {
		t.Fatalf("data type = %T, want json.RawMessage", data)
	}
	var result map[string]json.RawMessage
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatalf("unmarshal result %s: %v", raw, err)
	}
	entries, present := result["entries"]
	if !present {
		t.Fatalf("answer %s carries no entries", raw)
	}
	if string(entries) != "[]" {
		t.Errorf("entries = %s, want the empty array []", entries)
	}
}

func TestHandleCommandUnknown(t *testing.T) {
	plug := &irrPlugin{}
	status, _, err := plug.handleCommand("show firewall unknown", nil, nil)
	if err == nil {
		t.Fatal("expected error for unknown command")
	}
	if status != statusError {
		t.Errorf("status = %q, want %q", status, statusError)
	}
}

// VALIDATES: `show firewall irr prefix` registers `| limit name <name>`,
// answers all enforced references bare, narrows server-side to one reference on
// `| limit name`, refuses unknown keys and an unknown reference.
// PREVENTS: Class K display-selector regressions on firewall IRR prefixes.
func TestClassKDisplayCommandsLimitByKey(t *testing.T) {
	filters := command.PipeFiltersForCommand(cmdShowIRRPrefix)
	if len(filters) != 1 {
		t.Fatalf("PipeFiltersForCommand(%q) = %+v, want 1 filter", cmdShowIRRPrefix, filters)
	}
	if filters[0].Name != pipeOpLimit || filters[0].Argument != command.ArgText || !slices.Equal(filters[0].Keys, []string{limitKeyName}) {
		t.Fatalf("unexpected filter = %+v", filters[0])
	}
	if len(command.PipeFiltersForCommand(cmdShowIRR)) != 0 {
		t.Fatalf("parent %q must not inherit limit filter", cmdShowIRR)
	}

	line, err := command.ReadDispatchLine("show firewall irr prefix | limit name AS-TEST")
	if err != nil {
		t.Fatalf("ReadDispatchLine valid limit: %v", err)
	}
	if got := line.DeclaredOperations(); len(got) != 1 || got[0].Name != pipeOpLimit || !slices.Equal(got[0].Args, []string{limitKeyName, "AS-TEST"}) {
		t.Fatalf("declared operations = %+v", got)
	}
	badLine, err := command.ReadDispatchLine("show firewall irr prefix | limit bogus AS-TEST")
	if err != nil {
		t.Fatalf("ReadDispatchLine unknown limit key: %v", err)
	}
	if badLine.ResidualRefusal() == nil {
		t.Fatal("ReadDispatchLine accepted unknown limit key")
	}

	plug := &irrPlugin{
		refs: map[string]*refState{
			"AS64500": {
				ref: irrRef{Name: "AS64500"},
				copy: &enforcedCopy{
					asSet: "AS-64500",
					entry: &store.CachedEntry{
						IPv4: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")},
					},
				},
			},
			"AS-EXAMPLE": {
				ref: irrRef{Name: "AS-EXAMPLE", IsASSet: true},
				copy: &enforcedCopy{
					asSet: "AS-EXAMPLE",
					entry: &store.CachedEntry{
						IPv6: []netip.Prefix{netip.MustParsePrefix("2001:db8::/32")},
					},
				},
			},
		},
	}

	// Bare returns all enforced entries.
	status, data, err := plug.handleCommand(cmdShowIRRPrefix, nil, nil)
	if err != nil {
		t.Fatalf("bare show firewall irr prefix: %v", err)
	}
	if status != statusDone {
		t.Fatalf("bare status = %q", status)
	}
	var all struct {
		Entries []map[string]any `json:"entries"`
	}
	bareRaw, isRaw := data.(json.RawMessage)
	if !isRaw {
		t.Fatalf("bare data = %T, want json.RawMessage", data)
	}
	if err := json.Unmarshal(bareRaw, &all); err != nil {
		t.Fatalf("unmarshal bare: %v", err)
	}
	if len(all.Entries) != 2 {
		t.Fatalf("bare entries = %d, want 2", len(all.Entries))
	}

	// Narrowed by `| limit name` (case-insensitive match).
	status, data, err = plug.handleCommand(cmdShowIRRPrefix, nil, []sdk.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyName, "as-example"}},
	})
	if err != nil {
		t.Fatalf("narrowed show firewall irr prefix: %v", err)
	}
	if status != statusDone {
		t.Fatalf("narrowed status = %q", status)
	}
	var one map[string]any
	narrowedRaw, isRaw := data.(json.RawMessage)
	if !isRaw {
		t.Fatalf("narrowed data = %T, want json.RawMessage", data)
	}
	if err := json.Unmarshal(narrowedRaw, &one); err != nil {
		t.Fatalf("unmarshal narrowed: %v", err)
	}
	if one["name"] != "AS-EXAMPLE" {
		t.Fatalf("narrowed name = %v, want AS-EXAMPLE", one["name"])
	}

	// Unknown reference refused, naming the enforced ones.
	status, _, err = plug.handleCommand(cmdShowIRRPrefix, nil, []sdk.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyName, "AS-NOPE"}},
	})
	if err == nil || status != statusError {
		t.Fatalf("unknown ref = (%q, %v), want error", status, err)
	}
	if !strings.Contains(err.Error(), "AS-EXAMPLE, AS64500") {
		t.Errorf("unknown ref refusal %q does not list the enforced references", err)
	}
}

// VALIDATES: `show firewall irr prefix` types its `| limit name` key by the
// name kind and declares name as its default selector, so `show firewall irr
// prefix AS-TEST` runs as `| limit name AS-TEST` and two words are refused by
// the dispatcher.
// PREVENTS: the forwarder or the plugin reading or refusing a positional
// word itself (AC-9).
func TestShowIRRPrefixWordJudgedByDispatcher(t *testing.T) {
	filters := command.PipeFiltersForCommand(cmdShowIRRPrefix)
	if len(filters) != 1 || filters[0].KeyKinds[limitKeyName] != command.ValueKindName {
		t.Fatalf("filters = %+v, want | limit name of the name kind", filters)
	}
	selector, declared := command.DefaultSelectorForCommand(cmdShowIRRPrefix)
	if key, isKey := selector.Key(); !declared || !isKey || key != limitKeyName {
		t.Fatalf("default selector = %v (declared %v), want | limit name", selector, declared)
	}

	restore := command.ReplaceArgDefSourceForTest(func(string) ([]command.ArgDef, error) { return nil, nil })
	t.Cleanup(func() { command.ReplaceArgDefSourceForTest(restore) })
	if err := command.RegisterCommandPath(cmdShowIRRPrefix); err != nil {
		t.Fatalf("record %s: %v", cmdShowIRRPrefix, err)
	}
	got, err := command.CanonicalLine("show firewall irr prefix AS-TEST")
	if err != nil {
		t.Fatalf("show firewall irr prefix AS-TEST refused: %v", err)
	}
	if got != "show firewall irr prefix | limit name AS-TEST" {
		t.Errorf("show firewall irr prefix AS-TEST = %q, want the | limit name AS-TEST pipe form", got)
	}
	if _, err := command.CanonicalLine("show firewall irr prefix AS-TEST AS-OTHER"); !errors.As(err, new(*opererr.Error)) {
		t.Errorf("two words = %v, want an operator refusal", err)
	}
}

// showEntries runs "show firewall irr" and returns its entry list.
func showEntries(t *testing.T, plug *irrPlugin) []map[string]any {
	t.Helper()
	status, data, err := plug.handleCommand("show firewall irr", nil, nil)
	if err != nil {
		t.Fatalf("show firewall irr: %v", err)
	}
	if status != statusDone {
		t.Fatalf("status = %q, want %q", status, statusDone)
	}
	raw, ok := data.(json.RawMessage)
	if !ok {
		t.Fatalf("data type = %T, want json.RawMessage", data)
	}
	var result struct {
		Entries []map[string]any `json:"entries"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatalf("unmarshal %s: %v", raw, err)
	}
	return result.Entries
}
