// Design: docs/architecture/resolve.md -- DNS resolver
// Related: cache.go -- in-memory cache for DNS query results
// RFC: standards/rfc/short/rfc4035.md -- DNSSEC stub-resolver handling (EDNS0 DO bit, the
// upstream AD bit, and SERVFAIL on a broken chain)

package dns

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"sync/atomic"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ResolverConfig holds DNS resolver configuration from YANG.
type ResolverConfig struct {
	// Servers are the DNS servers asked, in order ("192.0.2.53" or
	// "192.0.2.53:5353"; a server with no port is asked on 53). None means
	// every query fails with "no DNS server configured" until SetServers
	// names one: the resolver never reads a resolv.conf of its own. In the
	// daemon the hub keeps them equal to the router's selection
	// (system.Resolvers).
	Servers   []string
	Timeout   uint16 // Query timeout in seconds, for each attempt at a server (queryTries attempts at most).
	CacheSize uint32 // Max cached entries. 0 disables caching.
	CacheTTL  uint32 // Max cache TTL in seconds. 0 means use response TTL only.
	// DNSSECValidation controls upstream-answer DNSSEC handling (RFC 4035 stub
	// model): "off" (default) leaves behavior unchanged; "permissive" and
	// "strict" set the EDNS0 DO bit and rely on a validating upstream (CD=0) to
	// SERVFAIL a broken chain. "strict" rejects such answers as an error;
	// "permissive" logs and returns the (empty) result. Empty means off.
	DNSSECValidation string
}

// DNSSEC validation modes. Each word is the one the YANG enumeration at
// system/dns/dnssec-validation spells, because an operator writes the mode
// there and `ze resolve dns --dnssec` passes the same word in.
// enumeration: gated by TestValidationModesMatchTheYANGEnumeration
const (
	dnssecOff        = "off"
	dnssecPermissive = "permissive"
	dnssecStrict     = "strict"
)

// ValidationModes answers the modes a resolver acts on, weakest first.
//
// This is the one place Go names the set: a caller that has to accept, refuse,
// or describe a mode reads it here rather than spelling the words again
// (ai/rules/principles.md). validation_yang_test.go holds it to the YANG
// enumeration an operator configures.
func ValidationModes() []string {
	return []string{dnssecOff, dnssecPermissive, dnssecStrict}
}

// Status is what the answer says about the NAME, separated from what the
// transport says about the query. A caller that acts on an answer needs both:
// an error means Ze never learned anything, while a Status means Ze learned
// something and this is what it learned.
//
// Ze collapses the RFC 1035 Section 4.1.1 RCODE space to the four outcomes a
// caller acts on differently, because every remaining code is a server-side
// failure a retry can clear and they take one branch. The numeric RCODE stays
// in the resolver: a caller comparing against mdns.RcodeNameError would be
// reading the wire format of a dependency this package exists to hide.
//
// StatusUnspecified is the zero value and is never a real answer. It is what a
// return carrying an error holds, so a caller that reads the Status without
// checking the error gets a value no branch accepts rather than a plausible
// one (ai/rules/principles.md).
type Status uint8

const (
	// StatusUnspecified means no answer was obtained. The error says why.
	StatusUnspecified Status = iota
	// StatusSuccess is NOERROR: the answer is authoritative for the name, and
	// an EMPTY record list means the name holds no record of this type.
	StatusSuccess
	// StatusNameError is NXDOMAIN: the name does not exist. Authoritative.
	StatusNameError
	// StatusServerFailure is SERVFAIL, which a broken DNSSEC chain also
	// produces upstream. Transient: it says nothing about the name.
	StatusServerFailure
	// StatusRefused is REFUSED and every other non-success RCODE. Transient.
	StatusRefused
)

// Authoritative reports whether the status describes the NAME rather than the
// server. A caller may act on the record list only when this is true: on a
// transient status the list is empty because the server did not answer, not
// because the name holds nothing.
func (s Status) Authoritative() bool {
	return s == StatusSuccess || s == StatusNameError
}

// String names the status for a log line or an operator-facing field. It is
// never compared against: callers branch on the constants.
func (s Status) String() string {
	switch s {
	case StatusSuccess:
		return "NOERROR"
	case StatusNameError:
		return "NXDOMAIN"
	case StatusServerFailure:
		return "SERVFAIL"
	case StatusRefused:
		return "REFUSED"
	case StatusUnspecified:
		return "unspecified"
	default:
		panic("BUG: invalid DNS resolver status")
	}
}

// ParseStatus reads back a spelling String produced. It is the return path for
// a status that crossed a process boundary, so the vocabulary is declared once
// here rather than a second time in the transport (ai/rules/principles.md).
//
// An unrecognized spelling answers StatusUnspecified, which no branch treats as
// an answer, rather than the nearest plausible value.
func ParseStatus(s string) Status {
	switch s {
	case "NOERROR":
		return StatusSuccess
	case "NXDOMAIN":
		return StatusNameError
	case "SERVFAIL":
		return StatusServerFailure
	case "REFUSED":
		return StatusRefused
	}
	return StatusUnspecified
}

// statusFromRcode maps an RFC 1035 Section 4.1.1 RCODE onto the outcome a
// caller branches on. Anything past REFUSED is a server-side condition that
// says nothing about the name, so it takes the REFUSED branch: keep what you
// had and try again.
func statusFromRcode(rcode int) Status {
	switch rcode {
	case mdns.RcodeSuccess:
		return StatusSuccess
	case mdns.RcodeNameError:
		return StatusNameError
	case mdns.RcodeServerFailure:
		return StatusServerFailure
	}
	return StatusRefused
}

// Server pairs one upstream DNS server address with the outbound source-address
// and optional network-instance VRF device used to dial it. A zero Source
// (SourceUnstated) is refused without opening a socket.
type Server struct {
	Address         string
	Source          network.SourceAddress
	NetworkInstance string
}

// Resolver provides DNS query services to Ze components.
// Safe for concurrent use. Caller MUST call Close when done.
type Resolver struct {
	client  *mdns.Client
	servers atomic.Pointer[[]Server] // host:port + source, in the order asked; never nil after NewResolver
	cache   *cache
	logger  *slog.Logger
	dnssec  string // one of dnssecOff/dnssecPermissive/dnssecStrict
}

// SetServers replaces the servers the resolver asks, in order, using system
// source selection (auto) for each. A query in flight finishes on the list it
// started with. Safe for concurrent use.
func (r *Resolver) SetServers(servers []string) {
	entries := make([]Server, len(servers))
	for i, server := range servers {
		entries[i] = Server{
			Address: server,
			Source:  network.SourceAddressAuto(),
		}
	}
	r.SetServerEntries(entries)
}

// SetServerEntries replaces the servers and their per-server outbound
// source-addresses in order. A query in flight finishes on the list it started
// with. Safe for concurrent use.
func (r *Resolver) SetServerEntries(servers []Server) {
	entries := make([]Server, len(servers))
	for i, server := range servers {
		entries[i] = Server{
			Address:         serverWithPort(server.Address),
			Source:          server.Source,
			NetworkInstance: network.NormalizeDevice(server.NetworkInstance),
		}
	}
	r.servers.Store(&entries)
}

// Servers answers the servers the resolver asks, in order, each with its
// port. The slice is the caller's.
func (r *Resolver) Servers() []string {
	entries := *r.servers.Load()
	out := make([]string, len(entries))
	for i, entry := range entries {
		out[i] = entry.Address
	}
	return out
}

// serverWithPort answers server with port 53 added when it names none.
func serverWithPort(server string) string {
	if _, _, err := net.SplitHostPort(server); err == nil {
		return server
	}
	return net.JoinHostPort(server, "53")
}

// NewResolver creates a DNS resolver with the given configuration.
// Caller MUST call Close when done to release resources.
func NewResolver(cfg ResolverConfig) *Resolver {
	timeout := time.Duration(cfg.Timeout) * time.Second
	if timeout == 0 {
		timeout = 5 * time.Second
	}

	dnssec := cfg.DNSSECValidation
	if dnssec == "" {
		dnssec = dnssecOff
	}

	r := &Resolver{
		client: &mdns.Client{
			Net:     "udp",
			Timeout: timeout,
		},
		cache:  newCache(cfg.CacheSize, cfg.CacheTTL),
		logger: slogutil.Logger("dns"),
		dnssec: dnssec,
	}
	r.SetServers(cfg.Servers)
	return r
}

// dnssecDecision decides how a resolver in mode should treat a response with the
// given rcode and AuthenticatedData bit. It returns a non-nil error to reject
// the answer (strict mode, broken chain), or a non-empty warn string to log
// (permissive mode), or neither. The stub model (RFC 4035): a validating
// upstream returns SERVFAIL for a broken chain (CD=0), so SERVFAIL under
// validation is the failure signal. A NOERROR answer is accepted whether it is
// secure (AD=1) or insecure/unsigned (AD=0) -- rejecting AD=0 would break every
// unsigned zone.
func dnssecDecision(rcode int, _ bool, mode string) (warn string, reject error) {
	if mode == "" || mode == dnssecOff {
		return "", nil
	}
	if rcode == mdns.RcodeServerFailure {
		switch mode {
		case dnssecStrict:
			return "", fmt.Errorf("dnssec validation failed: upstream returned SERVFAIL (broken chain or unreachable)")
		case dnssecPermissive:
			return "dnssec: upstream SERVFAIL under validation (possible broken chain), returning empty result", nil
		}
	}
	return "", nil
}

// CacheStats returns a snapshot of DNS cache counters.
func (r *Resolver) CacheStats() CacheStats {
	return r.cache.Stats()
}

// CacheClear removes all entries and resets all counters.
func (r *Resolver) CacheClear() {
	r.cache.Clear()
}

// CacheDelete removes a single entry by name and record type.
// Returns true if the entry existed and was removed.
func (r *Resolver) CacheDelete(name string, qtype uint16) bool {
	return r.cache.Delete(name, qtype)
}

// CacheDeleteByName removes all entries matching the given name regardless of type.
// Returns the number of entries removed.
func (r *Resolver) CacheDeleteByName(name string) int {
	return r.cache.deleteByName(name)
}

// CacheResetStats zeros all counters without removing cached entries.
func (r *Resolver) CacheResetStats() {
	r.cache.resetStats()
}

// CacheEntries returns a snapshot of all cached entries with remaining TTL
// and human-readable type names.
func (r *Resolver) CacheEntries() []CacheEntryInfo {
	entries := r.cache.Entries()
	for i := range entries {
		if name, ok := mdns.TypeToString[entries[i].Type]; ok {
			entries[i].TypeName = name
		}
	}
	return entries
}

// Close releases resolver resources.
func (r *Resolver) Close() {
	// Currently no persistent connections to close.
	// Present for API contract: NewResolver documents "MUST call Close".
}

// Resolve queries DNS for records of the given type.
// Returns the string representation of each answer record.
func (r *Resolver) Resolve(name string, qtype uint16) ([]string, error) {
	// Check cache first.
	if records, ok := r.cache.get(name, qtype); ok {
		r.logger.Debug("cache hit", "name", name, "type", mdns.TypeToString[qtype])
		return records, nil
	}

	records, ttl, _, err := r.query(context.Background(), name, qtype)
	if err != nil {
		return nil, err
	}

	// Only cache non-empty results. NXDOMAIN returns empty records and is not cached.
	if len(records) > 0 {
		r.cache.put(name, qtype, records, ttl)
	}

	return records, nil
}

// ResolveWithTTL queries DNS and returns records, the TTL in seconds, and what
// the answer said about the name.
// On cache hit, returns the remaining TTL. On cache miss, returns the response TTL.
//
// The Status separates a name that does not exist from a server that could not
// answer, which the record list alone cannot: both arrive as an empty list. A
// caller that programs state from the answer MUST read it, because emptying
// that state on a SERVFAIL enforces a server outage rather than a fact about
// the name. On an error the Status is StatusUnspecified: nothing was learned.
//
// A cache hit is always StatusSuccess. Only a successful answer carrying
// records is cached (put is called for no other outcome), so a hit is by
// construction a name that resolved.
func (r *Resolver) ResolveWithTTL(name string, qtype uint16) ([]string, uint32, Status, error) {
	return r.ResolveWithTTLWithin(context.Background(), name, qtype)
}

// ResolveWithTTLWithin is ResolveWithTTL for a caller with a deadline: the whole
// lookup ends at ctx's deadline at the latest, and the servers share that time
// (query).
func (r *Resolver) ResolveWithTTLWithin(ctx context.Context, name string, qtype uint16) ([]string, uint32, Status, error) {
	if records, ttl, ok := r.cache.getWithTTL(name, qtype); ok {
		return records, ttl, StatusSuccess, nil
	}

	records, ttl, status, err := r.query(ctx, name, qtype)
	if err != nil {
		return nil, 0, StatusUnspecified, err
	}

	if len(records) > 0 {
		r.cache.put(name, qtype, records, ttl)
	}

	return records, ttl, status, nil
}

// ResolveTXT queries for TXT records.
func (r *Resolver) ResolveTXT(name string) ([]string, error) {
	return r.Resolve(name, mdns.TypeTXT)
}

// ResolveTXTWithin queries for TXT records, every exchange ending at ctx's
// deadline at the latest, and refuses an answer that says nothing about the
// name.
//
// It differs from ResolveTXT in two ways, both for a caller that must tell
// "this name holds no record" from "I could not find out". A query that every
// server answered with a server failure (SERVFAIL, REFUSED) returns an error
// here, where ResolveTXT returns an empty list. And ctx bounds the walk: once
// it is done, no further server is asked, and ctx's error is returned. A name
// that does not exist (NXDOMAIN) is an empty list and no error, as it is for
// ResolveTXT. Shares ResolveTXT's cache. Safe for concurrent use.
func (r *Resolver) ResolveTXTWithin(ctx context.Context, name string) ([]string, error) {
	if records, ok := r.cache.get(name, mdns.TypeTXT); ok {
		return records, nil
	}

	records, ttl, status, err := r.query(ctx, name, mdns.TypeTXT)
	if err != nil {
		return nil, err
	}
	if !status.Authoritative() {
		return nil, fmt.Errorf("dns query %s TXT: every server answered %s", name, status.String())
	}

	if len(records) > 0 {
		r.cache.put(name, mdns.TypeTXT, records, ttl)
	}
	return records, nil
}

// ResolveA queries for A (IPv4) records.
func (r *Resolver) ResolveA(name string) ([]string, error) {
	return r.Resolve(name, mdns.TypeA)
}

// ResolveAAAA queries for AAAA (IPv6) records.
func (r *Resolver) ResolveAAAA(name string) ([]string, error) {
	return r.Resolve(name, mdns.TypeAAAA)
}

// CheckResolve implements command.ResolveAvailabilityChecker so `| resolve`
// refuses with Ze's structured operator error when the resolver holds no
// configured or learned DNS server, and succeeds immediately once servers are
// installed with no restart.
func (r *Resolver) CheckResolve() error {
	if r != nil {
		if len(r.Servers()) > 0 {
			return nil
		}
	}
	if fn := network.CurrentNoServerRefusal(); fn != nil {
		return fn("reverse lookup")
	}
	return network.NoServerError("reverse lookup", network.NoServerSpec{
		Reason: network.NoServerNoneConfiguredOrLearned,
	})
}

// ResolvePTR queries for PTR (reverse DNS) records.
// The address parameter is an IP address; it is automatically converted to
// the in-addr.arpa or ip6.arpa format.
func (r *Resolver) ResolvePTR(address string) ([]string, error) {
	arpa, err := mdns.ReverseAddr(address)
	if err != nil {
		return nil, fmt.Errorf("reverse addr %q: %w", address, err)
	}
	return r.Resolve(arpa, mdns.TypePTR)
}

// query sends a DNS query and extracts answer records.
// Returns records, minimum TTL from answers, what the answer said about the
// name, and any error. Every error return carries StatusUnspecified: an error
// means the exchange produced no answer, so there is nothing for a status to
// describe.
//
// The servers are asked in order, each within the configured timeout. A server
// that gives no answer (a transport error, a timeout) passes the query to the
// next, and so does one that answers with a status that says nothing about the
// name (SERVFAIL, REFUSED and every other RCODE but NOERROR and NXDOMAIN). The
// first NOERROR or NXDOMAIN answer is the answer. A server that timed out is
// asked again after every other server was tried, up to queryTries times in
// all. When no server gives an answer, the last server failure a
// server answered is returned as the status, with no error and no records, so
// the caller keeps what it had; when no server answered at all, the error
// names the last failure.
//
// ctx bounds the walk: once it is done no further server is asked and its error
// is returned. The servers still to ask share the time to its deadline equally, so
// a silent first server leaves time for the one that answers. A single server
// keeps half of the time for its second try. The
// callers with no deadline of their own pass context.Background(), which
// leaves queryTries attempts of the configured timeout per server as the only
// bound.
func (r *Resolver) query(ctx context.Context, name string, qtype uint16) ([]string, uint32, Status, error) {
	servers := *r.servers.Load()
	if len(servers) == 0 {
		return nil, 0, StatusUnspecified, fmt.Errorf("dns query %s %s: no DNS server configured", name, mdns.TypeToString[qtype])
	}

	var lastErr error
	failure := StatusUnspecified
	for try := range queryTries {
		// silent: the servers of this pass that timed out, in order, which
		// the next pass asks again.
		var silent []Server
		for i, server := range servers {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, 0, StatusUnspecified, fmt.Errorf("dns query %s %s: %w", name, mdns.TypeToString[qtype], ctxErr)
			}
			// The rest of this pass. Time is kept for a later try only when there is
			// one server: with several, the next server covers a lost query, and
			// smaller shares would end before a distant server can answer.
			possible := len(servers) - i
			if len(servers) == 1 {
				possible += queryTries - 1 - try
			}
			records, ttl, status, err := r.queryServerWithin(ctx, possible, server, name, qtype)
			if err != nil {
				if _, unanswered := errors.AsType[*unansweredError](err); !unanswered {
					return nil, 0, StatusUnspecified, err
				}
				if timedOut(err) {
					silent = append(silent, server)
				}
				r.logger.Warn("DNS server did not answer, asking the next", "server", server.Address, "name", name, "err", err)
				lastErr = err
				continue
			}
			// RFC 1034 Section 5.3.3: "if the response shows a servers failure or
			// other bizarre contents, delete the server from the SLIST and go back
			// to step 3."
			if !status.Authoritative() {
				r.logger.Warn("DNS server answered a server failure, asking the next", "server", server.Address, "name", name, "rcode", status.String())
				failure = status
				continue
			}
			return records, ttl, status, nil
		}
		servers = silent
	}
	if failure != StatusUnspecified {
		return nil, 0, failure, nil
	}
	return nil, 0, StatusUnspecified, lastErr
}

// queryTries is how many times query sends one question to a server that
// does not answer in time, the first time included. Each pass over the
// servers asks again only the ones that timed out, so a server is asked
// again only after every other server was tried.
//
// RFC 1035 Section 4.2.1: "Queries sent using UDP may be lost, and hence a
// retransmission strategy is required."
//
// RFC 1035 Section 4.2.1: "The client should try other servers and server
// addresses before repeating a query to a specific address of a server."
//
// The RFC names no count. Two is the stub resolver default of BIND's
// resolver library, which glibc keeps in resolv/resolv.h as RES_DFLRETRY
// ("Default #/tries."), beside a RES_TIMEOUT of 5 seconds per try, the
// timeout NewResolver defaults to.
const queryTries = 2

// timedOut reports whether err is a server that did not answer in time,
// which is what a lost query or a lost reply looks like. A server that
// refused the exchange, or answered a failure, is not asked again.
func timedOut(err error) bool {
	var netErr net.Error
	if !errors.As(err, &netErr) {
		return false
	}
	return netErr.Timeout()
}

// unansweredError is a query a server never answered: the next server may.
type unansweredError struct {
	err error
}

func (e *unansweredError) Error() string { return e.err.Error() }
func (e *unansweredError) Unwrap() error { return e.err }

// queryServerWithin is queryServer with an equal share of the time to ctx's
// deadline, when ctx has one. possible is how many exchanges share that time,
// this one included, and MUST be at least 1.
func (r *Resolver) queryServerWithin(ctx context.Context, possible int, server Server, name string, qtype uint16) ([]string, uint32, Status, error) {
	deadline, bounded := ctx.Deadline()
	if !bounded {
		return r.queryServer(ctx, server, name, qtype)
	}
	share, cancel := context.WithTimeout(ctx, time.Until(deadline)/time.Duration(possible))
	defer cancel()
	return r.queryServer(share, server, name, qtype)
}

// queryServer asks one server. A failure to obtain an answer is an
// *unansweredError; an answer refused by DNSSEC policy or a missing/invalid
// source-address is not, because another server must not mask it.
func (r *Resolver) queryServer(ctx context.Context, server Server, name string, qtype uint16) ([]string, uint32, Status, error) {
	if !server.Source.IsStated() {
		return nil, 0, StatusUnspecified, fmt.Errorf("dns query %s %s to %s: %w", name, mdns.TypeToString[qtype], server.Address, network.ErrUnstatedSource)
	}
	if server.Source.IsListener() {
		return nil, 0, StatusUnspecified, fmt.Errorf("dns query %s %s to %s: %w", name, mdns.TypeToString[qtype], server.Address, network.ErrListenerSourceUnresolved)
	}

	fqdn := mdns.Fqdn(name)

	validating := r.dnssec != "" && r.dnssec != dnssecOff

	m := new(mdns.Msg)
	m.SetQuestion(fqdn, qtype)
	m.RecursionDesired = true
	// Set the EDNS0 DO (DNSSEC OK) bit only when validation is enabled, so a
	// validating upstream signs / validates and reports SERVFAIL on a broken
	// chain (CD stays 0). Off mode keeps today's non-DNSSEC query exactly.
	m.SetEdns0(4096, validating)

	raddr, err := net.ResolveUDPAddr("udp", server.Address)
	if err != nil {
		return nil, 0, StatusUnspecified, &unansweredError{fmt.Errorf("dns query %s %s to %s: %w", name, mdns.TypeToString[qtype], server.Address, err)}
	}
	conn, err := network.DialUDPInDevice("udp", server.Source, raddr, server.NetworkInstance)
	if err != nil {
		if errors.Is(err, network.ErrUnstatedSource) {
			return nil, 0, StatusUnspecified, fmt.Errorf("dns query %s %s to %s: %w", name, mdns.TypeToString[qtype], server.Address, err)
		}
		if errors.Is(err, network.ErrListenerSourceUnresolved) {
			return nil, 0, StatusUnspecified, fmt.Errorf("dns query %s %s to %s: %w", name, mdns.TypeToString[qtype], server.Address, err)
		}
		if errors.Is(err, network.ErrSourceFamilyMismatch) {
			return nil, 0, StatusUnspecified, fmt.Errorf("dns query %s %s to %s: %w", name, mdns.TypeToString[qtype], server.Address, err)
		}
		return nil, 0, StatusUnspecified, &unansweredError{fmt.Errorf("dns query %s %s to %s: %w", name, mdns.TypeToString[qtype], server.Address, err)}
	}
	defer conn.Close() //nolint:errcheck // query socket is discarded after the exchange

	// ExchangeWithConnContext ends the exchange at the earlier of ctx's
	// deadline and the client's configured timeout.
	dnsConn := &mdns.Conn{Conn: conn, UDPSize: 4096}
	resp, _, err := r.client.ExchangeWithConnContext(ctx, m, dnsConn)
	if err != nil {
		return nil, 0, StatusUnspecified, &unansweredError{fmt.Errorf("dns query %s %s to %s: %w", name, mdns.TypeToString[qtype], server.Address, err)}
	}

	if resp == nil {
		return nil, 0, StatusUnspecified, &unansweredError{fmt.Errorf("dns query %s %s to %s: nil response", name, mdns.TypeToString[qtype], server.Address)}
	}

	if resp.Truncated {
		r.logger.Warn("truncated DNS response", "name", name, "type", mdns.TypeToString[qtype])
	}

	// DNSSEC policy: reject (strict) or log (permissive) a broken chain before
	// the generic rcode handling below turns a SERVFAIL into an empty result.
	if warn, reject := dnssecDecision(resp.Rcode, resp.AuthenticatedData, r.dnssec); reject != nil {
		return nil, 0, StatusUnspecified, fmt.Errorf("dns query %s %s: %w", name, mdns.TypeToString[qtype], reject)
	} else if warn != "" {
		r.logger.Warn(warn, "name", name, "type", mdns.TypeToString[qtype])
	}

	status := statusFromRcode(resp.Rcode)

	// NXDOMAIN and other non-error response codes return empty results, not
	// errors. The status is what tells them apart: a caller acting on the
	// answer reads it, and one that only wants records ignores it, which is
	// how Resolve keeps its own signature.
	if resp.Rcode != mdns.RcodeSuccess {
		return nil, 0, status, nil
	}

	records, ttl := extractRecords(resp, qtype)
	return records, ttl, status, nil
}

// extractRecords returns values of the queried type, or every supported type
// for ANY. It uses the minimum TTL in the answer so a cached result expires
// when a CNAME it depends on expires. A zero TTL prevents caching.
func extractRecords(resp *mdns.Msg, qtype uint16) ([]string, uint32) {
	if len(resp.Answer) == 0 {
		return nil, 300
	}
	var records []string
	minTTL := uint32(math.MaxUint32)

	for _, rr := range resp.Answer {
		hdr := rr.Header()
		minTTL = min(minTTL, hdr.Ttl)
		requested := hdr.Rrtype == qtype || qtype == mdns.TypeANY
		if !requested {
			continue
		}

		switch v := rr.(type) {
		case *mdns.A:
			records = append(records, v.A.String())
		case *mdns.AAAA:
			records = append(records, v.AAAA.String())
		case *mdns.TXT:
			records = append(records, textbuf.Join(v.Txt, ""))
		case *mdns.PTR:
			records = append(records, v.Ptr)
		case *mdns.CNAME:
			records = append(records, v.Target)
		case *mdns.MX:
			records = append(records, v.Mx)
		case *mdns.NS:
			records = append(records, v.Ns)
		case *mdns.SRV:
			var bSrv textbuf.Buffer
			records = append(records, bSrv.Reset().Str(v.Target).Byte(':').Uint16(v.Port).String())
		}
	}

	return records, minTTL
}
