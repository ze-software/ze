package command

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testProviderProtocols are the protocols the test protocol kind accepts.
var testProviderProtocols = []string{"bgp", "bmp", "ospf", "static", "testproto"}

// testProviderFamilies are the families the test address-family kind accepts.
var testProviderFamilies = []string{"ipv4/unicast", "ipv6/unicast", "l2vpn/evpn"}

// setUpMergedProviders opens `show rib` to providers (setUpProviderCommand),
// registers the value kinds its keys and the providers' keys name (the
// longest-match key's ip-address kind is the one this package registers), gives it
// the default selector longest-match then protocol, and registers the test
// providers bgp (keys peer and community, views received and advertised, the
// second replacing the command's answer, so a `| limit` typed after it is
// refused with the reordered line), ospf (view fast-reroute, families
// ipv4/unicast and ipv6/unicast) and bmp (key community). Everything is taken
// back when the test ends.
func setUpMergedProviders(t *testing.T) {
	t.Helper()
	setUpProviderCommand(t)
	enumerated := func(name, noun string, values []string) ValueKind {
		return ValueKind{
			Name: name, Noun: noun, Plural: noun + "s", Example: values[0],
			Check: func(value string) (string, ValueVerdict, string) {
				if slices.Contains(values, strings.ToLower(value)) {
					return strings.ToLower(value), ValueAccepted, ""
				}
				return "", ValueUnknown, ""
			},
			Enumerate: func() []string { return slices.Clone(values) },
		}
	}
	registerValueKindForTest(t, enumerated("protocol-name", "protocol", testProviderProtocols))
	registerValueKindForTest(t, enumerated("address-family", "address family", testProviderFamilies))
	registerValueKindForTest(t, ValueKind{
		Name: "peer-selection", Noun: "peer", Plural: "peers", Example: "edge1", Form: "a peer name",
		Check: func(value string) (string, ValueVerdict, string) {
			if value == "" {
				return "", ValueMalformed, "empty"
			}
			return value, ValueAccepted, ""
		},
	})
	registerValueKindForTest(t, ValueKind{
		Name: "community", Noun: "community", Plural: "communities", Example: "65000:1", Form: "ASN:VALUE",
		Check: func(value string) (string, ValueVerdict, string) {
			if !strings.Contains(value, ":") {
				return "", ValueMalformed, "no colon"
			}
			return value, ValueAccepted, ""
		},
	})
	RegisterDefaultSelector([]string{testProviderCommand}, SelectByFirstAccepting(
		SelectorChoice{Key: "longest-match"}, SelectorChoice{Key: "protocol"}))
	RegisterProtocolProvider(ProtocolProvider{
		Command: testProviderCommand, Protocol: "bgp", HiddenCommand: "show bgp rib",
		Keys:  []ProviderKey{{Key: "peer", Kind: "peer-selection"}, {Key: "community", Kind: "community"}},
		Views: []PipeFilter{{Name: "received", Argument: ArgNone}, {Name: "advertised", Argument: ArgNone, ReplacesAnswer: true}},
	})
	RegisterProtocolProvider(ProtocolProvider{
		Command: testProviderCommand, Protocol: "ospf", HiddenCommand: "show ospf route",
		Views:    []PipeFilter{{Name: "fast-reroute", Argument: ArgNone}},
		Families: []string{"ipv4/unicast", "ipv6/unicast"},
	})
	RegisterProtocolProvider(ProtocolProvider{
		Command: testProviderCommand, Protocol: "bmp", HiddenCommand: "show bmp rib",
		Keys: []ProviderKey{{Key: "community", Kind: "community"}},
	})
}

// providerResolver resolves `show rib` as the dispatcher would, with no leaf.
func providerResolver(words []string) (CommandResolution, error) {
	if len(words) >= 2 && words[0] == "show" && words[1] == "rib" {
		return CommandResolution{Path: testProviderCommand, Consumed: 2, Known: true, HoldsArgDefs: true}, nil
	}
	return CommandResolution{}, nil
}

// readProviderLine reads input as the dispatcher reads it.
func readProviderLine(t *testing.T, input string) DispatchLine {
	t.Helper()
	line, err := ReadDispatchLineWith(input, providerResolver)
	require.NoError(t, err, input)
	return line
}

// requireOneFix asserts that refusal is one operator error whose last line is
// the one fix line want.
func requireOneFix(t *testing.T, refusal error, want string) string {
	t.Helper()
	require.Error(t, refusal)
	text := refusal.Error()
	assert.Equal(t, 1, strings.Count(text, "fix: "), "one fix line: %s", text)
	assert.True(t, strings.HasSuffix(text, "fix: "+want), "fix %q in %s", want, text)
	return text
}

// TestProtocolProviderPipelinePartition proves a line that selects a provider
// is partitioned against the command's set merged with that provider's, by
// the shorthand and the pipe form alike, naming the provider; and that a key
// or view only another provider declares is refused naming its owner, with
// one fix line.
//
// VALIDATES: spec-show-rib-1-command-providers AC-3 (the partition side), AC-4.
// PREVENTS: a provider's keys or views leaking into a line that does not
// select it, or a refusal carrying two fixes.
func TestProtocolProviderPipelinePartition(t *testing.T) {
	setUpMergedProviders(t)

	short := readProviderLine(t, "show rib bgp | limit peer edge1 | advertised")
	piped := readProviderLine(t, "show rib | limit protocol bgp | limit peer edge1 | advertised")
	for _, line := range []DispatchLine{short, piped} {
		require.NoError(t, line.ResidualRefusal(), line.Text())
		assert.Equal(t, "show rib | limit protocol bgp | limit peer edge1 | advertised", line.Text())
		assert.Equal(t, []PipeOperation{
			{Name: "limit", Args: []string{"protocol", "bgp"}},
			{Name: "limit", Args: []string{"peer", "edge1"}},
			{Name: "advertised"},
		}, line.DeclaredOperations())
		protocol, hidden, selected := line.Provider()
		assert.True(t, selected)
		assert.Equal(t, "bgp", protocol)
		assert.Equal(t, "show bgp rib", hidden)
	}
	received := readProviderLine(t, "show rib bgp | received")
	require.NoError(t, received.ResidualRefusal())
	assert.True(t, HasPipeOperation(received.DeclaredOperations(), "received"))

	bare := readProviderLine(t, "show rib | limit longest-match 10.1.1.1")
	require.NoError(t, bare.ResidualRefusal())
	_, _, selected := bare.Provider()
	assert.False(t, selected, "a line naming no protocol selects no provider")

	refusals := []struct {
		line, fix, why string
	}{
		{"show rib | limit peer edge1", "show rib bgp | limit peer edge1", "belongs to the protocol bgp"},
		{"show rib | advertised", "show rib bgp | advertised", "the view advertised"},
		{
			"show rib ospf | limit community 65000:1", `show command help "show rib"`,
			"show rib bgp | limit community 65000:1, then show rib bmp | limit community 65000:1",
		},
		{"show rib bgp | advertised | limit peer edge1", "show rib bgp | limit peer edge1 | advertised", "advertised"},
		{
			"show rib | limit protocol bgp | limit protocol ospf", `show command help "show rib"`,
			"type show rib bgp, show rib ospf for one protocol, or show rib with no protocol selected",
		},
	}
	for _, refusal := range refusals {
		line := readProviderLine(t, refusal.line)
		text := requireOneFix(t, line.ResidualRefusal(), refusal.fix)
		assert.Contains(t, text, refusal.why, refusal.line)
	}
	unknown := readProviderLine(t, "show rib bgp | limit nosuch x")
	require.Error(t, unknown.ResidualRefusal())
	assert.Contains(t, unknown.ResidualRefusal().Error(), `does not accept key "nosuch"`)
	assert.NotContains(t, unknown.ResidualRefusal().Error(), "belongs to the protocol")

	passing := readProviderLine(t, "show rib bgp | limit longest-match 10.1.1.1")
	assert.NoError(t, passing.ResidualRefusal(), "a | limit stage before any view passes")
}

// TestProtocolProviderFamilyNarrowing proves a line selecting a provider that
// declares supported families refuses a family the key's own kind accepts but
// the provider does not answer, with one fix line, while a line selecting no
// provider, or one declaring no family, is judged by the key's kind alone.
//
// VALIDATES: spec-show-rib-1-command-providers AC-5.
// PREVENTS: a provider handed a family it never answers, read as no rows.
func TestProtocolProviderFamilyNarrowing(t *testing.T) {
	setUpMergedProviders(t)

	_, err := ReadDispatchLineWith("show rib ospf | limit family l2vpn/evpn", providerResolver)
	text := requireOneFix(t, err, `show command help "show rib"`)
	assert.Contains(t, text, "answers the families ipv4/unicast, ipv6/unicast")
	assert.Contains(t, text, "show rib ospf | limit family ipv4/unicast, then show rib ospf | limit family ipv6/unicast")

	accepted := readProviderLine(t, "show rib ospf | limit family ipv6/unicast")
	require.NoError(t, accepted.ResidualRefusal())
	readProviderLine(t, "show rib | limit family l2vpn/evpn")
	readProviderLine(t, "show rib bgp | limit family l2vpn/evpn")

	RegisterProtocolProvider(ProtocolProvider{
		Command: testProviderCommand, Protocol: "static", HiddenCommand: "show static route",
		Families: []string{"ipv4/unicast"},
	})
	_, err = ReadDispatchLineWith("show rib static | limit family ipv6/unicast", providerResolver)
	requireOneFix(t, err, "show rib static | limit family ipv4/unicast")
}

// providerTabTexts answers the texts Tab offers for input.
func providerTabTexts(t *testing.T, completer *TreeCompleter, input string) []string {
	t.Helper()
	suggestions, err := completer.CompleteChecked(input)
	require.NoError(t, err, input)
	texts := make([]string, 0, len(suggestions))
	for _, suggestion := range suggestions {
		texts = append(texts, suggestion.Text)
	}
	return texts
}

// TestProtocolProviderCompletion proves Tab offers the set the partition
// reads on the line typed: the command's own keys and views with no provider
// selected, those of the selected provider too by either spelling, only the
// provider's supported families, and after the bare command its children,
// views and the protocols.
//
// VALIDATES: spec-show-rib-1-command-providers AC-8.
// PREVENTS: Tab offering a key or view the partition refuses on that line.
func TestProtocolProviderCompletion(t *testing.T) {
	setUpMergedProviders(t)
	rib := &Node{Name: "rib", WireMethod: "test:show-rib", Children: map[string]*Node{"rpf": {Name: "rpf", WireMethod: "test:rpf"}}}
	completer := NewTreeCompleter(&Node{Children: map[string]*Node{"show": {Name: "show", Children: map[string]*Node{"rib": rib}}}})

	assert.Equal(t, []string{"protocol", "family", "longest-match"}, providerTabTexts(t, completer, "show rib | limit "))
	assert.Equal(t, testProviderProtocols, providerTabTexts(t, completer, "show rib | limit protocol "))
	bgpKeys := []string{"protocol", "family", "longest-match", "peer", "community"}
	assert.Equal(t, bgpKeys, providerTabTexts(t, completer, "show rib bgp | limit "))
	assert.Equal(t, bgpKeys, providerTabTexts(t, completer, "show rib | limit protocol bgp | limit "))

	bgpViews := providerTabTexts(t, completer, "show rib bgp | ")
	assert.Contains(t, bgpViews, "received")
	assert.Contains(t, bgpViews, "advertised")
	assert.NotContains(t, bgpViews, "fast-reroute")
	bareViews := providerTabTexts(t, completer, "show rib | ")
	assert.Contains(t, bareViews, "best")
	assert.NotContains(t, bareViews, "received")

	assert.Equal(t, []string{"ipv4/unicast", "ipv6/unicast"}, providerTabTexts(t, completer, "show rib ospf | limit family "))
	assert.Equal(t, testProviderFamilies, providerTabTexts(t, completer, "show rib | limit family "))

	words := providerTabTexts(t, completer, "show rib ")
	for _, want := range append([]string{"rpf", "best"}, testProviderProtocols...) {
		assert.Contains(t, words, want)
	}
}

// TestProtocolProviderCompletionBelowChildBoundary proves Tab reads a line
// whose command part holds the protocol word as a run of the line reads it, on
// a command whose child boundary gives every word typed after it an empty
// floor (RegisterChildBoundary, as the system RIB declares on show rib for its
// children rpf and nexthop): the one-word spelling completes the selected
// provider's families, keys and views exactly as its pipe form does, and the
// child command still inherits none of them.
//
// VALIDATES: spec-show-rib-8-isis AC-3 (Tab after `show rib isis | limit
// family ` offers the provider's families) and spec-show-rib-1-command-providers
// AC-8, on a command that also has a child boundary.
// PREVENTS: the child boundary's floor answering the completer for `show rib
// <p>`, so Tab offers no family, key or view on the one-word spelling.
func TestProtocolProviderCompletionBelowChildBoundary(t *testing.T) {
	setUpMergedProviders(t)
	// setUpMergedProviders emptied the pipe-filter registry; the boundary
	// reaches the other registries it confines too, so each is emptied for this
	// test and handed back.
	for _, empty := range []func() func(){
		shapeRegistry.emptyForTest, columnRegistry.emptyForTest, tableCellRegistry.emptyForTest,
		tableColumnLabels.emptyForTest, addressFieldRegistry.emptyForTest, aliasRegistry.emptyForTest,
	} {
		t.Cleanup(empty())
	}
	// The dispatcher records every command it runs, and the line's reading
	// resolves the command by that record.
	require.Nil(t, registerCommandPathFor(testChildOwner, testProviderCommand))
	RegisterChildBoundary(testProviderCommand)
	rib := &Node{Name: "rib", WireMethod: "test:show-rib", Children: map[string]*Node{"rpf": {Name: "rpf", WireMethod: "test:rpf"}}}
	completer := NewTreeCompleter(&Node{Children: map[string]*Node{"show": {Name: "show", Children: map[string]*Node{"rib": rib}}}})

	assert.Equal(t, []string{"ipv4/unicast", "ipv6/unicast"}, providerTabTexts(t, completer, "show rib ospf | limit family "))
	assert.Equal(t, []string{"ipv6/unicast"}, providerTabTexts(t, completer, "show rib ospf | limit family ipv6"))
	bgpKeys := []string{"protocol", "family", "longest-match", "peer", "community"}
	assert.Equal(t, bgpKeys, providerTabTexts(t, completer, "show rib bgp | limit "))
	assert.Equal(t, bgpKeys, providerTabTexts(t, completer, "show rib | limit protocol bgp | limit "))
	assert.Equal(t, bgpKeys, providerTabTexts(t, completer, "show rib bgp | limit peer edge1 | limit "))

	bgpViews := providerTabTexts(t, completer, "show rib bgp | ")
	assert.Contains(t, bgpViews, "received")
	assert.Contains(t, bgpViews, "best")
	assert.NotContains(t, bgpViews, "fast-reroute")

	assert.Empty(t, providerTabTexts(t, completer, "show rib rpf | limit "),
		"the child keeps none of the parent's keys")
}

// TestProtocolProviderHelp proves the command's help lists its own operations,
// then each provider's keys and views under its protocol, protocols sorted,
// and a provider registered later with no edit.
//
// VALIDATES: spec-show-rib-1-command-providers AC-9.
// PREVENTS: help that hides what a provider adds, or names it as the command's.
func TestProtocolProviderHelp(t *testing.T) {
	setUpMergedProviders(t)
	var listed []string
	for _, entry := range PipeOperationsForCommand(testProviderCommand) {
		if entry.Source != PipeSourceProvider {
			assert.Empty(t, entry.Protocol)
			continue
		}
		listed = append(listed, entry.Protocol+" "+entry.Name+" "+strings.Join(entry.Keys, ","))
	}
	assert.Equal(t, []string{
		"bgp limit peer,community", "bgp received ", "bgp advertised ",
		"bmp limit community", "ospf fast-reroute ",
	}, listed)

	RegisterProtocolProvider(ProtocolProvider{
		Command: testProviderCommand, Protocol: "testproto", HiddenCommand: "show testproto rib",
		Views: []PipeFilter{{Name: "testview", Argument: ArgNone}},
	})
	entries := PipeOperationsForCommand(testProviderCommand)
	last := entries[len(entries)-1]
	assert.Equal(t, "testproto", last.Protocol)
	assert.Equal(t, "testview", last.Name)
}

// TestProtocolProviderNoProtocolNamed proves a provider the command package
// never heard of reaches registration, the partition, completion and help with
// no edit to the package, and that no non-test file of the package holds a
// protocol name in a string literal.
//
// VALIDATES: spec-show-rib-1-command-providers AC-10 (the leftover fix is
// phase 3's TestProtocolProviderLeftoverRedirect).
// PREVENTS: a protocol name in the shared command infrastructure.
func TestProtocolProviderNoProtocolNamed(t *testing.T) {
	setUpMergedProviders(t)
	RegisterProtocolProvider(ProtocolProvider{
		Command: testProviderCommand, Protocol: "testproto", HiddenCommand: "show testproto rib",
		Keys:  []ProviderKey{{Key: "testkey", Kind: "peer-selection"}},
		Views: []PipeFilter{{Name: "testview", Argument: ArgNone}},
	})
	line := readProviderLine(t, "show rib testproto | limit testkey a | testview")
	require.NoError(t, line.ResidualRefusal())
	protocol, _, selected := line.Provider()
	assert.True(t, selected)
	assert.Equal(t, "testproto", protocol)
	refused := readProviderLine(t, "show rib | testview")
	requireOneFix(t, refused.ResidualRefusal(), "show rib testproto | testview")
	completer := NewTreeCompleter(&Node{})
	assert.Contains(t, providerTabTexts(t, completer, "show rib testproto | limit "), "testkey")
	assert.Contains(t, providerOperationEntries(testProviderCommand), PipeOperationEntry{
		Name: "testview", Source: PipeSourceProvider, Protocol: "testproto", Argument: ArgNone.String(), Available: PipeAvailableAlways,
	})

	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	fset := token.NewFileSet()
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		source, readErr := os.ReadFile(file)
		require.NoError(t, readErr)
		parsed, parseErr := parser.ParseFile(fset, file, source, parser.SkipObjectResolution)
		require.NoError(t, parseErr)
		ast.Inspect(parsed, func(node ast.Node) bool {
			literal, isLiteral := node.(*ast.BasicLit)
			if !isLiteral || literal.Kind != token.STRING {
				return true
			}
			words := strings.FieldsFunc(strings.ToLower(literal.Value), func(r rune) bool {
				return (r < 'a' || r > 'z') && (r < '0' || r > '9')
			})
			for _, protocol := range testProviderProtocols {
				assert.NotContains(t, words, protocol, "%s names the protocol %s", fset.Position(literal.Pos()), protocol)
			}
			return true
		})
	}
}
