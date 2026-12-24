// Design: docs/architecture/dns/lan-resolver.md -- the readiness checks ze doctor runs
// Related: config.go -- parseConfig, the one parse the checks share with the verifier

package dnsresolver

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"time"

	"github.com/miekg/dns"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/dnsserver"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const codeDoctorServiceNotStarted = "doctor-service-not-started"

const severityWarning = "warning"

// doctorProbeTimeout bounds one upstream probe. DoctorProbeTimeout can only
// shorten it.
const doctorProbeTimeout = 3 * time.Second

// listenerBind is the bind probe the listener check runs. It is a variable
// so a test can stand in a refused bind; nothing else assigns it.
var listenerBind = probeBindable

// doctorChecks are the readiness checks the resolver registers: one for
// each runtime dependency, its listeners and its upstreams.
func doctorChecks() []registry.DoctorCheckDef {
	return []registry.DoctorCheckDef{
		{
			Name:         "dns-resolver-listen-capability",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        727,
			Dependencies: []string{pluginName},
			Platforms:    []string{"any"},
			Codes:        []string{codeDoctorDNSResolverPortUnavailable},
			Check:        checkResolverListeners,
		},
		{
			Name:         "dns-resolver-upstream-reachable",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        728,
			Dependencies: []string{pluginName},
			Platforms:    []string{"any"},
			Codes:        []string{codeDoctorDNSResolverUpstreamUnreachable},
			Check:        checkResolverUpstreams,
		},
	}
}

// doctorConfig parses the resolver config out of the doctor's tree through
// the same delivery the plugin sees (Tree.ToPluginMap, JSON, parseConfig),
// and answers ok only for an enabled resolver. A config that does not parse
// answers ok false too: config validation, which ze doctor runs first,
// reports that config, and a readiness probe of an invalid config would only
// repeat it.
func doctorConfig(ctx registry.DoctorCheckContext) (resolverConfig, bool) {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok {
		return resolverConfig{}, false
	}
	if tree == nil {
		return resolverConfig{}, false
	}
	data, err := json.Marshal(tree.ToPluginMap())
	if err != nil {
		return resolverConfig{}, false
	}
	cfg, err := parseConfig(string(data))
	if err != nil {
		return resolverConfig{}, false
	}
	return cfg, cfg.Enabled
}

// checkResolverListeners warns for each listener of an enabled resolver
// that cannot bind its address and port for both UDP and TCP.
func checkResolverListeners(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	// doctorConfig answers ok false only for a disabled resolver, or a config
	// validation already reports: neither has a listener to probe.
	if cfg, ok := doctorConfig(ctx); ok {
		return listenerDiagnostics(cfg.Listeners, listenerBind)
	}
	return nil
}

// listenerDiagnostics is the decision: one warning for each listener whose
// bind is refused for lack of permission. A busy port is reported by ze
// doctor's listener probe, which probes every ze:listener endpoint
// (doctor-listen-unavailable, internal/component/doctor checkListeners), so
// this check names only the cause that probe cannot: port 53 needs
// CAP_NET_BIND_SERVICE. An address that is not on this host yet is no finding
// by itself: bind probes with IP_FREEBIND, as the resolver binds, so such an
// address binds and the permission answer still reaches this check; register.go
// tells the listener probe the same (config.RegisterListenerFreebind). bind is
// a seam for testing.
func listenerDiagnostics(listeners []listenerEndpoint, bind func(netip.AddrPort) error) []rpc.DoctorCheckDiagnostic {
	var out []rpc.DoctorCheckDiagnostic
	for _, l := range listeners {
		endpoint := netip.AddrPortFrom(l.IP, l.Port)
		err := bind(endpoint)
		if err == nil {
			continue
		}
		if !errors.Is(err, os.ErrPermission) {
			continue
		}
		var msg textbuf.Buffer
		msg.WriteString("dns-resolver listener ")
		msg.WriteString(l.Name)
		msg.WriteString(" cannot bind ")
		msg.WriteString(endpoint.String())
		msg.WriteString(" (")
		msg.WriteString(err.Error())
		msg.WriteString("): a port below 1024 needs CAP_NET_BIND_SERVICE or root; " +
			"run ze with that capability, or set `service dns-resolver listener ")
		msg.WriteString(l.Name)
		msg.WriteString(" port` to 1024 or above")
		out = append(out, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorDNSResolverPortUnavailable,
			Fix:      "sudo setcap cap_net_bind_service+ep /usr/local/bin/ze",
			Severity: severityWarning,
			Message:  msg.String(),
		})
	}
	return out
}

// probeBindable binds endpoint for UDP and TCP and releases both at once. It
// binds with IP_FREEBIND, as the resolver's listeners do (newResolverServer,
// Freebind: true): Linux checks the address before the port, so a plain bind
// of an address the host does not hold yet fails EADDRNOTAVAIL and hides the
// permission or port answer the resolver would meet.
func probeBindable(endpoint netip.AddrPort) error {
	addr := endpoint.String()
	lc := dnsserver.ListenConfig(true)
	ctx := context.Background()
	pc, err := lc.ListenPacket(ctx, networkUDP, addr)
	if err != nil {
		return err
	}
	// refuse-by-default: guards listenerDiagnostics -- bind probe already succeeded; closing the throwaway probe socket cannot change bindability
	if cerr := pc.Close(); cerr != nil {
		loggerPtr.Load().Debug("dns-resolver: close udp port probe", "error", cerr)
	}
	ln, err := lc.Listen(ctx, networkTCP, addr)
	if err != nil {
		return err
	}
	// refuse-by-default: guards listenerDiagnostics -- bind probe already succeeded; closing the throwaway probe socket cannot change bindability
	if cerr := ln.Close(); cerr != nil {
		loggerPtr.Load().Debug("dns-resolver: close tcp port probe", "error", cerr)
	}
	return nil
}

// checkResolverUpstreams warns when an enabled resolver has no forward
// server that answers a probe query.
func checkResolverUpstreams(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	// doctorConfig answers ok false only for a disabled resolver, or a config
	// validation already reports: neither has an upstream to probe.
	if cfg, ok := doctorConfig(ctx); ok {
		return upstreamDiagnostics(cfg.Forward, diagnostic.DoctorProbeTimeout(doctorProbeTimeout))
	}
	return nil
}

// upstreamDiagnostics probes each usable upstream in order from its resolved
// source address. Entries without a usable source are skipped (no probe is
// sent) and reported under doctor-service-not-started with the fix. It warns
// doctor-dns-resolver-upstream-unreachable only when at least one upstream was
// probed and none answered: one answering upstream is enough to resolve, and
// failover reaches it. Any reply counts, whatever its rcode, because it proves
// the server is there and speaks DNS.
func upstreamDiagnostics(forward []upstream, timeout time.Duration) []rpc.DoctorCheckDiagnostic {
	var missing []rpc.DoctorCheckDiagnostic
	var tried textbuf.Buffer
	probed := 0
	answered := false
	for _, u := range forward {
		if !u.usable() {
			reason := "source-address is not set"
			if u.SourceErr != nil {
				reason = u.SourceErr.Error()
			}
			missing = append(missing, rpc.DoctorCheckDiagnostic{
				Code:     codeDoctorServiceNotStarted,
				Fix:      "set service dns-resolver forward server " + u.IP.String() + " source-address auto",
				Severity: severityWarning,
				Message:  "dns-resolver forward server " + u.IP.String() + ": " + reason + ", so no probe was sent",
			})
			continue
		}
		err := probeUpstream(u.addrPort(), u.Source, timeout)
		probed++
		if err == nil {
			answered = true
			continue
		}
		if probed > 1 {
			tried.WriteString(", ")
		}
		tried.WriteString(u.addrPort().String())
		tried.WriteString(": ")
		tried.WriteString(err.Error())
	}
	if answered {
		return missing
	}
	if probed == 0 {
		return missing
	}
	var msg textbuf.Buffer
	msg.WriteString("no dns-resolver forward server answered a probe query within ")
	msg.WriteString(timeout.String())
	msg.WriteString(" (tried ")
	msg.WriteString(tried.String())
	msg.WriteString("), so every client query would get SERVFAIL; check `service dns-resolver forward server` " +
		"and the route and firewall towards each upstream")
	return append(missing, rpc.DoctorCheckDiagnostic{
		Code:     codeDoctorDNSResolverUpstreamUnreachable,
		Fix:      "ze show system dns",
		Severity: severityWarning,
		Message:  msg.String(),
	})
}

// probeUpstream sends the query the resolver itself would send for the
// root NS RRset, over UDP through the resolver's own exchange bound to src,
// and answers the error when no matching reply came back within timeout.
func probeUpstream(up netip.AddrPort, src network.SourceAddress, timeout time.Duration) error {
	query := upstreamQuery(dns.Question{Name: ".", Qtype: dns.TypeNS, Qclass: dns.ClassINET}, dns.Id())
	_, err := exchange(networkUDP, up, src, query, time.Now().Add(timeout))
	return err
}
