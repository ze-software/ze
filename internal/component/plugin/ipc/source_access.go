// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Design: docs/architecture/api/process-protocol.md -- TLS transport for external plugins
// Related: tls.go -- StartListeners and PluginAcceptor
// Related: ../manager/manager.go -- Manager.SetSourceAccess wires hub startup and reload

package ipc

import (
	"net"
	"net/netip"
	"slices"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

const (
	metricPluginHubSourceRefused = "ze_plugin_hub_source_refused_total"
	hubSourceAccessPath          = "bus hub"
)

var (
	forkedPluginLoopback4 = netip.MustParsePrefix("127.0.0.1/32")
	forkedPluginLoopback6 = netip.MustParsePrefix("::1/128")
)

type hubAccessMetrics struct {
	sourceRefused metrics.CounterVec
}

var hubAccessMetricsPtr atomic.Pointer[hubAccessMetrics]

// SetHubAccessMetrics publishes the plugin hub's source-access refusal counter
// backed by reg. Passing nil disables metric updates (used in tests). Safe for
// concurrent use.
func SetHubAccessMetrics(reg metrics.Registry) {
	if reg == nil {
		hubAccessMetricsPtr.Store(nil)
		return
	}
	hubAccessMetricsPtr.Store(&hubAccessMetrics{
		sourceRefused: reg.CounterVec(
			metricPluginHubSourceRefused,
			"Plugin hub connections refused by source access policy, by reason.",
			[]string{"reason"},
		),
	})
}

func countHubSourceRefusal(reason string) {
	m := hubAccessMetricsPtr.Load()
	if m == nil {
		return
	}
	m.sourceRefused.With(reason).Inc()
}

// openHubPolicy returns an unrestricted source-access policy for a plugin hub
// listener before any operator allow-from or deny-from list is installed.
func openHubPolicy() *sourceaccess.Policy {
	pol, err := sourceaccess.Build(hubSourceAccessPath, nil, nil, policygroup.Lookup{})
	if err != nil {
		panic("BUG: plugin/ipc: open hub source access policy failed: " + err.Error())
	}
	return pol
}

// forkedPluginSources returns the always-admitted source prefixes for Ze's own
// forked plugins connecting back to a hub bound on listenHost.
//
// process.go passes the concrete bound address in ZE_PLUGIN_HUB_HOST and
// rewrites unspecified addresses (0.0.0.0, ::) to 127.0.0.1; the SDK dials
// without a LocalAddr, so Linux selects 127.0.0.1, ::1, or that concrete bound
// address as the source IP. Narrowing loopback to 127.0.0.1/32 and ::1/128
// admits Ze's own forked plugins while still enforcing allow-from and deny-from
// against other loopback clients such as 127.0.0.2.
func forkedPluginSources(listenHost string) []netip.Prefix {
	always := []netip.Prefix{forkedPluginLoopback4, forkedPluginLoopback6}
	if listenHost == "" {
		return always
	}
	ip, err := netip.ParseAddr(listenHost)
	if err != nil {
		return always
	}
	ip = ip.Unmap().WithZone("")
	if !ip.IsValid() {
		return always
	}
	if ip.IsUnspecified() {
		return always
	}
	prefix := netip.PrefixFrom(ip, ip.BitLen())
	if !slices.Contains(always, prefix) {
		always = append(always, prefix)
	}
	return always
}

// BuildHubAcceptorSourceAccess builds the plugin hub acceptor's source-access
// policy, always admitting Ze's own forked plugins connecting to listenHost.
func BuildHubAcceptorSourceAccess(listenHost string, allow, deny []string, groups policygroup.Lookup) (*sourceaccess.Policy, error) {
	return sourceaccess.Build(hubSourceAccessPath, allow, deny, groups, forkedPluginSources(listenHost)...)
}

// sourceAccessTLSListener pairs a TLS listener with the pre-TLS
// sourceaccess.Listener beneath it so callers can swap the policy atomically
// without rebinding the socket or disturbing established connections.
type sourceAccessTLSListener struct {
	net.Listener
	access *sourceaccess.Listener
	counts *sourceaccess.Counters
}

// SetListenerSourceAccess atomically installs policy on a listener created by
// StartListeners (or a *sourceaccess.Listener directly), returning true when
// the listener carries a source-access gate. Safe for concurrent use.
func SetListenerSourceAccess(ln net.Listener, policy *sourceaccess.Policy) bool {
	switch wrapped := ln.(type) {
	case *sourceAccessTLSListener:
		wrapped.access.SetPolicy(policy)
		return true
	case *sourceaccess.Listener:
		wrapped.SetPolicy(policy)
		return true
	default:
		return false
	}
}
