// Design: docs/architecture/config/yang-config-design.md -- Option A listener source-address on service dns-resolver
// Related: config.go -- parseForward, parseUpstream
// Related: state.go -- forwardUpstreams (AC-23)

package dnsresolver

import (
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/dnssource"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestDNSResolverOptionASourceResolution proves Option A listener resolution
// on service dns-resolver forward server entries: single match, explicit
// source-listener, ambiguous match, zero match, dangling name, wildcard
// listener, family mismatch, mutual exclusion, missing source, and unspecified
// source addresses.
func TestDNSResolverOptionASourceResolution(t *testing.T) {
	baseJSON := func(listeners, server string) string {
		return `{"service":{"dns-resolver":{"enabled":"true",` +
			`"listener":{` + listeners + `},` +
			`"allow-from":["127.0.0.0/8"],` +
			`"forward":{"server":[` + server + `]}}}}`
	}

	t.Run("source-address auto", func(t *testing.T) {
		cfg, err := parseConfig(baseJSON(`"lan":{"ip":"127.0.0.1"}`, `{"ip":"192.0.2.53","source-address":"auto"}`))
		require.NoError(t, err)
		require.Len(t, cfg.Forward, 1)
		assert.NoError(t, cfg.Forward[0].SourceErr)
		assert.True(t, cfg.Forward[0].Source.IsAuto())
	})

	t.Run("source-address listener single IPv4 match", func(t *testing.T) {
		cfg, err := parseConfig(baseJSON(`"lan":{"ip":"127.0.0.1"}`, `{"ip":"192.0.2.53","source-address":"listener"}`))
		require.NoError(t, err)
		require.Len(t, cfg.Forward, 1)
		assert.NoError(t, cfg.Forward[0].SourceErr)
		assert.Equal(t, netip.MustParseAddr("127.0.0.1"), cfg.Forward[0].Source.Addr())
	})

	t.Run("source-address listener picks matching family when one per family", func(t *testing.T) {
		listeners := `"v4":{"ip":"127.0.0.1"},"v6":{"ip":"::1"}`
		cfg, err := parseConfig(baseJSON(listeners, `{"ip":"2001:db8::53","source-address":"listener"}`))
		require.NoError(t, err)
		require.Len(t, cfg.Forward, 1)
		assert.NoError(t, cfg.Forward[0].SourceErr)
		assert.Equal(t, netip.MustParseAddr("::1"), cfg.Forward[0].Source.Addr())
	})

	t.Run("source-address listener ambiguous match", func(t *testing.T) {
		listeners := `"lan":{"ip":"127.0.0.1"},"dmz":{"ip":"127.0.0.2"}`
		cfg, err := parseConfig(baseJSON(listeners, `{"ip":"192.0.2.53","source-address":"listener"}`))
		require.NoError(t, err)
		require.Len(t, cfg.Forward, 1)
		require.ErrorContains(t, cfg.Forward[0].SourceErr, "source-listener")
		assert.False(t, cfg.Forward[0].usable())
	})

	t.Run("source-address listener zero matching family", func(t *testing.T) {
		cfg, err := parseConfig(baseJSON(`"lan":{"ip":"127.0.0.1"}`, `{"ip":"2001:db8::53","source-address":"listener"}`))
		require.NoError(t, err)
		require.Len(t, cfg.Forward, 1)
		require.ErrorContains(t, cfg.Forward[0].SourceErr, "matches no non-wildcard IPv6 listener")
		assert.False(t, cfg.Forward[0].usable())
	})

	t.Run("source-listener selects named listener", func(t *testing.T) {
		listeners := `"lan":{"ip":"127.0.0.1"},"dmz":{"ip":"127.0.0.2"}`
		cfg, err := parseConfig(baseJSON(listeners, `{"ip":"192.0.2.53","source-listener":"dmz"}`))
		require.NoError(t, err)
		require.Len(t, cfg.Forward, 1)
		assert.NoError(t, cfg.Forward[0].SourceErr)
		assert.Equal(t, netip.MustParseAddr("127.0.0.2"), cfg.Forward[0].Source.Addr())
	})

	t.Run("source-listener dangling name lists declared listeners", func(t *testing.T) {
		listeners := `"lan":{"ip":"127.0.0.1"},"dmz":{"ip":"127.0.0.2"}`
		cfg, err := parseConfig(baseJSON(listeners, `{"ip":"192.0.2.53","source-listener":"missing"}`))
		require.NoError(t, err)
		require.Len(t, cfg.Forward, 1)
		require.ErrorContains(t, cfg.Forward[0].SourceErr, "does not exist")
		assert.ErrorContains(t, cfg.Forward[0].SourceErr, "dmz")
		assert.ErrorContains(t, cfg.Forward[0].SourceErr, "lan")
	})

	t.Run("source-listener family mismatch", func(t *testing.T) {
		cfg, err := parseConfig(baseJSON(`"lan":{"ip":"127.0.0.1"}`, `{"ip":"2001:db8::53","source-listener":"lan"}`))
		require.NoError(t, err)
		require.Len(t, cfg.Forward, 1)
		require.ErrorContains(t, cfg.Forward[0].SourceErr, "does not match target 2001:db8::53")
	})

	t.Run("mutual exclusion both set", func(t *testing.T) {
		cfg, err := parseConfig(baseJSON(`"lan":{"ip":"127.0.0.1"}`, `{"ip":"192.0.2.53","source-address":"auto","source-listener":"lan"}`))
		require.NoError(t, err)
		require.Len(t, cfg.Forward, 1)
		require.ErrorContains(t, cfg.Forward[0].SourceErr, "both source-address and source-listener")
	})

	t.Run("neither set keeps entry and verifier refuses", func(t *testing.T) {
		raw := baseJSON(`"lan":{"ip":"127.0.0.1"}`, `{"ip":"192.0.2.53"}`)
		cfg, err := parseConfig(raw)
		require.NoError(t, err)
		require.Len(t, cfg.Forward, 1)
		require.ErrorContains(t, cfg.Forward[0].SourceErr, "source-address is not set")
		assert.False(t, cfg.Forward[0].usable())

		err = verifyResolverConfig([]sdk.ConfigSection{{Root: configRootService, Data: raw}})
		require.ErrorContains(t, err, "source-address is not set")
	})

	t.Run("unspecified source refused", func(t *testing.T) {
		for _, bad := range []string{"0.0.0.0", "::", "::0", "::ffff:0:0"} {
			cfg, err := parseConfig(baseJSON(`"lan":{"ip":"127.0.0.1"}`, `{"ip":"192.0.2.53","source-address":"`+bad+`"}`))
			require.NoError(t, err)
			require.Len(t, cfg.Forward, 1)
			require.ErrorContains(t, cfg.Forward[0].SourceErr, "not an address Ze can send from", bad)
		}
	})
}

// TestForwardServerWithoutSourceHoldsClass proves AC-23: when every forward
// server lacks a usable source, configured holds its class under first-usable
// so queries get SERVFAIL and DHCP-learned servers receive no query. Under
// merge mode or when received precedes configured, received servers are used.
// When one sibling is usable and another is not, only the usable one is asked.
func TestForwardServerWithoutSourceHoldsClass(t *testing.T) {
	learned := aUpstream(t, 0)
	learnedRec := []dnssource.Record{{
		Origin:    "dhcpv4",
		Rank:      100,
		Interface: "eth0",
		Unit:      "0",
		Addresses: []netip.Addr{learned.upstream().IP},
		Received:  time.Unix(1, 0).UTC(),
	}}

	unusable := upstream{
		IP:        netip.MustParseAddr("192.0.2.53"),
		Port:      defaultPort,
		SourceErr: errors.New("source-address is not set"),
	}

	t.Run("default first-usable holds class and answers SERVFAIL", func(t *testing.T) {
		cfg := testConfig()
		cfg.Forward = []upstream{unusable}
		upstreams, sel := forwardUpstreams(&cfg, learnedRec, time.Unix(2, 0).UTC())
		assert.Empty(t, upstreams)
		assert.Equal(t, []dnssource.Class{dnssource.ClassConfigured}, sel.Used)
		assert.Empty(t, sel.Servers)

		res := newTestResolver(t, cfg, newTestClock())
		require.NoError(t, res.relearn(learnedSnapshot(t, 1, []string{learned.upstream().IP.String()})))
		reply := ask(res, query("example.test", dns.TypeA), "127.0.0.1", false)
		require.NotNil(t, reply)
		assert.Equal(t, dns.RcodeServerFailure, reply.Rcode)
		assert.Zero(t, learned.queries.Load(), "DHCP-learned server must receive no query under AC-23")
	})

	t.Run("received before configured still uses received", func(t *testing.T) {
		list, err := dnssource.NewList(forwardDNSSourcePath, dnssource.FamilyAll, dnssource.AudienceZe,
			dnssource.ModeFirstUsable, dnssource.ClassReceived, dnssource.ClassConfigured)
		require.NoError(t, err)
		cfg := testConfig()
		cfg.Sources = list
		cfg.Forward = []upstream{unusable}
		upstreams, sel := forwardUpstreams(&cfg, learnedRec, time.Unix(2, 0).UTC())
		require.Len(t, upstreams, 1)
		assert.Equal(t, learned.upstream().IP, upstreams[0].IP)
		assert.Equal(t, []dnssource.Class{dnssource.ClassReceived}, sel.Used)
	})

	t.Run("merge mode uses received beside unusable configured entry", func(t *testing.T) {
		list, err := dnssource.NewList(forwardDNSSourcePath, dnssource.FamilyAll, dnssource.AudienceZe,
			dnssource.ModeMerge, dnssource.ClassConfigured, dnssource.ClassReceived)
		require.NoError(t, err)
		cfg := testConfig()
		cfg.Sources = list
		cfg.Forward = []upstream{unusable}
		upstreams, sel := forwardUpstreams(&cfg, learnedRec, time.Unix(2, 0).UTC())
		require.Len(t, upstreams, 1)
		assert.Equal(t, learned.upstream().IP, upstreams[0].IP)
		assert.Equal(t, []dnssource.Class{dnssource.ClassReceived}, sel.Used)
	})

	t.Run("usable sibling serves while unusable sibling is skipped", func(t *testing.T) {
		good := aUpstream(t, 0)
		bad := aUpstream(t, 0)
		badUp := bad.upstream()
		badUp.Source = network.SourceAddress{}
		badUp.SourceErr = errors.New("source-address is not set")
		cfg := testConfig()
		cfg.Forward = []upstream{badUp, good.upstream()}
		upstreams, _ := forwardUpstreams(&cfg, learnedRec, time.Unix(2, 0).UTC())
		require.Len(t, upstreams, 1)
		assert.Equal(t, good.upstream().IP, upstreams[0].IP)
		assert.Equal(t, good.upstream().Port, upstreams[0].Port)

		res := newTestResolver(t, cfg, newTestClock())
		reply := ask(res, query("example.test", dns.TypeA), "127.0.0.1", false)
		require.NotNil(t, reply)
		assert.Equal(t, dns.RcodeSuccess, reply.Rcode)
		assert.Zero(t, bad.queries.Load())
		assert.Equal(t, int32(1), good.queries.Load())
	})
}

// TestExchangeRefusesUnstatedSource proves exchangeWire refuses an unstated
// zero SourceAddress without opening a socket.
func TestExchangeRefusesUnstatedSource(t *testing.T) {
	up := aUpstream(t, 0)
	q := upstreamQuery(dns.Question{Name: "example.test.", Qtype: dns.TypeA, Qclass: dns.ClassINET}, dns.Id())
	_, err := exchange(networkUDP, up.upstream().addrPort(), network.SourceAddress{}, q, time.Now().Add(time.Second))
	require.ErrorIs(t, err, network.ErrUnstatedSource)
	assert.Zero(t, up.queries.Load())
}
