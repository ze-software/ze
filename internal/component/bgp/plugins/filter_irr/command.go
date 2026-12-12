// Design: docs/architecture/bgp/filter-irr.md -- IRR plugin command handlers (show bgp irr)

package filter_irr

import (
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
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

// The value kinds of the `| limit` keys, by the names the BGP subsystem
// registers them under (internal/component/bgp/plugin). The dispatcher judges
// a value by its kind before this plugin sees it.
const (
	valueKindNonzeroASNumber = "nonzero-as-number"
	valueKindPeerSelector    = "peer-selector"
)

// whyRetiredIRRPrefix is the why sentence of the retired `prefix` spellings.
const whyRetiredIRRPrefix = "IRR prefix list queries moved onto show bgp irr with | get prefixes (or | prefixes) and | limit peer / | limit asn"

// irrRetiredSpellings declares the spellings `show bgp irr` no longer accepts,
// which the dispatcher refuses with their fix before the command runs
// (docs/architecture/api/commands.md, "Per-command declarations"). The typed
// `<peer>` fills the fix only when the peer-selector kind accepts the word;
// any other word meets `prefix *`, whose fix carries usage text and never the
// word. The lone `prefix` is declared too, so it is never read as a peer.
func irrRetiredSpellings() []rpc.RetiredSpellingDecl {
	const usage = cmdShowIRR + " | get prefixes | limit peer <peer>"
	return []rpc.RetiredSpellingDecl{
		{Pattern: "prefix", Why: whyRetiredIRRPrefix, Replacement: usage},
		{Pattern: "prefix <peer>", Why: whyRetiredIRRPrefix, Replacement: usage},
		{Pattern: "prefix *", Why: whyRetiredIRRPrefix, Replacement: usage},
	}
}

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
		return plug.showIRRWithPipes(pipes)
	case cmdShowIRRCheck:
		return plug.showIRRCheck(args)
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
	return plug.showIRRWithPipes(nil)
}

// showIRRWithPipes answers `show bgp irr` and its declared pipes. It reads no
// word typed after the command: the dispatcher rewrites one word into
// `| limit peer <word>` or a view, refuses the retired `prefix` spellings with
// their fix, and refuses any other word, before the command reaches this
// plugin (commandDecls, DefaultSelector and RetiredSpellings).
func (plug *irrPlugin) showIRRWithPipes(pipes []sdk.PipeOperation) (string, any, error) {
	filter, err := parseIRRLimits(pipes)
	if err != nil {
		return statusError, nil, err
	}
	if refusal := plug.unenrolledPeerRefusal(filter.peers); refusal != nil {
		return statusError, nil, refusal
	}

	recursive := irrHasPipeOp(pipes, pipeOpRecursive)
	view, hasView := irrViewPosition(pipes)
	if !hasView {
		return plug.renderIRRBranch(filter, irrGetPaths(pipes), recursive)
	}

	// The operations apply in the order typed (docs/architecture/api/commands.md,
	// Design decisions: a pipe operation works on the answer of the command
	// before it): a `| get` typed before the view selects the answer the view
	// describes. The view is the last operation this plugin is handed: it
	// replaces the answer, so the dispatcher's partition runs a `| get`, a
	// `| recursive` or a second view typed after it as the catalog's generic
	// over the view's answer, and refuses a `| limit` typed there. An
	// operation handed after the view anyway is a fault between the dispatcher
	// and this plugin, answered as one rather than applied or dropped.
	viewName := strings.ToLower(pipes[view].Name)
	if fault := irrAfterViewFault(viewName, pipes[view+1:]); fault != nil {
		return statusError, nil, fault
	}
	return plug.renderIRRView(filter, viewName, irrGetPaths(pipes[:view]), recursive)
}

// irrAfterViewFault answers the internal fault of after, the operations
// handed after the view viewName, or nil when none is: a second view is
// refused as two views (command.TwoViewsFault), any other operation as one
// typed after the view (command.AfterViewFault).
func irrAfterViewFault(viewName string, after []sdk.PipeOperation) error {
	if len(after) == 0 {
		return nil
	}
	next := strings.ToLower(after[0].Name)
	if _, isView := irrViewPosition(after[:1]); isView {
		return command.TwoViewsFault(cmdShowIRR, viewName, next)
	}
	return command.AfterViewFault(cmdShowIRR, viewName, next)
}

// renderIRRView answers `| status` or `| summary` (viewName). With no `| get`
// before it, the view is this plugin's own count over the enrolled ASNs the
// `| limit` selects. After a `| get`, it describes the branch the get selected,
// which holds no ASN state to count, so it is the catalog's generic view of
// that answer, the one the engine runs over any command's answer.
func (plug *irrPlugin) renderIRRView(filter irrLimitFilter, viewName string, before []string, recursive bool) (string, any, error) {
	if len(before) == 0 {
		return plug.renderIRRStatus(filter, viewName == pipeOpSummary)
	}
	status, data, err := plug.renderIRRBranch(filter, before, recursive)
	if err != nil {
		return status, data, err
	}
	return genericIRRView(data, viewName)
}

// genericIRRView runs the catalog's `| status` or `| summary` (viewName) over
// data, the answer of a `| get`, and answers its JSON document.
func genericIRRView(data any, viewName string) (string, any, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return statusError, nil, err
	}
	var chain textbuf.Buffer
	chain.Str(viewName).Str(" | json")
	format, problem := command.ProcessStandalonePipesChecked(chain.String())
	if problem != "" {
		// The chain is built here from a declared view name, so a refusal is a
		// Ze defect and never an operator's mistake.
		var fault textbuf.Buffer
		fault.Str("BUG: bgp-filter-irr: the catalog refused | ").Str(chain.String()).Str(": ").Str(problem)
		return statusError, nil, errors.New(fault.String())
	}
	out := format(string(raw))
	if command.IsPipeError(out) {
		return statusError, nil, opererr.New(
			strings.TrimPrefix(out, command.PipeErrorPrefix),
			"| "+viewName+" after | get describes the branch the get selected",
			cmdShowIRR+" | "+viewName,
		)
	}
	return statusDone, json.RawMessage(out), nil
}

// irrViewPosition answers the position of the first `| status` or `| summary`
// in the typed chain, and false when neither is typed.
func irrViewPosition(pipes []sdk.PipeOperation) (int, bool) {
	for i, op := range pipes {
		if strings.EqualFold(op.Name, pipeOpStatus) {
			return i, true
		}
		if strings.EqualFold(op.Name, pipeOpSummary) {
			return i, true
		}
	}
	return 0, false
}

// renderIRRBranch answers `show bgp irr` with no view: the entries, or the
// branch the `| get` paths select, the `prefixes` branch built lazily.
func (plug *irrPlugin) renderIRRBranch(filter irrLimitFilter, getPaths []string, recursive bool) (string, any, error) {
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

// parseIRRLimits converts the `| limit` operations into the filter. The
// dispatcher has already judged each operation: its arity and key against the
// declared keys (pipeDecls) and its value against the key's kind
// (`nonzero-as-number` for asn, which refuses AS 0, and `peer-selector` for
// peer, which takes one peer by name or address), so the value arrives in its
// canonical form. This function only converts it. A value it cannot convert
// means the kind and this conversion disagree, a Ze defect answered as an
// internal fault and never as a second operator refusal
// (ai/rules/no-layering.md).
func parseIRRLimits(pipes []sdk.PipeOperation) (irrLimitFilter, error) {
	var filter irrLimitFilter
	for _, op := range pipes {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			continue
		}
		if len(op.Args) != 2 {
			return irrLimitFilter{}, irrLimitFault(op.Args, nil)
		}
		key := strings.ToLower(op.Args[0])
		val := op.Args[1]
		switch key {
		case limitKeyASN:
			parsed, err := asn.Parse(val)
			if err != nil {
				return irrLimitFilter{}, irrLimitFault(op.Args, err)
			}
			// AS 0 is reserved (RFC 7607), so no IRR entry holds it and the
			// nonzero-as-number kind refuses it before this point.
			if parsed == 0 {
				return irrLimitFilter{}, irrLimitFault(op.Args, nil)
			}
			filter.asns = append(filter.asns, parsed)
		case limitKeyPeer:
			filter.peers = append(filter.peers, val)
		default:
			return irrLimitFilter{}, irrLimitFault(op.Args, nil)
		}
	}
	return filter, nil
}

// irrLimitFault is the internal fault of a `| limit` operation the dispatcher
// passed and this plugin cannot read. The words are bounded before they are
// quoted.
func irrLimitFault(args []string, cause error) error {
	var tb textbuf.Buffer
	tb.Str("BUG: bgp-filter-irr: show bgp irr | limit")
	for _, arg := range args {
		tb.Byte(' ').Quoted(arg[:min(len(arg), irrEchoMax)])
	}
	tb.Str(" passed the dispatcher's judgment but does not convert")
	if cause != nil {
		tb.Str(": ").Err(cause)
	}
	return errors.New(tb.String())
}

const (
	// irrEchoMax bounds a typed value quoted back in a refusal or a fault.
	irrEchoMax = 64
	// enrolledPeersShownMax bounds the enrolled peers an unknown-peer refusal
	// lists, so a large enrollment cannot flood the operator's terminal.
	enrolledPeersShownMax = 16
)

// unenrolledPeerRefusal answers the refusal of the first `| limit peer` value
// no enrolled peer matches, or nil when every value names one. The dispatcher's
// peer-selector kind judges the value's form; only this plugin holds the peers
// enrolled in IRR filtering, so only it can tell a peer it covers from one it
// does not, and an unknown peer is refused here rather than answered with no
// rows (spec-cli-command-rationalization-families AC-11, AC-13).
//
// Safe for concurrent use: it holds plug.mu for reading.
func (plug *irrPlugin) unenrolledPeerRefusal(selectors []string) error {
	if len(selectors) == 0 {
		return nil
	}
	plug.mu.RLock()
	defer plug.mu.RUnlock()
	enrolled := plug.enrolledPeersLocked()
	for _, selector := range selectors {
		if matchesIRRPeer(enrolled, selector) {
			continue
		}
		return unenrolledPeerError(selector, enrolled)
	}
	return nil
}

// enrolledPeersLocked answers every peer an enrolled ASN lists, once each and
// sorted. The caller MUST hold plug.mu.
func (plug *irrPlugin) enrolledPeersLocked() []string {
	var peers []string
	for _, st := range plug.byASN {
		for _, addr := range st.peerAddrs {
			if !slices.Contains(peers, addr) {
				peers = append(peers, addr)
			}
		}
	}
	slices.Sort(peers)
	return peers
}

// unenrolledPeerError words the refusal of a peer no enrolled ASN lists: the
// value, the enrolled peers (at most enrolledPeersShownMax of them), and a fix
// that narrows to an enrolled peer, or shows the enrollment when none is.
func unenrolledPeerError(selector string, enrolled []string) error {
	var problem, why, fix textbuf.Buffer
	problem.Str("no peer enrolled in IRR filtering matches ").
		Quoted(selector[:min(len(selector), irrEchoMax)]).Str(" in | limit peer")
	if len(enrolled) == 0 {
		why.Str("no peer is enrolled in IRR filtering, so no peer has IRR entries to show")
		return opererr.New(problem.String(), why.String(), cmdShowIRR)
	}
	why.Str("the peers enrolled in IRR filtering are ")
	shown := enrolled[:min(len(enrolled), enrolledPeersShownMax)]
	why.Str(strings.Join(shown, ", "))
	if more := len(enrolled) - len(shown); more > 0 {
		why.Str(" and ").Int(int64(more)).Str(" more")
	}
	fix.Str(cmdShowIRR).Str(" | limit peer ").Str(enrolled[0])
	return opererr.New(problem.String(), why.String(), fix.String())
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
