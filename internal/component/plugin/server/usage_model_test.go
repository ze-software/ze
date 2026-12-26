// Design: docs/architecture/api/commands.md -- the generated invocation form
//
// usage_model_test.go proves both halves of one change: a command whose value
// lived only in a description now DECLARES that value, and the invocation an
// operator already typed still dispatches (spec-generated-command-usage,
// R-5).
//
// The two halves have to be proven together, and here. A leaf is only visible
// to the renderer through the whole command tree, and it changes dispatch only
// through the argument definitions the same tree produces, so a fixture module
// proves neither. This package is the one that may import the composition root
// (internal/component/plugin/all) and also holds the Dispatcher.

package server_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"

	// Trigger every module and RPC registration, so the tree under test is the
	// one the daemon assembles.
	_ "github.com/ze-software/ze/internal/component/plugin/all"
)

// commandNode walks the merged command tree to the node at path, or fails the
// test. It answers the node rather than its usage line so a caller can assert
// the argument definitions too.
func commandNode(t *testing.T, path string) *command.Node {
	t.Helper()
	loader, err := yang.DefaultLoader()
	require.NoError(t, err, "load the embedded YANG modules")
	node := yang.BuildCommandTree(loader)
	for segment := range strings.FieldsSeq(path) {
		require.NotNil(t, node, "no node at %q", path)
		node = node.Children[segment]
	}
	require.NotNil(t, node, "no node at %q", path)
	return node
}

const pipeOpLimit = "limit"

// requireLimitPipeKeys checks that command.PipeOperationsForCommand(path)
// publishes a `limit` operation whose declared keys match wantKeys.
func requireLimitPipeKeys(t *testing.T, path string, wantKeys []string) {
	t.Helper()
	ops := command.PipeOperationsForCommand(path)
	for i := range ops {
		op := &ops[i]
		if op.Name == pipeOpLimit {
			assert.Equal(t, wantKeys, op.Keys, "limit pipe keys for %q", path)
			return
		}
	}
	require.Failf(t, "missing limit pipe operation", "PipeOperationsForCommand(%q) did not publish %q", path, pipeOpLimit)
}

// TestUsageRendersTheDeclaredValues pins the generated invocation form of every
// command this spec taught to declare its own values.
//
// VALIDATES: the value a description used to spell in prose is now a leaf the
// renderer reads, with the leaf's own name and type; display commands whose
// selector moved to `| limit <key> <val>` render without positional selectors
// and publish their `limit` keys through PipeOperationsForCommand.
// PREVENTS: a leaf declared with a name or a mandatory flag that renders a line
// no operator could type, which the gate's difference count alone would not
// distinguish from a line nobody generated at all.
func TestUsageRendersTheDeclaredValues(t *testing.T) {
	cases := []struct {
		path      string
		want      string
		limitKeys []string
	}{
		{path: "create interface name address", want: "create interface name <name> address <prefix>"},
		{path: "create interface bridge name address", want: "create interface bridge name <name> address <prefix>"},
		{path: "create interface bridge name unit", want: "create interface bridge name <name> unit <vid>"},
		{path: "create interface dummy name address", want: "create interface dummy name <name> address <prefix>"},
		{path: "create interface dummy name unit", want: "create interface dummy name <name> unit <vid>"},
		{path: "create interface name unit", want: "create interface name <name> unit <vid>"},
		{path: "create interface veth name", want: "create interface veth name <name> <peer>"},
		{path: "delete interface name address", want: "delete interface name <name> address <prefix>"},
		{path: "resolve cymru asn-name", want: "resolve cymru asn-name <asn>"},
		{path: "resolve dns a", want: "resolve dns a <hostname>"},
		{path: "resolve dns aaaa", want: "resolve dns aaaa <hostname>"},
		{path: "resolve dns ptr", want: "resolve dns ptr <ip-address>"},
		{path: "resolve dns txt", want: "resolve dns txt <hostname>"},
		{path: "resolve peeringdb as-set", want: "resolve peeringdb as-set <asn>"},
		{path: "resolve peeringdb max-prefix", want: "resolve peeringdb max-prefix <asn>"},
		{path: "resolve ping", want: "resolve ping <destination> [source <source>] [count <count>] [size <size>] [do-not-fragment <honor-cache|bypass-cache>]"},
		{path: "resolve traceroute", want: "resolve traceroute <destination> [source <source>] [max-hops <max-hops>] [timeout <timeout>] [probes <probes>] [do-not-fragment <honor-cache|bypass-cache>]"},
		{path: "show config cat", want: "show config cat", limitKeys: []string{"id"}},
		{path: "show data cat", want: "show data cat", limitKeys: []string{"key"}},
		{path: "show env get", want: "show env get", limitKeys: []string{"name"}},
		{path: "show firewall ruleset", want: "show firewall ruleset", limitKeys: []string{"name"}},
		{path: "show interface", want: "show interface", limitKeys: []string{"name", "type"}},
		{path: "show interface rate", want: "show interface rate", limitKeys: []string{"name"}},
		{path: "show route", want: "show route", limitKeys: []string{"prefix"}},
		{path: "show route lookup", want: "show route lookup <ip>"},
		{path: "show neighbor", want: "show neighbor", limitKeys: []string{"family"}},
		// The three origination forms are three commands, one line each, since
		// 2026-08-30. Each answers under `send bgp <selector>`, and the selector
		// sits in the line because the model declares it on the bgp container.
		{path: "send bgp unicast", want: "send bgp <selector> unicast <prefix> [next-hop <address>] [community <value> ...] [tag <key> <value>] [for <duration>]"},
		{path: "send bgp blackhole", want: "send bgp <selector> blackhole <prefix> [tag <key> <value>] [for <duration>]"},
		{path: "show announcements", want: "show announcements [tag <tag>] [selector <selector>] [family <family>]"},
		// The value set reads in the order ze-log-cmd.yang declares it, which
		// for a severity is the progression an operator expects. enumNames
		// (internal/component/config/yang/command.go) sorted it by name until
		// the bare-alternation rule needed the module's own order.
		{path: "request log level", want: "request log level <logger> <disabled|debug|info|warn|err>"},
		{path: "request peer teardown", want: "request peer <selector> teardown <cease-subcode> [message <message>]"},
		// `filter` and `update` each declare a leaf of their own name, so the
		// line reads the leaf rather than the container, and `update` states
		// its value with no brackets because the group is required.
		{path: "show policy test", want: "show policy test <import|export> [filter <name>] update <hex> [route-kind <learned|local>] [source-asn4 <true|false>]"},
		{path: "show metrics", want: "show metrics [label <key> <value> ...]", limitKeys: []string{"name"}},

		// The four rendering rules this phase added, on the commands that
		// needed them. A required group renders its keyword and its values with
		// no brackets; a group with no leaf renders as a flag; a choice group
		// renders the words its leaf declares and never its own name.
		{
			path: "debug ip ospf inject opaque",
			want: "debug ip ospf inject opaque scope <link|area|as> id <opaque-id> " +
				"[type <type>] [hex <body> ...] [tlv <type> <value-hex> ...] [withdraw]",
		},
		{
			path: "debug ipv6 ospf inject lsa",
			want: "debug ipv6 ospf inject lsa type <ls-type> id <link-state-id> " +
				"[scope <link|area|as>] [hex <body> ...] [withdraw] " +
				"[address-family <ipv6-unicast|ipv6-multicast|ipv4-unicast|ipv4-multicast>]",
		},
		{path: "show policy chain", want: "show policy chain [import|export]", limitKeys: []string{"peer"}},
		// The protocol, direction, and peer filters are pipe operations of the command,
		// not modifier groups of the model, so the usage line stops at the subject (D-9).
		{path: "show rib", want: "show rib"},
		// Whole-form alternation: each output form is its own command, so the
		// line an operator reads names the form rather than an alternation the
		// parent's description used to spell. The algorithm is a closed set the
		// operator types one word of, which is a choice group and never a
		// keyword-introduced value.
		{path: "show pki certificate", want: "show pki certificate"},
		{path: "show pki certificate pem", want: "show pki certificate pem"},
		{path: "show pki certificate bundle pem", want: "show pki certificate bundle pem confirm"},
		{
			path: "show pki certificate fingerprint",
			want: "show pki certificate fingerprint [sha256|sha384|sha512]",
		},
	}

	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			node := commandNode(t, c.path)
			got := command.UsageLine(command.Usage(strings.Fields(c.path), node))
			assert.Equal(t, c.want, got)
			if len(c.limitKeys) > 0 {
				requireLimitPipeKeys(t, c.path, c.limitKeys)
			}
		})
	}
}

// TestDeclaredValuesKeepAcceptedInvocations dispatches the invocation each
// command accepted BEFORE its value was declared, through the argument
// definitions the model now produces, and verifies display commands whose
// selector moved to `| limit <key> <val>` publish and dispatch their pipe
// operations cleanly.
//
// VALIDATES: R-5. Declaring a leaf narrows what the dispatcher admits, so every
// form an operator already typed is re-run against the new definitions, and
// every converted display command's `| limit <key> <val>` form partitions and
// dispatches to its handler.
// PREVENTS: a leaf whose type refuses a value its handler accepts, a leaf
// whose name makes the dispatcher lift the value out of the argument list the
// handler reads, or a converted display command whose `limit` key fails
// PipeOperationsForCommand or ReadDispatchLine.
func TestDeclaredValuesKeepAcceptedInvocations(t *testing.T) {
	cases := []struct {
		path  string
		input string
		// requiresSelector mirrors the RPCRegistration of the command under
		// test. It changes whether Dispatch adopts a lone trailing positional
		// as the peer selector, so a case that carries one has to declare it.
		requiresSelector bool
		// peer is the selector an operator supplies out of band, which is how
		// `announce` gets one: its own tail is a route, not a selector.
		peer      string
		args      []string
		selectors map[string]string
		// limitKeys and pipeOps are set for display commands whose selector
		// moved out of the command path into `| limit <key> <val>`.
		limitKeys []string
		pipeOps   []command.PipeOperation
	}{
		{
			path:      "create interface name address",
			input:     "create interface name eth0 address 10.0.0.1/24",
			args:      []string{"10.0.0.1/24"},
			selectors: map[string]string{"name": "eth0"},
		},
		{
			// The documented form of `show policy test`, which 5f5b73261
			// refused: it declared selector, filter, update and source-asn4 and
			// no direction, so the bare `export` token reached the filter leaf
			// and the enum that should have claimed it did not exist. The
			// mis-binding is the half a passing test hid: `... export update
			// <hex>` was accepted with `export` read as a filter NAME, and only
			// survived because the handler re-parses the raw tokens. Binding
			// `export` to direction rather than to filter is what this asserts.
			path:  "show policy test",
			input: "show policy test export filter STRIP update 0xffff",
			// The whole tail reaches the handler because parsePolicyTestArgs reads
			// it itself. The declared leaves exist so command.ValidateArgs can PLACE
			// each token, not so it can consume them: what matters is that `export`
			// is placed on the direction enum rather than offered to the filter string.
			args: []string{"export", "filter", "STRIP", "update", "0xffff"},
		},
		{
			path:      "create interface name unit",
			input:     "create interface name eth0 unit 100",
			args:      []string{"100"},
			selectors: map[string]string{"name": "eth0"},
		},
		{
			path:      "create interface dummy name unit",
			input:     "create interface dummy name zeens0 unit 100",
			args:      []string{"100"},
			selectors: map[string]string{"name": "zeens0"},
		},
		{
			path:      "create interface dummy name address",
			input:     "create interface dummy name zeens0 address 10.0.0.1/24",
			args:      []string{"10.0.0.1/24"},
			selectors: map[string]string{"name": "zeens0"},
		},
		{
			path:      "create interface bridge name unit",
			input:     "create interface bridge name br0 unit 4094",
			args:      []string{"4094"},
			selectors: map[string]string{"name": "br0"},
		},
		{
			path:      "create interface bridge name address",
			input:     "create interface bridge name br0 address 2001:db8::1/64",
			args:      []string{"2001:db8::1/64"},
			selectors: map[string]string{"name": "br0"},
		},
		{
			path:      "create interface veth name",
			input:     "create interface veth name veth0 veth1",
			args:      []string{"veth1"},
			selectors: map[string]string{"name": "veth0"},
		},
		{
			path:      "delete interface name address",
			input:     "delete interface name zetest0 address 10.99.0.1/24",
			args:      []string{"10.99.0.1/24"},
			selectors: map[string]string{"name": "zetest0"},
		},
		{
			path:  "resolve cymru asn-name",
			input: "resolve cymru asn-name 64512",
			args:  []string{"64512"},
		},
		{
			path:  "resolve dns a",
			input: "resolve dns a example.com",
			args:  []string{"example.com"},
		},
		{
			path:  "resolve dns ptr",
			input: "resolve dns ptr 192.0.2.1",
			args:  []string{"192.0.2.1"},
		},
		{
			path:  "resolve peeringdb max-prefix",
			input: "resolve peeringdb max-prefix 64512",
			args:  []string{"64512"},
		},
		{
			path:  "resolve ping",
			input: "resolve ping 192.0.2.1 source 10.0.0.1 count 4 size 56",
			args:  []string{"192.0.2.1", "source", "10.0.0.1", "count", "4", "size", "56"},
		},
		{
			path:  "resolve traceroute",
			input: "resolve traceroute example.com source 10.0.0.1 max-hops 30 timeout 2s probes 3",
			args:  []string{"example.com", "source", "10.0.0.1", "max-hops", "30", "timeout", "2s", "probes", "3"},
		},
		{
			path:      "show config cat",
			input:     "show config cat | limit id 42",
			args:      []string{},
			limitKeys: []string{"id"},
			pipeOps:   []command.PipeOperation{{Name: pipeOpLimit, Args: []string{"id", "42"}}},
		},
		{
			path:      "show data cat",
			input:     "show data cat | limit key file/active/etc/ze/router.conf",
			args:      []string{},
			limitKeys: []string{"key"},
			pipeOps:   []command.PipeOperation{{Name: pipeOpLimit, Args: []string{"key", "file/active/etc/ze/router.conf"}}},
		},
		{
			path:      "show env get",
			input:     "show env get | limit name ze.cli.format",
			args:      []string{},
			limitKeys: []string{"name"},
			pipeOps:   []command.PipeOperation{{Name: pipeOpLimit, Args: []string{"name", "ze.cli.format"}}},
		},
		{
			path:      "show firewall ruleset",
			input:     "show firewall ruleset | limit name filter",
			args:      []string{},
			limitKeys: []string{"name"},
			pipeOps:   []command.PipeOperation{{Name: pipeOpLimit, Args: []string{"name", "filter"}}},
		},
		{
			path:      "show interface",
			input:     "show interface | limit type ethernet",
			args:      []string{},
			limitKeys: []string{"name", "type"},
			pipeOps:   []command.PipeOperation{{Name: pipeOpLimit, Args: []string{"type", "ethernet"}}},
		},
		{
			path:      "show interface rate",
			input:     "show interface rate | limit name eth0",
			args:      []string{},
			limitKeys: []string{"name"},
			pipeOps:   []command.PipeOperation{{Name: pipeOpLimit, Args: []string{"name", "eth0"}}},
		},
		{
			path:      "show route",
			input:     "show route | limit prefix 10.0.0.0/8",
			args:      []string{},
			limitKeys: []string{"prefix"},
			pipeOps:   []command.PipeOperation{{Name: pipeOpLimit, Args: []string{"prefix", "10.0.0.0/8"}}},
		},
		{
			path:  "show route lookup",
			input: "show route lookup 192.0.2.1",
			args:  []string{"192.0.2.1"},
		},
		{
			path:      "show neighbor",
			input:     "show neighbor | limit family ipv4",
			args:      []string{},
			limitKeys: []string{"family"},
			pipeOps:   []command.PipeOperation{{Name: pipeOpLimit, Args: []string{"family", "ipv4"}}},
		},
		{
			path:             "send bgp unicast",
			input:            "send bgp edge1 unicast 10.0.0.0/24 next-hop self tag color blue for 300s",
			requiresSelector: true,
			peer:             "edge1",
			args:             []string{"10.0.0.0/24", "next-hop", "self", "tag", "color", "blue", "for", "300s"},
			selectors:        map[string]string{"selector": "edge1"},
			// A modifier group is a child of the command node, so its leaves are
			// not the command's own argument definitions and the whole tail
			// still reaches parseTrailingOpts unchanged. The selector is not
			// ADOPTED from a spare positional either: the model anchors it to
			// `bgp`, so matchCommandTokens lifts it out of the path by name and
			// the nine-token tail is never a candidate.
		},
		{
			path:  "show announcements",
			input: "show announcements tag color selector edge1 family ipv4",
			args:  []string{"tag", "color", "selector", "edge1", "family", "ipv4"},
		},
		{
			path:  "request log level",
			input: "request log level bgp.reactor debug",
			args:  []string{"bgp.reactor", "debug"},
		},
		{
			path:             "request peer teardown",
			input:            "request peer edge1 teardown 6",
			requiresSelector: true,
			args:             []string{"6"},
			selectors:        map[string]string{"selector": "edge1"},
		},
		{
			path:      "show policy chain",
			input:     "show policy chain import | limit peer edge1",
			args:      []string{"import"},
			limitKeys: []string{"peer"},
			pipeOps:   []command.PipeOperation{{Name: pipeOpLimit, Args: []string{"peer", "edge1"}}},
		},
		{
			path:  "show policy test",
			input: "show policy test import filter my-filter update ffffffffffffffffffffffffffffffff00132 source-asn4 false",
			args:  []string{"import", "filter", "my-filter", "update", "ffffffffffffffffffffffffffffffff00132", "source-asn4", "false"},
		},
		// The commands whose value the operator types between the container
		// that names the object and the action. The leaf moved onto that
		// container, so the model now states the position; each case re-runs
		// the invocation the dispatcher accepted before the move.
		{
			path:             "request peer flush",
			input:            "request peer edge1 flush",
			requiresSelector: true,
			args:             []string{},
			selectors:        map[string]string{"selector": "edge1"},
		},
		{
			path:             "request peer pause",
			input:            "request peer edge1 pause",
			requiresSelector: true,
			args:             []string{},
			selectors:        map[string]string{"selector": "edge1"},
		},
		{
			path:             "request peer resume",
			input:            "request peer edge1 resume",
			requiresSelector: true,
			args:             []string{},
			selectors:        map[string]string{"selector": "edge1"},
		},
		{
			// Depth is no limit: three keywords follow the value.
			path:      "request peer plugin session ready",
			input:     "request peer edge1 plugin session ready",
			args:      []string{},
			selectors: map[string]string{"selector": "edge1"},
		},
		{
			// The four commands ze-refresh-cmd.yang merges onto the same
			// container. They declared the selector themselves and now inherit
			// it, so the definition they bind against must be identical.
			// refresh, borr and eorr each send one AFI/SAFI (RFC 2918 Section
			// 3, RFC 7313 Section 3), and their handler refused a line with no
			// family before the family leaf was declared, reading the family
			// as its first word: the form it accepted carries the family bare.
			path:             "request peer refresh",
			input:            "request peer edge1 refresh ipv4/unicast",
			requiresSelector: true,
			args:             []string{"ipv4/unicast"},
			// applyExtractedSelectors bridges the `selector` leaf onto
			// CommandContext.Peer, which is what every peer-scoped handler
			// reads. The map is the assertion; the bridge is asserted below.
			selectors: map[string]string{"selector": "edge1"},
		},
		{
			path:             "request peer borr",
			input:            "request peer edge1 borr ipv4/unicast",
			requiresSelector: true,
			args:             []string{"ipv4/unicast"},
			selectors:        map[string]string{"selector": "edge1"},
		},
		{
			path:             "request peer eorr",
			input:            "request peer edge1 eorr ipv4/unicast",
			requiresSelector: true,
			args:             []string{"ipv4/unicast"},
			selectors:        map[string]string{"selector": "edge1"},
		},
		{
			path:      "request peer clear soft",
			input:     "request peer edge1 clear soft",
			args:      []string{},
			selectors: map[string]string{"selector": "edge1"},
		},
		{
			path:      "show bgp peer",
			input:     "show bgp peer | limit name edge1",
			args:      []string{},
			limitKeys: []string{"name", "ip", "asn", "family"},
			pipeOps:   []command.PipeOperation{{Name: pipeOpLimit, Args: []string{"name", "edge1"}}},
		},
		{
			path:      "show bgp peer",
			input:     "show bgp peer | limit name edge1 | history",
			args:      []string{},
			limitKeys: []string{"name", "ip", "asn", "family"},
			pipeOps: []command.PipeOperation{
				{Name: pipeOpLimit, Args: []string{"name", "edge1"}},
				{Name: "history"},
			},
		},
		{
			path:             "update bgp peer prefix",
			input:            "update bgp peer edge1 prefix",
			requiresSelector: true,
			args:             []string{},
			selectors:        map[string]string{"selector": "edge1"},
		},
		{
			path:      "show metrics",
			input:     "show metrics label peer edge1 | limit name ze_bgp_updates_total",
			args:      []string{"label", "peer", "edge1"},
			limitKeys: []string{"name"},
			pipeOps:   []command.PipeOperation{{Name: pipeOpLimit, Args: []string{"name", "ze_bgp_updates_total"}}},
		},
	}

	loader, err := yang.DefaultLoader()
	require.NoError(t, err)
	argDefs := yang.PathToArgDefs(loader)

	for _, c := range cases {
		t.Run(c.input, func(t *testing.T) {
			defs := argDefs[c.path]
			if len(c.limitKeys) > 0 {
				assert.Empty(t, defs, "converted display command %q declares no positional selector leaf", c.path)
				requireLimitPipeKeys(t, c.path, c.limitKeys)
				line, readErr := command.ReadDispatchLine(c.input)
				require.NoError(t, readErr)
				require.NoError(t, line.ResidualRefusal())
				assert.Equal(t, c.pipeOps, line.DeclaredOperations())
			} else {
				require.NotEmpty(t, defs, "the model declares no argument for %q", c.path)
			}

			var gotArgs []string
			var gotSelectors map[string]string
			var gotPipeOps []command.PipeOperation
			handler := func(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
				args := validated.Tokens()
				gotArgs = args
				gotSelectors = ctx.Selectors
				gotPipeOps = validated.PipeOperations()
				return &plugin.Response{Status: plugin.StatusDone}, nil
			}

			d := plugindispatch.NewDispatcher()
			if err := d.RegisterWithOptions(c.path, handler, "under test", plugindispatch.RegisterOptions{
				RequiresSelector: c.requiresSelector,
				ArgDefs:          defs,
			}); err != nil {
				t.Fatal(err)
			}

			ctx := &plugindispatch.CommandContext{Peer: c.peer}
			resp, dispatchErr := d.Dispatch(ctx, c.input)
			require.NoError(t, dispatchErr)
			require.NotNil(t, resp)
			assert.Equal(t, "done", resp.Status)
			assert.Equal(t, c.args, gotArgs, "the handler still reads the tail it read before")
			assert.Equal(t, c.selectors, gotSelectors)
			if len(c.pipeOps) > 0 {
				assert.Equal(t, c.pipeOps, gotPipeOps)
			}
		})
	}
}

// TestModifierGroupsLeaveDispatchUntouched dispatches the invocation each
// command accepted BEFORE its tail was modeled as modifier groups.
//
// VALIDATES: R-5 for the four rendering rules. A modifier group's leaves live
// on a CHILD node, so the command node's own argument definitions do not grow
// and command.ValidateArgs (command.go) neither consumes nor refuses a token it
// used to pass through.
// PREVENTS: the failure a LEAF would have caused instead. Phase 1 of
// command.ValidateArgs demands a value after every declared leaf name it meets,
// so a `withdraw` leaf turns the shipped `debug ip ospf inject opaque ...
// withdraw` into "withdraw requires a value"; and an optional `type` leaf
// leaves unmatchedDefCount above zero, so the first token no definition accepts
// becomes positionalError instead of the handler's business.
func TestModifierGroupsLeaveDispatchUntouched(t *testing.T) {
	cases := []struct {
		path      string
		input     string
		args      []string
		selectors map[string]string
		// ownArgDefs is how many argument definitions the COMMAND node carries.
		// A modifier group adds none, and that is the property the dispatch
		// result above depends on.
		ownArgDefs int
	}{
		{
			path:  "debug ip ospf inject opaque",
			input: "debug ip ospf inject opaque scope link id 5 type 200 hex deadbeef tlv 1 aabb withdraw",
			args: []string{
				"scope", "link", "id", "5", "type", "200",
				"hex", "deadbeef", "tlv", "1", "aabb", "withdraw",
			},
		},
		{
			path:  "debug ipv6 ospf inject lsa",
			input: "debug ipv6 ospf inject lsa scope area type 0x2009 id 3 hex ab withdraw",
			args:  []string{"scope", "area", "type", "0x2009", "id", "3", "hex", "ab", "withdraw"},
		},
		{
			path:       "show policy chain",
			input:      "show policy chain export",
			args:       []string{"export"},
			ownArgDefs: 0,
		},
		{
			path:       "show pki certificate fingerprint",
			input:      "show pki certificate fingerprint sha512",
			args:       []string{"sha512"},
			ownArgDefs: 0,
		},
		{
			// The one command whose groups are declared by ANOTHER module. The
			// nineteen match components reach this node through the augment in
			// ze-flowspec-cmd.yang, and the property is the same one: they are
			// groups, so none of them is one of the node's own argument
			// definitions and handleAnnounceFlowspecCmd
			// (internal/component/bgp/plugins/cmd/announce/announce.go) reads
			// the whole tail. A component lifted out here would never reach
			// splitFlowspecArgs, which is what cuts the tail at the action.
			//
			// The one own definition is the selector the bgp container declares.
			// It is lifted out by name, which is the point: it is the only token
			// in the path that is a value, and the tail is untouched by it.
			path:       "send bgp flowspec",
			input:      "send bgp * flowspec destination-ipv4 192.0.2.0/24 protocol =6 destination-port =80 rate-limit 9600",
			ownArgDefs: 1,
			selectors:  map[string]string{"selector": "*"},
			args: []string{
				"destination-ipv4", "192.0.2.0/24", "protocol", "=6",
				"destination-port", "=80", "rate-limit", "9600",
			},
		},
	}

	loader, err := yang.DefaultLoader()
	require.NoError(t, err)
	argDefs := yang.PathToArgDefs(loader)

	for _, c := range cases {
		t.Run(c.input, func(t *testing.T) {
			defs := argDefs[c.path]
			assert.Len(t, defs, c.ownArgDefs, "the command node's own argument definitions")

			var gotArgs []string
			var gotSelectors map[string]string
			handler := func(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
				args := validated.Tokens()
				gotArgs = args
				gotSelectors = ctx.Selectors
				return &plugin.Response{Status: plugin.StatusDone}, nil
			}

			d := plugindispatch.NewDispatcher()
			if err := d.RegisterWithOptions(c.path, handler, "under test", plugindispatch.RegisterOptions{ArgDefs: defs}); err != nil {
				t.Fatal(err)
			}

			resp, dispatchErr := d.Dispatch(&plugindispatch.CommandContext{}, c.input)
			require.NoError(t, dispatchErr)
			require.NotNil(t, resp)
			assert.Equal(t, "done", resp.Status)
			assert.Equal(t, c.args, gotArgs, "the handler still reads the tail it read before")
			assert.Equal(t, c.selectors, gotSelectors)
		})
	}
}

// TestAnnounceFlowspecUsageStatesTheComponents pins the line
// `send bgp flowspec help` prints, which is the line that replaced the last
// authored `Usage:` sentence in the tree.
//
// VALIDATES: the whole grammar comes from the model. The eighteen components
// are declared by ze-flowspec-cmd.yang and arrive through an augment, the
// action and the two options are declared by ze-cli-announce-cmd.yang, and one
// line carries both modules' words.
// PREVENTS: an augment that loads without contributing anything. A container
// that omits `config false` is dropped by mergeYANGEntry
// (internal/component/config/yang/command.go) with no diagnostic, so the module
// would still parse, the gate would still count zero authored sentences, and
// the operator would read `send bgp flowspec` with no grammar at all.
//
// The second render comes from a SECOND tree, because commandNode loads and
// builds one for each call. That is what A-3 asks: Children is a map, every
// augmented container carries ModifierOrder 0, and the answer must not depend
// on which order the map was walked in.
func TestAnnounceFlowspecUsageStatesTheComponents(t *testing.T) {
	const path = "send bgp flowspec"
	const want = "send bgp <selector> flowspec " +
		"[destination-ipv4 <prefix> ...] [destination-ipv6 <prefix> ...] " +
		"[destination-port <value> ...] [dscp <value> ...] [flow-label <value> ...] " +
		"[fragment <value> ...] [icmp-code <value> ...] [icmp-type <value> ...] " +
		"[next-header <value> ...] [packet-length <value> ...] [port <value> ...] " +
		"[protocol <value> ...] [rd <value>] [source-ipv4 <prefix> ...] " +
		"[source-ipv6 <prefix> ...] [source-port <value> ...] [tcp-flags <value> ...] " +
		"[traffic-class <value> ...] " +
		"(community <value>|rate-limit <bytes-per-second>|discard) " +
		"[tag <key> <value>] [for <duration>]"

	first := command.UsageLine(command.Usage(strings.Fields(path), commandNode(t, path)))
	assert.Equal(t, want, first)

	second := command.UsageLine(command.Usage(strings.Fields(path), commandNode(t, path)))
	assert.Equal(t, first, second, "a second build of the tree renders the same line")
}

// TestDeclaredNumericBoundsHold walks each numeric leaf this spec declared to
// its bound and one past it.
//
// VALIDATES: the range each new leaf states is the range its handler already
// enforced, so declaring the type refuses nothing the handler accepted.
// PREVENTS: a bound copied from the description rather than from the code. The
// VLAN id read 1-4094 in handleUnitAdd until the model became its only
// statement (parseVID, internal/component/iface/cmd/manage.go); the ping count,
// ping size, traceroute hop count and probe count read theirs from
// internal/component/ping/cmd/resolve.go and
// internal/component/traceroute/cmd/resolve.go.
func TestDeclaredNumericBoundsHold(t *testing.T) {
	cases := []struct {
		path    string
		leaf    string
		lowest  string
		highest string
		below   string
		above   string
	}{
		{path: "create interface dummy name unit", leaf: "vid", lowest: "1", highest: "4094", below: "0", above: "4095"},
		{path: "create interface name unit", leaf: "vid", lowest: "1", highest: "4094", below: "0", above: "4095"},
		{path: "delete interface name unit", leaf: "vid", lowest: "1", highest: "4094", below: "0", above: "4095"},
		{path: "resolve ping", leaf: "count", lowest: "1", highest: "100", below: "0", above: "101"},
		{path: "resolve ping", leaf: "size", lowest: "1", highest: "65507", below: "0", above: "65508"},
		{path: "resolve traceroute", leaf: "max-hops", lowest: "1", highest: "64", below: "0", above: "65"},
		{path: "resolve traceroute", leaf: "probes", lowest: "1", highest: "10", below: "0", above: "11"},
	}

	loader, err := yang.DefaultLoader()
	require.NoError(t, err)
	argDefs := yang.PathToArgDefs(loader)

	for _, c := range cases {
		t.Run(c.path+" "+c.leaf, func(t *testing.T) {
			var def *command.ArgDef
			for i, candidate := range argDefs[c.path] {
				if candidate.Name() == c.leaf {
					def = &argDefs[c.path][i]
				}
			}
			require.NotNil(t, def, "the model declares no %q leaf on %q", c.leaf, c.path)

			assert.NoError(t, command.ValidateArgString(c.lowest, def), "lowest accepted value")
			assert.NoError(t, command.ValidateArgString(c.highest, def), "highest accepted value")
			assert.Error(t, command.ValidateArgString(c.below, def), "one below the range")
			assert.Error(t, command.ValidateArgString(c.above, def), "one above the range")
		})
	}
}

// TestDeclaredASNLeafTakesTheFullWidth pins the width and the notations of the
// one AS number leaf a lookup command takes.
//
// VALIDATES: the leaf takes every AS number a four-octet speaker can hold, in
// asplain and in the asdot form of RFC 5396 Section 2, and refuses one past the
// 32-bit width. That is what requireASN reaches: it calls asn.Parse
// (internal/core/bgp/asn/asn.go), the one function in Ze that turns AS number
// text into a number.
// PREVENTS: a range narrowed to the private or the 16-bit space, which would
// refuse an AS number the resolver looks up today, and a leaf that takes the
// decimal spelling alone, which would refuse the notation an operator reads the
// number in.
//
// Two of these assertions used to say the opposite, because the leaf was a bare
// uint32 before it took zt:asn-notated. Both moved with a deliberate change:
// asdot arrived with RFC 5396, and AS 0 left because zt:asn is ranged 1.. for
// the reserved value of RFC 7607. The comment above them cited requireASN's
// ParseUint(s, 10, 32), a producer that no longer exists.
//
// asn.Parse itself still accepts 0, so the leaf is the stricter of the two. One
// reserved value, refused at the surface an operator types and accepted by the
// function under it.
func TestDeclaredASNLeafTakesTheFullWidth(t *testing.T) {
	loader, err := yang.DefaultLoader()
	require.NoError(t, err)
	defs := yang.PathToArgDefs(loader)["resolve cymru asn-name"]
	require.Len(t, defs, 1)

	assert.NoError(t, command.ValidateArgString("1", &defs[0]))
	assert.NoError(t, command.ValidateArgString("4294967295", &defs[0]))
	assert.NoError(t, command.ValidateArgString("64512.1", &defs[0]))
	assert.Error(t, command.ValidateArgString("4294967296", &defs[0]))
	assert.Error(t, command.ValidateArgString("0", &defs[0]))
}

// TestCommandsThatTakeNoInheritedValueKeepTheirBareForm dispatches display
// commands that declare no path selector, ensuring their bare invocation
// reaches their handler with no inherited selector leaf.
//
// VALIDATES: bare display commands carry no inherited selector leaf in their
// argument definitions, so the bare invocation still reaches its handler.
// PREVENTS: a mandatory selector leaf leaking onto `show bgp peer` or `show rib`,
// which would make Phase 3 of command.ValidateArgs (command.go) refuse the bare
// invocation with "required argument missing: selector".
func TestCommandsThatTakeNoInheritedValueKeepTheirBareForm(t *testing.T) {
	loader, err := yang.DefaultLoader()
	require.NoError(t, err)
	argDefs := yang.PathToArgDefs(loader)

	for _, path := range []string{"show bgp peer", "show rib"} {
		t.Run(path, func(t *testing.T) {
			assert.Empty(t, argDefs[path], "the container's leaf reached a command that takes none")

			var gotArgs []string
			var gotSelectors map[string]string
			handler := func(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
				args := validated.Tokens()
				gotArgs = args
				gotSelectors = ctx.Selectors
				return &plugin.Response{Status: plugin.StatusDone}, nil
			}

			d := plugindispatch.NewDispatcher()
			if err := d.RegisterWithOptions(path, handler, "under test", plugindispatch.RegisterOptions{ArgDefs: argDefs[path]}); err != nil {
				t.Fatal(err)
			}

			resp, dispatchErr := d.Dispatch(&plugindispatch.CommandContext{}, path)
			require.NoError(t, dispatchErr)
			require.NotNil(t, resp)
			assert.Equal(t, "done", resp.Status)
			assert.Equal(t, []string{}, gotArgs)
			assert.Nil(t, gotSelectors)
		})
	}
}

// TestInheritedSelectorReachesThePeerBridge dispatches one command whose
// selector now comes from its container and reads the field every peer-scoped
// handler uses.
//
// VALIDATES: applyExtractedSelectors (command.go) still bridges the `selector`
// leaf onto CommandContext.Peer when the leaf is declared by the container
// rather than by the command.
// PREVENTS: an inherited leaf that arrives under a different name or with a
// different case, which would leave ctx.Peer empty and send every peer command
// to every peer.
func TestInheritedSelectorReachesThePeerBridge(t *testing.T) {
	loader, err := yang.DefaultLoader()
	require.NoError(t, err)
	defs := yang.PathToArgDefs(loader)["request peer flush"]
	require.Len(t, defs, 1)
	assert.Equal(t, "peer", defs[0].Anchor(), "the selector is anchored to the container that declares it")

	var gotPeer string
	handler := func(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		gotPeer = ctx.Peer
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}

	d := plugindispatch.NewDispatcher()
	if err := d.RegisterWithOptions("request peer flush", handler, "under test", plugindispatch.RegisterOptions{
		RequiresSelector: true,
		ArgDefs:          defs,
	}); err != nil {
		t.Fatal(err)
	}

	_, dispatchErr := d.Dispatch(&plugindispatch.CommandContext{}, "request peer edge1 flush")
	require.NoError(t, dispatchErr)
	assert.Equal(t, "edge1", gotPeer)
}
