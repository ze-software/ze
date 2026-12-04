// Design: docs/guide/config-editor.md -- leaf-list member verbs on the firewall address matches.
// Related: editor_leaflist_test.go, editor_set_flag_test.go.

package cli

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/firewall/yang" // Register the firewall schema the address leaf-lists live in.
)

// The firewall source-address and destination-address matches are YANG
// leaf-lists (ordered-by user) so that an operator edits one member at a
// time. These tests type the editor commands an operator types, through the
// TUI model's dispatch (ExecuteConfigCommand), and judge the result in the
// working tree, in its serialized text read back, and in the committed file
// reopened.

// addressTermFrom is the from block of the one term every seed carries.
var addressTermFrom = []string{"firewall", "table", "wan", "chain", "input", "term", "match", "from"}

// addressLeaves are the two leaf-lists under test.
var addressLeaves = []string{"source-address", "destination-address"}

// addressFamily holds disjoint members of one address family, so that no
// member repeats or contains another (firewall verify refuses both).
type addressFamily struct {
	name   string
	seed   string // a prefix the seed term carries
	added  string // a prefix a set adds
	third  string // a third prefix for a three-member seed
	host   string // a bare host address
	stored string // the prefix the tree stores the host as
	first  string // a prefix inserted first
	last   string // a second bare host address, inserted last
	lastAt string // the prefix the tree stores the second host as
}

// addressFamilies carries one IPv4 and one IPv6 family. A bare IPv4 host is
// stored as /32 and a bare IPv6 host as /128.
var addressFamilies = []addressFamily{
	{
		name: "ipv4", seed: "82.219.212.0/24", added: "192.168.1.0/24", third: "198.51.100.0/24",
		host: "10.0.0.1", stored: "10.0.0.1/32", first: "10.9.0.0/16",
		last: "203.0.113.7", lastAt: "203.0.113.7/32",
	},
	{
		name: "ipv6", seed: "2001:db8:1::/48", added: "2001:db8:2::/48", third: "2001:db8:4::/48",
		host: "2001:db8:3::1", stored: "2001:db8:3::1/128", first: "2001:db8:9::/48",
		last: "2001:db8:5::7", lastAt: "2001:db8:5::7/128",
	},
}

// forEachAddressLeaf runs body once for each leaf-list and each family.
func forEachAddressLeaf(t *testing.T, body func(t *testing.T, leaf string, family addressFamily)) {
	t.Helper()
	for _, leaf := range addressLeaves {
		for _, family := range addressFamilies {
			t.Run(leaf+"/"+family.name, func(t *testing.T) { body(t, leaf, family) })
		}
	}
}

// addressSeed answers a valid config whose one term matches leaf on members,
// written in the file syntax an operator writes: one member bare, several in
// brackets.
func addressSeed(leaf string, members []string) string {
	statement := leaf + " " + members[0]
	if len(members) > 1 {
		statement = leaf + " [ " + strings.Join(members, " ") + " ]"
	}
	return validBGPConfig + `
firewall {
    backend kernel;
    table wan { family inet; chain input {
        type filter; hook input; priority 0; policy drop;
        term match { from { ` + statement + `; } then { accept; } }
    } }
}
`
}

// newAddressEditor opens a session editor over a seed whose term carries
// members on leaf, and checks the schema and the seed before any command:
// the leaf is a plain leaf-list (add-member set), and the seed parsed to
// seeded, each member in its stored spelling.
func newAddressEditor(t *testing.T, leaf string, members, seeded []string) (*Editor, string) {
	t.Helper()
	ed, _, configPath := newLoadSessionEditor(t, addressSeed(leaf, members))
	require.True(t, ed.treeValid, "the test seed must parse before any command")
	node := ed.schema.LookupTokenPath(slices.Concat(addressTermFrom, []string{leaf}))
	_, isLeafList := node.(*config.ValueOrArrayNode)
	require.True(t, isLeafList, "%s must be a plain leaf-list, which set edits member by member", leaf)
	require.Equal(t, seeded, addressMembers(t, ed.tree, ed.schema, leaf), "the seed members, as stored")
	return ed, configPath
}

// typeAddressCommand runs one editor line `<verb> <term from> <leaf> <words>`,
// as the operator types it.
func typeAddressCommand(t *testing.T, ed *Editor, verb, leaf string, words ...string) {
	t.Helper()
	line := strings.Join(slices.Concat([]string{verb}, addressTermFrom, []string{leaf}, words), " ")
	_, err := ed.ExecuteConfigCommand(contract.ConfigCommandRequest{Line: line})
	require.NoError(t, err, line)
}

// addressMembers answers the ordered members of leaf in tree's term.
func addressMembers(t *testing.T, tree *config.Tree, schema *config.Schema, leaf string) []string {
	t.Helper()
	from := walkPath(tree, schema, addressTermFrom)
	require.NotNil(t, from, "the term's from block must exist")
	return from.GetSlice(leaf)
}

// assertAddressText checks the file syntax of leaf in text: one member bare,
// several in brackets, in order.
func assertAddressText(t *testing.T, text, leaf string, want []string) {
	t.Helper()
	statement := leaf + " [ " + strings.Join(want, " ") + " ]"
	if len(want) == 1 {
		statement = leaf + " " + want[0]
		assert.NotContains(t, text, leaf+" [", "one member prints bare, never in brackets")
	}
	assert.Regexp(t, regexp.MustCompile(`(?m)(?:^|[ \t])`+regexp.QuoteMeta(statement)+`$`), text)
}

// assertWorkingAddress checks that the working tree holds want on leaf, in
// order, and that its serialized text prints it and parses back to it.
func assertWorkingAddress(t *testing.T, ed *Editor, leaf string, want []string) {
	t.Helper()
	assert.Equal(t, want, addressMembers(t, ed.tree, ed.schema, leaf), "working members, in order")
	text := config.Serialize(ed.tree, ed.schema)
	assertAddressText(t, text, leaf, want)
	reparsed, err := config.NewParser(ed.schema).Parse(text)
	require.NoError(t, err, "the serialized working tree must parse")
	assert.Equal(t, want, addressMembers(t, reparsed, ed.schema, leaf), "members after serialize and re-parse")
}

// assertCommittedAddress commits the session, reopens the committed config
// and checks that it holds want on leaf, in order, and prints it.
func assertCommittedAddress(t *testing.T, ed *Editor, configPath, leaf string, want []string) {
	t.Helper()
	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	committed := committedLoadTree(t, ed, configPath)
	assert.Equal(t, want, addressMembers(t, committed, ed.schema, leaf), "committed members, in order")
	assertAddressText(t, config.Serialize(committed, ed.schema), leaf, want)
}

// TestFirewallAddressSetAddsMember: a set on a term that already matches one
// address adds a second member, after the first.
//
// VALIDATES: `set <term> from source-address 192.168.1.0/24` on a term
// holding 82.219.212.0/24 holds both, printed in brackets in that order,
// through serialize, re-parse and commit; the same for destination-address
// and for IPv6.
// PREVENTS: a set replacing the address the term already matched, which is
// what a scalar leaf did before these matches became leaf-lists.
func TestFirewallAddressSetAddsMember(t *testing.T) {
	forEachAddressLeaf(t, func(t *testing.T, leaf string, family addressFamily) {
		ed, configPath := newAddressEditor(t, leaf, []string{family.seed}, []string{family.seed})
		typeAddressCommand(t, ed, cmdSet, leaf, family.added)
		want := []string{family.seed, family.added}
		assertWorkingAddress(t, ed, leaf, want)
		assertCommittedAddress(t, ed, configPath, leaf, want)
	})
}

// TestFirewallAddressBareHostMember: a bare host member is stored as its
// host prefix, and a delete finds it by either spelling.
//
// VALIDATES: `set ... source-address 10.0.0.1` stores 10.0.0.1/32 (IPv6:
// /128); `delete ... source-address 10.0.0.1` removes it; after a second
// set, `delete ... source-address 10.0.0.1/32` removes it too; the other
// member stays and prints bare.
// PREVENTS: a host member stored as typed beside the /32 the file parser
// stores, and a delete in the spelling the operator set that misses the
// stored member.
func TestFirewallAddressBareHostMember(t *testing.T) {
	forEachAddressLeaf(t, func(t *testing.T, leaf string, family addressFamily) {
		ed, configPath := newAddressEditor(t, leaf, []string{family.seed}, []string{family.seed})
		withHost := []string{family.seed, family.stored}
		alone := []string{family.seed}

		typeAddressCommand(t, ed, cmdSet, leaf, family.host)
		assertWorkingAddress(t, ed, leaf, withHost)
		assertCommittedAddress(t, ed, configPath, leaf, withHost)

		typeAddressCommand(t, ed, cmdDelete, leaf, family.host)
		assertWorkingAddress(t, ed, leaf, alone)
		assertCommittedAddress(t, ed, configPath, leaf, alone)

		typeAddressCommand(t, ed, cmdSet, leaf, family.host)
		assertCommittedAddress(t, ed, configPath, leaf, withHost)
		typeAddressCommand(t, ed, cmdDelete, leaf, family.stored)
		assertWorkingAddress(t, ed, leaf, alone)
		assertCommittedAddress(t, ed, configPath, leaf, alone)
	})
}

// TestFirewallAddressDeleteKeepsOthers: a delete removes one member and
// keeps the rest in order; down to one member, the leaf prints bare.
//
// VALIDATES: from three members, deleting the middle one leaves the outer
// two in brackets in order; deleting one more leaves one member printed
// bare; both survive serialize, re-parse and commit.
// PREVENTS: a member delete removing the whole leaf-list, and a one-member
// list printed in a form the file syntax does not use for one member.
func TestFirewallAddressDeleteKeepsOthers(t *testing.T) {
	forEachAddressLeaf(t, func(t *testing.T, leaf string, family addressFamily) {
		seed := []string{family.seed, family.added, family.third}
		ed, configPath := newAddressEditor(t, leaf, seed, seed)

		typeAddressCommand(t, ed, cmdDelete, leaf, family.added)
		outer := []string{family.seed, family.third}
		assertWorkingAddress(t, ed, leaf, outer)
		assertCommittedAddress(t, ed, configPath, leaf, outer)

		typeAddressCommand(t, ed, cmdDelete, leaf, family.third)
		alone := []string{family.seed}
		assertWorkingAddress(t, ed, leaf, alone)
		assertCommittedAddress(t, ed, configPath, leaf, alone)
	})
}

// TestFirewallAddressInsertPlacesMember: insert places a member first, last,
// or before a member named in the spelling the operator wrote it.
//
// VALIDATES: on a term whose file holds the bare host 10.0.0.1 (stored as
// 10.0.0.1/32), `insert ... source-address 10.9.0.0/16 first` places it
// first, `insert ... source-address 192.168.1.0/24 before 10.0.0.1` places it
// before the stored host member, and `insert ... source-address 203.0.113.7
// last` stores 203.0.113.7/32 last; the order survives serialize, re-parse
// and commit; the same for destination-address and for IPv6.
// PREVENTS: an insert that cannot find its reference member because the
// operator named it as the bare host the file holds, an inserted host stored
// as typed, and an order the editor shows but the file does not keep.
func TestFirewallAddressInsertPlacesMember(t *testing.T) {
	forEachAddressLeaf(t, func(t *testing.T, leaf string, family addressFamily) {
		ed, configPath := newAddressEditor(t, leaf,
			[]string{family.seed, family.host}, []string{family.seed, family.stored})

		typeAddressCommand(t, ed, cmdInsert, leaf, family.first, config.InsertFirst)
		assertWorkingAddress(t, ed, leaf, []string{family.first, family.seed, family.stored})

		typeAddressCommand(t, ed, cmdInsert, leaf, family.added, config.InsertBefore, family.host)
		assertWorkingAddress(t, ed, leaf, []string{family.first, family.seed, family.added, family.stored})

		typeAddressCommand(t, ed, cmdInsert, leaf, family.last, config.InsertLast)
		want := []string{family.first, family.seed, family.added, family.stored, family.lastAt}
		assertWorkingAddress(t, ed, leaf, want)
		assertCommittedAddress(t, ed, configPath, leaf, want)
	})
}

// TestFirewallAddressDeactivateBareHost: deactivate and activate find a host
// member by its bare spelling.
//
// VALIDATES: `deactivate ... source-address 10.0.0.1` marks the stored
// 10.0.0.1/32 member inactive, the committed config keeps it inactive, and
// `activate ... source-address 10.0.0.1` makes it active again; the same for
// destination-address and for IPv6. The host is the last member, so the
// question is the lookup by its bare spelling and not where the file writes
// a deactivated member (after the active ones, config-editor.md).
// PREVENTS: a deactivation that misses the stored /32 or /128 member because
// the operator named the host as typed.
func TestFirewallAddressDeactivateBareHost(t *testing.T) {
	forEachAddressLeaf(t, func(t *testing.T, leaf string, family addressFamily) {
		seed := []string{family.seed, family.added, family.host}
		stored := []string{family.seed, family.added, family.stored}
		ed, configPath := newAddressEditor(t, leaf, seed, stored)

		typeAddressCommand(t, ed, cmdDeactivate, leaf, family.host)
		inactive := []config.MemberState{
			{Value: family.seed}, {Value: family.added}, {Value: family.stored, Inactive: true},
		}
		from := walkPath(ed.tree, ed.schema, addressTermFrom)
		require.NotNil(t, from)
		assert.Equal(t, inactive, from.GetMultiValuesState(leaf), "the stored host member, deactivated in place")
		result, err := ed.CommitSession()
		require.NoError(t, err)
		require.Empty(t, result.Conflicts)
		committed := walkPath(committedLoadTree(t, ed, configPath), ed.schema, addressTermFrom)
		require.NotNil(t, committed)
		assert.Equal(t, inactive, committed.GetMultiValuesState(leaf), "the deactivation survives commit")

		typeAddressCommand(t, ed, cmdActivate, leaf, family.host)
		assertWorkingAddress(t, ed, leaf, stored)
		assertCommittedAddress(t, ed, configPath, leaf, stored)
	})
}
