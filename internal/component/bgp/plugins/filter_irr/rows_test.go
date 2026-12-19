// Design: docs/architecture/bgp/filter-irr.md -- what show, check and doctor answer for each session
// Related: rows.go -- the rows and the check these tests read
// Related: doctor.go -- the findings written from the same rows

package filter_irr

import (
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// shownRow is the part of one `show bgp irr` row that says which policy it is.
type shownRow struct {
	ASN        uint32   `json:"asn"`
	Filter     string   `json:"filter"`
	ASSet      string   `json:"as-set"`
	SelectedBy string   `json:"selected-by"`
	Status     string   `json:"status"`
	Peers      []string `json:"peers"`
}

// shownCheck is the answer of `show bgp irr check`.
type shownCheck struct {
	ASN          uint32 `json:"asn"`
	Filter       string `json:"filter"`
	ASSet        string `json:"as-set"`
	SelectedBy   string `json:"selected-by"`
	Accepted     bool   `json:"accepted"`
	Reason       string `json:"reason"`
	MatchedEntry string `json:"matched-entry"`
}

type shownStatus struct {
	TotalPolicies int        `json:"total-policies"`
	Entries       []shownRow `json:"entries"`
}

// limitTo is the `| limit <key> <value>` operation the dispatcher hands over.
func limitTo(key, value string) sdk.PipeOperation {
	return sdk.PipeOperation{Name: pipeOpLimit, Args: []string{key, value}}
}

// shownRows is the rows `show bgp irr` answers under pipes.
func shownRows(t *testing.T, plug *irrPlugin, pipes ...sdk.PipeOperation) []shownRow {
	t.Helper()
	_, answer, err := plug.handleCommandWithPipes(cmdShowIRR, nil, pipes)
	require.NoError(t, err)
	var decoded struct {
		Entries []shownRow `json:"entries"`
	}
	require.NoError(t, json.Unmarshal(rawAnswer(t, answer), &decoded))
	return decoded.Entries
}

// statusOf is the answer of `show bgp irr ... | status` after pipes.
func statusOf(t *testing.T, plug *irrPlugin, pipes ...sdk.PipeOperation) shownStatus {
	t.Helper()
	allPipes := make([]sdk.PipeOperation, 0, len(pipes)+1)
	allPipes = append(allPipes, pipes...)
	allPipes = append(allPipes, sdk.PipeOperation{Name: pipeOpStatus})
	_, answer, err := plug.handleCommandWithPipes(cmdShowIRR, nil, allPipes)
	require.NoError(t, err)
	var decoded shownStatus
	require.NoError(t, json.Unmarshal(rawAnswer(t, answer), &decoded))
	return decoded
}

// checked is the answer of `show bgp irr check <peer> <prefix>`.
func checked(t *testing.T, plug *irrPlugin, peer, prefix string) shownCheck {
	t.Helper()
	_, answer, err := plug.handleCommand(cmdShowIRRCheck, []string{peer, prefix})
	require.NoError(t, err)
	var decoded shownCheck
	require.NoError(t, json.Unmarshal(rawAnswer(t, answer), &decoded))
	return decoded
}

// optedOutPeer is testPeer with `session irr enable disable`.
func optedOutPeer(address, number string, entries ...string) map[string]any {
	peer := testPeer(address, number, "", entries...)
	peer["session"] = map[string]any{
		"asn": map[string]any{"remote": number}, "irr": map[string]any{"enable": "disable"},
	}
	return peer
}

// listenRange is a group whose members connect without a configuration of
// their own, importing through the plugin named alone.
func listenRange(asSet string) map[string]any {
	group := map[string]any{
		"connection": map[string]any{"remote": map[string]any{"ip": "dynamic"}},
		"filter":     importChain(pluginName),
	}
	if asSet != "" {
		group["session"] = map[string]any{"irr": map[string]any{"as-set": asSet}}
	}
	return group
}

// follow makes the filter follow one member of a listen range, as the
// re-admission worker does for a member that sent a route.
func follow(plug *irrPlugin, address, group string, number uint32) string {
	member := newSession(dynamicNamePrefix+address, group, number)
	plug.mu.Lock()
	defer plug.mu.Unlock()
	if plug.members == nil {
		plug.members = make(map[session]netip.Addr)
	}
	plug.members[member] = netip.MustParseAddr(address)
	return member.name
}

// VALIDATES: AC-23, AC-14 -- one row for each distinct AS number, reference,
// AS-SET and way of selecting it, each with its peers; the two limits and the
// prefixes narrow those rows; total-asns counts AS numbers, total-policies rows.
// PREVENTS: two sessions of one AS on two sets shown as one row, and a limit
// that answers the other session's list.
// MUTATION: leave the policy out of rowKey in policyRowsLocked.
func TestShowRowsPerPolicy(t *testing.T) {
	const named = pluginName + ":AS-TWO"
	plug := configured(twoSets(t), map[string]any{"peer": map[string]any{
		"one":   testPeer(addressOne, "65001", "AS-ONE", pluginName),
		"two":   testPeer(addressTwo, "65001", "AS-TWO", pluginName),
		"three": testPeer("192.0.2.3", "65001", "AS-ONE", pluginName),
		"four":  testPeer("192.0.2.4", "65002", "", named),
		"five":  testPeer("192.0.2.5", "65003", "", named),
		"six":   optedOutPeer("192.0.2.6", "65001", pluginName),
	}})
	out := shownRow{ASN: 65001, Filter: pluginName, Status: "opted-out", Peers: []string{"six"}}
	one := shownRow{ASN: 65001, Filter: pluginName, ASSet: "AS-ONE", SelectedBy: "peer", Status: "ok", Peers: []string{"one", "three"}}
	two := shownRow{ASN: 65001, Filter: pluginName, ASSet: "AS-TWO", SelectedBy: "peer", Status: "ok", Peers: []string{"two"}}
	four := shownRow{ASN: 65002, Filter: named, ASSet: "AS-TWO", SelectedBy: "filter", Status: "ok", Peers: []string{"four"}}
	five := shownRow{ASN: 65003, Filter: named, ASSet: "AS-TWO", SelectedBy: "filter", Status: "ok", Peers: []string{"five"}}

	assert.Equal(t, []shownRow{out, one, two, four, five}, shownRows(t, plug))
	assert.Equal(t, []shownRow{out, one, two}, shownRows(t, plug, limitTo(limitKeyASN, "65001")))
	assert.Equal(t, []shownRow{two}, shownRows(t, plug, limitTo(limitKeyPeer, "two")))
	assert.Equal(t, []shownRow{two}, shownRows(t, plug, limitTo(limitKeyPeer, addressTwo)))
	assert.Empty(t, shownRows(t, plug, limitTo(limitKeyASN, "65002"), limitTo(limitKeyPeer, "two")))

	_, answer, err := plug.handleCommandWithPipes(cmdShowIRR, nil, []sdk.PipeOperation{
		limitTo(limitKeyPeer, "two"), {Name: pipeOpGet, Args: []string{branchPrefixes}},
	})
	require.NoError(t, err)
	assert.Contains(t, string(rawAnswer(t, answer)), `"`+prefixTwo+`"`)
	assert.NotContains(t, string(rawAnswer(t, answer)), prefixOne)

	_, answer, err = plug.handleCommandWithPipes(cmdShowIRR, nil, []sdk.PipeOperation{{Name: pipeOpSummary}})
	require.NoError(t, err)
	var counts map[string]int
	require.NoError(t, json.Unmarshal(rawAnswer(t, answer), &counts))
	assert.Equal(t, map[string]int{
		"total-asns": 3, "total-policies": 5, "ok": 4, "pending": 0, "error": 0, "opted-out": 1,
		"total-ipv4-prefixes": 4, "total-ipv6-prefixes": 0,
	}, counts)
}

// VALIDATES: AC-24, AC-14 -- the check answers for the peer asked about: which
// filter, AS-SET and selection decided, the matching entry, and each reason. With
// two references the first that refuses is described, else the first.
// PREVENTS: the check answering from another session of the same AS number.
// MUTATION: drop the loop over the later policies in showIRRCheck.
func TestCheckAnswersThePeersPolicy(t *testing.T) {
	const named = pluginName + ":AS-TWO"
	state := twoSets(t)
	state.storeList(t, "AS-BAD", prefixOne)
	damaged := 0
	for key, value := range state.values {
		if strings.HasPrefix(key, "meta/irr-data/") && strings.Contains(strings.ToUpper(key), "/AS-BAD/") {
			value[len(value)-1] ^= 0xff
			damaged++
		}
	}
	require.Equal(t, 1, damaged)
	plug := configured(state, map[string]any{"peer": map[string]any{
		"one":     testPeer(addressOne, "65001", "AS-ONE", pluginName),
		"two":     testPeer(addressTwo, "65001", "AS-TWO", pluginName),
		"both":    testPeer("192.0.2.3", "65001", "AS-ONE", pluginName, named),
		"waiting": testPeer("192.0.2.4", "65001", "AS-ABSENT", pluginName),
		"broken":  testPeer("192.0.2.5", "65001", "AS-BAD", pluginName),
		"out":     optedOutPeer("192.0.2.6", "65001", pluginName),
	}})
	answer := func(filter, asSet, by, reason string) shownCheck {
		return shownCheck{ASN: 65001, Filter: filter, ASSet: asSet, SelectedBy: by, Reason: reason}
	}
	for _, tc := range []struct {
		peer, prefix string
		want         shownCheck
	}{
		{"one", prefixTwo, answer(pluginName, "AS-ONE", "peer", checkNotInList)},
		{"two", prefixOne, answer(pluginName, "AS-TWO", "peer", checkNotInList)},
		{"both", prefixOne, answer(named, "AS-TWO", "filter", checkNotInList)},
		{"both", prefixTwo, answer(pluginName, "AS-ONE", "peer", checkNotInList)},
		{"waiting", prefixOne, answer(pluginName, "AS-ABSENT", "peer", checkNoList)},
		{"broken", prefixOne, answer(pluginName, "AS-BAD", "peer", checkUnreadable)},
	} {
		assert.Equal(t, tc.want, checked(t, plug, tc.peer, tc.prefix), "%s %s", tc.peer, tc.prefix)
	}
	accepted := checked(t, plug, addressOne, prefixOne)
	assert.True(t, accepted.Accepted)
	assert.Equal(t, "AS-ONE", accepted.ASSet)
	assert.NotEmpty(t, accepted.MatchedEntry)
	assert.Empty(t, accepted.Reason)
	assert.Equal(t, shownCheck{ASN: 65001, Filter: pluginName, Accepted: true, Reason: checkOptedOut}, checked(t, plug, "out", prefixOne))
}

// requireSelection requires the one row of `show bgp irr` and the check of
// testPeerName to name asSet, the way it was selected, and to enforce it.
func requireSelection(t *testing.T, plug *irrPlugin, asSet, by string) {
	t.Helper()
	assert.Equal(t, []shownRow{{
		ASN: boundASN, Filter: pluginName, ASSet: asSet, SelectedBy: by, Status: "ok", Peers: []string{testPeerName},
	}}, shownRows(t, plug))
	answer := checked(t, plug, testPeerName, prefixOne)
	assert.Equal(t, asSet, answer.ASSet)
	assert.Equal(t, by, answer.SelectedBy)
	assert.True(t, answer.Accepted)
}

// VALIDATES: AC-8 -- while PeeringDB has not answered, the set of the AS number
// itself is enforced and both `show bgp irr` and the check say selected-by
// unconfirmed. The answer that comes later replaces it, whether it names another
// set or confirms that the AS registers none.
// PREVENTS: an operator reading a fallback as PeeringDB's answer, and the word
// staying after PeeringDB answered with the same list.
func TestUnconfirmedBindingIsShownUntilPeeringDBAnswers(t *testing.T) {
	for _, tc := range []struct{ name, asSet, by string }{
		{"another set", "AS-TEST", "peeringdb"},
		{"no registered set", "AS65001", "as-number"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := newFakeConsumerState()
			state.bindUnconfirmed(t)
			state.storeList(t, "AS65001", prefixOne)
			plug := storedPlugin(state, map[uint32]string{boundASN: ""})
			readStored(plug)
			requireSelection(t, plug, "AS65001", "unconfirmed")

			state.bind(t, tc.asSet)
			deliver(plug, state.storeList(t, tc.asSet, prefixOne))
			requireSelection(t, plug, tc.asSet, tc.by)
		})
	}
}

// rangedPlugin follows one member of each of two listen ranges, beside a
// configured peer of AS 65001. Range "open" names no set, so a member's AS number
// chooses it; range "customers" names AS-TWO. PeeringDB bound AS 65001 to AS-ONE.
func rangedPlugin(t *testing.T) *irrPlugin {
	t.Helper()
	state := twoSets(t)
	state.bind(t, "AS-ONE")
	plug := configured(state, map[string]any{
		"peer":  map[string]any{"fixed": testPeer(addressOne, "65001", "", pluginName)},
		"group": map[string]any{"open": listenRange(""), "customers": listenRange("AS-TWO")},
	})
	follow(plug, "198.51.100.9", "open", 65001)
	follow(plug, "198.51.100.10", "customers", 65010)
	return plug
}

// VALIDATES: AC-22, AC-23 -- a followed member of a listen range is in the rows
// with the AS number of its OPEN and its group's policy, sharing the row of a
// configured peer that enforces the same policy, and both limits find it.
// PREVENTS: an operator seeing configured peers only, so a filtered member of a
// route server has no row at all.
// MUTATION: leave plug.members out of sessionsLocked.
func TestShowRowsHoldListenRangeMembers(t *testing.T) {
	plug := rangedPlugin(t)
	follow(plug, "198.51.100.11", "open", 65011)
	follow(plug, "198.51.100.12", "removed", 65012)
	shared := shownRow{
		ASN: 65001, Filter: pluginName, ASSet: "AS-ONE", SelectedBy: "peeringdb", Status: "ok",
		Peers: []string{"fixed", "dyn-198.51.100.9"},
	}
	customer := shownRow{
		ASN: 65010, Filter: pluginName, ASSet: "AS-TWO", SelectedBy: "group", Status: "ok",
		Peers: []string{"dyn-198.51.100.10"},
	}
	unread := shownRow{ASN: 65011, Filter: pluginName, Status: "pending", Peers: []string{"dyn-198.51.100.11"}}
	assert.Equal(t, []shownRow{shared, customer, unread}, shownRows(t, plug))
	assert.Equal(t, []shownRow{customer}, shownRows(t, plug, limitTo(limitKeyASN, "65010")))
	assert.Equal(t, []shownRow{customer}, shownRows(t, plug, limitTo(limitKeyPeer, "dyn-198.51.100.10")))
	assert.Equal(t, []shownRow{customer}, shownRows(t, plug, limitTo(limitKeyPeer, "198.51.100.10")))
}

// VALIDATES: AC-22, AC-24, AC-32 -- the check answers for a followed member by name
// and by address, from its group's policy and its own AS number; and once the
// filter follows a member of another AS from that address, the rows and the check
// answer for the new AS alone.
// METHOD: the second half records both members as the product does, by judging an
// UPDATE of each and running the worker's promotion.
// PREVENTS: an operator shown the list of the AS that held the address before.
// MUTATION: skip the maps.DeleteFunc in memberWatch.promote.
func TestCheckAnswersForAListenRangeMember(t *testing.T) {
	plug := rangedPlugin(t)
	for _, selector := range []string{"dyn-198.51.100.10", "198.51.100.10"} {
		accepted := checked(t, plug, selector, prefixTwo)
		assert.True(t, accepted.Accepted, selector)
		assert.Equal(t, uint32(65010), accepted.ASN)
		assert.Equal(t, "group", accepted.SelectedBy)
		assert.Equal(t, checkNotInList, checked(t, plug, selector, prefixOne).Reason)
	}

	const address = "198.51.100.20"
	state := twoSets(t)
	bindTo(t, state, 65010, "AS-ONE")
	bindTo(t, state, 65020, "AS-TWO")
	ix := rangeOn(t, state, ranges(map[string]map[string]any{"ix": listenRange("")}))
	for _, met := range []struct {
		asn               uint32
		asSet, own, other string
	}{
		{65010, "AS-ONE", prefixOne, prefixTwo},
		{65020, "AS-TWO", prefixTwo, prefixOne},
	} {
		member := memberAt(address, met.asn)
		require.Equal(t, sdk.FilterReject, ix.announces(member, met.own), "no list of AS %d is followed yet", met.asn)
		ix.promote()

		row := shownRow{ASN: met.asn, Filter: pluginName, ASSet: met.asSet, SelectedBy: "peeringdb", Status: "ok", Peers: []string{member.name}}
		assert.Equal(t, []shownRow{row}, shownRows(t, ix.plug))
		refused := shownCheck{ASN: met.asn, Filter: pluginName, ASSet: met.asSet, SelectedBy: "peeringdb", Reason: checkNotInList}
		for _, selector := range []string{member.name, address} {
			assert.Equal(t, []shownRow{row}, shownRows(t, ix.plug, limitTo(limitKeyPeer, selector)), selector)
			accepted := checked(t, ix.plug, selector, met.own)
			assert.True(t, accepted.Accepted, selector)
			assert.Equal(t, met.asn, accepted.ASN, selector)
			assert.Equal(t, refused, checked(t, ix.plug, selector, met.other), selector)
		}
	}
}

func refusalOf(t *testing.T, err error) *opererr.Error {
	t.Helper()
	require.Error(t, err)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "%v is no operator error", err)
	return refusal
}

// VALIDATES: AC-23, AC-24. One AS has two sessions whose names differ only
// in case, beside exact unenrolled peers (both with and without a remote AS).
// A unique name still accepts another case.
// PREVENTS: exact unenrolled names reporting false ambiguity or borrowing an
// enrolled peer's policy, and case-folded lookups silently picking one of two
// colliding peer spellings.
// MUTATION: use strings.EqualFold in the exact comparison in sessionSelected,
// or omit PeerNames from parseIRRConfig.
func TestIRRPeerSelectorUsesTheExactSession(t *testing.T) {
	incompletePeer := map[string]any{
		"connection": map[string]any{"remote": map[string]any{"ip": "192.0.2.7"}},
	}
	plug := configured(twoSets(t), map[string]any{"peer": map[string]any{
		"EDGE":  testPeer(addressOne, "65001", "AS-ONE", pluginName),
		"edge":  testPeer(addressTwo, "65001", "AS-TWO", pluginName),
		"Edge":  testPeer("192.0.2.6", "65001", ""),
		"West":  testPeer("2001:db8::3", "65002", "AS-TWO", pluginName),
		"NORTH": testPeer("192.0.2.4", "65003", "AS-ONE", pluginName),
		"north": testPeer("192.0.2.5", "65003", ""),
		"SOUTH": testPeer("192.0.2.8", "65004", "AS-ONE", pluginName),
		"south": incompletePeer,
	}})
	for _, tc := range []struct{ selector, peer, set, own, other string }{
		{"edge", "edge", "AS-TWO", prefixTwo, prefixOne},
		{"EDGE", "EDGE", "AS-ONE", prefixOne, prefixTwo},
		{addressTwo, "edge", "AS-TWO", prefixTwo, prefixOne},
		{"west", "West", "AS-TWO", prefixTwo, prefixOne},
		{"2001:0DB8:0:0::3", "West", "AS-TWO", prefixTwo, prefixOne},
	} {
		rows := shownRows(t, plug, limitTo(limitKeyPeer, tc.selector))
		require.Len(t, rows, 1, tc.selector)
		assert.Equal(t, []string{tc.peer}, rows[0].Peers, tc.selector)
		assert.Equal(t, tc.set, rows[0].ASSet, tc.selector)
		statusData := statusOf(t, plug, limitTo(limitKeyPeer, tc.selector))
		assert.Equal(t, 1, statusData.TotalPolicies, tc.selector)
		require.Len(t, statusData.Entries, 1, tc.selector)
		assert.Equal(t, []string{tc.peer}, statusData.Entries[0].Peers, tc.selector)
		answer := checked(t, plug, tc.selector, tc.own)
		assert.Equal(t, tc.set, answer.ASSet, tc.selector)
		assert.True(t, answer.Accepted, tc.selector)
		assert.Equal(t, checkNotInList, checked(t, plug, tc.selector, tc.other).Reason, tc.selector)
	}
	// Exact configured names with no IRR policy (including Edge alongside EDGE
	// and edge, and south with no remote-as) must be refused as not found, never
	// as ambiguous and never borrowing another peer's list.
	for _, selector := range []string{"Edge", "north", "south"} {
		_, _, checkErr := plug.handleCommand(cmdShowIRRCheck, []string{selector, prefixOne})
		_, _, limitErr := plug.handleCommandWithPipes(cmdShowIRR, nil, []sdk.PipeOperation{
			limitTo(limitKeyPeer, "West"), limitTo(limitKeyPeer, selector),
		})
		for _, err := range []error{checkErr, limitErr} {
			refusal := refusalOf(t, err)
			assert.Contains(t, refusal.Problem(), selector)
			assert.NotContains(t, refusal.Problem(), "ambiguous")
		}
	}
	// Case-folded spellings that match two configured names (two enrolled, or one
	// enrolled and one unenrolled / incomplete) must be refused as ambiguous.
	for _, tc := range []struct{ selector, first, second string }{
		{"eDgE", "EDGE", "edge"},
		{"North", "NORTH", "north"},
		{"South", "SOUTH", "south"},
	} {
		_, _, checkErr := plug.handleCommand(cmdShowIRRCheck, []string{tc.selector, prefixOne})
		_, _, limitErr := plug.handleCommandWithPipes(cmdShowIRR, nil, []sdk.PipeOperation{
			limitTo(limitKeyPeer, "West"), limitTo(limitKeyPeer, tc.selector),
		})
		for _, err := range []error{checkErr, limitErr} {
			refusal := refusalOf(t, err)
			assert.Contains(t, refusal.Problem(), tc.selector)
			assert.Contains(t, refusal.Problem(), "ambiguous")
			assert.Contains(t, err.Error(), tc.first)
			assert.Contains(t, err.Error(), tc.second)
			assert.Equal(t, cmdShowIRR, refusal.Fix())
		}
	}
}

// VALIDATES: AC-24 -- each refusal of `show bgp irr check` ends with a command
// this plugin answers, run here as written.
// PREVENTS: the help telling the operator to type `check peer <peer> prefix
// <prefix>`, which the command itself refuses.
// MUTATION: put the words peer and prefix back in checkExample.
func TestCheckRefusalsNameACommandThatRuns(t *testing.T) {
	plug := configured(twoSets(t), twoSetsOneASN())
	for _, args := range [][]string{
		nil,
		{"one"},
		{"peer", "one", "prefix", prefixOne},
		{"one", "nonsense"},
		{"nobody", "nonsense"},
		{"nobody", prefixOne},
	} {
		_, _, err := plug.handleCommand(cmdShowIRRCheck, args)
		fix := refusalOf(t, err).Fix()
		typed, isCheck := strings.CutPrefix(fix, cmdShowIRRCheck+" ")
		if !isCheck {
			assert.Equal(t, cmdShowIRR, fix, "%v", args)
			continue
		}
		_, _, err = plug.handleCommand(cmdShowIRRCheck, strings.Fields(typed))
		assert.NoError(t, err, "%v is refused with the fix %q, which is refused too", args, fix)
	}

	_, _, err := (&irrPlugin{}).handleCommand(cmdShowIRRCheck, nil)
	assert.Equal(t, cmdShowIRR, refusalOf(t, err).Fix(), "with no IRR policy there is no peer to check")
}

// VALIDATES: the declared examples of `show bgp irr check`, which the command
// catalog prints, have the form the command takes: a peer, then a prefix.
// PREVENTS: a published example that is refused as typed.
// MUTATION: write the example as `check peer 192.0.2.1 prefix 198.51.100.0/24`.
func TestDeclaredCheckExamplesHaveTheFormTheCommandTakes(t *testing.T) {
	examples := 0
	for _, decl := range commandDecls() {
		if decl.Name != cmdShowIRRCheck {
			continue
		}
		for _, example := range decl.Examples {
			examples++
			words := strings.Fields(strings.TrimPrefix(example.Command, cmdShowIRRCheck))
			if !assert.Len(t, words, 2, example.Command) {
				continue
			}
			_, err := netip.ParsePrefix(words[1])
			assert.NoError(t, err, example.Command)
		}
	}
	assert.NotZero(t, examples)
}

// VALIDATES: the list of a set a listen range names is reported by doctor while
// no member is followed, when it is missing and when it cannot be read, naming
// the range and the command that fetches it; once a member is followed its row
// has the problem, and doctor names the member.
// PREVENTS: a listen range whose list is unreadable with nothing saying so until
// a member has its routes rejected.
// MUTATION: leave cfg.Groups out of judgedListsLocked.
func TestDoctorReportsTheListOfAnIdleListenRange(t *testing.T) {
	state := newFakeConsumerState()
	plug := configured(state, map[string]any{"group": map[string]any{"customers": listenRange("AS-TWO")}})
	findings := findingsOf(t, plug)
	require.Len(t, findings, 1)
	assert.Equal(t, codeIRRListMissing, findings[0].Code)
	for _, want := range []string{"AS-TWO", "listen range customers", "rejected"} {
		assert.Contains(t, findings[0].Message, want)
	}

	notice := state.storeList(t, "AS-TWO", prefixTwo)
	state.mu.Lock()
	for key, value := range state.values {
		if strings.HasPrefix(key, "meta/irr-data/") {
			value[len(value)-1] ^= 0xff
		}
	}
	state.mu.Unlock()
	deliver(plug, notice)
	unreadable := func() sdk.DoctorCheckDiagnostic {
		t.Helper()
		for _, finding := range findingsOf(t, plug) {
			if finding.Code == codeIRRStoredCopyUnreadable {
				return finding
			}
		}
		t.Fatalf("no finding %s", codeIRRStoredCopyUnreadable)
		return sdk.DoctorCheckDiagnostic{}
	}
	assert.Contains(t, unreadable().Message, "listen range customers")
	assert.Equal(t, "update irr as-set AS-TWO", unreadable().Fix)

	name := follow(plug, "198.51.100.10", "customers", 65010)
	assert.Contains(t, unreadable().Message, name)
	assert.Contains(t, unreadable().Message, "AS65010")
	assert.NotContains(t, unreadable().Message, "listen range")

	deliver(plug, state.storeList(t, "AS-TWO", prefixTwo+" "+prefixOne))
	assert.Empty(t, findingsOf(t, plug))
}

// VALIDATES: AC-39 (the doctor side) -- while the filter refuses members because
// it follows memberMax of them, doctor says so under a registered code the check
// declares, with the bound, the count and the effect; with room again it is quiet.
// PREVENTS: members rejected whole with nothing but one log line to say why.
// MUTATION: answer false from membersFullFinding.
func TestDoctorReportsAFullMemberTable(t *testing.T) {
	plug := &irrPlugin{}
	assert.Empty(t, findingsOf(t, plug))

	plug.memberRefused.Store(3)
	findings := findingsOf(t, plug)
	require.Len(t, findings, 1)
	assert.Equal(t, codeIRRMembersFull, findings[0].Code)
	assert.Equal(t, string(diagnostic.SeverityError), findings[0].Severity)
	for _, want := range []string{"4096", "refused 3", "rejected"} {
		assert.Contains(t, findings[0].Message, want)
	}
	assert.NotEmpty(t, findings[0].Fix)
	assert.NotNil(t, diagnostic.Lookup(codeIRRMembersFull))
	assert.True(t, slices.Contains(storedCopyCheckDecl.Codes, codeIRRMembersFull))

	plug.memberRefused.Store(0)
	assert.Empty(t, findingsOf(t, plug))
}
