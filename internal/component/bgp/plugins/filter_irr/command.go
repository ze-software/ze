// Design: docs/architecture/bgp/filter-irr.md -- IRR plugin command handlers (show bgp irr)

package filter_irr

import (
	"encoding/json"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	statusDone  = "done"
	statusError = "error"

	pipeOpStatus    = "status"
	pipeOpSummary   = "summary"
	pipeOpLimit     = "limit"
	pipeOpGet       = "get"
	pipeOpDepth     = "depth"
	pipeOpRecursive = "recursive"
	pipeOpPrefixes  = "prefixes"

	limitKeyASN    = "asn"
	limitKeyPeer   = "peer"
	branchPrefixes = "prefixes"
)

type irrLimitFilter struct {
	asns  []uint32
	peers []string
}

// handleCommand answers the show commands without declared pipe operations.
func (plug *irrPlugin) handleCommand(command string, args []string) (string, any, error) {
	return plug.handleCommandWithPipes(command, args, nil)
}

// handleCommandWithPipes answers `show bgp irr` (with declared pipes) and
// `show bgp irr check`. The filter fetches nothing, so it serves no update or
// clear verb: `update irr ...` and `clear irr ...` belong to the irr plugin.
func (plug *irrPlugin) handleCommandWithPipes(command string, args []string, pipes []sdk.PipeOperation) (string, any, error) {
	switch command {
	case cmdShowIRR:
		return plug.showIRRWithPipes(args, pipes)
	case cmdShowIRRCheck:
		return plug.showIRRCheck(args)
	case "show bgp irr prefix":
		return statusError, nil, refuseIRRPositionalArgs(append([]string{"prefix"}, args...))
	default:
		return statusError, nil, opererr.New(
			"unknown IRR command: "+command,
			"bgp-filter-irr serves show bgp irr and show bgp irr check",
			cmdShowIRR,
		)
	}
}

// showIRR answers bare `show bgp irr` with no filters or lazy prefix expansion.
func (plug *irrPlugin) showIRR() (string, any, error) {
	return plug.showIRRWithPipes(nil, nil)
}

func (plug *irrPlugin) showIRRWithPipes(args []string, pipes []sdk.PipeOperation) (string, any, error) {
	if len(args) > 0 {
		return statusError, nil, refuseIRRPositionalArgs(args)
	}

	filter, err := parseIRRLimits(pipes)
	if err != nil {
		return statusError, nil, err
	}

	wantStatus := irrHasPipeOp(pipes, pipeOpStatus)
	wantSummary := irrHasPipeOp(pipes, pipeOpSummary)
	if wantStatus && wantSummary {
		return statusError, nil, opererr.New(
			"cannot combine | status and | summary on show bgp irr",
			"status and summary are mutually exclusive views",
			cmdShowIRR+" | status",
		)
	}

	getPaths := irrGetPaths(pipes)
	recursive := irrHasPipeOp(pipes, pipeOpRecursive)

	if wantStatus {
		return plug.renderIRRStatus(filter, false)
	}
	if wantSummary {
		return plug.renderIRRStatus(filter, true)
	}

	if len(getPaths) > 0 {
		segments := strings.Split(getPaths[0], ".")
		first := strings.ToLower(segments[0])
		trailing := remainingIRRGetPaths(segments[1:], getPaths[1:])
		if first == branchPrefixes {
			status, data, prefixErr := plug.renderIRRPrefixes(filter)
			if prefixErr != nil {
				return status, data, prefixErr
			}
			if len(trailing) == 0 {
				return status, data, nil
			}
			return applyIRRGetPaths(data, append([]string{branchPrefixes}, trailing...))
		}
		status, data, baseErr := plug.renderIRREntries(filter, recursive)
		if baseErr != nil {
			return status, data, baseErr
		}
		return applyIRRGetPaths(data, getPaths)
	}

	return plug.renderIRREntries(filter, recursive)
}

func (plug *irrPlugin) matchedASNStatesLocked(filter irrLimitFilter) []*asnState {
	sortedASNs := make([]uint32, 0, len(plug.byASN))
	for number := range plug.byASN {
		sortedASNs = append(sortedASNs, number)
	}
	slices.Sort(sortedASNs)

	out := make([]*asnState, 0, len(sortedASNs))
	for _, number := range sortedASNs {
		st := plug.byASN[number]
		if !matchesIRRFilter(st, filter) {
			continue
		}
		out = append(out, st)
	}
	return out
}

func matchesIRRFilter(st *asnState, filter irrLimitFilter) bool {
	if len(filter.asns) > 0 && !slices.Contains(filter.asns, st.asn) {
		return false
	}
	if len(filter.peers) == 0 {
		return true
	}
	for _, want := range filter.peers {
		if matchesIRRPeer(st.peerAddrs, want) {
			return true
		}
	}
	return false
}

func matchesIRRPeer(peerAddrs []string, selector string) bool {
	wantIP, wantIPErr := netip.ParseAddr(selector)
	for _, addr := range peerAddrs {
		if strings.EqualFold(addr, selector) {
			return true
		}
		if wantIPErr == nil {
			if parsed, err := netip.ParseAddr(addr); err == nil && parsed == wantIP {
				return true
			}
		}
	}
	return false
}

func (plug *irrPlugin) renderIRREntries(filter irrLimitFilter, includePrefixes bool) (string, any, error) {
	plug.mu.RLock()
	defer plug.mu.RUnlock()

	states := plug.matchedASNStatesLocked(filter)
	b := textbuf.Get()
	defer b.Release()

	b.Str(`{"entries":[`)
	appendIRREntries(b, states, includePrefixes)
	b.Str(`]}`)
	return statusDone, json.RawMessage(b.String()), nil
}

func (plug *irrPlugin) renderIRRStatus(filter irrLimitFilter, compact bool) (string, any, error) {
	plug.mu.RLock()
	defer plug.mu.RUnlock()

	states := plug.matchedASNStatesLocked(filter)
	var okCount, errCount, pendingCount, v4Total, v6Total int
	for _, st := range states {
		switch {
		case st.readErr != "":
			errCount++
		case st.list != nil && len(st.list.entries) > 0:
			okCount++
		default:
			pendingCount++
		}
		v4Total += st.v4Count
		v6Total += st.v6Count
	}

	b := textbuf.Get()
	defer b.Release()
	b.Str(`{"total-asns":`).Int(int64(len(states)))
	b.Str(`,"ok":`).Int(int64(okCount))
	b.Str(`,"pending":`).Int(int64(pendingCount))
	b.Str(`,"error":`).Int(int64(errCount))
	b.Str(`,"total-ipv4-prefixes":`).Int(int64(v4Total))
	b.Str(`,"total-ipv6-prefixes":`).Int(int64(v6Total))
	if !compact {
		b.Str(`,"entries":[`)
		appendIRREntries(b, states, false)
		b.Byte(']')
	}
	b.Byte('}')
	return statusDone, json.RawMessage(b.String()), nil
}

func appendIRREntries(b *textbuf.Buffer, states []*asnState, includePrefixes bool) {
	for i, st := range states {
		if i > 0 {
			b.Byte(',')
		}
		// The AS number is a row an operator reads, so it carries the notation
		// bgp/as-notation selected (asn.AppendJSON states the rule).
		b.Str(`{"asn":`).Str(asn.JSONValue(st.asn))
		b.Str(`,"as-set":`).Quoted(st.asSet)
		switch {
		case st.readErr != "":
			b.Str(`,"status":"error"`)
			b.Str(`,"error":`).Quoted(st.readErr)
		case st.list != nil && len(st.list.entries) > 0:
			b.Str(`,"status":"ok"`)
		default:
			b.Str(`,"status":"pending"`)
		}
		b.Str(`,"ipv4-count":`).Int(int64(st.v4Count))
		b.Str(`,"ipv6-count":`).Int(int64(st.v6Count))
		if st.list != nil {
			b.Str(`,"server":`).Quoted(st.pointer.Server)
			b.Str(`,"generation":`).Uint32(st.pointer.Generation)
			writeShowTime(b, "checked-at", st.checkedAt)
			writeShowTime(b, "refreshed-at", st.refreshedAt)
		}
		b.Str(`,"peers":[`)
		for j, addr := range st.peerAddrs {
			if j > 0 {
				b.Byte(',')
			}
			b.Quoted(addr)
		}
		b.Byte(']')
		if includePrefixes {
			b.Str(`,"prefixes":[`)
			if st.list != nil {
				for j, e := range st.list.entries {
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

	states := plug.matchedASNStatesLocked(filter)
	b := textbuf.Get()
	defer b.Release()

	b.Str(`{"prefixes":[`)
	written := 0
	for _, st := range states {
		if st.list == nil {
			continue
		}
		for _, e := range st.list.entries {
			if written > 0 {
				b.Byte(',')
			}
			written++
			b.Str(`{"asn":`).Str(asn.JSONValue(st.asn))
			b.Str(`,"as-set":`).Quoted(st.asSet)
			b.Str(`,"prefix":"`).Str(e.prefix.String()).Byte('"')
			b.Str(`,"ge":`).Uint8(e.ge)
			b.Str(`,"le":`).Uint8(e.le)
			b.Byte('}')
		}
	}
	b.Str(`]}`)
	return statusDone, json.RawMessage(b.String()), nil
}

// writeShowTime writes one RFC 3339 time field, or nothing for an unset time.
func writeShowTime(b *textbuf.Buffer, key string, at time.Time) {
	if at.IsZero() {
		return
	}
	b.Str(`,"`).Str(key).Str(`":"`).Str(at.UTC().Format(time.RFC3339)).Byte('"')
}

func (plug *irrPlugin) showIRRCheck(args []string) (string, any, error) {
	if len(args) < 2 {
		return statusError, nil, opererr.New(
			"show bgp irr check requires peer and prefix",
			"provide both peer address and CIDR prefix to evaluate against the IRR filter",
			cmdShowIRRCheck+" peer <peer> prefix <prefix>",
		)
	}
	peerAddr := args[0]
	prefixStr := args[1]

	prefix, err := netip.ParsePrefix(prefixStr)
	if err != nil {
		return statusError, nil, opererr.New(
			"invalid prefix: "+prefixStr,
			"prefix must be a valid IPv4 or IPv6 CIDR such as 198.51.100.0/24",
			cmdShowIRRCheck+" peer "+peerAddr+" prefix 198.51.100.0/24",
		)
	}

	plug.mu.RLock()
	defer plug.mu.RUnlock()

	var matchSt *asnState
	for _, st := range plug.byASN {
		if matchesIRRPeer(st.peerAddrs, peerAddr) {
			matchSt = st
			break
		}
	}
	if matchSt == nil {
		return statusError, nil, opererr.New(
			"peer not found in IRR state: "+peerAddr,
			"no enrolled IRR ASN lists this peer address",
			cmdShowIRR,
		)
	}

	accepted := false
	matchedEntry := ""
	if matchSt.list != nil {
		accepted = evaluatePrefix(matchSt.list.entries, prefix)
		if accepted {
			matchedEntry = findMatchingEntry(matchSt.list.entries, prefix)
		}
	}
	b := textbuf.Get()
	defer b.Release()
	b.Str(`{"prefix":"`).Str(prefixStr).Byte('"')
	b.Str(`,"asn":`).Str(asn.JSONValue(matchSt.asn))
	b.Str(`,"accepted":`).Bool(accepted)
	if matchedEntry != "" {
		b.Str(`,"matched-entry":"`).Str(matchedEntry).Byte('"')
	}
	b.Byte('}')
	return statusDone, json.RawMessage(b.String()), nil
}

func parseIRRLimits(pipes []sdk.PipeOperation) (irrLimitFilter, error) {
	var filter irrLimitFilter
	for _, op := range pipes {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			continue
		}
		if len(op.Args) != 2 {
			return irrLimitFilter{}, opererr.New(
				"show bgp irr | limit requires <key> <value>",
				"valid limit keys for show bgp irr are asn and peer",
				cmdShowIRR+" | limit asn 65001",
			)
		}
		key := strings.ToLower(op.Args[0])
		val := op.Args[1]
		switch key {
		case limitKeyASN:
			parsed, err := asn.Parse(val)
			if err != nil {
				return irrLimitFilter{}, opererr.New(
					"invalid ASN in | limit asn: "+val,
					"IRR ASN must be a valid 32-bit AS number in range 1..4294967295",
					cmdShowIRR+" | limit asn 65001",
				)
			}
			if parsed == 0 {
				return irrLimitFilter{}, opererr.New(
					"invalid ASN 0 in | limit asn",
					"AS 0 is reserved (RFC 7607); IRR ASN must be in range 1..4294967295",
					cmdShowIRR+" | limit asn 65001",
				)
			}
			filter.asns = append(filter.asns, parsed)
		case limitKeyPeer:
			if strings.TrimSpace(val) == "" {
				return irrLimitFilter{}, opererr.New(
					"show bgp irr | limit peer requires a non-empty peer selector",
					"provide a peer address enrolled in IRR filtering",
					cmdShowIRR+" | limit peer 192.0.2.1",
				)
			}
			filter.peers = append(filter.peers, val)
		default:
			return irrLimitFilter{}, opererr.New(
				"unknown | limit key for show bgp irr: "+op.Args[0],
				"valid limit keys for show bgp irr are asn and peer",
				cmdShowIRR+" | limit asn 65001",
			)
		}
	}
	return filter, nil
}

func irrHasPipeOp(pipes []sdk.PipeOperation, name string) bool {
	for _, op := range pipes {
		if strings.EqualFold(op.Name, name) {
			return true
		}
	}
	return false
}

func irrGetPaths(pipes []sdk.PipeOperation) []string {
	var paths []string
	for _, op := range pipes {
		if !strings.EqualFold(op.Name, pipeOpGet) {
			continue
		}
		if len(op.Args) == 0 {
			continue
		}
		if op.Args[0] == "" {
			continue
		}
		paths = append(paths, op.Args[0])
	}
	return paths
}

func remainingIRRGetPaths(firstRest, extra []string) []string {
	var out []string
	if len(firstRest) > 0 {
		out = append(out, strings.Join(firstRest, "."))
	}
	out = append(out, extra...)
	return out
}

func applyIRRGetPaths(data any, paths []string) (string, any, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return statusError, nil, err
	}
	var current any
	if err := json.Unmarshal(raw, &current); err != nil {
		return statusError, nil, err
	}
	for _, path := range paths {
		next, walkErr := traverseIRRGetPath(current, path)
		if walkErr != nil {
			return statusError, nil, walkErr
		}
		current = next
	}
	out, err := json.Marshal(current)
	if err != nil {
		return statusError, nil, err
	}
	return statusDone, json.RawMessage(out), nil
}

func traverseIRRGetPath(root any, path string) (any, error) {
	segments := strings.Split(path, ".")
	current := root
	for _, seg := range segments {
		switch node := current.(type) {
		case map[string]any:
			val, found := node[seg]
			if !found {
				for k, v := range node {
					if strings.EqualFold(k, seg) {
						val = v
						found = true
						break
					}
				}
			}
			if !found {
				keys := make([]string, 0, len(node))
				for k := range node {
					keys = append(keys, k)
				}
				slices.Sort(keys)
				return nil, opererr.New(
					"get could not find field "+strconv.Quote(seg),
					"available keys at this level: "+strings.Join(keys, ", "),
					cmdShowIRR+" | json",
				)
			}
			current = val
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil {
				return nil, irrInvalidIndexErr(seg, len(node))
			}
			if idx < 0 {
				return nil, irrInvalidIndexErr(seg, len(node))
			}
			if idx >= len(node) {
				return nil, irrInvalidIndexErr(seg, len(node))
			}
			current = node[idx]
		default:
			return nil, opererr.New(
				"cannot descend into scalar value at "+strconv.Quote(seg),
				"the selected value is not an object or array",
				cmdShowIRR+" | json",
			)
		}
	}
	return current, nil
}

func irrInvalidIndexErr(seg string, length int) error {
	return opererr.New(
		"invalid array index in | get: "+seg,
		"index must be a non-negative integer less than "+strconv.Itoa(length),
		cmdShowIRR+" | json",
	)
}
