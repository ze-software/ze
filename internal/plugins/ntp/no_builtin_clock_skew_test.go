// Design: docs/architecture/doctor-and-health-checks.md -- clock-skew doctor check asks configured servers only
// Related: doctor_clock_skew.go -- checkClockSkew

package ntp

import (
	"errors"
	"testing"
	"time"

	"github.com/beevik/ntp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/network"
)

type clockSkewCall struct {
	address string
	source  network.SourceAddress
}

type ntpEntrySpec struct {
	name   string
	addr   string
	source string
}

func ntpTreeWithEntries(enabled string, entries []ntpEntrySpec) *config.Tree {
	tree := config.NewTree()
	ntpContainer := tree.GetOrCreateContainer(configRootEnvironment).GetOrCreateContainer("ntp")
	if enabled != "" {
		ntpContainer.Set("enabled", enabled)
	}
	for _, entry := range entries {
		server := config.NewTree()
		if entry.addr != "" {
			server.Set("address", entry.addr)
		}
		if entry.source != "" {
			server.Set("source-address", entry.source)
		}
		ntpContainer.AddListEntry("server", entry.name, server)
	}
	return tree
}

// VALIDATES: spec-no-built-in-servers AC-20 -- checkClockSkew queries
// configured environment ntp servers in order whether NTP is enabled or
// disabled, skips entries without a usable source-address, and contacts nobody
// when no server is configured.
// PREVENTS: ze doctor silently sending UDP NTP queries to pool.ntp.org or
// dialing servers without a usable source-address.
func TestClockSkewAsksConfiguredServers(t *testing.T) {
	stubQuery := func(t *testing.T, fn func(string, network.SourceAddress, time.Duration) (*ntp.Response, error)) {
		t.Helper()
		prev := clockSkewQuery
		clockSkewQuery = fn
		t.Cleanup(func() { clockSkewQuery = prev })
	}

	usableReply := validNTPResponse

	t.Run("configured enabled reports clock skew", func(t *testing.T) {
		var calls []clockSkewCall
		stubQuery(t, func(addr string, src network.SourceAddress, _ time.Duration) (*ntp.Response, error) {
			calls = append(calls, clockSkewCall{address: addr, source: src})
			return usableReply(time.Hour), nil
		})

		tree := ntpTreeWithEntries("true", []ntpEntrySpec{
			{name: "time1", addr: "192.0.2.123", source: "auto"},
		})

		diags := checkClockSkew(diagnostic.DoctorCheckContext{Tree: tree})
		require.Len(t, calls, 1)
		assert.Equal(t, "192.0.2.123", calls[0].address)
		assert.True(t, calls[0].source.IsAuto())
		diag := requireOneDiag(t, diags, codeClockSkew, diagnostic.SeverityWarning)
		assert.Equal(t, "set environment ntp enabled true", diag.Fix)
	})

	t.Run("configured disabled still asks operator server", func(t *testing.T) {
		var calls []clockSkewCall
		stubQuery(t, func(addr string, src network.SourceAddress, _ time.Duration) (*ntp.Response, error) {
			calls = append(calls, clockSkewCall{address: addr, source: src})
			return usableReply(time.Hour), nil
		})

		tree := ntpTreeWithEntries("false", []ntpEntrySpec{
			{name: "time1", addr: "192.0.2.123", source: "auto"},
		})

		diags := checkClockSkew(diagnostic.DoctorCheckContext{Tree: tree})
		require.Len(t, calls, 1)
		assert.Equal(t, "192.0.2.123", calls[0].address)
		requireOneDiag(t, diags, codeClockSkew, diagnostic.SeverityWarning)
	})

	t.Run("absent ntp block and empty server list contact nobody", func(t *testing.T) {
		var calls []clockSkewCall
		stubQuery(t, func(addr string, src network.SourceAddress, _ time.Duration) (*ntp.Response, error) {
			calls = append(calls, clockSkewCall{address: addr, source: src})
			return usableReply(time.Hour), nil
		})

		for _, tree := range []*config.Tree{
			nil,
			config.NewTree(),
			ntpTreeWithEntries("false", nil),
			ntpTreeWithEntries("true", nil),
		} {
			diags := checkClockSkew(diagnostic.DoctorCheckContext{Tree: tree})
			assert.Empty(t, diags)
		}
		assert.Empty(t, calls, "no server should be contacted when none is configured")
	})

	t.Run("missing or unusable source is skipped without dialing", func(t *testing.T) {
		var calls []clockSkewCall
		stubQuery(t, func(addr string, src network.SourceAddress, _ time.Duration) (*ntp.Response, error) {
			calls = append(calls, clockSkewCall{address: addr, source: src})
			return usableReply(time.Hour), nil
		})

		// Only unusable-source entries -> zero queries.
		unusableOnly := ntpTreeWithEntries("true", []ntpEntrySpec{
			{name: "nosrc", addr: "192.0.2.10", source: ""},
			{name: "unspec", addr: "192.0.2.11", source: "0.0.0.0"},
			{name: "mismatch", addr: "192.0.2.12", source: "2001:db8::1"},
		})
		assert.Empty(t, checkClockSkew(diagnostic.DoctorCheckContext{Tree: unusableOnly}))
		assert.Empty(t, calls)

		// Unusable entries followed by a usable entry -> only the usable one is queried.
		withFallback := ntpTreeWithEntries("false", []ntpEntrySpec{
			{name: "nosrc", addr: "192.0.2.10", source: ""},
			{name: "unspec", addr: "192.0.2.11", source: "0.0.0.0"},
			{name: "usable", addr: "192.0.2.13", source: "127.0.0.2"},
		})
		diags := checkClockSkew(diagnostic.DoctorCheckContext{Tree: withFallback})
		require.Len(t, calls, 1)
		assert.Equal(t, "192.0.2.13", calls[0].address)
		assert.True(t, calls[0].source.IsAddr())
		assert.Equal(t, "127.0.0.2", calls[0].source.Addr().String())
		requireOneDiag(t, diags, codeClockSkew, diagnostic.SeverityWarning)
	})

	t.Run("tries servers in order until accepted reply", func(t *testing.T) {
		var calls []string
		stubQuery(t, func(addr string, _ network.SourceAddress, _ time.Duration) (*ntp.Response, error) {
			calls = append(calls, addr)
			switch addr {
			case "192.0.2.1":
				return nil, errors.New("timeout")
			case "192.0.2.2":
				return &ntp.Response{Stratum: 16, ClockOffset: time.Hour}, nil
			default:
				return usableReply(10 * time.Minute), nil
			}
		})

		tree := ntpTreeWithEntries("true", []ntpEntrySpec{
			{name: "first", addr: "192.0.2.1", source: "auto"},
			{name: "second", addr: "192.0.2.2", source: "auto"},
			{name: "third", addr: "192.0.2.3", source: "auto"},
			{name: "fourth", addr: "192.0.2.4", source: "auto"},
		})
		diags := checkClockSkew(diagnostic.DoctorCheckContext{Tree: tree})
		assert.Equal(t, []string{"192.0.2.1", "192.0.2.2", "192.0.2.3"}, calls)
		requireOneDiag(t, diags, codeClockSkew, diagnostic.SeverityWarning)
	})

	t.Run("stops at first accepted reply even when within threshold", func(t *testing.T) {
		var calls []string
		stubQuery(t, func(addr string, _ network.SourceAddress, _ time.Duration) (*ntp.Response, error) {
			calls = append(calls, addr)
			if addr == "192.0.2.1" {
				return usableReply(time.Second), nil
			}
			return usableReply(time.Hour), nil
		})

		tree := ntpTreeWithEntries("true", []ntpEntrySpec{
			{name: "first", addr: "192.0.2.1", source: "auto"},
			{name: "second", addr: "192.0.2.2", source: "auto"},
		})
		assert.Empty(t, checkClockSkew(diagnostic.DoctorCheckContext{Tree: tree}))
		assert.Equal(t, []string{"192.0.2.1"}, calls)
	})
}
