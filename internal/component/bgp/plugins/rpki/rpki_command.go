// Design: docs/guide/rpki.md — lazy structured-tree command handlers for show bgp rpki
// Related: rpki.go — plugin registration, commandDecls, pipeDecls
// Related: rpki_status.go — action and peer-action JSON builders

package rpki

import (
	"encoding/json"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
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

	branchCacheServers = "cache-servers"
	branchROAs         = "roas"
	branchASPAs        = "aspas"
)

type rpkiLimitFilter struct {
	prefix    string
	hasPrefix bool
	asn       uint32
	hasASN    bool
}

// showRPKICommand serves the unified lazy `show bgp rpki` command tree.
// Bare `show bgp rpki` emits settings, counters, effective actions, full-RTR
// `cache-servers[]`, and lazy counts for `roas` and `aspas` without ever
// serializing full VRP or ASPA tables.
func (rp *rPKIPlugin) showRPKICommand(args []string, pipes []sdk.PipeOperation) (string, any, error) {
	if len(args) > 0 {
		return statusError, "", refuseRPKIPositionalArgs(args)
	}

	filter, err := parseRPKILimits(pipes)
	if err != nil {
		return statusError, "", err
	}

	wantStatus := hasPipeOp(pipes, pipeOpStatus)
	wantSummary := hasPipeOp(pipes, pipeOpSummary)
	if wantStatus && wantSummary {
		return statusError, "", opererr.New(
			"cannot combine | status and | summary on show bgp rpki",
			"status and summary are mutually exclusive views",
			"show bgp rpki | status",
		)
	}
	if wantStatus {
		return rp.statusCommand()
	}
	if wantSummary {
		return rp.summaryCommand()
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

func parseRPKILimits(pipes []sdk.PipeOperation) (rpkiLimitFilter, error) {
	var filter rpkiLimitFilter
	for _, op := range pipes {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			continue
		}
		if len(op.Args) != 2 {
			return rpkiLimitFilter{}, opererr.New(
				"show bgp rpki | limit requires <key> <value>",
				"valid limit keys for show bgp rpki are prefix and asn",
				"show bgp rpki | roas | limit prefix 192.0.2.0/24",
			)
		}
		key := strings.ToLower(op.Args[0])
		val := op.Args[1]
		switch key {
		case limitKeyPrefix:
			_, ipnet, err := net.ParseCIDR(val)
			if err != nil {
				return rpkiLimitFilter{}, opererr.New(
					"invalid prefix in | limit prefix: "+val,
					"prefix must be a valid IPv4 or IPv6 CIDR such as 192.0.2.0/24",
					"show bgp rpki | roas | limit prefix 192.0.2.0/24",
				)
			}
			filter.prefix = ipnet.String()
			filter.hasPrefix = true
		case limitKeyASN:
			parsed, err := asn.Parse(val)
			if err != nil {
				return rpkiLimitFilter{}, opererr.New(
					"invalid ASN in | limit asn: "+val,
					"ASN must be a valid 32-bit AS number in range 0..4294967295",
					"show bgp rpki | roas | limit asn 65001",
				)
			}
			filter.asn = parsed
			filter.hasASN = true
		default:
			return rpkiLimitFilter{}, opererr.New(
				"unknown | limit key for show bgp rpki: "+op.Args[0],
				"valid limit keys for show bgp rpki are prefix and asn",
				"show bgp rpki | roas | limit prefix 192.0.2.0/24",
			)
		}
	}
	return filter, nil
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

func refuseRPKIPositionalArgs(args []string) error {
	sub := strings.ToLower(args[0])
	switch sub {
	case pipeOpStatus:
		return opererr.New(
			`"show bgp rpki status" is retired`,
			"RPKI status moved onto show bgp rpki as the | status pipe view",
			"show bgp rpki | status",
		)
	case "summary":
		return opererr.New(
			`"show bgp rpki summary" is retired`,
			"RPKI summary moved onto show bgp rpki as the | summary pipe view",
			"show bgp rpki | summary",
		)
	case "cache":
		return opererr.New(
			`"show bgp rpki cache" is retired`,
			"RPKI cache server inspection moved onto show bgp rpki as the | cache pipe view",
			"show bgp rpki | cache",
		)
	case "roa":
		fix := "show bgp rpki | roas"
		if len(args) > 1 && args[1] != "" {
			fix = "show bgp rpki | roas | limit prefix " + args[1]
		}
		return opererr.New(
			`"show bgp rpki roa" is retired`,
			"ROA table queries moved onto show bgp rpki with | roas and | limit prefix / | limit asn",
			fix,
		)
	case "aspa":
		fix := "show bgp rpki | aspas"
		if len(args) > 1 && args[1] != "" {
			fix = "show bgp rpki | aspas | limit asn " + args[1]
		}
		return opererr.New(
			`"show bgp rpki aspa" is retired`,
			"ASPA table queries moved onto show bgp rpki with | aspas and | limit asn",
			fix,
		)
	default:
		return opererr.New(
			"show bgp rpki does not accept positional arguments",
			"use pipe views (| status, | summary, | cache, | roas, | aspas) or | limit prefix / | limit asn",
			"show bgp rpki",
		)
	}
}

func refuseRetiredRPKICommand(command string, args []string) error {
	switch command {
	case "show bgp rpki status":
		return refuseRPKIPositionalArgs([]string{pipeOpStatus})
	case "show bgp rpki summary":
		return refuseRPKIPositionalArgs([]string{"summary"})
	case "show bgp rpki cache":
		return refuseRPKIPositionalArgs([]string{"cache"})
	case "show bgp rpki roa":
		return refuseRPKIPositionalArgs(append([]string{"roa"}, args...))
	case "show bgp rpki aspa":
		return refuseRPKIPositionalArgs(append([]string{"aspa"}, args...))
	default:
		return opererr.New(
			"unknown RPKI command: "+command,
			"bgp-rpki serves show bgp rpki and request bgp rpki validate",
			"show bgp rpki",
		)
	}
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
// serialize the full VRP/ASPA tables (R-7).
func (rp *rPKIPlugin) overviewCommand(recursive bool, filter rpkiLimitFilter) (string, any, error) {
	snaps := rp.snapshots()
	v4, v6 := rp.cache.Count()
	totalVRPs := v4 + v6
	aspaTotal := rp.aspaCache.count()
	synced := syncedSessions(snaps)

	b := textbuf.Get()
	defer b.Release()
	b.Str(`{"running":`).Bool(rp.active.Load())
	b.Byte(',')
	rp.appendSummaryFields(b, snaps)
	b.Str(`,"vrp-count-ipv4":`).Int(int64(v4))
	b.Str(`,"vrp-count-ipv6":`).Int(int64(v6))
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
		b.Str(`,"roas":{"total-vrps":`).Int(int64(totalVRPs))
		b.Str(`,"ipv4-vrps":`).Int(int64(v4))
		b.Str(`,"ipv6-vrps":`).Int(int64(v6)).Byte('}')
		b.Str(`,"aspas":{"total-records":`).Int(int64(aspaTotal))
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
