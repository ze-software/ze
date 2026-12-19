// Design: docs/functional-tests.md -- service clients that read what a daemon serves
// Related: register_dns_client_subnet.go -- the registration of this client
// Related: service_client_fixture.go -- client/dns-query, the client that polls and sends no client subnet

package fixture

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	dnsClientSubnetUsage = "client/dns-client-subnet needs four arguments: <address:port> <name> <client address> <expected A address>"

	// dnsClientSubnetExchangeTimeout bounds the one query and its answer.
	dnsClientSubnetExchangeTimeout = 5 * time.Second
	// dnsClientSubnetUDPOctets is the UDP payload size the query advertises.
	dnsClientSubnetUDPOctets = 4096

	// The FAMILY values of the client subnet option, RFC 7871 Section 6: the
	// Address Family Numbers of IPv4 and IPv6.
	dnsClientSubnetFamilyIPv4 = 1
	dnsClientSubnetFamilyIPv6 = 2
)

// dnsClientSubnet runs `client/dns-client-subnet <address:port> <name> <client
// address> <expected A address>`: it asks the server for the A record of name
// as a resolver does on behalf of the client, with the whole client address in
// the EDNS client subnet option (RFC 7871), and requires NOERROR with exactly
// one A record, the expected one.
//
// It asks once. A test reads what the config in force answers, so a second
// attempt would accept a wrong answer that a later one replaced. The .ci puts
// its own readiness step in front.
func dnsClientSubnet(ctx context.Context, args []string) error {
	if len(args) != 4 {
		return errors.New(dnsClientSubnetUsage)
	}
	if _, err := netip.ParseAddrPort(args[0]); err != nil {
		return fmt.Errorf("server %q: %w: %s", args[0], err, dnsClientSubnetUsage)
	}
	server, name := args[0], mdns.Fqdn(args[1])
	client, err := netip.ParseAddr(args[2])
	if err != nil {
		return fmt.Errorf("client address: %w: %s", err, dnsClientSubnetUsage)
	}
	want, err := netip.ParseAddr(args[3])
	if err != nil {
		return fmt.Errorf("expected address: %w: %s", err, dnsClientSubnetUsage)
	}
	if !want.Is4() {
		return fmt.Errorf("expected address %s is not IPv4, and an A record holds no other: %s", want, dnsClientSubnetUsage)
	}

	query := dnsClientSubnetQuery(name, client)
	reply, err := dnsClientSubnetExchange(ctx, server, query)
	if err != nil {
		return fmt.Errorf("ask %s for %s as client %s: %w", server, name, client, err)
	}
	if err := judgeDNSClientSubnet(query, reply, want); err != nil {
		return fmt.Errorf("%s answered %s for client %s: %w", server, name, client, err)
	}
	var tb textbuf.Buffer
	return tb.Str("OK: client ").Addr(client).Str(" got A ").Addr(want).Str(" for ").Str(name).Byte('\n').StdOut()
}

// dnsClientSubnetQuery builds the A query for name with the client subnet
// option, RFC 7871 Section 6, holding the whole address (/32 or /128):
//
//	| OPTION-CODE 8 (2) | OPTION-LENGTH (2) | FAMILY (2) |
//	| SOURCE PREFIX-LENGTH (1) | SCOPE PREFIX-LENGTH 0 (1) | ADDRESS (4 or 16) |
func dnsClientSubnetQuery(name string, client netip.Addr) *mdns.Msg {
	family := uint16(dnsClientSubnetFamilyIPv6)
	if client.Is4() {
		family = dnsClientSubnetFamilyIPv4
	}
	query := new(mdns.Msg)
	query.SetQuestion(name, mdns.TypeA)
	// The query goes to the authoritative server itself, so it asks for no
	// recursion.
	query.RecursionDesired = false
	query.SetEdns0(dnsClientSubnetUDPOctets, false)
	opt := query.IsEdns0()
	opt.Option = append(opt.Option, &mdns.EDNS0_SUBNET{
		Code:          mdns.EDNS0SUBNET,
		Family:        family,
		SourceNetmask: uint8(client.BitLen()), //nolint:gosec // an address holds 32 or 128 bits
		Address:       net.IP(client.AsSlice()),
	})
	return query
}

// dnsClientSubnetExchange sends query once over UDP and reads one datagram.
// mdns.Client.Exchange is not used: it reads past a reply with another
// identifier, and on this socket such a reply is a defect of the server.
func dnsClientSubnetExchange(ctx context.Context, server string, query *mdns.Msg) (*mdns.Msg, error) {
	dialer := net.Dialer{Timeout: dnsClientSubnetExchangeTimeout}
	socket, err := dialer.DialContext(ctx, "udp", server)
	if err != nil {
		return nil, err
	}
	conn := &mdns.Conn{Conn: socket, UDPSize: dnsClientSubnetUDPOctets}
	defer conn.Close() //nolint:errcheck // the answer was read; a close failure changes no verdict
	if err := conn.SetDeadline(time.Now().Add(dnsClientSubnetExchangeTimeout)); err != nil {
		return nil, err
	}
	if err := conn.WriteMsg(query); err != nil {
		return nil, fmt.Errorf("send the query: %w", err)
	}
	reply, err := conn.ReadMsg()
	if err != nil {
		return nil, fmt.Errorf("read the answer: %w", err)
	}
	return reply, nil
}

// judgeDNSClientSubnet accepts one answer: a NOERROR response to this query
// with exactly one A record, want.
func judgeDNSClientSubnet(query, reply *mdns.Msg, want netip.Addr) error {
	if !reply.Response {
		return errors.New("the datagram is a query, not a response")
	}
	if reply.Id != query.Id {
		return fmt.Errorf("the response carries identifier %d, the query %d", reply.Id, query.Id)
	}
	if reply.Rcode != mdns.RcodeSuccess {
		return fmt.Errorf("rcode %s, want NOERROR", mdns.RcodeToString[reply.Rcode])
	}
	var got []netip.Addr
	for _, record := range reply.Answer {
		a, isA := record.(*mdns.A)
		if !isA {
			continue
		}
		address, valid := netip.AddrFromSlice(a.A)
		if !valid {
			return fmt.Errorf("the A record %q holds no address", a.String())
		}
		got = append(got, address.Unmap())
	}
	if len(got) != 1 {
		return fmt.Errorf("the A records are %v, want exactly one, %s", got, want)
	}
	if got[0] != want {
		return fmt.Errorf("the A record is %s, want %s", got[0], want)
	}
	return nil
}
