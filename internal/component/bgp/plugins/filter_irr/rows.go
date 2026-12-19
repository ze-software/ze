// Design: docs/architecture/bgp/filter-irr.md -- one row per policy, for show bgp irr, its check and doctor
// Related: command.go -- the commands and pipes that answer these rows
// Related: doctor.go -- the findings written from the same rows

package filter_irr

import (
	"cmp"
	"encoding/json"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// policyRow is one row of `show bgp irr`: the peers of one AS number that
// enforce one set under one reference, chosen the same way.
type policyRow struct {
	asn    uint32
	policy irrPolicy
	state  *datasetState // nil for an opted-out policy, which has no list
	peers  []string      // by name
}

// policyRowsLocked builds the rows, sorted by AS number, reference and set. It
// is the one producer of them. The caller MUST hold plug.mu, and MUST NOT use a
// row after releasing it: its state is the live one.
func (plug *irrPlugin) policyRowsLocked() []policyRow {
	if plug.config == nil {
		return nil
	}
	type rowKey struct {
		asn    uint32
		policy irrPolicy
	}
	position := make(map[rowKey]int)
	var rows []policyRow
	for i := range plug.config.Peers {
		peer := &plug.config.Peers[i]
		for _, policy := range peer.Policies {
			key := rowKey{asn: peer.RemoteASN, policy: policy}
			at, exists := position[key]
			if !exists {
				at = len(rows)
				position[key] = at
				rows = append(rows, policyRow{asn: peer.RemoteASN, policy: policy, state: plug.stateOfLocked(policy, peer.RemoteASN)})
			}
			rows[at].peers = append(rows[at].peers, peer.PeerAddr)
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
// nil for an opted-out policy. The caller MUST hold plug.mu.
func (plug *irrPlugin) stateOfLocked(policy irrPolicy, asn uint32) *datasetState {
	if policy.optedOut() {
		return nil
	}
	return plug.datasets[policy.dataset(asn)]
}

// asSet is the set the row enforces, empty while PeeringDB has not been asked
// and for an opted-out row.
func (row *policyRow) asSet() string {
	if row.state == nil {
		return ""
	}
	return row.state.asSet
}

// selectedBy names how the row's set was chosen, empty when none was: an
// opted-out row, and an AS number no binding is stored for yet.
func selectedBy(policy irrPolicy, state *datasetState) string {
	switch policy.selected {
	case selectionPeer:
		return "peer"
	case selectionGroup:
		return "group"
	case selectionFilter:
		return "filter"
	case selectionDiscovered:
		if state.asSet == "" {
			return ""
		}
		if state.unconfirmed {
			return "unconfirmed"
		}
		if state.asSet == asNumberName(state.ref.asn) {
			return "as-number"
		}
		return "peeringdb"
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
		return "session irr enable disable takes these peers out of IRR filtering, so the filter accepts all their routes"
	}
	if !row.policy.enforced() {
		return "no import filter of these peers names bgp-filter-irr, so the list is fetched and no route is filtered by it"
	}
	return ""
}

// describe starts a doctor message with the AS number, the set and the peers.
func (row *policyRow) describe(b *textbuf.Buffer) {
	b.Str("bgp-filter-irr: AS").Uint32(row.asn)
	if set := row.asSet(); set != "" {
		b.Byte(' ').Str(set)
	}
	b.Str(" (")
	writePeerNames(b, row.peers)
	b.Byte(')')
}

// matchedRowsLocked answers the rows filter selects. The caller MUST hold
// plug.mu.
func (plug *irrPlugin) matchedRowsLocked(filter irrLimitFilter) []policyRow {
	return slices.DeleteFunc(plug.policyRowsLocked(), func(row policyRow) bool {
		if len(filter.asns) > 0 && !slices.Contains(filter.asns, row.asn) {
			return true
		}
		if len(filter.peers) == 0 {
			return false
		}
		return !slices.ContainsFunc(filter.peers, func(selector string) bool {
			peer := plug.config.peerSelected(selector)
			return peer != nil && slices.Contains(row.peers, peer.PeerAddr)
		})
	})
}

// peerSelected finds the peer a selector names, by its name or its address,
// among those that have a policy. It answers nil when none matches.
func (cfg *irrConfig) peerSelected(selector string) *peerIRRConfig {
	if cfg == nil {
		return nil
	}
	address, err := netip.ParseAddr(selector)
	byAddress := err == nil
	for i := range cfg.Peers {
		peer := &cfg.Peers[i]
		if len(peer.Policies) == 0 {
			continue
		}
		if strings.EqualFold(peer.PeerAddr, selector) {
			return peer
		}
		if byAddress && peer.RemoteIP == address {
			return peer
		}
	}
	return nil
}

func (plug *irrPlugin) renderIRREntries(filter irrLimitFilter, includePrefixes bool) (string, any, error) {
	plug.mu.RLock()
	defer plug.mu.RUnlock()

	b := textbuf.Get()
	defer b.Release()
	b.Str(`{"entries":[`)
	appendIRREntries(b, plug.matchedRowsLocked(filter), includePrefixes)
	b.Str(`]}`)
	return statusDone, json.RawMessage(b.String()), nil
}

func (plug *irrPlugin) renderIRRStatus(filter irrLimitFilter, compact bool) (string, any, error) {
	plug.mu.RLock()
	defer plug.mu.RUnlock()

	rows := plug.matchedRowsLocked(filter)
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
	plug.mu.RLock()
	defer plug.mu.RUnlock()

	b := textbuf.Get()
	defer b.Release()
	b.Str(`{"prefixes":[`)
	written := 0
	for _, row := range plug.matchedRowsLocked(filter) {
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
	checkNotInList   = "not-in-list"
	checkNoList      = "no-list-yet"
	checkUnreadable  = "list-unreadable"
	checkOptedOut    = "opted-out"
	checkCommandForm = cmdShowIRRCheck + " peer <peer> prefix <prefix>"
)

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
	if len(args) < 2 {
		return statusError, nil, opererr.New(
			"show bgp irr check requires peer and prefix",
			"provide both peer address and CIDR prefix to evaluate against the IRR filter",
			checkCommandForm,
		)
	}
	selector := args[0]
	prefix, err := netip.ParsePrefix(args[1])
	if err != nil {
		return statusError, nil, opererr.New(
			"invalid prefix: "+args[1],
			"prefix must be a valid IPv4 or IPv6 CIDR such as 198.51.100.0/24",
			cmdShowIRRCheck+" peer "+selector+" prefix 198.51.100.0/24",
		)
	}

	plug.mu.RLock()
	defer plug.mu.RUnlock()
	peer := plug.config.peerSelected(selector)
	if peer == nil {
		return statusError, nil, opererr.New(
			"peer not found in IRR state: "+selector,
			"no peer of that name or address names an IRR filter or states an IRR AS-SET",
			cmdShowIRR,
		)
	}
	decisive := peer.Policies[0]
	state := plug.stateOfLocked(decisive, peer.RemoteASN)
	accepted, reason := checkPolicy(state, prefix)
	for _, policy := range peer.Policies[1:] {
		if !accepted {
			break
		}
		next := plug.stateOfLocked(policy, peer.RemoteASN)
		if admits, why := checkPolicy(next, prefix); !admits {
			decisive, state, accepted, reason = policy, next, false, why
		}
	}

	b := textbuf.Get()
	defer b.Release()
	b.Str(`{"prefix":`).Quoted(args[1])
	b.Str(`,"asn":`).Str(asn.JSONValue(peer.RemoteASN))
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

// unenrolledPeerRefusal answers the refusal of the first `| limit peer` value
// no peer with an IRR policy matches, or nil when every value names one. The
// dispatcher's peer-selector kind judges the value's form; only this plugin
// holds the peers that have a policy, so only it can tell a peer it covers from
// one it does not, and an unknown peer is refused here rather than answered with
// no rows (spec-cli-command-rationalization-families AC-11, AC-13).
//
// Safe for concurrent use: it holds plug.mu for reading.
func (plug *irrPlugin) unenrolledPeerRefusal(selectors []string) error {
	if len(selectors) == 0 {
		return nil
	}
	plug.mu.RLock()
	defer plug.mu.RUnlock()
	for _, selector := range selectors {
		if plug.config.peerSelected(selector) != nil {
			continue
		}
		var enrolled []string
		if plug.config != nil {
			for i := range plug.config.Peers {
				if len(plug.config.Peers[i].Policies) > 0 {
					enrolled = append(enrolled, plug.config.Peers[i].PeerAddr)
				}
			}
		}
		return unenrolledPeerError(selector, enrolled)
	}
	return nil
}
