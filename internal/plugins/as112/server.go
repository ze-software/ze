// Design: docs/architecture/dns/as112.md -- as112 DNS server (answer policy,
// source access enforcement, thin harness wiring)
// RFC: standards/rfc/short/rfc1035.md -- DNS messages, SOA, NS
// RFC: standards/rfc/short/rfc7534.md -- Section 3.5 authoritative-only, recursion disabled

package as112

import (
	"log/slog"
	"net/netip"
	"sync"
	"time"

	"github.com/miekg/dns"

	zepki "github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/core/dnsserver"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// as112AccessCounters counts source access refusals across policy reloads and
// reports each refusal to ze_as112_source_refused_total by reason.
var as112AccessCounters = sourceaccess.Counters{Report: countSourceRefusal}

// answerQuery is as112's dnsserver.AnswerFunc. The harness has already
// shaped msg (SetReply/Authoritative/Compress/no-recursion, RFC 1035) and
// owns the single wire write; as112 supplies the enabled check, the shared
// source access check, and the static zone-answer policy, then returns whether
// the harness should send msg.
func answerQuery(msg, r *dns.Msg, p dnsserver.Peer) bool {
	start := time.Now()
	m := ametrics()

	// Metric labels reflect only r.Question[0]: answerQuestions below still
	// answers every question in a multi-question message (RFC 1035 permits
	// QDCOUNT > 1), this just avoids per-message multi-valued metric labels
	// for a shape essentially no real resolver sends (in practice DNS
	// clients send exactly one question per message).
	zoneLabel, qLabel := "none", "NONE"
	if len(r.Question) > 0 {
		qLabel = qtypeLabel(r.Question[0].Qtype)
	}

	st := loadState()
	if st == nil || !st.cfg.Enabled {
		msg.SetRcode(r, dns.RcodeRefused)
		m.requestTotal.With(zoneLabel, qLabel).Inc()
		m.responseTotal.With(zoneLabel, qLabel, dns.RcodeToString[msg.Rcode]).Inc()
		return true
	}

	if len(r.Question) > 0 {
		if z, ok := matchZone(r.Question[0].Name); ok {
			zoneLabel = z
		}
	}

	client := dnsserver.RemoteAddr(p)
	if !as112AccessCounters.Admit(st.access, client) {
		// requestTotal counts every received request per its own registered
		// description, including ones dropped by source access lists -- a
		// refused query is still a request received, just not answered (mirrors
		// the disabled-service branch above, which counts both request and
		// response even though it also refuses to serve).
		m.requestTotal.With(zoneLabel, qLabel).Inc()
		m.deniedTotal.With("source-not-allowed").Inc()
		return false
	}
	m.requestTotal.With(zoneLabel, qLabel).Inc()

	answerQuestions(msg, r, st.serial, st.cfg.Hostname, st.cfg.Facility, st.cfg.Location)

	m.responseTotal.With(zoneLabel, qLabel, dns.RcodeToString[msg.Rcode]).Inc()
	m.latency.Observe(float64(time.Since(start).Microseconds()) / 1000.0)
	return true
}

// onListenerChange publishes bind/unbind transitions to as112's own
// listenerUp gauge, whose label values are this plugin's listen addresses.
// The harness owns only the metric no consumer can see, the write-failure
// counter of internal/core/dnsserver/metrics.go.
func onListenerChange(proto, addr string, up bool) {
	v := 0.0
	if up {
		v = 1
	}
	ametrics().listenerUp.With(proto, addr).Set(v)
}

// as112Server is a thin adapter over dnsserver.Manager, keeping as112's own
// applyConfig/stopAll call shape so register.go is unaffected by the harness's
// endpoint-agnostic ApplyWithSecure/Stop signatures.
type as112Server struct {
	mgr *dnsserver.Manager

	mu        sync.Mutex
	upV4      map[string]bool // proto/addr keys of currently-up NON-loopback IPv4 listeners
	upV6      map[string]bool // proto/addr keys of currently-up NON-loopback IPv6 listeners
	onServing func()          // notified on a per-family first-up / last-down anycast edge
}

// newServerManager builds the as112 DNS server on top of the shared harness
// with Options{Freebind: true} (finding B2): the harness owns the listener
// lifecycle, client-IP resolution, and the authoritative-answer/
// recursion-refusal guard; as112 supplies only answerQuery (metrics +
// policy) and its own listener-up gauge. onServing (may be nil) is invoked on
// the serving-state edge -- the first anycast listener coming up or the last
// going down -- so the redistribute producer announces/withdraws the covering
// prefixes in step with actual DNS serving (RFC 7534 Section 3.3), including a
// runtime listener crash (dnsserver reports it via OnListenerChange up=false).
func newServerManager(log *slog.Logger, onServing func()) *as112Server {
	s := &as112Server{upV4: make(map[string]bool), upV6: make(map[string]bool), onServing: onServing}
	handler := dnsserver.Authoritative(log, answerQuery)
	s.mgr = dnsserver.New(log, handler, dnsserver.Options{
		Freebind:         true,
		OnListenerChange: s.listenerChanged,
		// The PKI store lives in the hub process. Injecting the resolver here
		// (rather than letting core dnsserver reach for it) keeps the
		// core-must-not-import-component tier rule intact, and makes an
		// out-of-process instance fail loudly: its store is empty, so a
		// configured `tls { certificate }` errors and the secure listeners do
		// not start, instead of quietly serving a self-signed certificate.
		TLSMaterialResolver: zepki.ServerTLSMaterial,
	})
	return s
}

// listenerChanged updates the per-listener gauge and tracks serving state
// PER FAMILY across the anycast (non-loopback) listeners, firing onServing on
// each family's down->up (first) and up->down (last) edges. Tracking per family
// means an IPv6-only outage (all v6 binds fail while v4 is up) fires an edge and
// withdraws only the v6 covering prefixes, rather than leaving them announced
// into a dead v6 server. Loopback listeners are diagnostic only and do not gate
// the anycast covering-prefix announcement. The serving key carries the port,
// so two listeners on one IP with different ports are tracked apart and the
// loss of one does not withdraw a family the other still serves.
func (s *as112Server) listenerChanged(proto string, listen netip.AddrPort, up bool) {
	ip := listen.Addr()
	onListenerChange(proto, ip.String(), up) // per-listener gauge, labeled by IP

	if ip.IsLoopback() {
		return
	}
	key := proto + "/" + listen.String()
	s.mu.Lock()
	m := s.upV6
	if ip.Is4() {
		m = s.upV4
	}
	was := len(m) > 0
	if up {
		m[key] = true
	} else {
		delete(m, key)
	}
	now := len(m) > 0
	s.mu.Unlock()

	// Notify (no arg) only on a family's serving edge; the producer re-reads
	// servingFor(family) live per family, so it converges to the true per-family
	// state even if concurrent edges notify out of order. Called outside s.mu, so
	// no lock is held across the producer's route dispatch.
	if s.onServing != nil && was != now {
		s.onServing()
	}
}

// servingFor reports whether any anycast (non-loopback) listener of fam's
// address family is currently up. The producer reads this live per family on
// each reconcile via servingFn.
func (s *as112Server) servingFor(fam family.Family) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if fam.AFI == family.IPv4Unicast.AFI {
		return len(s.upV4) > 0
	}
	return len(s.upV6) > 0
}

// applyConfig reconciles every listener with cfg: the fixed anycast addresses
// filtered by address-family, plus loopback (the cleartext UDP+TCP set), plus
// any DoT (RFC 7858) / DoH (RFC 8484) listeners on the same addresses sharing
// the tls cert material. A pure host-data change is a no-op; a listener-set or
// certificate change stops and rebinds (dnsserver's listener-signature check).
func (s *as112Server) applyConfig(cfg as112Config, policy dnsserver.BindPolicy) error {
	plain := serverEndpoints(cfg.AddressFamily)
	return s.mgr.ApplyWithSecure(cfg.Enabled, plain, cfg.Secure, policy, loggerPtr.Load())
}

func (s *as112Server) stopAll() { s.mgr.Stop() }
