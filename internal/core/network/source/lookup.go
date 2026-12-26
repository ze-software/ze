// Design: docs/architecture/resolve.md -- single name lookup and DNS client registration
// Related: refusal.go -- structured operator refusals when no DNS server is available
// Related: nameserver.go -- parsing and validating --system-name-server entries
// Related: internal/core/network/lookup.go -- package network re-exports

package source

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// DNS resource record type numbers (RFC 1035 Section 3.2.2, RFC 3596 Section 2.1).
// Declared here so internal/core/network/source stays free of github.com/miekg/dns.
const (
	DNSTypeA    uint16 = 1
	DNSTypePTR  uint16 = 12
	DNSTypeTXT  uint16 = 16
	DNSTypeAAAA uint16 = 28
)

// DefaultHostsFilePath is the host table file consulted for local machine names.
const DefaultHostsFilePath = "/etc/hosts"

const (
	dnsStatusNoError  = "NOERROR"
	dnsStatusNXDomain = "NXDOMAIN"
	localhostName     = "localhost"
)

var (
	// ErrNoDNSServer marks a refusal produced because no DNS server is available to ask.
	ErrNoDNSServer = errors.New("no DNS server available")
	// ErrHostNotFound indicates an authoritative empty or NXDOMAIN lookup outcome.
	ErrHostNotFound = errors.New("host not found")

	localhostV4 = netip.MustParseAddr("127.0.0.1")
	localhostV6 = netip.MustParseAddr("::1")
)

// DNSClient answers DNS queries for Ze's single process-wide lookup seam.
//
// Resolve queries name for DNS resource record type qtype (such as DNSTypeA,
// DNSTypeAAAA, DNSTypePTR, or DNSTypeTXT) and MUST honor ctx's deadline.
// Implementations MUST ask for name as written, MUST NOT append any search
// domain, and MUST NOT consult /etc/resolv.conf.
//
// records holds the answer strings; ttl is the minimum TTL in seconds; status
// is the DNS response status name ("NOERROR", "NXDOMAIN", "SERVFAIL",
// "REFUSED"). An error means the exchange produced no answer; callers MUST
// check err before reading records or status.
type DNSClient interface {
	Resolve(ctx context.Context, name string, qtype uint16) (records []string, ttl uint32, status string, err error)
}

// DNSClientFunc adapts a function to DNSClient.
type DNSClientFunc func(ctx context.Context, name string, qtype uint16) (records []string, ttl uint32, status string, err error)

// Resolve calls f(ctx, name, qtype).
func (f DNSClientFunc) Resolve(ctx context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
	return f(ctx, name, qtype)
}

// NoServerRefusalFunc builds the structured operator refusal returned when
// target cannot be resolved because no DNS server is available.
type NoServerRefusalFunc func(target string) *opererr.Error

type dnsClientSlot struct {
	client DNSClient
}

type noServerRefusalSlot struct {
	fn NoServerRefusalFunc
}

var (
	dnsRegMu         sync.Mutex
	registeredClient atomic.Pointer[dnsClientSlot]
	registeredRefuse atomic.Pointer[noServerRefusalSlot]
	hostsPathSlot    atomic.Pointer[string]
)

// RegisterDNSClient installs client as the process-wide DNS client for Ze's
// single lookup seam and returns a one-shot function that restores the prior
// registration. Passing nil clears the active client. Safe for concurrent use.
func RegisterDNSClient(client DNSClient) func() {
	dnsRegMu.Lock()
	prev := registeredClient.Load()
	var next *dnsClientSlot
	if client != nil {
		next = &dnsClientSlot{client: client}
	}
	registeredClient.Store(next)
	dnsRegMu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			dnsRegMu.Lock()
			registeredClient.Store(prev)
			dnsRegMu.Unlock()
		})
	}
}

// CurrentDNSClient returns the currently registered DNS client, or nil when
// none is registered. Safe for concurrent use.
func CurrentDNSClient() DNSClient {
	slot := registeredClient.Load()
	if slot == nil {
		return nil
	}
	return slot.client
}

// RegisterNoServerRefusal installs fn as the refusal builder invoked when a
// lookup needs DNS and no DNS client is registered, and returns a one-shot
// function that restores the prior registration. Passing nil restores the
// default daemon refusal. Safe for concurrent use.
func RegisterNoServerRefusal(fn NoServerRefusalFunc) func() {
	dnsRegMu.Lock()
	prev := registeredRefuse.Load()
	var next *noServerRefusalSlot
	if fn != nil {
		next = &noServerRefusalSlot{fn: fn}
	}
	registeredRefuse.Store(next)
	dnsRegMu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			dnsRegMu.Lock()
			registeredRefuse.Store(prev)
			dnsRegMu.Unlock()
		})
	}
}

// CurrentNoServerRefusal returns the registered refusal builder, or nil when
// the default daemon refusal is active. Safe for concurrent use.
func CurrentNoServerRefusal() NoServerRefusalFunc {
	slot := registeredRefuse.Load()
	if slot == nil {
		return nil
	}
	return slot.fn
}

// SetHostsFilePath overrides the hosts file path read by LookupHost and
// LookupAddr (primarily for unit tests) and returns a one-shot function that
// restores the previous path. Passing an empty string disables hosts-file
// reading. Safe for concurrent use.
func SetHostsFilePath(path string) func() {
	dnsRegMu.Lock()
	prev := hostsPathSlot.Load()
	p := path
	hostsPathSlot.Store(&p)
	dnsRegMu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			dnsRegMu.Lock()
			hostsPathSlot.Store(prev)
			dnsRegMu.Unlock()
		})
	}
}

func noServerRefusalFor(target string) *opererr.Error {
	if fn := CurrentNoServerRefusal(); fn != nil {
		return fn(target)
	}
	return NoServerError(target, NoServerSpec{
		Reason: NoServerNoneConfiguredOrLearned,
	})
}

// LookupPort looks up the port number for the given network and service name
// from the local services table (/etc/services) without consulting DNS or
// /etc/resolv.conf.
func LookupPort(ctx context.Context, nw, service string) (int, error) {
	return (&net.Resolver{}).LookupPort(ctx, nw, service)
}

// LookupHost resolves host to IP addresses without consulting Go's resolver or
// /etc/resolv.conf.
//
// Resolution order:
//  1. IP address literal (IPv4-mapped IPv6 addresses are unmapped).
//  2. localhost -> 127.0.0.1 then ::1, even when /etc/hosts is absent.
//  3. Local hosts file parsed by Ze's own reader (IPv4 before IPv6, deduplicated).
//  4. Registered DNS client queried for host exactly as written (IPv4 before IPv6).
//
// When no DNS client is registered for step 4, LookupHost returns a structured
// *opererr.Error naming what failed, why, and the exact fix.
func LookupHost(ctx context.Context, host string) ([]netip.Addr, error) {
	if host == "" {
		return nil, errors.New("lookup host: empty host name")
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{addr.Unmap()}, nil
	}
	if isLocalhostName(host) {
		return []netip.Addr{localhostV4, localhostV6}, nil
	}
	hostsAddrs, err := lookupHostsForward(host)
	if err != nil {
		return nil, err
	}
	if len(hostsAddrs) > 0 {
		return hostsAddrs, nil
	}
	return lookupHostDNS(ctx, host)
}

func lookupHostDNS(ctx context.Context, host string) ([]netip.Addr, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	client := CurrentDNSClient()
	if client == nil {
		return nil, noServerRefusalFor(host)
	}

	aRecords, _, aStatus, aErr := client.Resolve(ctx, host, DNSTypeA)
	if isImmediateLookupError(aErr) {
		return nil, aErr
	}

	v4, v6 := collectResolvedAddrs(nil, nil, aRecords)

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	aaaaRecords, _, aaaaStatus, aaaaErr := client.Resolve(ctx, host, DNSTypeAAAA)
	if isImmediateLookupError(aaaaErr) {
		return nil, aaaaErr
	}

	v4, v6 = collectResolvedAddrs(v4, v6, aaaaRecords)
	v4 = append(v4, v6...)
	if len(v4) > 0 {
		return v4, nil
	}
	if aErr != nil {
		return nil, aErr
	}
	if aaaaErr != nil {
		return nil, aaaaErr
	}
	if badStatus := nonAuthoritativeStatus(aStatus, aaaaStatus); badStatus != "" {
		var tb textbuf.Buffer
		tb.Str("lookup ").Str(host).Str(": DNS server answered ").Str(badStatus)
		return nil, errors.New(tb.String())
	}
	return nil, fmt.Errorf("lookup %s: %w", host, ErrHostNotFound)
}

func isNoServerFailure(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrNoDNSServer) {
		return true
	}
	_, isOpErr := errors.AsType[*opererr.Error](err)
	return isOpErr
}

func isImmediateLookupError(err error) bool {
	if err == nil {
		return false
	}
	if isNoServerFailure(err) {
		return true
	}
	if errors.Is(err, context.Canceled) {
		return true
	}
	return errors.Is(err, context.DeadlineExceeded)
}

func collectResolvedAddrs(v4, v6 []netip.Addr, records []string) (out4, out6 []netip.Addr) {
	out4, out6 = v4, v6
	for _, rec := range records {
		addr, err := netip.ParseAddr(strings.TrimSpace(rec))
		if err != nil {
			continue
		}
		unmapped := addr.Unmap()
		if unmapped.Is4() {
			out4 = appendUniqueAddr(out4, unmapped)
			continue
		}
		out6 = appendUniqueAddr(out6, unmapped)
	}
	return out4, out6
}

func nonAuthoritativeStatus(statuses ...string) string {
	for _, status := range statuses {
		if status == "" {
			continue
		}
		if status == dnsStatusNoError {
			continue
		}
		if status == dnsStatusNXDomain {
			continue
		}
		return status
	}
	return ""
}

// LookupAddr resolves addr to hostnames via local hosts entries first and then
// PTR lookup through the registered DNS client, without consulting Go's
// resolver or /etc/resolv.conf.
func LookupAddr(ctx context.Context, addr netip.Addr) ([]string, error) {
	if !addr.IsValid() {
		return nil, errors.New("lookup addr: invalid IP address")
	}
	unmapped := addr.Unmap()
	names, err := lookupHostsReverse(unmapped)
	if err != nil {
		return nil, err
	}
	if len(names) > 0 {
		return names, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	client := CurrentDNSClient()
	if client == nil {
		return nil, noServerRefusalFor(unmapped.String())
	}
	arpa := reverseARPAName(unmapped)
	records, _, status, err := client.Resolve(ctx, arpa, DNSTypePTR)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(records))
	for _, rec := range records {
		trimmed := strings.TrimSpace(rec)
		if trimmed == "" {
			continue
		}
		out = appendUniqueString(out, trimmed)
	}
	if len(out) > 0 {
		return out, nil
	}
	if badStatus := nonAuthoritativeStatus(status); badStatus != "" {
		var tb textbuf.Buffer
		tb.Str("lookup addr ").Str(unmapped.String()).Str(": DNS server answered ").Str(badStatus)
		return nil, errors.New(tb.String())
	}
	return nil, fmt.Errorf("lookup addr %s: %w", unmapped, ErrHostNotFound)
}

// LookupTXT resolves TXT records for name exactly as written through the
// registered DNS client, without consulting Go's resolver or /etc/resolv.conf.
func LookupTXT(ctx context.Context, name string) ([]string, error) {
	if name == "" {
		return nil, errors.New("lookup txt: empty name")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	client := CurrentDNSClient()
	if client == nil {
		return nil, noServerRefusalFor(name)
	}
	records, _, status, err := client.Resolve(ctx, name, DNSTypeTXT)
	if err != nil {
		return nil, err
	}
	if len(records) > 0 {
		return slices.Clone(records), nil
	}
	if badStatus := nonAuthoritativeStatus(status); badStatus != "" {
		var tb textbuf.Buffer
		tb.Str("lookup txt ").Str(name).Str(": DNS server answered ").Str(badStatus)
		return nil, errors.New(tb.String())
	}
	return nil, fmt.Errorf("lookup txt %s: %w", name, ErrHostNotFound)
}

func isLocalhostName(host string) bool {
	trimmed := strings.TrimSuffix(host, ".")
	return strings.EqualFold(trimmed, localhostName)
}

func readHostsFile() ([]byte, error) {
	slot := hostsPathSlot.Load()
	if slot == nil {
		data, err := os.ReadFile(DefaultHostsFilePath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, nil
			}
			return nil, fmt.Errorf("read hosts file %s: %w", DefaultHostsFilePath, err)
		}
		return data, nil
	}
	path := *slot
	if path == "" {
		return nil, nil
	}
	clean := filepath.Clean(path)
	dir := filepath.Dir(clean)
	root, err := os.OpenRoot(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("open hosts dir %s: %w", dir, err)
	}
	data, readErr := root.ReadFile(filepath.Base(clean))
	closeErr := root.Close()
	if readErr != nil {
		if errors.Is(readErr, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read hosts file %s: %w", clean, readErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close hosts dir %s: %w", dir, closeErr)
	}
	return data, nil
}

func lookupHostsForward(host string) ([]netip.Addr, error) {
	data, err := readHostsFile()
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, nil
	}
	target := strings.TrimSuffix(host, ".")
	if target == "" {
		return nil, nil
	}
	var v4, v6 []netip.Addr
	for line := range strings.SplitSeq(string(data), "\n") {
		addr, aliases, ok := parseHostsLine(line)
		if !ok {
			continue
		}
		if !hostsLineMatchesName(aliases, target) {
			continue
		}
		if addr.Is4() {
			v4 = appendUniqueAddr(v4, addr)
			continue
		}
		v6 = appendUniqueAddr(v6, addr)
	}
	v4 = append(v4, v6...)
	if len(v4) == 0 {
		return nil, nil
	}
	return v4, nil
}

func lookupHostsReverse(target netip.Addr) ([]string, error) {
	data, err := readHostsFile()
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, nil
	}
	var names []string
	for line := range strings.SplitSeq(string(data), "\n") {
		addr, aliases, ok := parseHostsLine(line)
		if !ok {
			continue
		}
		if addr != target {
			continue
		}
		for _, alias := range aliases {
			names = appendUniqueString(names, alias)
		}
	}
	return names, nil
}

func parseHostsLine(line string) (netip.Addr, []string, bool) {
	if idx := strings.IndexByte(line, '#'); idx >= 0 {
		line = line[:idx]
	}
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return netip.Addr{}, nil, false
	}
	addr, err := netip.ParseAddr(fields[0])
	if err != nil {
		return netip.Addr{}, nil, false
	}
	return addr.Unmap(), fields[1:], true
}

func hostsLineMatchesName(aliases []string, target string) bool {
	for _, alias := range aliases {
		trimmed := strings.TrimSuffix(alias, ".")
		if strings.EqualFold(trimmed, target) {
			return true
		}
	}
	return false
}

func appendUniqueAddr(addrs []netip.Addr, addr netip.Addr) []netip.Addr {
	if slices.Contains(addrs, addr) {
		return addrs
	}
	return append(addrs, addr)
}

func appendUniqueString(items []string, item string) []string {
	if slices.Contains(items, item) {
		return items
	}
	return append(items, item)
}

const hexDigits = "0123456789abcdef"

func reverseARPAName(addr netip.Addr) string {
	var tb textbuf.Buffer
	if addr.Is4() {
		octets := addr.As4()
		tb.Int(int64(octets[3])).Byte('.').
			Int(int64(octets[2])).Byte('.').
			Int(int64(octets[1])).Byte('.').
			Int(int64(octets[0])).
			Str(".in-addr.arpa.")
		return tb.String()
	}
	octets := addr.As16()
	for i := len(octets) - 1; i >= 0; i-- {
		tb.Byte(hexDigits[octets[i]&0x0f]).Byte('.')
		tb.Byte(hexDigits[octets[i]>>4]).Byte('.')
	}
	tb.Str("ip6.arpa.")
	return tb.String()
}
