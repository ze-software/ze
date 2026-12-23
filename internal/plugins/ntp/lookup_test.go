package ntp

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"testing"

	"github.com/beevik/ntp"
	mdns "github.com/miekg/dns"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/dnssource"
)

// dnsAnswer is what the DNS client of the test says to one question.
type dnsAnswer struct {
	records []string
	status  string
	err     error
}

// VALIDATES: Ze finds the address of a server through its own DNS client, IPv4
// first, keeps a port, and asks nothing for an address or for localhost.
// PREVENTS: a server given by name that never resolves on a system without
// /etc/resolv.conf, and one that is looked up at a server the operator never named.
func TestAServerNameIsLookedUpByZe(t *testing.T) {
	noError := func(records ...string) dnsAnswer { return dnsAnswer{records: records, status: "NOERROR"} }
	for _, tc := range []struct {
		name, server string
		noRoute      string // an address this machine has no route to
		a, aaaa      dnsAnswer
		want         string // empty when the lookup is refused
		questions    int
		refusal      string
	}{
		{name: "IPv4 first", server: "time.example", a: noError("192.0.2.1", "192.0.2.2"), aaaa: noError("2001:db8::1"), want: "192.0.2.1", questions: 1},
		{name: "IPv6 only", server: "time.example", a: noError(), aaaa: noError("2001:db8::1"), want: "2001:db8::1", questions: 2},
		{name: "IPv4 fails", server: "time.example", a: dnsAnswer{err: errors.New("timeout")}, aaaa: noError("2001:db8::1"), want: "2001:db8::1", questions: 2},
		{name: "no route to IPv4", server: "time.example", noRoute: "192.0.2.1", a: noError("192.0.2.1"), aaaa: noError("2001:db8::1"), want: "2001:db8::1", questions: 2},
		{name: "no route and no IPv6", server: "time.example", noRoute: "192.0.2.1", a: noError("192.0.2.1"), aaaa: noError(), want: "192.0.2.1", questions: 2},
		{name: "port", server: "time.example:1123", a: noError("192.0.2.1"), want: "192.0.2.1:1123", questions: 1},
		{name: "port and IPv6", server: "time.example:1123", a: noError(), aaaa: noError("2001:db8::1"), want: "[2001:db8::1]:1123", questions: 2},
		{name: "an IPv4 address", server: "192.0.2.9", want: "192.0.2.9"},
		{name: "an IPv6 address", server: "2001:db8::9", want: "2001:db8::9"},
		{name: "a zone", server: "fe80::1%eth0", want: "fe80::1%eth0"},
		{name: "an address and a port", server: "[2001:db8::9]:1123", want: "[2001:db8::9]:1123"},
		{name: "brackets and no port", server: "[2001:db8::9]", want: "[2001:db8::9]"},
		{name: "localhost", server: "localhost", want: "127.0.0.1"},
		{name: "localhost in full", server: "Localhost.", want: "127.0.0.1"},
		{name: "no DNS server", server: "time.example", a: dnsAnswer{err: errors.New("no DNS server")}, aaaa: dnsAnswer{err: errors.New("no DNS server")}, questions: 2, refusal: "no DNS server"},
		{name: "no such name", server: "time.example", a: dnsAnswer{status: "NXDOMAIN"}, aaaa: dnsAnswer{status: "NXDOMAIN"}, questions: 2, refusal: "NXDOMAIN"},
		{name: "no address", server: "time.example", a: noError(), aaaa: noError(), questions: 2, refusal: "has no address"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newSyncWorker(ntpConfig{}, nil)
			w.routed = func(_ context.Context, address netip.Addr) bool { return address.String() != tc.noRoute }
			questions := 0
			w.lookup = func(ctx context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
				questions++
				assert.Equal(t, "time.example", name)
				_, bounded := ctx.Deadline()
				assert.True(t, bounded, "the lookup has no time limit")
				answer := tc.a
				if qtype == mdns.TypeAAAA {
					answer = tc.aaaa
				}
				return answer.records, 60, answer.status, answer.err
			}
			got, err := w.addressOf(tc.server)
			assert.Equal(t, tc.questions, questions, "questions asked")
			assert.Equal(t, tc.want, got)
			if tc.refusal == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.refusal)
			assert.ErrorContains(t, err, "system name-server", "the message does not say what to check")
		})
	}
}

// VALIDATES: a round asks the address the lookup gave, shows the server under the
// name the operator wrote, and sends no query while the name does not resolve. The
// server is asked in the next round, because Ze has sent it nothing.
// PREVENTS: a DNS server that starts after NTP costing a server its first queries.
func TestARoundLooksTheServerNameUp(t *testing.T) {
	w, _ := newRoundWorker(t, ntpConfig{Servers: []string{"time.example"}, IntervalSec: 3600, MaxStepSec: 3600})
	var asked []string
	ntpQueryFn = func(address string) (*ntp.Response, error) {
		asked = append(asked, address)
		return validNTPResponse(0), nil
	}
	w.routed = func(context.Context, netip.Addr) bool { return true }
	resolves := false
	w.lookup = func(context.Context, string, uint16) ([]string, uint32, string, error) {
		if !resolves {
			return nil, 0, "", errors.New("no DNS server")
		}
		return []string{"192.0.2.1"}, 60, "NOERROR", nil
	}
	logger := slog.New(slog.DiscardHandler)

	assert.False(t, w.doSync(logger))
	assert.Empty(t, asked, "a query was sent for a name that did not resolve")
	assert.Contains(t, w.peers["time.example"].LastError, "no DNS server")
	assert.Equal(t, burstInterval, w.poll.wait)
	assert.LessOrEqual(t, w.session.pace.remaining("time.example", w.clock.Now()), 0*burstInterval)

	resolves = true
	assert.True(t, w.doSync(logger))
	assert.Equal(t, []string{"192.0.2.1"}, asked)
	assert.Empty(t, w.peers["time.example"].LastError)
}

// VALIDATES: the query itself refuses a name.
// PREVENTS: a caller that forgets the lookup asking the DNS servers of the host.
func TestTheQueryTakesNoName(t *testing.T) {
	_, err := queryServer("time.example")
	require.ErrorIs(t, err, errNotAnAddress)
}

// VALIDATES: other DNS servers for the router call for a round at once while no
// server has corrected the clock. The same servers, no servers, and a change after the
// first synchronization do not.
// PREVENTS: a router whose NTP servers are names keeping a wrong clock for the rest of
// a back-off after its DNS servers became known.
func TestNewDNSServersCallForARound(t *testing.T) {
	first, second := netip.MustParseAddr("192.0.2.53"), netip.MustParseAddr("192.0.2.54")
	w, _ := newRoundWorker(t, ntpConfig{Servers: []string{"time.example"}})
	w.list, w.leases = w.readServers()
	announce := func(servers ...netip.Addr) (signaled bool) {
		w.session.learned.handleResolvers(&dnssource.Snapshot{Router: dnssource.ConsumerSelection{Servers: servers}})
		select {
		case <-w.session.learned.news:
			signaled = true
		default: // no signal
		}
		return signaled
	}

	assert.False(t, announce(), "the answer to the request at the start")
	assert.True(t, announce(first))
	assert.True(t, w.roundOwed())
	w.list, w.leases = w.readServers()
	assert.False(t, announce(first), "the same servers")
	assert.False(t, announce(), "no servers")
	assert.False(t, w.roundOwed())

	w.session.synchronized.Store(true)
	announce(second)
	assert.False(t, w.roundOwed(), "the clock is right already")
}

// VALIDATES: a stop that arrives during a lookup ends the round before the query.
// PREVENTS: a stop that waits for a reply after it waited for the lookup.
func TestAStopDuringTheLookupSendsNoQuery(t *testing.T) {
	w, _ := newRoundWorker(t, ntpConfig{Servers: []string{"time.example"}, IntervalSec: 3600, MaxStepSec: 3600})
	ntpQueryFn = func(string) (*ntp.Response, error) {
		t.Error("a query was sent after the stop")
		return validNTPResponse(0), nil
	}
	w.routed = func(context.Context, netip.Addr) bool { return true }
	w.lookup = func(context.Context, string, uint16) ([]string, uint32, string, error) {
		w.requestStop()
		return []string{"192.0.2.1"}, 60, "NOERROR", nil
	}
	assert.False(t, w.doSync(slog.New(slog.DiscardHandler)))
}
