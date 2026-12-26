// Design: docs/architecture/resolve.md -- single name lookup and DNS client registration
// Related: guard.go -- default HTTP transport and Go resolver guard
// Related: internal/core/network/source/lookup.go -- vrfnet-free lookup implementation shared with slogutil and crashlog
// Related: internal/core/network/source/refusal.go -- structured operator refusals when no DNS server is available
// Related: internal/core/network/source/nameserver.go -- parsing and validating --system-name-server entries

package network

import (
	"github.com/ze-software/ze/internal/core/network/source"
	"github.com/ze-software/ze/internal/core/opererr"
)

// DNS resource record type numbers (RFC 1035 Section 3.2.2, RFC 3596 Section 2.1).
const (
	DNSTypeA    = source.DNSTypeA
	DNSTypePTR  = source.DNSTypePTR
	DNSTypeTXT  = source.DNSTypeTXT
	DNSTypeAAAA = source.DNSTypeAAAA
)

// DefaultHostsFilePath is the host table file consulted for local machine names.
const DefaultHostsFilePath = source.DefaultHostsFilePath

var (
	// ErrNoDNSServer marks a refusal produced because no DNS server is available to ask.
	ErrNoDNSServer = source.ErrNoDNSServer
	// ErrHostNotFound indicates an authoritative empty or NXDOMAIN lookup outcome.
	ErrHostNotFound = source.ErrHostNotFound
)

// DNSClient answers DNS queries for Ze's single process-wide lookup seam.
type DNSClient = source.DNSClient

// DNSClientFunc adapts a function to DNSClient.
type DNSClientFunc = source.DNSClientFunc

// NoServerRefusalFunc builds the structured operator refusal returned when
// target cannot be resolved because no DNS server is available.
type NoServerRefusalFunc = source.NoServerRefusalFunc

// NoServerReason classifies why Ze has no usable DNS server to ask for a name.
type NoServerReason = source.NoServerReason

const (
	// NoServerUnspecified is the invalid zero value.
	NoServerUnspecified = source.NoServerUnspecified
	// NoServerNoneConfiguredOrLearned is the default daemon refusal.
	NoServerNoneConfiguredOrLearned = source.NoServerNoneConfiguredOrLearned
	// NoServerConfiguredSourceless means configured name servers state no source-address.
	NoServerConfiguredSourceless = source.NoServerConfiguredSourceless
	// NoServerLearnedOnlyWithConfigured means dns-source is learned-only with a usable configured server.
	NoServerLearnedOnlyWithConfigured = source.NoServerLearnedOnlyWithConfigured
	// NoServerLearnedOnlyWithoutConfigured means dns-source is learned-only with no usable configured server.
	NoServerLearnedOnlyWithoutConfigured = source.NoServerLearnedOnlyWithoutConfigured
	// NoServerConfiguredOnlyNoneConfigured means dns-source is configured-only with none configured.
	NoServerConfiguredOnlyNoneConfigured = source.NoServerConfiguredOnlyNoneConfigured
	// NoServerOfflineCommand is an offline CLI command with no DNS server available.
	NoServerOfflineCommand = source.NoServerOfflineCommand
	// NoServerManagedFirstStart is a managed first start with a hub name and no stored DNS server.
	NoServerManagedFirstStart = source.NoServerManagedFirstStart
)

// NoServerSpec describes the context needed to build a structured no-DNS-server refusal.
type NoServerSpec = source.NoServerSpec

// DaemonDNSState holds config-agnostic facts describing why the daemon has no usable DNS server.
type DaemonDNSState = source.DaemonDNSState

// RegisterDNSClient installs a process-wide DNS client and returns a restore function.
var RegisterDNSClient = source.RegisterDNSClient

// CurrentDNSClient returns the currently registered DNS client, or nil.
var CurrentDNSClient = source.CurrentDNSClient

// RegisterNoServerRefusal installs a refusal builder for lookups when no client is registered.
var RegisterNoServerRefusal = source.RegisterNoServerRefusal

// CurrentNoServerRefusal returns the registered refusal builder, or nil.
var CurrentNoServerRefusal = source.CurrentNoServerRefusal

// SetHostsFilePath overrides the hosts file path read by LookupHost and LookupAddr.
var SetHostsFilePath = source.SetHostsFilePath

// LookupHost resolves a host name to IP addresses without consulting /etc/resolv.conf.
var LookupHost = source.LookupHost

// LookupPort resolves a service name to a port number from local services without DNS.
var LookupPort = source.LookupPort

// LookupAddr resolves an IP address to hostnames via local hosts or PTR lookup.
var LookupAddr = source.LookupAddr

// LookupTXT resolves TXT records for a name through the registered DNS client.
var LookupTXT = source.LookupTXT

// ClassifyDaemonNoServer maps daemon DNS state to its NoServerSpec.
var ClassifyDaemonNoServer = source.ClassifyDaemonNoServer

// NoServerError builds the structured *opererr.Error refusal for host under spec.
func NoServerError(host string, spec NoServerSpec) *opererr.Error {
	return source.NoServerError(host, spec)
}

// StripRefusalFix returns an error's problem and explanation without any fix lines.
var StripRefusalFix = source.StripRefusalFix

// NameServerSpec is one validated DNS server entry parsed from
// --system-name-server, ze.system.name-server, or zefs.KeyManagedFirstStartDNS.
type NameServerSpec = source.NameServerSpec

// HostRequiresDNS reports whether host is a hostname requiring DNS resolution.
var HostRequiresDNS = source.HostRequiresDNS

// ParseNameServerSpecs parses comma-separated DNS server entries (IP/IP:port + optional source-address).
func ParseNameServerSpecs(raw string) ([]NameServerSpec, error) {
	return source.ParseNameServerSpecs(raw)
}

// FormatNameServerSpecs renders validated DNS server specs canonically.
var FormatNameServerSpecs = source.FormatNameServerSpecs
