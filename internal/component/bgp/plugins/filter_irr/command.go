// Design: docs/architecture/bgp/filter-irr.md -- IRR plugin command handlers (show bgp irr)

package filter_irr

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/command"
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

// The value kinds of the `| limit` keys, by the names the BGP subsystem
// registers them under (internal/component/bgp/plugin). The dispatcher judges
// a value by its kind before this plugin sees it.
const (
	valueKindNonzeroASNumber = "nonzero-as-number"
	valueKindPeerSelector    = "peer-selector"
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
// `show bgp irr check` for the default routing instance. The filter fetches
// nothing, so it serves no update or clear verb: `update irr ...` and
// `clear irr ...` belong to the irr plugin.
func (plug *irrPlugin) handleCommandWithPipes(command string, args []string, pipes []sdk.PipeOperation) (string, any, error) {
	return plug.handleCommandWithPipesInInstance("", command, args, pipes)
}

// handleCommandWithPipesInInstance answers `show bgp irr` and `show bgp irr
// check` scoped to networkInstance ("" or "default" for the default routing
// instance).
func (plug *irrPlugin) handleCommandWithPipesInInstance(networkInstance, command string, args []string, pipes []sdk.PipeOperation) (string, any, error) {
	inst := normalizeNetworkInstance(networkInstance)
	switch command {
	case cmdShowIRR:
		return plug.showIRRWithPipesInInstance(inst, pipes)
	case cmdShowIRRCheck:
		return plug.showIRRCheckInInstance(inst, args)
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
// `| limit peer <word>` or a view, and refuses any other word, before the
// command reaches this plugin (commandDecls, DefaultSelector).
func (plug *irrPlugin) showIRRWithPipes(pipes []sdk.PipeOperation) (string, any, error) {
	return plug.showIRRWithPipesInInstance("", pipes)
}

func (plug *irrPlugin) showIRRWithPipesInInstance(networkInstance string, pipes []sdk.PipeOperation) (string, any, error) {
	filter, err := parseIRRLimits(pipes)
	if err != nil {
		return statusError, nil, err
	}
	if refusal := plug.unenrolledPeerRefusalInInstance(networkInstance, filter.peers); refusal != nil {
		return statusError, nil, refusal
	}

	recursive := irrHasPipeOp(pipes, pipeOpRecursive)
	view, hasView := irrViewPosition(pipes)
	if !hasView {
		return plug.renderIRRBranchInInstance(networkInstance, filter, irrGetPaths(pipes), recursive)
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
	return plug.renderIRRViewInInstance(networkInstance, filter, viewName, irrGetPaths(pipes[:view]), recursive)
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
// before it, the view is this plugin's own count over the policies the
// `| limit` selects. After a `| get`, it describes the branch the get selected,
// which holds no policy to count, so it is the catalog's generic view of
// that answer, the one the engine runs over any command's answer.
func (plug *irrPlugin) renderIRRView(filter irrLimitFilter, viewName string, before []string, recursive bool) (string, any, error) {
	return plug.renderIRRViewInInstance("", filter, viewName, before, recursive)
}

func (plug *irrPlugin) renderIRRViewInInstance(networkInstance string, filter irrLimitFilter, viewName string, before []string, recursive bool) (string, any, error) {
	if len(before) == 0 {
		return plug.renderIRRStatusInInstance(networkInstance, filter, viewName == pipeOpSummary)
	}
	status, data, err := plug.renderIRRBranchInInstance(networkInstance, filter, before, recursive)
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
	return plug.renderIRRBranchInInstance("", filter, getPaths, recursive)
}

func (plug *irrPlugin) renderIRRBranchInInstance(networkInstance string, filter irrLimitFilter, getPaths []string, recursive bool) (string, any, error) {
	if len(getPaths) > 0 {
		segments := strings.Split(getPaths[0], ".")
		first := strings.ToLower(segments[0])
		trailing := remainingIRRGetPaths(segments[1:], getPaths[1:])
		if first == branchPrefixes {
			status, data, prefixErr := plug.renderIRRPrefixesInInstance(networkInstance, filter)
			if prefixErr != nil {
				return status, data, prefixErr
			}
			if len(trailing) == 0 {
				return status, data, nil
			}
			return applyIRRGetPaths(data, append([]string{branchPrefixes}, trailing...))
		}
		status, data, baseErr := plug.renderIRREntriesInInstance(networkInstance, filter, recursive)
		if baseErr != nil {
			return status, data, baseErr
		}
		return applyIRRGetPaths(data, getPaths)
	}

	return plug.renderIRREntriesInInstance(networkInstance, filter, recursive)
}

// writeShowTime writes one RFC 3339 time field, or nothing for an unset time.
func writeShowTime(b *textbuf.Buffer, key string, at time.Time) {
	if at.IsZero() {
		return
	}
	b.Str(`,"`).Str(key).Str(`":"`).Str(at.UTC().Format(time.RFC3339)).Byte('"')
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
)

// unenrolledPeerError words the refusal of a peer that has no IRR policy: the
// value, the enrolled peers (at most peersShownMax of them), and a fix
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
	writePeerNames(&why, enrolled)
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
