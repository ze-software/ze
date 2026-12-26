package cmd

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	mdns "github.com/miekg/dns"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/resolve"
	"github.com/ze-software/ze/internal/component/resolve/dns"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	dnsmock "github.com/ze-software/ze/internal/test/mock/dns"
)

func dnsCacheMap(t *testing.T, resp *plugin.Response) plugin.Map {
	t.Helper()
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "expected plugin.Map response data")
	return data
}

func assertDNSCacheKeys(t *testing.T, data plugin.Map, want ...string) {
	t.Helper()
	got := make([]string, 0, len(data))
	for key := range data {
		got = append(got, key)
	}
	assert.ElementsMatch(t, want, got)
}

func TestDNSLookup_Wiring(t *testing.T) {
	resp, err := handleDNSLookup(nil, commandtest.Args("localhost"))
	if err != nil {
		t.Fatal(err)
	}
	data, ok := resp.Data.(plugin.Map)
	if !ok {
		t.Fatal("expected map response")
	}
	if _, exists := data["name"]; !exists {
		t.Error("missing name field")
	}
	if _, exists := data["type"]; !exists {
		t.Error("missing type field")
	}
}

func TestDNSCacheStats_WithResolver(t *testing.T) {
	withTestResolver(t, func() {
		args := commandtest.Args().WithPipeOperations([]command.PipeOperation{
			{Name: pipeOpStatistics},
		})
		resp, err := handleDNSCacheList(nil, args)
		require.NoError(t, err)
		assert.Equal(t, plugin.StatusDone, resp.Status)
		data := dnsCacheMap(t, resp)
		assertDNSCacheKeys(t, data,
			"capacity",
			"entries",
			"evictions",
			"expired",
			"hit-rate",
			"hits",
			"miss-rate",
			"misses",
		)
	})
}

// requireDNSCacheListRefusal answers the operator error the dispatcher's one
// judgment (command.CanonicalLine) gives line, a `show dns cache list` line
// holding words the command does not take, after checking the three parts
// every such refusal carries: the problem names words the command does not
// take, the why names the view `statistics`, and the fix is exactly the
// command in its pipe form, never a refused word.
func requireDNSCacheListRefusal(t *testing.T, line string) *opererr.Error {
	t.Helper()
	require.NoError(t, command.RegisterCommandPath(cmdShowDNSCacheList))
	_, err := command.CanonicalLine(line)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "%q: want an operator refusal, got %v", line, err)
	assert.Contains(t, refusal.Problem(), "does not take", line)
	assert.Contains(t, refusal.Why(), pipeOpStatistics, "%q: the why names the view", line)
	assert.Equal(t, "show dns cache list | statistics", refusal.Fix(), line)
	return refusal
}

// VALIDATES: the words typed after `show dns cache list` are judged by the
// dispatcher (command.CanonicalLine) against the model, which declares no
// leaf on the command, before the handler runs: the view word `statistics`
// runs as `| statistics`, and the word `stats` (the former `show dns cache
// stats`) is refused as a word the command does not take, with the view as
// its fix. The removed ze-resolve:show-dns-cache-stats RPC stays unregistered.
// PREVENTS: a word the command does not take reaching the handler, or the
// removed RPC coming back. Replaces the handler's own refusal (deleted with
// fixShowDNSCacheStats), which the dispatcher made unreachable.
func TestDNSCacheStats_RejectsActionLikeArgs(t *testing.T) {
	require.NoError(t, command.RegisterCommandPath(cmdShowDNSCacheList))
	got, err := command.CanonicalLine(cmdShowDNSCacheList + " " + pipeOpStatistics)
	require.NoError(t, err)
	assert.Equal(t, "show dns cache list | statistics", got)

	_ = requireDNSCacheListRefusal(t, cmdShowDNSCacheList+" stats")

	for _, r := range plugindispatch.AllBuiltinRPCs() {
		assert.NotEqual(t, "ze-resolve:show-dns-cache-stats", r.WireMethod,
			"retired ze-resolve:show-dns-cache-stats must not be registered")
	}
}

func TestDNSCacheEntries_NoResolver(t *testing.T) {
	old := resolvers
	resolvers = nil
	defer func() { resolvers = old }()

	resp, err := handleDNSCacheList(nil, commandtest.Args())
	require.NoError(t, err)
	data := dnsCacheMap(t, resp)
	assert.Equal(t, plugin.Map{"status": "DNS cache not available"}, data)
}

func TestDNSCacheList_WithResolver(t *testing.T) {
	withTestResolver(t, func() {
		resp, err := handleDNSCacheList(nil, commandtest.Args())
		require.NoError(t, err)
		assert.Equal(t, plugin.StatusDone, resp.Status)
		data := dnsCacheMap(t, resp)
		assertDNSCacheKeys(t, data, "count", "entries")
		assert.Equal(t, 0, data["count"])
		entries, ok := data["entries"].([]map[string]any)
		require.True(t, ok, "entries should be a list of DNS cache entry maps")
		assert.Empty(t, entries)
	})
}

// VALIDATES: an action-like word typed after `show dns cache list` is refused
// by the dispatcher (command.CanonicalLine) before the handler runs: the
// former `stats` and the sibling command's `record example.com` are words
// the command does not take, and each refusal quotes the line, names the view
// `statistics`, and gives `show dns cache list | statistics` as the fix,
// with no refused word in it.
// PREVENTS: a word after `show dns cache list` reaching the handler, which
// reads only the pipe, so the full cache would answer a question the operator
// did not ask. Replaces the handler's own refusal, which the dispatcher made
// unreachable.
func TestDNSCacheList_RejectsActionLikeArgs(t *testing.T) {
	tests := []struct {
		name string
		args string
	}{
		{name: "stats keyword", args: "stats"},
		{name: "record keyword with hostname", args: "record example.com"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			line := cmdShowDNSCacheList + " " + tt.args
			refusal := requireDNSCacheListRefusal(t, line)
			assert.Contains(t, refusal.Problem(), line, "the problem quotes the line as typed")
			for word := range strings.FieldsSeq(tt.args) {
				assert.NotContains(t, refusal.Fix(), word, "the fix carries no refused word")
			}
		})
	}
}

// withSeededResolver runs fn with a resolver whose cache holds one A record
// for name: a loopback DNS stub answers it, and one lookup caches it.
func withSeededResolver(t *testing.T, name string, fn func()) {
	t.Helper()
	stub, err := dnsmock.Start("127.0.0.1:0")
	require.NoError(t, err)
	defer func() { require.NoError(t, stub.Close()) }()
	// A non-zero TTL, because the cache stores no zero-TTL answer.
	stub.Set(name, mdns.TypeA, dnsmock.Answer{TTL: 300, Addresses: []netip.Addr{netip.MustParseAddr("192.0.2.1")}})

	old := resolvers
	resolvers = &resolve.Resolvers{
		DNS: dns.NewResolver(dns.ResolverConfig{Servers: []string{stub.Addr().String()}, Timeout: 5, CacheSize: 100}),
	}
	defer func() {
		resolvers.DNS.Close()
		resolvers = old
	}()
	records, err := resolvers.DNS.ResolveA(name)
	require.NoError(t, err)
	require.Contains(t, records, "192.0.2.1")
	require.Len(t, resolvers.DNS.CacheEntries(), 1, "the lookup of %q cached one record", name)
	fn()
}

// VALIDATES: `show dns cache record | limit name <name>` answers the records
// the cache holds under that name: status Done, exactly the keys count,
// entries and filter, filter equal to the name, and the one entry. The
// name-kind owner rule: a name the cache does not hold is refused, listing
// the names it holds (bounded), never answered as an empty table (AC-13
// exception: the handler answered no rows).
// PREVENTS: a by-name answer losing its shape, or an unknown name answering
// no rows.
func TestDNSCacheRecords_FilterByName(t *testing.T) {
	byName := func(name string) command.ValidatedArgs {
		return commandtest.Args().WithPipeOperations([]command.PipeOperation{
			{Name: pipeOpLimit, Args: []string{keyName, name}},
		})
	}
	withSeededResolver(t, "example.com", func() {
		resp, err := handleDNSCacheRecord(nil, byName("example.com"))
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status, "error: %s", resp.Error)
		data := dnsCacheMap(t, resp)
		assertDNSCacheKeys(t, data, "count", "entries", "filter")
		assert.Equal(t, "example.com", data["filter"])
		assert.Equal(t, 1, data[keyCount])
		entries, ok := data[keyEntries].([]map[string]any)
		require.True(t, ok, "entries is %T", data[keyEntries])
		require.Len(t, entries, 1)
		assert.Equal(t, "example.com", entries[0][keyName])

		// A name the cache does not hold is refused, listing the held one.
		resp, err = handleDNSCacheRecord(nil, byName("example.net"))
		require.NoError(t, err)
		assert.Equal(t, plugin.StatusError, resp.Status)
		assert.Contains(t, resp.Error, `no cached record is named "example.net"`)
		assert.Contains(t, resp.Error, "the DNS cache holds records named example.com")
	})

	withTestResolver(t, func() {
		args := commandtest.Args().WithPipeOperations([]command.PipeOperation{
			{Name: pipeOpLimit, Args: []string{keyName, "example.com"}},
		})
		resp, err := handleDNSCacheRecord(nil, args)
		require.NoError(t, err)
		assert.Equal(t, plugin.StatusError, resp.Status)
		assert.Contains(t, resp.Error, `no cached record is named "example.com"`)
		assert.Contains(t, resp.Error, "the DNS cache holds no record")
		assert.Contains(t, resp.Error, cmdShowDNSCacheList)
	})

	held := make([]string, 0, cacheRecordNamesMax+2)
	for i := range cacheRecordNamesMax + 2 {
		held = append(held, "host"+string(rune('a'+i))+".example.")
	}
	refusal := unknownCacheRecord("nope.example.", held)
	assert.Contains(t, refusal.Why(), "hosta.example.")
	assert.NotContains(t, refusal.Why(), held[cacheRecordNamesMax])
	assert.Contains(t, refusal.Why(), " and 2 more")
	assert.Equal(t, "the DNS cache holds records named a., b.", unknownCacheRecord("c.", []string{"a.", "b."}).Why())
}

func TestDNSCacheRecords_MissingName(t *testing.T) {
	resp, err := handleDNSCacheRecord(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "| limit name <name>")
}

// VALIDATES: `show dns cache record` registers `| limit name <name>`, requires
// `| limit name` on bare invocation with the pipe fix, narrows via `| limit name`,
// and refuses unknown keys and retired positional arguments.
// PREVENTS: Class K display-selector regressions on DNS cache record inspection.
func TestResolveClassKDisplayCommandsLimitByKey(t *testing.T) {
	filters := command.PipeFiltersForCommand(cmdShowDNSCacheRecord)
	require.Len(t, filters, 1)
	assert.Equal(t, pipeOpLimit, filters[0].Name)
	assert.Equal(t, command.ArgText, filters[0].Argument)
	assert.Equal(t, []string{keyName}, filters[0].Keys)

	line, err := command.ReadDispatchLine("show dns cache record | limit name example.com")
	require.NoError(t, err)
	require.Len(t, line.DeclaredOperations(), 1)
	assert.True(t, slices.Equal(line.DeclaredOperations()[0].Args, []string{keyName, "example.com"}))

	badLine, err := command.ReadDispatchLine("show dns cache record | limit bogus example.com")
	require.NoError(t, err)
	require.Error(t, badLine.ResidualRefusal())

	assert.Equal(t, map[string]string{keyName: command.ValueKindName}, filters[0].KeyKinds)

	// One word after the command is the name of the default key, rewritten by
	// the dispatcher into the pipe form; two words are refused with the
	// | limit fix (AC-9). The handler reads only the pipe.
	require.NoError(t, command.RegisterCommandPath(cmdShowDNSCacheRecord))
	got, err := command.CanonicalLine("show dns cache record example.com")
	require.NoError(t, err)
	assert.Equal(t, "show dns cache record | limit name example.com", got)
	_, err = command.CanonicalLine("show dns cache record example.com example.net")
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "two words: want an operator refusal, got %v", err)
	// The fix carries the name kind's example, so it runs when pasted; the
	// handler's own refusal (fixShowDNSCacheRecord) keeps the usage text.
	assert.Equal(t, "show dns cache record | limit name name1", refusal.Fix())
}

// TestShowDNSLookupRefusesWithoutDNSClient verifies AC-16: when neither
// resolvers.DNS nor a network.DNSClient is registered, `show dns lookup`
// refuses with the structured reason and fix instead of falling back to Go's
// stdlib resolver; when a network.DNSClient is registered, A, AAAA, TXT, and
// PTR lookups route through it.
//
// VALIDATES: spec-names-never-through-resolv-conf AC-16.
// PREVENTS: `show dns lookup` falling back to net.Resolver / /etc/resolv.conf.
func TestShowDNSLookupRefusesWithoutDNSClient(t *testing.T) {
	old := resolvers
	resolvers = nil
	t.Cleanup(func() { resolvers = old })
	restoreEmpty := network.RegisterDNSClient(nil)
	t.Cleanup(restoreEmpty)

	for _, args := range [][]string{
		{"router1.example.test"},
		{"router1.example.test", argType, "TXT"},
		{"router1.example.test", argType, "MX"},
		{"192.0.2.5", argType, "PTR"},
	} {
		resp, err := handleDNSLookup(nil, commandtest.Args(args...))
		require.NoError(t, err)
		assert.Equal(t, plugin.StatusError, resp.Status, "args %v must refuse without DNS client", args)
		assert.Contains(t, resp.Error, "Ze asks only the DNS servers")
		assert.Contains(t, resp.Error, "fix: set system name-server")
	}

	restoreDNS := network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
		switch {
		case name == "router1.example.test" && qtype == network.DNSTypeA:
			return []string{"192.0.2.5"}, 60, "NOERROR", nil
		case name == "router1.example.test" && qtype == network.DNSTypeTXT:
			return []string{"v=ze"}, 60, "NOERROR", nil
		case name == "5.2.0.192.in-addr.arpa." && qtype == network.DNSTypePTR:
			return []string{"router1.example.test."}, 60, "NOERROR", nil
		default:
			return nil, 0, "NOERROR", nil
		}
	}))
	t.Cleanup(restoreDNS)

	respA, err := handleDNSLookup(nil, commandtest.Args("router1.example.test"))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, respA.Status)
	dataA := dnsCacheMap(t, respA)
	assert.Equal(t, []string{"192.0.2.5"}, dataA[keyRecords])

	respTXT, err := handleDNSLookup(nil, commandtest.Args("router1.example.test", argType, "TXT"))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, respTXT.Status)
	dataTXT := dnsCacheMap(t, respTXT)
	assert.Equal(t, []string{"v=ze"}, dataTXT[keyRecords])

	respPTR, err := handleDNSLookup(nil, commandtest.Args("192.0.2.5", argType, "PTR"))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, respPTR.Status)
	dataPTR := dnsCacheMap(t, respPTR)
	assert.Equal(t, []string{"router1.example.test."}, dataPTR[keyRecords])
}

// TestShowDNSLookupRefusesWithEmptyResolver verifies AC-16 when the daemon
// has initialized resolvers.DNS with zero configured or learned servers:
// handleDNSLookup falls through to the shared lookup / registered no-server
// refusal hook instead of returning a raw error inside StatusDone.
//
// VALIDATES: spec-names-never-through-resolv-conf AC-16.
// PREVENTS: a non-nil resolvers.DNS with 0 servers bypassing the Section 1
// refusal and doctor-dns-no-server recording.
func TestShowDNSLookupRefusesWithEmptyResolver(t *testing.T) {
	emptyDNS := dns.NewResolver(dns.ResolverConfig{Timeout: 1})
	t.Cleanup(emptyDNS.Close)

	old := resolvers
	resolvers = &resolve.Resolvers{DNS: emptyDNS}
	t.Cleanup(func() { resolvers = old })

	var recordedHost string
	restoreRefusal := network.RegisterNoServerRefusal(func(target string) *opererr.Error {
		recordedHost = target
		return network.NoServerError(target, network.NoServerSpec{
			Reason: network.NoServerNoneConfiguredOrLearned,
		})
	})
	t.Cleanup(restoreRefusal)
	restoreClient := network.RegisterDNSClient(nil)
	t.Cleanup(restoreClient)

	resp, err := handleDNSLookup(nil, commandtest.Args("peer.example.test"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Equal(t, "peer.example.test", recordedHost)
	assert.Contains(t, resp.Error, "Ze asks only the DNS servers")
	assert.Contains(t, resp.Error, "fix: set system name-server")
}
