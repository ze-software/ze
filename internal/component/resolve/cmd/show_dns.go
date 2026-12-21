// Design: docs/architecture/diagnostics/procfs-diagnostics.md -- DNS lookup and cache stats (dig replacement)
// Related: dns.go -- clear dns cache (same resolve component owner)

package cmd

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"strings"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/component/resolve/dns"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	defaultDNSLookupTimeout = 5 * time.Second
	cmdShowDNSLookup        = "show dns lookup"
	cmdShowDNSCacheList     = "show dns cache list"
	cmdShowDNSCacheRecord   = "show dns cache record"
	pipeOpLimit             = "limit"
	pipeOpStatistics        = "statistics"
	fixShowDNSCacheRecord   = "show dns cache record | limit name <name>"
	// resultKeyStatus is the answer key that carries a lookup's DNS status, or
	// why the cache cannot answer.
	resultKeyStatus = "status"
)

// dnsLookups is the one place Go names the record types `show dns lookup`
// answers. Each word selects the standard-library lookup that serves it when
// no Ze resolver is running, and its RR type number comes from the miekg/dns
// registry (mdns.StringToType) rather than from a second copy here. The
// enumeration at show/dns/lookup/type in ze-resolve-cmd.yang offers the same
// words to an operator; TestDNSLookupTypesMatchTheModel holds the two
// together, because neither side can be derived from the other
// (ai/rules/principles.md).
// enumeration: gated by TestDNSLookupTypesMatchTheModel
var dnsLookups = map[string]dnsStdlibLookup{
	"A":     lookupA,
	"AAAA":  lookupAAAA,
	"CNAME": lookupCNAME,
	"MX":    lookupMX,
	"NS":    lookupNS,
	"PTR":   lookupPTR,
	"TXT":   lookupTXT,
}

// dnsStdlibLookup answers the records of one type for name through the
// standard-library resolver.
type dnsStdlibLookup func(ctx context.Context, resolver *net.Resolver, name string) ([]string, error)

// dnsLookupTypes answers the words dnsLookups holds, sorted, for a refusal
// that names what an operator may write.
func dnsLookupTypes() []string {
	return slices.Sorted(maps.Keys(dnsLookups))
}

// dnsLookupStdlib answers the records of qtype for name through the standard
// library. A type dnsLookups does not hold is an error rather than an empty
// answer, so a caller that skipped the table cannot read "no records" for a
// type nothing looked up.
func dnsLookupStdlib(name, qtype string) ([]string, error) {
	lookup, ok := dnsLookups[qtype]
	if !ok {
		return nil, fmt.Errorf("dns lookup: unsupported type %s (use %s)", qtype, strings.Join(dnsLookupTypes(), ", "))
	}
	ctx, cancel := context.WithTimeout(context.Background(), defaultDNSLookupTimeout)
	defer cancel()
	return lookup(ctx, &net.Resolver{}, name)
}

func lookupA(ctx context.Context, resolver *net.Resolver, name string) ([]string, error) {
	return lookupIPFamily(ctx, resolver, name, true)
}

func lookupAAAA(ctx context.Context, resolver *net.Resolver, name string) ([]string, error) {
	return lookupIPFamily(ctx, resolver, name, false)
}

// lookupIPFamily keeps the addresses of one family out of a dual-stack answer.
func lookupIPFamily(ctx context.Context, resolver *net.Resolver, name string, ipv4 bool) ([]string, error) {
	ips, err := resolver.LookupIPAddr(ctx, name)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, ip := range ips {
		if (ip.IP.To4() != nil) == ipv4 {
			out = append(out, ip.IP.String())
		}
	}
	return out, nil
}

func lookupMX(ctx context.Context, resolver *net.Resolver, name string) ([]string, error) {
	mxs, err := resolver.LookupMX(ctx, name)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, mx := range mxs {
		out = append(out, mx.Host)
	}
	return out, nil
}

func lookupNS(ctx context.Context, resolver *net.Resolver, name string) ([]string, error) {
	nss, err := resolver.LookupNS(ctx, name)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, ns := range nss {
		out = append(out, ns.Host)
	}
	return out, nil
}

func lookupTXT(ctx context.Context, resolver *net.Resolver, name string) ([]string, error) {
	return resolver.LookupTXT(ctx, name)
}

func lookupCNAME(ctx context.Context, resolver *net.Resolver, name string) ([]string, error) {
	cname, err := resolver.LookupCNAME(ctx, name)
	if err != nil {
		return nil, err
	}
	if cname != "" {
		return []string{cname}, nil
	}
	return nil, nil
}

func lookupPTR(ctx context.Context, resolver *net.Resolver, name string) ([]string, error) {
	return resolver.LookupAddr(ctx, name)
}

func init() {
	command.RegisterShape([]string{cmdShowDNSLookup}, command.ShapeDoc)
	command.RegisterAddressFields([]string{cmdShowDNSLookup})

	dnsCacheColumns := command.ColumnOrder{keyName, keyType, "ttl-seconds", keyRecords}

	command.RegisterShape([]string{cmdShowDNSCacheList}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowDNSCacheList}, dnsCacheColumns)
	command.RegisterAddressFields([]string{cmdShowDNSCacheList})
	// `| statistics` is a view: it replaces the cache rows with the counters,
	// so the dispatcher hands the command nothing typed after it.
	command.RegisterPipeFilters([]string{cmdShowDNSCacheList}, command.PipeFilter{
		Name:           pipeOpStatistics,
		Description:    "Show DNS cache hit, miss, eviction, expiry, and hit-rate counters",
		Argument:       command.ArgNone,
		ReplacesAnswer: true,
	})

	command.RegisterShape([]string{cmdShowDNSCacheRecord}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowDNSCacheRecord}, dnsCacheColumns)
	command.RegisterAddressFields([]string{cmdShowDNSCacheRecord})
	command.RegisterPipeFilters([]string{cmdShowDNSCacheRecord}, command.PipeFilter{
		Name:        pipeOpLimit,
		Description: "Select one DNS cache record by exact cache key name",
		Argument:    command.ArgText,
		Keys:        []string{keyName},
		KeyKinds:    map[string]string{keyName: command.ValueKindName},
	})
	// One word after the command is the cache key name; the dispatcher
	// rewrites it into `| limit name <name>` (command.CanonicalLine).
	command.RegisterDefaultSelector([]string{cmdShowDNSCacheRecord}, command.SelectByKey(keyName))

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: "ze-resolve:show-dns-lookup", Handler: handleDNSLookup},
		pluginserver.RPCRegistration{WireMethod: "ze-resolve:show-dns-cache-list", Handler: handleDNSCacheList},
		pluginserver.RPCRegistration{WireMethod: "ze-resolve:show-dns-cache-record", Handler: handleDNSCacheRecord},
	)
}

// handleDNSCacheList serves `show dns cache list`, and its counters with
// `| statistics`. It reads only the pipe: the model declares no leaf for the
// command, so the dispatcher runs the view word `statistics` as its pipe and
// refuses any other word (the retired `stats` included), naming the view,
// before this handler runs.
func handleDNSCacheList(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if command.HasPipeOperation(validated.PipeOperations(), pipeOpStatistics) {
		return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(getDNSCacheStats())}, nil
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(getDNSCacheEntries(""))}, nil
}

// handleDNSCacheRecord serves `show dns cache record | limit name <name>`. The
// dispatcher judges the words typed after the command (one word is the name)
// and the name by its kind, so this handler reads only the pipe. A name the
// cache does not hold is refused, listing names it holds.
func handleDNSCacheRecord(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	names := command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, keyName)
	if len(names) == 0 {
		return plugin.OperatorErrorResponse(opererr.New(
			"dns cache record: missing record name",
			"show dns cache record inspects one cache key; use show dns cache list for all entries",
			fixShowDNSCacheRecord,
		)), nil
	}
	if len(names) > 1 {
		return plugin.OperatorErrorResponse(opererr.New(
			"dns cache record: multiple limit name filters are not supported",
			"show dns cache record inspects one record name at a time",
			fixShowDNSCacheRecord,
		)), nil
	}
	answer := getDNSCacheEntries(names[0])
	// The count is present only when a cache answered; an unavailable cache
	// answers its status instead.
	if count, counted := answer[keyCount].(int); counted && count == 0 {
		return plugin.OperatorErrorResponse(unknownCacheRecord(names[0], heldCacheNames())), nil
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(answer)}, nil
}

// cacheRecordNamesMax bounds the names an unknown-record refusal lists: a cache
// can hold thousands, and show dns cache list prints them all.
const cacheRecordNamesMax = 16

// heldCacheNames answers the distinct names the DNS cache holds, sorted, or
// nil when no cache is running.
func heldCacheNames() []string {
	if resolvers == nil || resolvers.DNS == nil {
		return nil
	}
	entries := resolvers.DNS.CacheEntries()
	held := make([]string, 0, len(entries))
	for i := range entries {
		held = append(held, entries[i].Name)
	}
	slices.Sort(held)
	return slices.Compact(held)
}

// unknownCacheRecord refuses a record name the DNS cache does not hold,
// listing at most cacheRecordNamesMax of the names it holds, so an unknown
// name never answers an empty table.
func unknownCacheRecord(name string, held []string) *opererr.Error {
	var why textbuf.Buffer
	switch {
	case len(held) == 0:
		why.Str("the DNS cache holds no record")
	case len(held) <= cacheRecordNamesMax:
		why.Str("the DNS cache holds records named ").Join(held, ", ")
	default:
		why.Str("the DNS cache holds records named ").Join(held[:cacheRecordNamesMax], ", ").
			Str(" and ").Int(int64(len(held) - cacheRecordNamesMax)).Str(" more")
	}
	var problem textbuf.Buffer
	problem.Str("dns cache record: no cached record is named ").Quoted(name)
	return opererr.New(problem.String(), why.String(), cmdShowDNSCacheList)
}

func handleDNSLookup(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := recordWords(validated)
	name := ""
	qtype := "A"

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case argType:
			if i+1 < len(args) {
				i++
				qtype = strings.ToUpper(args[i])
			}
		default:
			if name == "" {
				name = args[i]
			}
		}
	}

	if name == "" {
		return &plugin.Response{Status: plugin.StatusError, Error: "dns lookup: missing hostname"}, nil
	}
	if len(name) > 253 {
		return &plugin.Response{Status: plugin.StatusError, Error: "dns lookup: hostname exceeds 253-character limit"}, nil
	}

	if _, ok := dnsLookups[qtype]; !ok {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "dns lookup: unsupported type " + qtype + " (use " + strings.Join(dnsLookupTypes(), ", ") + ")",
		}, nil
	}
	// The RR type number is the miekg/dns registry's, which is the one place
	// the number is declared; dnsLookups holds the word alone.
	qtypeNum, ok := mdns.StringToType[qtype]
	if !ok {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "dns lookup: type " + qtype + " has no RR type number in the DNS registry",
		}, nil
	}

	start := time.Now()
	var records []string
	var ttl uint32
	var status dns.Status
	var lookupErr error

	if resolvers != nil && resolvers.DNS != nil {
		records, ttl, status, lookupErr = resolvers.DNS.ResolveWithTTL(name, qtypeNum)
	} else {
		records, lookupErr = dnsLookupStdlib(name, qtype)
	}

	queryTime := time.Since(start)

	result := map[string]any{
		keyName:         name,
		keyType:         qtype,
		keyRecords:      records,
		keyCount:        len(records),
		"ttl":           ttl,
		"query-time-ms": float64(queryTime.Microseconds()) / 1000.0,
	}

	if lookupErr != nil {
		var dnsErr *net.DNSError
		if errors.As(lookupErr, &dnsErr) && dnsErr.IsNotFound {
			result[resultKeyStatus] = "NXDOMAIN"
		} else {
			result["error"] = lookupErr.Error()
		}
	}

	// The Ze resolver answers a non-success RCODE with no error, so without the
	// status this line reads exactly like a name that resolved to nothing. The
	// stdlib path above reaches the same field through net.DNSError, which is
	// the only signal it carries.
	if lookupErr == nil && status != dns.StatusUnspecified && status != dns.StatusSuccess {
		result[resultKeyStatus] = status.String()
	}

	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map(result)}, nil
}

func getDNSCacheStats() map[string]any {
	if resolvers == nil || resolvers.DNS == nil {
		return map[string]any{
			resultKeyStatus: msgCacheUnavailable,
		}
	}
	s := resolvers.DNS.CacheStats()
	total := s.Hits + s.Misses
	var hitRate, missRate float64
	if total > 0 {
		hitRate = float64(s.Hits) / float64(total) * 100
		missRate = float64(s.Misses) / float64(total) * 100
	}
	return map[string]any{
		keyEntries:  s.Entries,
		"capacity":  s.Capacity,
		"hits":      s.Hits,
		"misses":    s.Misses,
		"hit-rate":  hitRate,
		"miss-rate": missRate,
		"evictions": s.Evictions,
		"expired":   s.Expired,
	}
}

func getDNSCacheEntries(filterName string) map[string]any {
	if resolvers == nil {
		return map[string]any{
			resultKeyStatus: msgCacheUnavailable,
		}
	}
	if resolvers.DNS == nil {
		return map[string]any{
			resultKeyStatus: msgCacheUnavailable,
		}
	}
	entries := resolvers.DNS.CacheEntries()
	all := make([]map[string]any, len(entries))
	for i, e := range entries {
		all[i] = map[string]any{
			keyName:       e.Name,
			keyType:       e.TypeName,
			keyRecords:    e.Records,
			"ttl-seconds": e.TTLSeconds,
		}
	}
	if filterName == "" {
		return map[string]any{
			keyEntries: all,
			keyCount:   len(all),
		}
	}
	filtered := make([]map[string]any, 0)
	for _, e := range all {
		if name, _ := e[keyName].(string); name == filterName {
			filtered = append(filtered, e)
		}
	}
	return map[string]any{
		keyEntries: filtered,
		keyCount:   len(filtered),
		"filter":   filterName,
	}
}
