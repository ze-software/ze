// Detail: leftover_redirect.go -- the registered leftover-word redirect and its reading order

package command

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

// testKind is a synthetic value kind judged by accepts, its value answered as
// typed.
func testKind(name, example string, accepts func(value string) bool) ValueKind {
	return ValueKind{
		Name: name, Noun: name, Plural: name + "s", Example: example, Form: "a " + name,
		Check: func(value string) (string, ValueVerdict, string) {
			if !accepts(value) {
				return "", ValueMalformed, ""
			}
			return value, ValueAccepted, ""
		},
	}
}

// testFragment accepts the start of a dotted IPv4 address: digits and dots,
// each octet at most 255.
func testFragment(value string) bool {
	if value == "" {
		return false
	}
	for octet := range strings.SplitSeq(value, ".") {
		if octet == "" {
			continue
		}
		number, err := strconv.Atoi(octet)
		if err != nil {
			return false
		}
		if number > 255 {
			return false
		}
	}
	return true
}

// testMistyped accepts a word of IP characters holding a dot, colon or slash.
func testMistyped(value string) bool {
	if !strings.ContainsAny(value, ".:/") {
		return false
	}
	return strings.Trim(value, "0123456789abcdefABCDEF.:/") == ""
}

// testDigits accepts a nonempty word of decimal digits.
func testDigits(value string) bool {
	if value == "" {
		return false
	}
	return strings.Trim(value, "0123456789") == ""
}

// refusalOf reads input with resolve and answers the operator refusal it must
// get.
func refusalOf(t *testing.T, input string, resolve CommandResolver) *opererr.Error {
	t.Helper()
	_, err := ReadDispatchLineWith(input, resolve)
	refusal, refused := errors.AsType[*opererr.Error](err)
	require.True(t, refused, "%q: want an operator refusal, got %v", input, err)
	return refusal
}

// widgetResolver resolves the two-word test commands of
// TestLeftoverRedirectRegistered, with no leaf.
func widgetResolver(words []string) (CommandResolution, error) {
	if len(words) < 2 {
		return CommandResolution{}, nil
	}
	path := strings.ToLower(words[0] + " " + words[1])
	switch path {
	case "show widget", "show gizmo", "show gadget":
		return CommandResolution{Path: path, Consumed: 2, Known: true, HoldsArgDefs: true}, nil
	}
	return CommandResolution{}, nil
}

// TestLeftoverRedirectRegistered proves the leftover-word fix of a selector of
// several choices reads the redirect the command's owner registered, in its
// order, a compiled-in owner's and a plugin owner's alike, and never a value
// kind's Belongs: a command whose choice kind names a key in its Belongs but
// that registers no redirect gets the selector's usage.
//
// VALIDATES: spec-show-rib-1-command-providers AC-6 (in this package, with a
// test redirect) and AC-1's owner-keyed command redirect: read while its owner
// holds it, gone after UnregisterPluginCommandDeclarations.
// PREVENTS: a second source of the fix beside the redirect, a redirect entry
// naming no key read as a key, and a withdrawn plugin's redirect answering.
func TestLeftoverRedirectRegistered(t *testing.T) {
	t.Cleanup(EmptyPipeFiltersForTest())
	t.Cleanup(leftoverRedirectRegistry.emptyForTest())
	t.Cleanup(defaultSelectorRegistry.emptyForTest())
	fragment := testKind("test-fragment", "10.0.", testFragment)
	fragment.Belongs = func(string) (string, string) { return "peer", "a word belongs to peer" }
	registerValueKindForTest(t, fragment)
	registerValueKindForTest(t, testKind("test-mistyped", "256.", testMistyped))
	limit := PipeFilter{
		Name: pipeNameLimit, Argument: ArgText, Keys: []string{"prefix", "enabled", "asn", "peer"},
		KeyKinds: map[string]string{"prefix": ValueKindName, "enabled": ValueKindBoolean, "asn": ValueKindUnsignedID, "peer": ValueKindName},
	}
	RegisterPipeFilters([]string{"show widget", "show gizmo", "show gadget"}, limit)
	// A selector of choices holds two or more; the second, a boolean, takes no
	// word this test types.
	selector := SelectByFirstAccepting(SelectorChoice{Key: "prefix", Kind: "test-fragment"}, SelectorChoice{Key: "enabled"})
	RegisterDefaultSelector([]string{"show widget", "show gizmo"}, selector)
	RegisterLeftoverRedirect([]string{"show widget"},
		RedirectEntry{Key: "asn", Kind: ValueKindUnsignedID, Why: "a number is an AS number"},
		RedirectEntry{Kind: "test-mistyped"},
		RedirectEntry{Key: "peer", Why: "a word is a peer"},
	)

	choice, err := ReadDispatchLineWith("show widget 10.0.", widgetResolver)
	require.NoError(t, err)
	assert.Equal(t, "show widget | limit prefix 10.0.", choice.Text(), "a choice takes the word before any redirect is read")
	for _, tc := range []struct{ line, fix, why string }{
		{"show widget 65000", "show widget | limit asn 65000", "a number is an AS number"},
		{"show widget member-a", "show widget | limit peer member-a", "a word is a peer"},
	} {
		refusal := refusalOf(t, tc.line, widgetResolver)
		assert.Equal(t, tc.fix, refusal.Fix(), tc.line)
		assert.Contains(t, refusal.Why(), tc.why, tc.line)
	}
	keyless := refusalOf(t, "show widget 300.1", widgetResolver)
	assert.True(t, strings.HasPrefix(keyless.Fix(), "show widget | limit prefix "), keyless.Fix())
	assert.NotContains(t, keyless.Fix(), "300.1", "an entry naming no key stops the search: the fix shows the selector's form")
	assert.NotContains(t, keyless.Fix(), "| limit peer", "the entry naming no key comes before peer")

	unread := refusalOf(t, "show gizmo member-a", widgetResolver)
	assert.True(t, strings.HasPrefix(unread.Fix(), "show gizmo | limit prefix "), unread.Fix())
	assert.NotContains(t, unread.Fix(), "member-a", "the choice kind's Belongs is never read for the fix")
	assert.NotContains(t, unread.Why(), "a word belongs to peer")

	t.Cleanup(func() { UnregisterPluginCommandDeclarations("plugin-gadget") })
	require.NoError(t, RegisterPluginCommandDeclarations("plugin-gadget", []PluginCommandDeclaration{{
		Command: "show gadget", DefaultSelector: selector,
		LeftoverRedirect: []RedirectEntry{{Key: "peer", Why: "a gadget is reached by its peer"}},
	}}))
	held := refusalOf(t, "show gadget member-a", widgetResolver)
	assert.Equal(t, "show gadget | limit peer member-a", held.Fix())
	assert.Contains(t, held.Why(), "a gadget is reached by its peer")
	UnregisterPluginCommandDeclarations("plugin-gadget")
	withdrawn := refusalOf(t, "show gadget member-a", widgetResolver)
	assert.NotContains(t, withdrawn.Fix(), "member-a", "a withdrawn owner's redirect answers nothing")
	assert.NotContains(t, withdrawn.Why(), "a gadget is reached by its peer")
}

// setUpRedirectProviders opens `show rib` to providers with the selector
// longest-match, exact, prefix (by an IP fragment kind) then protocol, the
// command's own redirect taking a word beginning vrf- as `table`, and the test
// providers bgp (BGP's redirect order: asn, family, community, a mistyped IP
// form naming no key, peer; views received and advertised), ospf (view
// fast-reroute, no redirect) and static (a redirect taking any name as
// `table`). Everything is taken back when the test ends.
func setUpRedirectProviders(t *testing.T) {
	t.Helper()
	t.Cleanup(EmptyProtocolProvidersForTest())
	t.Cleanup(EmptyPipeFiltersForTest())
	t.Cleanup(leftoverRedirectRegistry.emptyForTest())
	t.Cleanup(defaultSelectorRegistry.emptyForTest())
	protocols := []string{"bgp", "ospf", "static"}
	families := []string{"ipv4/unicast", "ipv6/unicast"}
	registerValueKindForTest(t, testKind("test-protocol", "bgp", func(value string) bool { return slices.Contains(protocols, value) }))
	registerValueKindForTest(t, testKind("test-family", "ipv4/unicast", func(value string) bool { return slices.Contains(families, value) }))
	registerValueKindForTest(t, testKind("test-exact", "192.0.2.0/24", func(value string) bool {
		_, err := netip.ParsePrefix(value)
		return err == nil
	}))
	registerValueKindForTest(t, testKind("test-fragment", "10.0.", testFragment))
	registerValueKindForTest(t, testKind("test-asn", "65000", testDigits))
	registerValueKindForTest(t, testKind("test-community", "65000:1", func(value string) bool { return strings.Contains(value, ":") }))
	registerValueKindForTest(t, testKind("test-mistyped", "256.", testMistyped))
	registerValueKindForTest(t, testKind("test-vrf", "vrf-red", func(value string) bool { return strings.HasPrefix(value, "vrf-") }))
	RegisterPipeFilters([]string{testProviderCommand},
		PipeFilter{
			Name: pipeNameLimit, Argument: ArgText,
			Keys: []string{"protocol", "family", "longest-match", "exact", "prefix", "table"},
			KeyKinds: map[string]string{
				"protocol": "test-protocol", "family": "test-family", "longest-match": ValueKindIPAddress,
				"exact": "test-exact", "prefix": ValueKindName, "table": ValueKindName,
			},
		},
		PipeFilter{Name: "best", Argument: ArgNone},
	)
	RegisterProviderCommand(testProviderCommand)
	require.Nil(t, registerCommandPathFor(testChildOwner, testProviderCommand+" rpf"))
	t.Cleanup(func() { unregisterPluginCommandPaths(testChildOwner) })
	RegisterDefaultSelector([]string{testProviderCommand}, SelectByFirstAccepting(
		SelectorChoice{Key: "longest-match"}, SelectorChoice{Key: "exact"},
		SelectorChoice{Key: "prefix", Kind: "test-fragment"}, SelectorChoice{Key: "protocol"}))
	RegisterLeftoverRedirect([]string{testProviderCommand}, RedirectEntry{Key: "table", Kind: "test-vrf", Why: "a vrf- word names a table"})
	RegisterProtocolProvider(ProtocolProvider{
		Command: testProviderCommand, Protocol: "bgp", HiddenCommand: "request bgp rib provider-query",
		Keys:  []ProviderKey{{Key: "peer", Kind: ValueKindName}, {Key: "asn", Kind: "test-asn"}, {Key: "community", Kind: "test-community"}},
		Views: []PipeFilter{{Name: "received", Argument: ArgNone}, {Name: "advertised", Argument: ArgNone}},
		Redirect: []RedirectEntry{
			{Key: "asn", Kind: "test-asn", Why: "a number is an AS number"},
			{Key: "family", Kind: "test-family", Why: "a family selects routes"},
			{Key: "community", Kind: "test-community", Why: "a community selects routes"},
			{Kind: "test-mistyped"},
			{Key: "peer", Kind: ValueKindName, Why: "a name is a peer"},
		},
	})
	RegisterProtocolProvider(ProtocolProvider{
		Command: testProviderCommand, Protocol: "ospf", HiddenCommand: "show ospf rib",
		Views: []PipeFilter{{Name: "fast-reroute", Argument: ArgNone}},
	})
	RegisterProtocolProvider(ProtocolProvider{
		Command: testProviderCommand, Protocol: "static", HiddenCommand: "show static rib",
		Redirect: []RedirectEntry{{Key: "table", Kind: ValueKindName, Why: "a static table is named"}},
	})
}

// TestProtocolProviderLeftoverRedirect proves the leftover-word fix of a
// command open to providers reads the registered redirects in the one order of
// the "Leftover redirect" table, each refusal one operator error with one fix
// line: on a line selecting no provider the command's own redirect, then every
// provider's, protocols sorted, several candidates named in the why under the
// command's help as the fix; on `<command> <p> <word>` a view of the merged
// set first, then the command's own choices, its redirect, then <p>'s.
//
// VALIDATES: spec-show-rib-1-command-providers AC-7, AC-3's refusal of a view
// word after a selected provider, and AC-4's rendering of several candidates.
// PREVENTS: a second word after `<command> <p>` run as a view, a priority
// invented between protocols, a refusal carrying two fixes, and a provider's
// redirect read before the command's own.
func TestProtocolProviderLeftoverRedirect(t *testing.T) {
	setUpRedirectProviders(t)
	help := `show command help "show rib"`
	for _, tc := range []struct{ line, fix, why string }{
		{"show rib vrf-red", "show rib | limit table vrf-red", "a vrf- word names a table"},
		{"show rib bgp vrf-red", "show rib bgp | limit table vrf-red", "a vrf- word names a table"},
		{"show rib 65000", help, "show rib bgp | limit asn 65000, then show rib static | limit table 65000"},
		{"show rib member-a", help, "show rib bgp | limit peer member-a, then show rib static | limit table member-a"},
		{"show rib bgp member-a", "show rib bgp | limit peer member-a", "a name is a peer"},
		{"show rib bgp 10.1.1.1", "show rib bgp | limit longest-match 10.1.1.1", "never runs a second word"},
		{"show rib bgp 10", "show rib bgp | limit prefix 10", "never runs a second word"},
		{"show rib bgp received", "show rib bgp | received", "received is a view of show rib bgp, typed after a pipe"},
		{"show rib ospf fast-reroute", "show rib ospf | fast-reroute", "fast-reroute is a view of show rib ospf"},
		{"show rib bgp fast-reroute", "show rib bgp | limit peer fast-reroute", "a name is a peer"},
	} {
		_, err := ReadDispatchLineWith(tc.line, providerResolver)
		text := requireOneFix(t, err, tc.fix)
		assert.Contains(t, text, tc.why, tc.line)
		// ospf declares no redirect, so no problem or why names a line of
		// ospf as a candidate; the fix line is excluded, since a line
		// addressed to ospf (`show rib ospf fast-reroute`) is fixed on ospf.
		explained, _, _ := strings.Cut(text, "fix: ")
		assert.NotContains(t, explained, "show rib ospf |", "%s: a provider with no redirect gives no candidate line", tc.line)
	}
	keyless := refusalOf(t, "show rib bgp 256.", providerResolver)
	assert.True(t, strings.HasPrefix(keyless.Fix(), "show rib bgp | limit longest-match "), keyless.Fix())
	assert.NotContains(t, keyless.Fix(), "256.", "a mistyped IP form names no key: the fix is the selector's usage")
	view := refusalOf(t, "show rib bgp received", providerResolver)
	assert.Contains(t, view.Problem(), "received", "the word is refused, never run as the view")
}

// otherResolver resolves `show other`, a command no owner opened to providers.
func otherResolver(words []string) (CommandResolution, error) {
	if len(words) >= 2 && words[0] == "show" && words[1] == "other" {
		return CommandResolution{Path: "show other", Consumed: 2, Known: true, HoldsArgDefs: true}, nil
	}
	return providerResolver(words)
}

// TestCanonicalLineProtocolFirst proves the line reader moves a `| limit
// protocol <p>` stage typed after another `| limit` stage first among the
// stages on a command open to providers, so the three spellings read to one
// canonical line that a deny entry on `show rib | limit protocol bgp` matches,
// and that the answer is idempotent; on a command no owner opened, the line is
// answered byte for byte as typed.
//
// VALIDATES: spec-show-rib-1-command-providers AC-12. The deny entry is
// matched as authorization matches a prefix entry (authz Entry.matches: the
// entry is a prefix of the line at a word boundary); the end-to-end refusal
// through the dispatcher is child 2's.
// PREVENTS: an authorization entry the typed order of `| limit` stages slips
// past, and a reorder on a command not open to providers.
func TestCanonicalLineProtocolFirst(t *testing.T) {
	setUpMergedProviders(t)
	RegisterPipeFilters([]string{"show other"}, PipeFilter{
		Name: pipeNameLimit, Argument: ArgText, Keys: []string{"family", "protocol"},
		KeyKinds: map[string]string{"family": "address-family", "protocol": "protocol-name"},
	})
	const canonical = "show rib | limit protocol bgp | limit family ipv4/unicast"
	const denied = "show rib | limit protocol bgp"
	for _, typed := range []string{
		"show rib | limit family ipv4/unicast | limit protocol bgp",
		"show rib bgp | limit family ipv4/unicast",
		canonical,
	} {
		line, err := canonicalLineWith(typed, providerResolver)
		require.NoError(t, err, typed)
		assert.Equal(t, canonical, line, typed)
		assert.True(t, strings.HasPrefix(line+" ", denied+" "), "%q: the deny entry %q matches the line as read", typed, denied)
		read := readProviderLine(t, typed)
		assert.Equal(t, canonical, read.Text(), typed)
	}
	again, err := canonicalLineWith(canonical, providerResolver)
	require.NoError(t, err)
	assert.Equal(t, canonical, again, "the canonical line reads to itself")

	const closed = "show other | limit family ipv4/unicast | limit protocol bgp"
	unmoved, err := canonicalLineWith(closed, otherResolver)
	require.NoError(t, err)
	assert.Equal(t, closed, unmoved, "a command not open to providers is answered byte for byte")
}

// providerPanic answers the text RegisterProtocolProvider panics with for
// provider, "" when it registers.
func providerPanic(provider ProtocolProvider) (text string) {
	defer func() {
		if recovered := recover(); recovered != nil {
			text = fmt.Sprint(recovered)
		}
	}()
	RegisterProtocolProvider(provider)
	return ""
}

// redirectPanic answers the text RegisterLeftoverRedirect panics with for
// entries on command, "" when it registers.
func redirectPanic(command string, entries []RedirectEntry) (text string) {
	defer func() {
		if recovered := recover(); recovered != nil {
			text = fmt.Sprint(recovered)
		}
	}()
	RegisterLeftoverRedirect([]string{command}, entries...)
	return ""
}

// TestProtocolProviderValidatorShared proves the in-tree registration and the
// plugin-owner entry refuse the same malformed provider declaration with the
// one validator's problem, why and fix, and the same registry clash with the
// same words; and that the redirect-shape check judges a command's redirect
// alone, through RegisterLeftoverRedirect and RegisterPluginCommandDeclarations
// (which then records nothing), with the text it gives inside a provider.
//
// VALIDATES: spec-show-rib-1-command-providers AC-13.
// PREVENTS: a compiled-in provider and an external one judged by two checks
// that drift apart.
func TestProtocolProviderValidatorShared(t *testing.T) {
	setUpProviderCommand(t)
	mutate := func(change func(provider *ProtocolProvider)) ProtocolProvider {
		provider := testProvider("isis")
		change(&provider)
		return provider
	}
	for name, provider := range map[string]ProtocolProvider{
		"empty protocol":   mutate(func(p *ProtocolProvider) { p.Protocol = "" }),
		"65-byte protocol": mutate(func(p *ProtocolProvider) { p.Protocol = strings.Repeat("a", 65) }),
		"key not a token":  mutate(func(p *ProtocolProvider) { p.Keys[0].Key = "Bad Key" }),
		"kind not a token": mutate(func(p *ProtocolProvider) { p.Keys[0].Kind = "BadKind" }),
		"key twice":        mutate(func(p *ProtocolProvider) { p.Keys[1].Key = p.Keys[0].Key }),
		"view twice":       mutate(func(p *ProtocolProvider) { p.Views[1].Name = p.Views[0].Name }),
		"redirect neither": mutate(func(p *ProtocolProvider) { p.Redirect = []RedirectEntry{{Why: "nothing"}} }),
	} {
		validated := ValidateProtocolProvider(provider)
		require.Error(t, validated, name)
		plugin := RegisterPluginProtocolProviders("plugin-shared", []ProtocolProvider{provider})
		require.Error(t, plugin, name)
		assert.Equal(t, validated.Error(), plugin.Error(), name)
		assert.Equal(t, "BUG: command.RegisterProtocolProvider: "+validated.Error(), providerPanic(provider), name)
		_, held := ProtocolProviderFor(testProviderCommand, provider.Protocol)
		assert.False(t, held, "%s: nothing is recorded", name)
	}
	clashing := mutate(func(p *ProtocolProvider) { p.Protocol = "rpf" })
	require.NoError(t, ValidateProtocolProvider(clashing), "a well-formed declaration reaches the registry checks")
	plugin := RegisterPluginProtocolProviders("plugin-shared", []ProtocolProvider{clashing})
	require.Error(t, plugin)
	assert.Equal(t, "BUG: command.RegisterProtocolProvider: "+plugin.Error(), providerPanic(clashing),
		"the registry refuses a protocol named like a child with the same words on both entries")

	for name, entries := range map[string][]RedirectEntry{
		"neither key nor kind": {{Why: "nothing"}},
		"key not a token":      {{Key: "Bad"}},
		"kind not a token":     {{Kind: "Bad"}},
		"key twice":            {{Key: "peer"}, {Key: "peer"}},
	} {
		shape := ValidateLeftoverRedirect(entries)
		require.Error(t, shape, name)
		assert.Equal(t, "BUG: command.RegisterLeftoverRedirect: "+shape.Error(), redirectPanic("show shape", entries), name)
		declared := RegisterPluginCommandDeclarations("plugin-shape", []PluginCommandDeclaration{{Command: "show shape", LeftoverRedirect: entries}})
		require.Error(t, declared, name)
		assert.Equal(t, shape.Error(), declared.Error(), name)
		_, recorded := LeftoverRedirectForCommand("show shape")
		assert.False(t, recorded, "%s: nothing is recorded", name)
		assert.False(t, commandPathRecorded("show shape"), "%s: no command path is recorded", name)
		inProvider := ValidateProtocolProvider(mutate(func(p *ProtocolProvider) { p.Redirect = entries }))
		require.Error(t, inProvider, name)
		assert.Equal(t, shape.Error(), inProvider.Error(), "%s: the same text inside a provider declaration", name)
	}
}
