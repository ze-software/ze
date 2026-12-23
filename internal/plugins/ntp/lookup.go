// Design: docs/guide/configuration.md -- NTP Client: how Ze finds a server given by name
// Related: ntp.go -- syncWorker.doSync, which looks a server up before each query
// Related: query.go -- queryServer, which takes an address and never a name

package ntp

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"

	mdns "github.com/miekg/dns"

	"github.com/ze-software/ze/internal/component/resolve/dns"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// nameLookup asks Ze's own DNS client for the records of one name. It is
// sdk.Plugin.ResolveDNS, so it also works when NTP runs as a separate process.
type nameLookup func(ctx context.Context, name string, qtype uint16) (records []string, ttl uint32, status string, err error)

// routeCheck reports whether this machine has a route to an address.
type routeCheck func(ctx context.Context, address netip.Addr) bool

// localhostName is the one name Ze answers itself: it is this machine, whatever a
// DNS server says.
const localhostName = "localhost"

// addressOf returns the address to query for a configured server, which is an
// address, a name, or either with a port. Ze asks its own DNS client and nothing
// else: it never reads /etc/resolv.conf, which a router need not have.
//
// The whole lookup takes at most queryPartTimeout.
func (w *syncWorker) addressOf(server string) (string, error) {
	if w.lookup == nil {
		return server, nil
	}
	host, port := splitServer(server)
	if _, err := netip.ParseAddr(host); err == nil {
		return server, nil
	}
	if strings.EqualFold(strings.TrimSuffix(host, "."), localhostName) {
		return joinServer("127.0.0.1", port), nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), queryPartTimeout)
	defer cancel()
	address, err := w.firstAddress(ctx, host)
	if err != nil {
		return "", err
	}
	return joinServer(address.String(), port), nil
}

// firstAddress returns the first IPv4 address of a name, or its first IPv6 address
// when it has no IPv4 one or this machine has no route to that. IPv4 comes first
// because a host can have an IPv6 route that leads nowhere, and a UDP socket does not
// show that when it opens.
func (w *syncWorker) firstAddress(ctx context.Context, name string) (netip.Addr, error) {
	var refusals []error
	var unrouted netip.Addr // the IPv4 address, when this machine has no route to it
	for _, qtype := range []uint16{mdns.TypeA, mdns.TypeAAAA} {
		address, err := w.ask(ctx, name, qtype)
		if err != nil {
			refusals = append(refusals, err)
			continue
		}
		if !address.IsValid() {
			continue
		}
		if address.Is4() && !w.routed(ctx, address) {
			unrouted = address
			continue
		}
		return address, nil
	}
	if unrouted.IsValid() {
		return unrouted, nil // the query then fails with the reason
	}
	var tb textbuf.Buffer
	tb.Str("the name ").Str(name).Str(" has no address")
	if len(refusals) > 0 {
		// The two questions nearly always fail for one reason.
		tb.Str(": ").Err(refusals[0])
	}
	tb.Str("; check system name-server, or give the server as an address")
	return netip.Addr{}, errors.New(tb.String())
}

// ask puts one question to Ze's DNS client and returns the first address of the
// answer. The address is not valid when the name has none of that type.
//
// The question for IPv4, which comes first, gets half of the time. DNS servers that
// do not answer it then leave time for the other one.
func (w *syncWorker) ask(ctx context.Context, name string, qtype uint16) (netip.Addr, error) {
	if qtype == mdns.TypeA {
		half, cancel := context.WithTimeout(ctx, queryPartTimeout/2)
		defer cancel()
		ctx = half
	}
	records, _, status, err := w.lookup(ctx, name, qtype)
	if err != nil {
		return netip.Addr{}, err
	}
	if dns.ParseStatus(status) != dns.StatusSuccess {
		return netip.Addr{}, errors.New("the DNS server answered " + status)
	}
	for _, record := range records {
		if address, parseErr := netip.ParseAddr(record); parseErr == nil {
			return address, nil
		}
	}
	return netip.Addr{}, nil
}

// hasRoute reports whether this machine has a route to an address. Opening a UDP
// socket sends nothing.
func hasRoute(ctx context.Context, address netip.Addr) bool {
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "udp", net.JoinHostPort(address.String(), "123"))
	if err == nil {
		err = conn.Close()
	}
	// refuse-by-default: guards firstAddress -- it then tries IPv6, and comes back to this address when there is none
	if err != nil {
		return false
	}
	return true
}

// splitServer separates the port from a server, when it states one, and takes the
// brackets off an IPv6 address.
func splitServer(server string) (host, port string) {
	host, port, err := net.SplitHostPort(server)
	if err == nil {
		return host, port
	}
	// No port: a name, or an address of either family.
	if inner, opened := strings.CutPrefix(server, "["); opened {
		if inner, closed := strings.CutSuffix(inner, "]"); closed {
			return inner, ""
		}
	}
	return server, ""
}

func joinServer(host, port string) string {
	if port == "" {
		return host
	}
	return net.JoinHostPort(host, port)
}
