// Design: docs/architecture/bgp/filter-irr.md -- one row per policy, for show bgp irr, its check and doctor
// Related: command.go -- the commands and pipes that answer these rows
// Related: doctor.go -- the findings written from the same rows

package filter_irr

import (
	"cmp"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// enforcingSession is one session that has an IRR policy: a configured peer, or
// a member of a listen range the filter follows.
type enforcingSession struct {
	name     string
	address  netip.Addr // invalid for a peer whose configuration states none
	asn      uint32
	policies []irrPolicy // never empty
}

// sessionsForLocked answers every session with an IRR policy in inst: the
// configured peers by name, then the members by name. The caller MUST hold plug.mu.
func (plug *irrPlugin) sessionsForLocked(inst *irrInstanceState) []enforcingSession {
	if inst == nil {
		return nil
	}
	if inst.config == nil {
		return nil
	}
	byName := func(a, b enforcingSession) int { return strings.Compare(a.name, b.name) }
	sessions := make([]enforcingSession, 0, len(inst.config.Peers)+len(inst.members))
	for i := range inst.config.Peers {
		peer := &inst.config.Peers[i]
		if len(peer.Policies) == 0 {
			continue
		}
		sessions = append(sessions, enforcingSession{
			name: peer.PeerAddr, address: peer.RemoteIP, asn: peer.RemoteASN, policies: peer.Policies,
		})
	}
	slices.SortFunc(sessions, byName)
	configured := len(sessions)

	ranges := make(map[string][]irrPolicy, len(inst.config.Groups))
	for i := range inst.config.Groups {
		ranges[inst.config.Groups[i].Name] = inst.config.Groups[i].Policies
	}
	stated := make(map[netip.Addr]struct{}, len(inst.config.Peers))
	for i := range inst.config.Peers {
		stated[inst.config.Peers[i].RemoteIP] = struct{}{}
	}
	for member, address := range inst.members {
		if _, configured := stated[address]; configured {
			continue // a commit gave the address to a configured peer, so the member left
		}
		policies := ranges[member.group]
		if len(policies) == 0 {
			continue // the configuration has no such listen range any more
		}
		sessions = append(sessions, enforcingSession{
			name: member.name, address: address, asn: member.asn, policies: policies,
		})
	}
	slices.SortFunc(sessions[configured:], byName)
	return sessions
}

// errIRRPeerNotFound reports that a selector did not match any enrolled IRR peer.
var errIRRPeerNotFound = errors.New("peer not found in IRR state")

// sessionSelected looks up an exact enrolled name, then an exact configured
// peer name (returning errIRRPeerNotFound so an unenrolled or incomplete peer
// never borrows another peer's list or triggers a false ambiguity error), then
// an enrolled peer's address. A different case is accepted only when it
// identifies one peer across all enrolled sessions and configured peer names.
// The caller MUST hold plug.mu for reading.
func (plug *irrPlugin) sessionSelected(sessions []enforcingSession, selector string) (*enforcingSession, error) {
	return plug.sessionSelectedForLocked(&plug.irrInstanceState, sessions, selector)
}

func (plug *irrPlugin) sessionSelectedForLocked(inst *irrInstanceState, sessions []enforcingSession, selector string) (*enforcingSession, error) {
	for i := range sessions {
		if sessions[i].name == selector {
			return &sessions[i], nil
		}
	}
	if inst != nil && inst.config != nil {
		if _, exists := slices.BinarySearch(inst.config.PeerNames, selector); exists {
			return nil, errIRRPeerNotFound
		}
	}
	if address, err := netip.ParseAddr(selector); err == nil {
		for i := range sessions {
			if sessions[i].address == address {
				return &sessions[i], nil
			}
		}
	}
	var match *enforcingSession
	for i := range sessions {
		if !strings.EqualFold(sessions[i].name, selector) {
			continue
		}
		if match != nil {
			return nil, ambiguousPeerError(selector, match.name, sessions[i].name)
		}
		match = &sessions[i]
	}
	if match == nil {
		return nil, errIRRPeerNotFound
	}
	// A configured peer with no IRR policy or no remote AS still owns its name.
	// A case-folded selector must never silently pick another peer's list.
	if inst != nil && inst.config != nil {
		for _, name := range inst.config.PeerNames {
			if name == match.name {
				continue
			}
			if strings.EqualFold(name, selector) {
				return nil, ambiguousPeerError(selector, match.name, name)
			}
		}
	}
	return match, nil
}

func ambiguousPeerError(selector, first, second string) error {
	var problem, why textbuf.Buffer
	problem.Str("ambiguous IRR peer ").Quoted(selector[:min(len(selector), irrEchoMax)])
	why.Str("both ").Quoted(first).Str(" and ").Quoted(second).
		Str(" match when case is ignored. Type the exact peer name or its address")
	return opererr.New(problem.String(), why.String(), cmdShowIRR)
}

// sessionNames names the sessions, in their order.
func sessionNames(sessions []enforcingSession) []string {
	names := make([]string, len(sessions))
	for i := range sessions {
		names[i] = sessions[i].name
	}
	return names
}

// policyRow is one row of `show bgp irr`: the sessions of one AS number that
// enforce one set under one reference, chosen the same way.
type policyRow struct {
	asn    uint32
	policy irrPolicy
	state  *datasetState // nil for an opted-out policy, which has no list
	peers  []string      // the configured peers by name, then the members by name
}

// policyRowsForLocked builds the rows of every session in inst, sorted by AS
// number, reference and set. The caller MUST hold plug.mu, and MUST NOT use a
// row after releasing it: its state is the live one.
func (plug *irrPlugin) policyRowsForLocked(inst *irrInstanceState) []policyRow {
	return plug.rowsOfLocked(plug.sessionsForLocked(inst))
}

// rowsOfLocked builds the rows of sessions, which sessionsLocked answered. It is
// the one producer of rows, and its caller has the obligations of
// policyRowsLocked.
func (plug *irrPlugin) rowsOfLocked(sessions []enforcingSession) []policyRow {
	type rowKey struct {
		asn    uint32
		policy irrPolicy
	}
	position := make(map[rowKey]int)
	var rows []policyRow
	for i := range sessions {
		from := &sessions[i]
		for _, policy := range from.policies {
			key := rowKey{asn: from.asn, policy: policy}
			at, exists := position[key]
			if !exists {
				at = len(rows)
				position[key] = at
				rows = append(rows, policyRow{asn: from.asn, policy: policy, state: plug.stateOfLocked(policy, from.asn)})
			}
			rows[at].peers = append(rows[at].peers, from.name)
		}
	}
	slices.SortFunc(rows, func(a, b policyRow) int {
		return cmp.Or(
			cmp.Compare(a.asn, b.asn),
			strings.Compare(a.policy.reference, b.policy.reference),
			strings.Compare(a.policy.asSet, b.policy.asSet),
			cmp.Compare(a.policy.selected, b.policy.selected),
		)
	})
	return rows
}

// stateOfLocked answers the list behind policy on a session of AS number asn,
// nil for an opted-out policy, which has none. A list the filter does not follow
// yet is answered as one nobody has read: there is none, and the session's
// routes are rejected. The caller MUST hold plug.mu.
func (plug *irrPlugin) stateOfLocked(policy irrPolicy, asn uint32) *datasetState {
	if policy.optedOut() {
		return nil
	}
	ref := policy.dataset(asn)
	if state, followed := plug.datasets[ref]; followed {
		return state
	}
	return newDatasetState(ref)
}

// asSet is the set the row enforces, empty while PeeringDB has not been asked
// and for an opted-out row.
func (row *policyRow) asSet() string {
	if row.state == nil {
		return ""
	}
	return row.state.asSet
}

// The values of the `selected-by` field of a row and of a check.
const (
	selectedByPeer        = "peer"
	selectedByGroup       = "group"
	selectedByFilter      = "filter"
	selectedByUnconfirmed = "unconfirmed"
	selectedByASNumber    = "as-number"
	selectedByPeeringDB   = "peeringdb"
)

// selectedBy names how the row's set was chosen, empty when none was: an
// opted-out row, and an AS number no binding is stored for yet.
func selectedBy(policy irrPolicy, state *datasetState) string {
	switch policy.selected {
	case selectionPeer:
		return selectedByPeer
	case selectionGroup:
		return selectedByGroup
	case selectionFilter:
		return selectedByFilter
	case selectionDiscovered:
		if state.asSet == "" {
			return ""
		}
		if state.unconfirmed {
			return selectedByUnconfirmed
		}
		if state.asSet == asNumberName(state.ref.asn) {
			return selectedByASNumber
		}
		return selectedByPeeringDB
	case selectionOptedOut:
		return ""
	case selectionUnspecified:
		panic("BUG: filter_irr: a policy with no selection")
	}
	panic("BUG: filter_irr: unhandled selection")
}

// The values of the `status` field of a row.
const (
	rowStatusOK       = "ok"
	rowStatusPending  = "pending"
	rowStatusError    = "error"
	rowStatusOptedOut = "opted-out"
)

func (row *policyRow) status() string {
	if row.state == nil {
		return rowStatusOptedOut
	}
	if row.state.problem() != "" {
		return rowStatusError
	}
	if row.state.hasPrefixes() {
		return rowStatusOK
	}
	return rowStatusPending
}

// reason says why no route is filtered by the row, empty when one is.
func (row *policyRow) reason() string {
	if row.state == nil {
		return "session irr enabled false takes these peers out of IRR filtering, so the filter accepts all their routes"
	}
	if !row.policy.enforced() {
		return "no import filter of these peers names bgp-filter-irr, so the list is fetched and no route is filtered by it"
	}
	return ""
}

// matchedRowsLocked answers the rows filter selects. The caller MUST hold
// plug.mu and pass the exact names resolved by unenrolledPeerRefusal.
func (plug *irrPlugin) matchedRowsLocked(filter irrLimitFilter) []policyRow {
	return plug.matchedRowsForLocked(&plug.irrInstanceState, filter)
}

func (plug *irrPlugin) matchedRowsForLocked(inst *irrInstanceState, filter irrLimitFilter) []policyRow {
	return slices.DeleteFunc(plug.policyRowsForLocked(inst), func(row policyRow) bool {
		if len(filter.asns) > 0 && !slices.Contains(filter.asns, row.asn) {
			return true
		}
		if len(filter.peers) == 0 {
			return false
		}
		return !slices.ContainsFunc(filter.peers, func(name string) bool { return slices.Contains(row.peers, name) })
	})
}

func (plug *irrPlugin) renderIRREntries(filter irrLimitFilter, includePrefixes bool) (string, any, error) {
	return plug.renderIRREntriesInInstance("", filter, includePrefixes)
}

func (plug *irrPlugin) renderIRREntriesInInstance(networkInstance string, filter irrLimitFilter, includePrefixes bool) (string, any, error) {
	plug.mu.RLock()
	defer plug.mu.RUnlock()

	inst := plug.instanceStateLocked(networkInstance)
	b := textbuf.Get()
	defer b.Release()
	b.Str(`{"entries":[`)
	appendIRREntries(b, plug.matchedRowsForLocked(inst, filter), includePrefixes)
	b.Str(`]}`)
	return statusDone, json.RawMessage(b.String()), nil
}

func (plug *irrPlugin) renderIRRStatusInInstance(networkInstance string, filter irrLimitFilter, compact bool) (string, any, error) {
	plug.mu.RLock()
	defer plug.mu.RUnlock()

	inst := plug.instanceStateLocked(networkInstance)
	rows := plug.matchedRowsForLocked(inst, filter)
	numbers := make(map[uint32]struct{}, len(rows))
	counts := make(map[string]int, 4)
	var v4Total, v6Total int
	for i := range rows {
		row := &rows[i]
		numbers[row.asn] = struct{}{}
		counts[row.status()]++
		if row.state != nil {
			v4Total += row.state.v4Count
			v6Total += row.state.v6Count
		}
	}

	b := textbuf.Get()
	defer b.Release()
	b.Str(`{"total-asns":`).Int(int64(len(numbers)))
	b.Str(`,"total-policies":`).Int(int64(len(rows)))
	b.Str(`,"ok":`).Int(int64(counts[rowStatusOK]))
	b.Str(`,"pending":`).Int(int64(counts[rowStatusPending]))
	b.Str(`,"error":`).Int(int64(counts[rowStatusError]))
	b.Str(`,"opted-out":`).Int(int64(counts[rowStatusOptedOut]))
	b.Str(`,"total-ipv4-prefixes":`).Int(int64(v4Total))
	b.Str(`,"total-ipv6-prefixes":`).Int(int64(v6Total))
	if !compact {
		b.Str(`,"entries":[`)
		appendIRREntries(b, rows, false)
		b.Byte(']')
	}
	b.Byte('}')
	return statusDone, json.RawMessage(b.String()), nil
}

func appendIRREntries(b *textbuf.Buffer, rows []policyRow, includePrefixes bool) {
	for i := range rows {
		row := &rows[i]
		if i > 0 {
			b.Byte(',')
		}
		// The AS number is a row an operator reads, so it carries the notation
		// bgp/as-notation selected (asn.AppendJSON states the rule).
		b.Str(`{"asn":`).Str(asn.JSONValue(row.asn))
		b.Str(`,"filter":`).Quoted(row.policy.written())
		b.Str(`,"as-set":`).Quoted(row.asSet())
		if by := selectedBy(row.policy, row.state); by != "" {
			b.Str(`,"selected-by":`).Quoted(by)
		}
		b.Str(`,"status":`).Quoted(row.status())
		if reason := row.reason(); reason != "" {
			b.Str(`,"reason":`).Quoted(reason)
		}
		var stored storedCopy
		if row.state != nil {
			stored = row.state.storedCopy
			if problem := row.state.problem(); problem != "" {
				b.Str(`,"error":`).Quoted(problem)
			}
		}
		b.Str(`,"ipv4-count":`).Int(int64(stored.v4Count))
		b.Str(`,"ipv6-count":`).Int(int64(stored.v6Count))
		if stored.list != nil {
			b.Str(`,"server":`).Quoted(stored.pointer.Server)
			b.Str(`,"generation":`).Uint32(stored.pointer.Generation)
			writeShowTime(b, "checked-at", stored.checkedAt)
			writeShowTime(b, "refreshed-at", stored.refreshedAt)
		}
		b.Str(`,"peers":[`)
		for j, name := range row.peers {
			if j > 0 {
				b.Byte(',')
			}
			b.Quoted(name)
		}
		b.Byte(']')
		if includePrefixes {
			b.Str(`,"prefixes":[`)
			if stored.list != nil {
				for j, e := range stored.list.entries {
					if j > 0 {
						b.Byte(',')
					}
					b.Byte('"').Str(e.prefix.String()).Byte('"')
				}
			}
			b.Byte(']')
		}
		b.Byte('}')
	}
}

func (plug *irrPlugin) renderIRRPrefixes(filter irrLimitFilter) (string, any, error) {
	return plug.renderIRRPrefixesInInstance("", filter)
}

func (plug *irrPlugin) renderIRRPrefixesInInstance(networkInstance string, filter irrLimitFilter) (string, any, error) {
	plug.mu.RLock()
	defer plug.mu.RUnlock()

	inst := plug.instanceStateLocked(networkInstance)
	b := textbuf.Get()
	defer b.Release()
	b.Str(`{"prefixes":[`)
	written := 0
	for _, row := range plug.matchedRowsForLocked(inst, filter) {
		if row.state == nil {
			continue
		}
		if row.state.list == nil {
			continue
		}
		for _, e := range row.state.list.entries {
			if written > 0 {
				b.Byte(',')
			}
			written++
			b.Str(`{"asn":`).Str(asn.JSONValue(row.asn))
			b.Str(`,"as-set":`).Quoted(row.asSet())
			b.Str(`,"prefix":"`).Str(e.prefix.String()).Byte('"')
			b.Str(`,"ge":`).Uint8(e.ge)
			b.Str(`,"le":`).Uint8(e.le)
			b.Byte('}')
		}
	}
	b.Str(`]}`)
	return statusDone, json.RawMessage(b.String()), nil
}

// The values of the `reason` field of `show bgp irr check`. Absent for a prefix
// a list admits.
const (
	checkNotInList  = "not-in-list"
	checkNoList     = "no-list-yet"
	checkUnreadable = "list-unreadable"
	checkOptedOut   = "opted-out"
)

// checkPrefixExample is the prefix the refusals of the check show.
const checkPrefixExample = "198.51.100.0/24"

// checkExample is a `show bgp irr check` line that runs: for the session typed
// when it has an IRR policy, else for the first that has one. An ambiguous
// name or an empty enrollment sends the operator to the list of peers.
// The caller MUST hold plug.mu for reading.
func (plug *irrPlugin) checkExample(sessions []enforcingSession, typed string) string {
	return plug.checkExampleForLocked(&plug.irrInstanceState, sessions, typed)
}

func (plug *irrPlugin) checkExampleForLocked(inst *irrInstanceState, sessions []enforcingSession, typed string) string {
	if len(sessions) == 0 {
		return cmdShowIRR
	}
	_, err := plug.sessionSelectedForLocked(inst, sessions, typed)
	if err != nil {
		if !errors.Is(err, errIRRPeerNotFound) {
			return cmdShowIRR
		}
		typed = sessions[0].name
	}
	var line textbuf.Buffer
	return line.Str(cmdShowIRRCheck).Byte(' ').Str(typed).Byte(' ').Str(checkPrefixExample).String()
}

// checkPolicy answers whether a policy accepts prefix, and the reason to show.
func checkPolicy(state *datasetState, prefix netip.Prefix) (accepted bool, reason string) {
	if state == nil {
		return true, checkOptedOut
	}
	if state.hasPrefixes() {
		if evaluatePrefix(state.list.entries, prefix) {
			return true, ""
		}
		return false, checkNotInList
	}
	if state.problem() != "" {
		return false, checkUnreadable
	}
	return false, checkNoList
}

// showIRRCheck answers whether the peer's IRR policies accept one prefix. A
// chain runs them all, so the answer is the first that refuses, else the first.
func (plug *irrPlugin) showIRRCheck(args []string) (string, any, error) {
	return plug.showIRRCheckInInstance("", args)
}

func (plug *irrPlugin) showIRRCheckInInstance(networkInstance string, args []string) (string, any, error) {
	plug.mu.RLock()
	defer plug.mu.RUnlock()
	inst := plug.instanceStateLocked(networkInstance)
	sessions := plug.sessionsForLocked(inst)
	if len(args) != 2 {
		typed := ""
		if len(args) > 0 {
			typed = args[0]
		}
		return statusError, nil, opererr.New(
			"show bgp irr check takes a peer and a prefix",
			"type the name or address of one peer, then one prefix in CIDR form, and no other word",
			plug.checkExampleForLocked(inst, sessions, typed),
		)
	}
	selector := args[0]
	prefix, err := netip.ParsePrefix(args[1])
	if err != nil {
		return statusError, nil, opererr.New(
			"invalid prefix: "+args[1],
			"prefix must be a valid IPv4 or IPv6 CIDR such as "+checkPrefixExample,
			plug.checkExampleForLocked(inst, sessions, selector),
		)
	}
	from, err := plug.sessionSelectedForLocked(inst, sessions, selector)
	if err != nil {
		if errors.Is(err, errIRRPeerNotFound) {
			return statusError, nil, opererr.New(
				"peer not found in IRR state: "+selector,
				"no peer of that name or address names an IRR filter or states an IRR AS-SET, "+
					"and the filter follows no listen-range member of that name or address",
				cmdShowIRR,
			)
		}
		return statusError, nil, err
	}
	decisive := from.policies[0]
	state := plug.stateOfLocked(decisive, from.asn)
	accepted, reason := checkPolicy(state, prefix)
	for _, policy := range from.policies[1:] {
		if !accepted {
			break
		}
		next := plug.stateOfLocked(policy, from.asn)
		if admits, why := checkPolicy(next, prefix); !admits {
			decisive, state, accepted, reason = policy, next, false, why
		}
	}

	b := textbuf.Get()
	defer b.Release()
	b.Str(`{"prefix":`).Quoted(args[1])
	b.Str(`,"asn":`).Str(asn.JSONValue(from.asn))
	b.Str(`,"filter":`).Quoted(decisive.written())
	if state != nil {
		b.Str(`,"as-set":`).Quoted(state.asSet)
	}
	if by := selectedBy(decisive, state); by != "" {
		b.Str(`,"selected-by":`).Quoted(by)
	}
	b.Str(`,"accepted":`).Bool(accepted)
	if reason != "" {
		b.Str(`,"reason":`).Quoted(reason)
	}
	if state != nil && accepted {
		b.Str(`,"matched-entry":`).Quoted(findMatchingEntry(state.list.entries, prefix))
	}
	b.Byte('}')
	return statusDone, json.RawMessage(b.String()), nil
}

// unenrolledPeerRefusal resolves each `| limit peer` value to an exact name
// in place, refusing the first missing or ambiguous peer. The caller MUST
// pass its own slice so rendering keeps the same names across a commit. The
// dispatcher's peer-selector kind judges the value's form; only this plugin
// holds the sessions that have a policy, so only it can tell a peer it covers
// from one it does not, and an unknown peer is refused here rather than answered
// with no rows (spec-cli-command-rationalization-families AC-11, AC-13).
//
// Safe for concurrent use: it holds plug.mu for reading.
func (plug *irrPlugin) unenrolledPeerRefusal(selectors []string) error {
	return plug.unenrolledPeerRefusalInInstance("", selectors)
}

func (plug *irrPlugin) unenrolledPeerRefusalInInstance(networkInstance string, selectors []string) error {
	if len(selectors) == 0 {
		return nil
	}
	plug.mu.RLock()
	defer plug.mu.RUnlock()
	inst := plug.instanceStateLocked(networkInstance)
	sessions := plug.sessionsForLocked(inst)
	for i, selector := range selectors {
		from, err := plug.sessionSelectedForLocked(inst, sessions, selector)
		if err != nil {
			if errors.Is(err, errIRRPeerNotFound) {
				return unenrolledPeerError(selector, sessionNames(sessions))
			}
			return err
		}
		selectors[i] = from.name
	}
	return nil
}
