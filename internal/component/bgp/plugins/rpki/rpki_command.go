// Design: docs/guide/rpki.md — lazy structured-tree command handlers for show bgp rpki
// Related: rpki.go — plugin registration, commandDecls, pipeDecls
// Related: rpki_status.go — action and peer-action JSON builders

package rpki

import (
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	pipeOpStatus    = "status"
	pipeOpLimit     = "limit"
	pipeOpGet       = "get"
	pipeOpDepth     = "depth"
	pipeOpRecursive = "recursive"
	pipeOpCache     = "cache"
	pipeOpROAs      = "roas"
	pipeOpASPAs     = "aspas"

	limitKeyPrefix = "prefix"
	limitKeyASN    = "asn"

	// The value kinds of the `| limit` keys, by the names the BGP subsystem
	// registers them under (internal/component/bgp/plugin). The dispatcher
	// judges a value by its kind before this plugin sees it.
	valueKindIPPrefix = "ip-prefix"
	valueKindASNumber = "as-number"

	branchCacheServers = "cache-servers"
	branchROAs         = "roas"
	branchASPAs        = "aspas"
)

type rpkiLimitFilter struct {
	prefix    string
	hasPrefix bool
	// prefixIPv4 is the family of prefix, read as ROACache.Lookup reads it
	// (a 32-bit mask), so the VRPs covering it are counted in that family.
	prefixIPv4 bool
	asn        uint32
	hasASN     bool
}

// rpkiCounts is what the `| status` and `| summary` views count: the VRPs by
// family and the ASPA records.
type rpkiCounts struct {
	vrpIPv4     int
	vrpIPv6     int
	aspaRecords int
}

// countsOf answers the counts of the data a `| limit` typed before the view
// selects: `| limit` narrows the command's data before the command answers
// (docs/architecture/api/commands.md, Design decisions, the row on `| limit`
// as pre-processing). With no `| limit` it answers the whole cache.
//
// A prefix selects the VRPs covering it, the ROAs `| roas | limit prefix`
// lists, kept to one origin AS when `| limit asn` is typed too, and no ASPA
// record: ASPA records are indexed by customer AS and `| aspas` refuses a
// prefix. An AS alone selects the VRPs of that origin AS and the ASPA record
// of that customer AS, as `| roas` and `| aspas` narrowed by `| limit asn` do.
func (rp *rPKIPlugin) countsOf(filter rpkiLimitFilter) rpkiCounts {
	if filter.hasPrefix {
		selected := 0
		for _, e := range rp.cache.Lookup(filter.prefix) {
			if selectsOrigin(filter, e.ASN) {
				selected++
			}
		}
		if filter.prefixIPv4 {
			return rpkiCounts{vrpIPv4: selected}
		}
		return rpkiCounts{vrpIPv6: selected}
	}
	if filter.hasASN {
		v4, v6 := rp.cache.CountByASN(filter.asn)
		records := 0
		if rp.aspaCache.lookupCustomer(filter.asn) != nil {
			records = 1
		}
		return rpkiCounts{vrpIPv4: v4, vrpIPv6: v6, aspaRecords: records}
	}
	v4, v6 := rp.cache.Count()
	return rpkiCounts{vrpIPv4: v4, vrpIPv6: v6, aspaRecords: rp.aspaCache.count()}
}

// selectsOrigin reports whether a VRP of origin AS origin is inside the
// `| limit asn` of filter; every origin is when no AS is typed.
func selectsOrigin(filter rpkiLimitFilter, origin uint32) bool {
	if !filter.hasASN {
		return true
	}
	return origin == filter.asn
}

// showRPKICommand serves the unified lazy `show bgp rpki` command tree.
// Bare `show bgp rpki` emits settings, counters, effective actions, full-RTR
// `cache-servers[]`, and lazy counts for `roas` and `aspas` without ever
// serializing full VRP or ASPA tables.
//
// It reads no word typed after the command: the dispatcher rewrites one word
// into `| limit prefix <word>` or a view, refuses a retired spelling with its
// fix, and refuses any other word, before the command reaches this plugin
// (commandDecls, DefaultSelector and RetiredSpellings).
func (rp *rPKIPlugin) showRPKICommand(pipes []sdk.PipeOperation) (string, any, error) {
	filter, err := parseRPKILimits(pipes)
	if err != nil {
		return statusError, "", err
	}

	wantStatus := hasPipeOp(pipes, pipeOpStatus)
	wantSummary := hasPipeOp(pipes, pipeOpSummary)
	// Each view replaces the answer, so the dispatcher's partition hands the
	// command one of them at most and runs one typed after the other as the
	// catalog's generic over the first one's answer. Both handed anyway are a
	// fault between the dispatcher and this plugin, answered as one rather
	// than with one view dropped.
	if wantStatus {
		if wantSummary {
			return statusError, "", command.TwoViewsFault(commandShowRPKI, pipeOpStatus, pipeOpSummary)
		}
	}
	// A `| limit` typed before the view narrows what it counts.
	if wantStatus {
		return rp.statusCommand(filter)
	}
	if wantSummary {
		return rp.summaryCommand(filter)
	}

	getPaths := rpkiGetPaths(pipes)
	recursive := hasPipeOp(pipes, pipeOpRecursive)

	if len(getPaths) > 0 {
		return rp.handleRPKIGet(getPaths, filter, recursive)
	}

	if filter.hasPrefix {
		return rp.roasViewCommand(filter)
	}

	return rp.overviewCommand(recursive, filter)
}

func (rp *rPKIPlugin) handleRPKIGet(getPaths []string, filter rpkiLimitFilter, recursive bool) (string, any, error) {
	segments := strings.Split(getPaths[0], ".")
	first := strings.ToLower(segments[0])
	trailing := remainingGetPaths(segments[1:], getPaths[1:])

	switch first {
	case branchCacheServers:
		status, data, err := rp.cacheCommand()
		if err != nil {
			return status, data, err
		}
		if len(trailing) == 0 {
			return status, data, nil
		}
		return applyRPKIGetPaths(data, append([]string{branchCacheServers}, trailing...))
	case branchROAs:
		status, data, err := rp.roasViewCommand(filter)
		if err != nil {
			return status, data, err
		}
		if len(trailing) == 0 {
			return status, data, nil
		}
		return applyRPKIGetPaths(data, append([]string{branchROAs}, trailing...))
	case branchASPAs:
		if filter.hasPrefix {
			return statusError, "", opererr.New(
				"show bgp rpki | aspas does not accept | limit prefix",
				"ASPA records are indexed by customer ASN, not IP prefix",
				"show bgp rpki | aspas | limit asn 65001",
			)
		}
		status, data, err := rp.aspasViewCommand(filter)
		if err != nil {
			return status, data, err
		}
		if len(trailing) == 0 {
			return status, data, nil
		}
		return applyRPKIGetPaths(data, append([]string{branchASPAs}, trailing...))
	default:
		status, data, err := rp.overviewCommand(recursive, filter)
		if err != nil {
			return status, data, err
		}
		return applyRPKIGetPaths(data, getPaths)
	}
}

func remainingGetPaths(firstRest, extra []string) []string {
	var out []string
	if len(firstRest) > 0 {
		out = append(out, strings.Join(firstRest, "."))
	}
	out = append(out, extra...)
	return out
}

// parseRPKILimits converts the `| limit` operations into the filter. The
// dispatcher has already judged each operation: its arity and key against the
// declared keys (pipeDecls) and its value against the key's kind (`ip-prefix`
// for prefix, `as-number` for asn), so the value arrives in its canonical form.
// This function only converts it. A value it cannot convert means the kind
// and this conversion disagree, a Ze defect answered as an internal fault and
// never as a second operator refusal (ai/rules/no-layering.md).
func parseRPKILimits(pipes []sdk.PipeOperation) (rpkiLimitFilter, error) {
	var filter rpkiLimitFilter
	for _, op := range pipes {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			continue
		}
		if len(op.Args) != 2 {
			return rpkiLimitFilter{}, rpkiLimitFault(op.Args, nil)
		}
		key := strings.ToLower(op.Args[0])
		val := op.Args[1]
		switch key {
		case limitKeyPrefix:
			_, ipnet, err := net.ParseCIDR(val)
			if err != nil {
				return rpkiLimitFilter{}, rpkiLimitFault(op.Args, err)
			}
			filter.prefix = ipnet.String()
			filter.hasPrefix = true
			_, bits := ipnet.Mask.Size()
			filter.prefixIPv4 = bits == 32
		case limitKeyASN:
			parsed, err := asn.Parse(val)
			if err != nil {
				return rpkiLimitFilter{}, rpkiLimitFault(op.Args, err)
			}
			filter.asn = parsed
			filter.hasASN = true
		default:
			return rpkiLimitFilter{}, rpkiLimitFault(op.Args, nil)
		}
	}
	return filter, nil
}

// rpkiLimitFault is the internal fault of a `| limit` operation the dispatcher
// passed and this plugin cannot read: the declaration and the conversion
// disagree, which no operator input can cause. The words are bounded before
// they are quoted.
func rpkiLimitFault(args []string, cause error) error {
	const echoMax = 64
	var tb textbuf.Buffer
	tb.Str("BUG: bgp-rpki: show bgp rpki | limit")
	for _, arg := range args {
		tb.Byte(' ').Quoted(arg[:min(len(arg), echoMax)])
	}
	tb.Str(" passed the dispatcher's judgment but does not convert")
	if cause != nil {
		tb.Str(": ").Err(cause)
	}
	return errors.New(tb.String())
}

func rpkiGetPaths(pipes []sdk.PipeOperation) []string {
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

// The why sentences of the retired `roa` and `aspa` spellings.
const (
	whyRetiredROA  = "ROA table queries moved onto show bgp rpki with | roas and | limit prefix / | limit asn"
	whyRetiredASPA = "ASPA table queries moved onto show bgp rpki with | aspas and | limit asn"
)

// rpkiRetiredSpellings declares the spellings `show bgp rpki` no longer
// accepts, which the dispatcher refuses with their fix before the command
// runs (docs/architecture/api/commands.md, "Per-command declarations"). A
// typed placeholder fills the fix only when the bound key's kind accepts the
// word: `roa 192.0.2.0/24` fills `| limit prefix`, `roa 64500` fills
// `| limit asn`, and any other word meets `roa *`, whose fix carries usage
// text and never the word. `status`, `summary` and `cache` are views of the
// command and run, so they have no entry.
func rpkiRetiredSpellings() []rpc.RetiredSpellingDecl {
	return []rpc.RetiredSpellingDecl{
		{Pattern: "roa", Why: whyRetiredROA, Replacement: commandShowRPKI + " | roas"},
		{Pattern: "roa <prefix>", Why: whyRetiredROA, Replacement: commandShowRPKI + " | roas | limit prefix <prefix>"},
		{Pattern: "roa <asn>", Why: whyRetiredROA, Replacement: commandShowRPKI + " | roas | limit asn <asn>"},
		{Pattern: "roa *", Why: whyRetiredROA, Replacement: commandShowRPKI + " | roas | limit prefix <pfx>"},
		{Pattern: "aspa", Why: whyRetiredASPA, Replacement: commandShowRPKI + " | aspas"},
		{Pattern: "aspa <asn>", Why: whyRetiredASPA, Replacement: commandShowRPKI + " | aspas | limit asn <asn>"},
		{Pattern: "aspa *", Why: whyRetiredASPA, Replacement: commandShowRPKI + " | aspas | limit asn <asn>"},
	}
}

// refuseUnknownRPKICommand answers a command this plugin does not serve. The
// dispatcher routes only the commands commandDecls declares, so it is reached
// by a caller that bypassed the registry.
func refuseUnknownRPKICommand(command string) error {
	return opererr.New(
		"unknown RPKI command: "+command,
		"bgp-rpki serves show bgp rpki and request bgp rpki validate",
		commandShowRPKI,
	)
}

// appendFullCacheServers writes the full RTR cache server array including
// preference, session-id, serial, and timers.
func appendFullCacheServers(b *textbuf.Buffer, snaps []SessionSnapshot) {
	b.Str(`"cache-servers":[`)
	for i, snap := range snaps {
		if i > 0 {
			b.Byte(',')
		}
		b.Str(`{"address":"`).Str(snap.Address).Byte('"')
		b.Str(`,"port":`).Uint16(snap.Port)
		b.Str(`,"preference":`).Uint8(snap.Preference)
		b.Str(`,"state":"`).Str(snap.State).Byte('"')
		b.Str(`,"synced":`).Bool(snap.Synced)
		b.Str(`,"version":`).Uint8(snap.Version)
		b.Str(`,"session-id":`).Uint(uint64(snap.SessionID))
		b.Str(`,"serial":`).Uint32(snap.Serial)
		b.Str(`,"refresh-interval":`).Int(int64(snap.RefreshInterval.Seconds()))
		b.Str(`,"retry-interval":`).Int(int64(snap.RetryInterval.Seconds()))
		b.Str(`,"expire-interval":`).Int(int64(snap.ExpireInterval.Seconds()))
		b.Byte('}')
	}
	b.Byte(']')
}

// overviewCommand answers `show bgp rpki`. When recursive is false and no ASN
// filter is active, `roas` and `aspas` emit lazy count summaries only and never
// serialize the full VRP/ASPA tables (R-7). Every VRP and ASPA counter counts
// what the `| limit` selected (countsOf), so a counter never totals the whole
// cache beside rows the `| limit` narrowed.
func (rp *rPKIPlugin) overviewCommand(recursive bool, filter rpkiLimitFilter) (string, any, error) {
	snaps := rp.snapshots()
	counts := rp.countsOf(filter)
	synced := syncedSessions(snaps)

	b := textbuf.Get()
	defer b.Release()
	b.Str(`{"running":`).Bool(rp.active.Load())
	b.Byte(',')
	rp.appendSummaryFields(b, snaps, counts)
	b.Str(`,"vrp-count-ipv4":`).Int(int64(counts.vrpIPv4))
	b.Str(`,"vrp-count-ipv6":`).Int(int64(counts.vrpIPv6))
	b.Str(`,"synced":`).Bool(synced > 0)
	rp.appendGlobalActions(b)
	rp.appendPeerActions(b)
	b.Byte(',')
	appendFullCacheServers(b, snaps)

	if recursive || filter.hasASN {
		b.Str(`,"roas":`)
		rp.appendROAEntriesArray(b, filter)
		b.Str(`,"aspas":`)
		rp.appendASPAEntriesArray(b, filter)
	} else {
		b.Str(`,"roas":{"total-vrps":`).Int(int64(counts.vrpIPv4 + counts.vrpIPv6))
		b.Str(`,"ipv4-vrps":`).Int(int64(counts.vrpIPv4))
		b.Str(`,"ipv6-vrps":`).Int(int64(counts.vrpIPv6)).Byte('}')
		b.Str(`,"aspas":{"total-records":`).Int(int64(counts.aspaRecords))
		b.Str(`,"enabled":`).Bool(rp.aspaEnabled.Load()).Byte('}')
	}

	b.Byte('}')
	return statusDone, json.RawMessage(b.String()), nil
}

func (rp *rPKIPlugin) roasViewCommand(filter rpkiLimitFilter) (string, any, error) {
	b := textbuf.Get()
	defer b.Release()

	if filter.hasPrefix {
		entries := rp.cache.Lookup(filter.prefix)
		if filter.hasASN {
			filtered := make([]DiagEntry, 0, len(entries))
			for _, e := range entries {
				if e.ASN == filter.asn {
					filtered = append(filtered, e)
				}
			}
			entries = filtered
		}
		b.Str(`{"prefix":"`).Str(filter.prefix).Byte('"')
		if filter.hasASN {
			b.Str(`,"asn":`).Str(asn.JSONValue(filter.asn))
		}
		b.Str(`,"synced":`).Bool(syncedSessions(rp.snapshots()) > 0)
		b.Str(`,"covering-vrps":`).Int(int64(len(entries)))
		b.Str(`,"covered":`).Bool(len(entries) > 0)
		b.Str(`,"roas":`)
		appendDiagEntries(b, entries)
		b.Byte('}')
		return statusDone, json.RawMessage(b.String()), nil
	}

	if filter.hasASN {
		entries, total := rp.cache.EntriesByASN(filter.asn, roaDiagLimit)
		b.Str(`{"asn":`).Str(asn.JSONValue(filter.asn))
		b.Str(`,"total-vrps":`).Int(int64(total))
		if total > roaDiagLimit {
			b.Str(`,"truncated":true,"limit":`).Int(int64(roaDiagLimit))
		}
		b.Str(`,"roas":`)
		appendDiagEntries(b, entries)
		b.Byte('}')
		return statusDone, json.RawMessage(b.String()), nil
	}

	v4, v6 := rp.cache.Count()
	total := v4 + v6
	entries := rp.cache.Entries(roaDiagLimit)

	b.Str(`{"total-vrps":`).Int(int64(total))
	b.Str(`,"ipv4-vrps":`).Int(int64(v4))
	b.Str(`,"ipv6-vrps":`).Int(int64(v6))
	if total > roaDiagLimit {
		b.Str(`,"truncated":true,"limit":`).Int(int64(roaDiagLimit))
	}
	b.Str(`,"roas":`)
	appendDiagEntries(b, entries)
	b.Byte('}')
	return statusDone, json.RawMessage(b.String()), nil
}

func (rp *rPKIPlugin) appendROAEntriesArray(b *textbuf.Buffer, filter rpkiLimitFilter) {
	if filter.hasASN {
		entries, _ := rp.cache.EntriesByASN(filter.asn, roaDiagLimit)
		appendDiagEntries(b, entries)
		return
	}
	appendDiagEntries(b, rp.cache.Entries(roaDiagLimit))
}

func appendDiagEntries(b *textbuf.Buffer, entries []DiagEntry) {
	b.Byte('[')
	for i, e := range entries {
		if i > 0 {
			b.Byte(',')
		}
		b.Str(`{"prefix":"`).Str(e.Prefix).Byte('"')
		b.Str(`,"max-length":`).Uint8(e.MaxLength)
		b.Str(`,"asn":`).Str(asn.JSONValue(e.ASN))
		b.Byte('}')
	}
	b.Byte(']')
}

func (rp *rPKIPlugin) aspasViewCommand(filter rpkiLimitFilter) (string, any, error) {
	b := textbuf.Get()
	defer b.Release()

	if filter.hasASN {
		providers := rp.aspaCache.lookupCustomer(filter.asn)
		b.Str(`{"customer-asn":`).Str(asn.JSONValue(filter.asn))
		if providers == nil {
			b.Str(`,"found":false,"aspas":[]}`)
			return statusDone, json.RawMessage(b.String()), nil
		}
		b.Str(`,"found":true,"aspas":[`)
		appendASPAEntry(b, filter.asn, providers)
		b.Str(`]}`)
		return statusDone, json.RawMessage(b.String()), nil
	}

	total := rp.aspaCache.count()
	entries := rp.aspaCache.Entries(aspaDiagLimit)
	b.Str(`{"total-records":`).Int(int64(total))
	b.Str(`,"enabled":`).Bool(rp.aspaEnabled.Load())
	if total > aspaDiagLimit {
		b.Str(`,"truncated":true,"limit":`).Int(int64(aspaDiagLimit))
	}
	b.Str(`,"aspas":[`)
	for i, e := range entries {
		if i > 0 {
			b.Byte(',')
		}
		appendASPAEntry(b, e.CustomerAS, e.Providers)
	}
	b.Str(`]}`)
	return statusDone, json.RawMessage(b.String()), nil
}

func (rp *rPKIPlugin) appendASPAEntriesArray(b *textbuf.Buffer, filter rpkiLimitFilter) {
	b.Byte('[')
	if filter.hasASN {
		if providers := rp.aspaCache.lookupCustomer(filter.asn); providers != nil {
			appendASPAEntry(b, filter.asn, providers)
		}
		b.Byte(']')
		return
	}
	for i, e := range rp.aspaCache.Entries(aspaDiagLimit) {
		if i > 0 {
			b.Byte(',')
		}
		appendASPAEntry(b, e.CustomerAS, e.Providers)
	}
	b.Byte(']')
}

func appendASPAEntry(b *textbuf.Buffer, customer uint32, providers []uint32) {
	b.Str(`{"customer-asn":`).Str(asn.JSONValue(customer))
	b.Str(`,"providers":[`)
	for i, p := range providers {
		if i > 0 {
			b.Byte(',')
		}
		b.Str(asn.JSONValue(p))
	}
	b.Str(`]}`)
}

func applyRPKIGetPaths(data any, paths []string) (string, any, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return statusError, "", err
	}
	var current any
	if err := json.Unmarshal(raw, &current); err != nil {
		return statusError, "", err
	}
	for _, path := range paths {
		next, walkErr := traverseRPKIGetPath(current, path)
		if walkErr != nil {
			return statusError, "", walkErr
		}
		current = next
	}
	out, err := json.Marshal(current)
	if err != nil {
		return statusError, "", err
	}
	return statusDone, json.RawMessage(out), nil
}

func traverseRPKIGetPath(root any, path string) (any, error) {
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
					"show bgp rpki | json",
				)
			}
			current = val
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil {
				return nil, rpkiInvalidIndexErr(seg, len(node))
			}
			if idx < 0 {
				return nil, rpkiInvalidIndexErr(seg, len(node))
			}
			if idx >= len(node) {
				return nil, rpkiInvalidIndexErr(seg, len(node))
			}
			current = node[idx]
		default:
			return nil, opererr.New(
				"cannot descend into scalar value at "+strconv.Quote(seg),
				"the selected value is not an object or array",
				"show bgp rpki | json",
			)
		}
	}
	return current, nil
}

func rpkiInvalidIndexErr(seg string, length int) error {
	return opererr.New(
		"invalid array index in | get: "+seg,
		"index must be a non-negative integer less than "+strconv.Itoa(length),
		"show bgp rpki | json",
	)
}
