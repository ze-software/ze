// Design: docs/architecture/resolve.md -- Ze never reads or uses /etc/resolv.conf
// Related: nameresolution.go -- AST scanner enforcing these allowlists
//
// allowlist.go holds every permanent, reasoned exception for shipped Ze files
// and linked vendored packages. Every entry carries a file (or directory
// prefix ending in "/"), the exact refused symbol (or "*" for the shared
// network owner), and the reason why the site never resolves through
// /etc/resolv.conf. CheckCheckout fails if any entry suppresses zero sites,
// and TestAllowlistsContainNoTemporaryEntries forbids temporary conversion
// placeholders.

package archnameresolution

// AllowKey uniquely identifies one allowlist rule by path and symbol.
type AllowKey struct {
	Path   string
	Symbol string
}

// String formats AllowKey for diagnostics.
func (k AllowKey) String() string {
	return k.Path + " (" + k.Symbol + ")"
}

// AllowEntry records one justified exception in Ze's shipped code or in a
// linked vendored package.
type AllowEntry struct {
	Path   string
	Symbol string
	Reason string
}

// Key returns the entry's lookup key.
func (e AllowEntry) Key() AllowKey {
	return AllowKey{Path: e.Path, Symbol: e.Symbol}
}

// Symbol constants shared by the scanner and the allowlist tables.
const (
	symAny                = "*"
	symNetDefaultResolver = "net.DefaultResolver"
	symNetResolver        = "net.Resolver"
	symNetDialer          = "net.Dialer"
	symNetDialUDP         = "net.DialUDP"
	symNetResolveTCPAddr  = "net.ResolveTCPAddr"
	symNetResolveUDPAddr  = "net.ResolveUDPAddr"
	symNetListenUDP       = "net.ListenUDP"
	symNetListenConfig    = "net.ListenConfig"
	symNetLookupHost      = "net.LookupHost"
	symHTTPTransport      = "http.Transport"
	symHTTPListenAndServe = "http.ListenAndServe"
	symHTTPServerListen   = "http.Server.ListenAndServe"
	symSyslogDial         = "syslog.Dial"
	symTLSDialer          = "tls.Dialer"
	symResolvConf         = "/etc/resolv.conf"
)

// Shared allowlist reasons and paths extracted to avoid repeated literals.
const (
	reasonYANGIPListener = "listener address is validated as a YANG zt:ip-address IP literal; never a host name"
	reasonAnalyzeTool    = "development analysis tool package; never linked by shipped ze"
	reasonPerfTool       = "development benchmark package; never linked by shipped ze"
	pathPerfBenchmark    = "internal/perf/benchmark.go"
	pathVRFNetUDP        = "internal/core/vrfnet/udp.go"
)

// shippedAllowlist lists every justified exception under cmd/, internal/, and
// pkg/ (excluding internal/le/, internal/test/, internal/chaos/, and tests).
var shippedAllowlist = []AllowEntry{
	// --- Shared network owner ---
	{
		Path:   "internal/core/network/",
		Symbol: symAny,
		Reason: "the shared lookup, dialer, listener, HTTP transport, and resolver guard owner",
	},

	// --- Permanent local Unix-domain socket dialers (never touch DNS) ---
	{
		Path:   "internal/appliance/crypto.go",
		Symbol: symNetDialer,
		Reason: "dials a local Unix domain socket (\"unix\") to request an appliance signing passphrase",
	},
	{
		Path:   "internal/appliance/dockerhost/systemctl.go",
		Symbol: symNetDialer,
		Reason: "dials a local Unix domain socket (\"unix\") to reach the docker-host shim",
	},
	{
		Path:   "internal/appliance/statement.go",
		Symbol: symNetDialer,
		Reason: "dials a local Unix domain socket (\"unix\") to reach the local signing agent",
	},
	{
		Path:   "internal/component/cli/reload.go",
		Symbol: symNetDialer,
		Reason: "dials a local Unix domain socket (\"unix\") to reach the daemon API socket",
	},
	{
		Path:   "internal/component/config/system/backend_gokrazy.go",
		Symbol: symNetDialer,
		Reason: "dials the local gokrazy management Unix domain socket (\"unix\")",
	},
	{
		Path:   "internal/component/gokrazy/gokrazy.go",
		Symbol: symNetDialer,
		Reason: "dials the local gokrazy management Unix domain socket (\"unix\")",
	},
	{
		Path:   "internal/component/vpp/trace_linux.go",
		Symbol: symNetDialer,
		Reason: "dials the local VPP CLI Unix domain socket (\"unix\")",
	},
	{
		Path:   "internal/plugins/iface/vpp/doctor_api.go",
		Symbol: symNetDialer,
		Reason: "dials the local VPP API Unix domain socket (\"unix\")",
	},
	{
		Path:   "internal/plugins/iface/vpp/health.go",
		Symbol: symNetDialer,
		Reason: "dials the local VPP API Unix domain socket (\"unix\")",
	},
	{
		Path:   "internal/core/crashlog/stderr.go",
		Symbol: symSyslogDial,
		Reason: "connects only to a local Unix domain syslog socket (\"unix\"); never resolves host names",
	},
	{
		Path:   "internal/core/slogutil/syslog.go",
		Symbol: symSyslogDial,
		Reason: "connects only to the local syslog daemon (\"\" or \"unix\"); remote syslog uses internal/core/network",
	},
	{
		Path:   "internal/core/slogutil/syslog.go",
		Symbol: symNetDialer,
		Reason: "used only in dialUnixSyslogSocket for local \"unixgram\" and \"unix\" domain sockets; never resolves host names",
	},

	// --- Permanent /etc/resolv.conf writers, mount targets, and sole explicit importer ---
	{
		Path:   "internal/appliance/dockerhost/boot.go",
		Symbol: symResolvConf,
		Reason: "writes /etc/resolv.conf inside the QEMU docker-host guest for dockerd (other programs)",
	},
	{
		Path:   "internal/component/config/cli/import_host_dns.go",
		Symbol: symResolvConf,
		Reason: "sole allowlisted /etc/resolv.conf reader: explicit one-shot `ze config import-host-dns` bootstrap command invoked only on operator demand, never at daemon or CLI lookup runtime",
	},
	{
		Path:   "internal/component/config/system/doctor.go",
		Symbol: symResolvConf,
		Reason: "validates writability of opt-in system dns resolv-conf-path output target; never reads host nameservers",
	},
	{
		Path:   "internal/plugins/container/network/resolver.go",
		Symbol: symResolvConf,
		Reason: "containerResolvPath names the bind-mount destination inside the container namespace; Ze writes router resolvers there and never reads host /etc/resolv.conf",
	},

	// --- Permanent address-only sockets and YANG zt:ip-address listeners ---
	{
		Path:   "internal/appliance/cmd_run.go",
		Symbol: symNetListenConfig,
		Reason: "probes port availability on literal 127.0.0.1 only",
	},
	{
		Path:   "internal/appliance/kernelbuilder/qemu.go",
		Symbol: symNetListenConfig,
		Reason: "allocates an ephemeral TCP port on literal 127.0.0.1:0 only",
	},
	{
		Path:   "internal/component/api/rest/server.go",
		Symbol: symNetListenConfig,
		Reason: reasonYANGIPListener,
	},
	{
		Path:   "internal/component/bfd/transport/udp.go",
		Symbol: symNetListenConfig,
		Reason: "binds parsed IP addresses for BFD UDP control and echo sockets only",
	},
	{
		Path:   "internal/component/bgp/plugins/bmp/doctor_receiver.go",
		Symbol: symNetListenConfig,
		Reason: "probes bindability of a YANG zt:ip-address BMP receiver endpoint only",
	},
	{
		Path:   "internal/component/bgp/plugins/bmp/receiver.go",
		Symbol: symNetListenConfig,
		Reason: reasonYANGIPListener,
	},
	{
		Path:   "internal/component/doctor/probe_device_linux.go",
		Symbol: symNetListenConfig,
		Reason: "probes socket bindability on an already-resolved IP address and kernel device only",
	},
	{
		Path:   "internal/component/doctor/probe_device_other.go",
		Symbol: symNetListenConfig,
		Reason: "probes socket bindability on an already-resolved IP address only",
	},
	{
		Path:   "internal/component/ike/dataplane/espform_open_linux.go",
		Symbol: symNetListenConfig,
		Reason: "opens raw IPv4 ESP protocol socket on literal 0.0.0.0 only",
	},
	{
		Path:   "internal/component/ike/engine/mobike_route_other.go",
		Symbol: symNetDialUDP,
		Reason: "passes a parsed net.UDPAddr carrying a net.IP to query the kernel route; never resolves a name",
	},
	{
		Path:   "internal/component/ike/transport/udp.go",
		Symbol: symNetResolveUDPAddr,
		Reason: "parses a YANG zt:ip-address local bind address for IKE UDP transport; never a host name",
	},
	{
		Path:   "internal/component/ike/transport/udp.go",
		Symbol: symNetListenUDP,
		Reason: "binds a parsed *net.UDPAddr local address for IKE UDP transport; never a host name",
	},
	{
		Path:   "internal/component/l2tp/listener.go",
		Symbol: symNetListenConfig,
		Reason: reasonYANGIPListener,
	},
	{
		Path:   "internal/component/l2tp/plugins/authradius/coa.go",
		Symbol: symNetResolveUDPAddr,
		Reason: "parses a port-only wildcard bind address (\":<port>\"); never a host name",
	},
	{
		Path:   "internal/component/l2tp/plugins/authradius/coa.go",
		Symbol: symNetListenUDP,
		Reason: "binds a parsed *net.UDPAddr wildcard port for RADIUS CoA; never a host name",
	},
	{
		Path:   "internal/component/plugin/ipc/tls.go",
		Symbol: symNetListenConfig,
		Reason: "listener address is validated as an IP literal for the plugin IPC hub; never a host name",
	},
	{
		Path:   "internal/component/resolve/dns/resolver.go",
		Symbol: symNetResolveUDPAddr,
		Reason: "parses validated IP addresses of Ze's own configured/learned DNS servers; never a host name",
	},
	{
		Path:   "internal/core/dnsserver/freebind_linux.go",
		Symbol: symNetListenConfig,
		Reason: "constructs IP_FREEBIND ListenConfig for DNS server listeners whose YANG addresses are IP literals",
	},
	{
		Path:   "internal/core/dnsserver/freebind_other.go",
		Symbol: symNetListenConfig,
		Reason: "constructs ListenConfig for DNS server listeners whose YANG addresses are IP literals",
	},
	{
		Path:   "internal/core/probe/errqueue_linux.go",
		Symbol: symNetDialer,
		Reason: "opens a connected UDP socket to an already-resolved netip.Addr for ICMP error-queue route lookup",
	},
	{
		Path:   "internal/core/probe/socket.go",
		Symbol: symNetListenConfig,
		Reason: "opens a raw ICMP socket on an already-resolved IP bind address only",
	},
	{
		Path:   "internal/core/vrfnet/vrfnet.go",
		Symbol: symNetDialer,
		Reason: "vrfnet.Dial enforces requireDialIPAddress before dialing so host names are always refused; callers resolve through internal/core/network first",
	},
	{
		Path:   "internal/core/vrfnet/vrfnet.go",
		Symbol: symNetListenConfig,
		Reason: "vrfnet.Listen opens VRF-bound listeners for SSH and doctor probes whose addresses are validated IP literals",
	},
	{
		Path:   pathVRFNetUDP,
		Symbol: symNetDialer,
		Reason: "vrfnet.DialUDP enforces requireDialIPAddress before dialing so host names are always refused; callers resolve through internal/core/network first",
	},
	{
		Path:   pathVRFNetUDP,
		Symbol: symNetDialUDP,
		Reason: "vrfnet.DialUDP enforces requireDialIPAddress and dials parsed *net.UDPAddr values only; host names are always refused",
	},
	{
		Path:   pathVRFNetUDP,
		Symbol: symNetListenConfig,
		Reason: "vrfnet.ListenUDP binds a parsed *net.UDPAddr (or \":0\") to a VRF device; never a host name",
	},
	{
		Path:   pathVRFNetUDP,
		Symbol: symNetListenUDP,
		Reason: "vrfnet.ListenUDP binds a parsed *net.UDPAddr in the default network instance; never a host name",
	},
	{
		Path:   "internal/plugins/as112/doctor.go",
		Symbol: symNetListenConfig,
		Reason: "probes bindability of a YANG zt:ip-address AS112 listener IP literal only",
	},
	{
		Path:   "internal/plugins/dhcpserver/register_reload_conformance.go",
		Symbol: symNetListenUDP,
		Reason: "dhcpserver reload conformance fixture binds an ephemeral UDP socket on literal 127.0.0.1:0 only",
	},
	{
		Path:   "internal/plugins/dhcpserver/socket_linux.go",
		Symbol: symNetListenConfig,
		Reason: "binds DHCPv4 broadcast UDP listener on an IP literal and kernel device only",
	},
	{
		Path:   "internal/plugins/dhcpserver/socket_other.go",
		Symbol: symNetListenUDP,
		Reason: "binds DHCPv4 UDP listener on a parsed *net.UDPAddr IP literal only",
	},
	{
		Path:   "internal/plugins/dnsresolver/register_reload_conformance.go",
		Symbol: symNetListenConfig,
		Reason: "dnsresolver reload conformance fixture probes an ephemeral loopback port on literal 127.0.0.1:0 only",
	},
	{
		Path:   "internal/plugins/geodns/doctor.go",
		Symbol: symNetListenConfig,
		Reason: "probes bindability of a YANG zt:ip-address GeoDNS listener IP literal only",
	},
	{
		Path:   "internal/plugins/geodns/register_reload_conformance.go",
		Symbol: symNetListenConfig,
		Reason: "geodns reload conformance fixture probes an ephemeral loopback port on literal 127.0.0.1:0 only",
	},
	{
		Path:   "internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go",
		Symbol: symNetListenUDP,
		Reason: "binds DHCPv4 client unicast socket on a parsed *net.UDPAddr IP literal only",
	},
	{
		Path:   "internal/plugins/iface/ra/sender_linux.go",
		Symbol: symNetListenConfig,
		Reason: "opens IPv6 ICMP router-advertisement socket on literal \"::\" only",
	},
	{
		Path:   "internal/plugins/imageserver/register.go",
		Symbol: symNetListenConfig,
		Reason: "listener address is derived from a resolved interface IP address; never a host name",
	},
	{
		Path:   "internal/plugins/ldp/doctor.go",
		Symbol: symNetListenConfig,
		Reason: "probes bindability of a YANG zt:ip-address LDP transport IP literal only",
	},
	{
		Path:   "internal/plugins/ntp/lookup.go",
		Symbol: symNetDialer,
		Reason: "opens a UDP socket to an already-parsed netip.Addr to check kernel route reachability",
	},
	{
		Path:   "internal/plugins/ospf/v3/transport/backend_linux.go",
		Symbol: symNetListenConfig,
		Reason: "opens raw IPv6 OSPF protocol socket on literal \"::\" only",
	},
	{
		Path:   "internal/plugins/tftpserver/handler.go",
		Symbol: symNetDialUDP,
		Reason: "opens transfer UDP socket to a parsed *net.UDPAddr peer address; never a host name",
	},
	{
		Path:   "internal/plugins/tftpserver/register_reload_conformance.go",
		Symbol: symNetListenUDP,
		Reason: "tftpserver reload conformance fixture binds an ephemeral UDP socket on literal 127.0.0.1:0 only",
	},
	{
		Path:   "internal/plugins/tftpserver/socket_linux.go",
		Symbol: symNetListenConfig,
		Reason: "binds TFTP server UDP listener on a resolved interface IP literal only",
	},
	{
		Path:   "internal/plugins/tftpserver/socket_other.go",
		Symbol: symNetListenUDP,
		Reason: "binds TFTP server UDP listener on a parsed *net.UDPAddr IP literal only",
	},

	// --- Development and test-only packages never linked by shipped ze ---
	{
		Path:   "internal/analyze/export_bmp.go",
		Symbol: symNetDialer,
		Reason: reasonAnalyzeTool,
	},
	{
		Path:   "internal/analyze/inject.go",
		Symbol: symNetDialer,
		Reason: reasonAnalyzeTool,
	},
	{
		Path:   "internal/analyze/record_bmp.go",
		Symbol: symNetListenConfig,
		Reason: reasonAnalyzeTool,
	},
	{
		Path:   "internal/analyze/replay.go",
		Symbol: symNetDialer,
		Reason: reasonAnalyzeTool,
	},
	{
		Path:   "internal/analyze/serve.go",
		Symbol: symNetListenConfig,
		Reason: reasonAnalyzeTool,
	},
	{
		Path:   "internal/component/web/testing/render_observer.go",
		Symbol: symNetDialer,
		Reason: "test-helper package under web/testing; never linked by shipped ze",
	},
	{
		Path:   "internal/core/certpath/certpathtest/certpathtest.go",
		Symbol: symTLSDialer,
		Reason: "test-helper package under certpathtest; never linked by shipped ze",
	},
	{
		Path:   pathPerfBenchmark,
		Symbol: symNetResolveTCPAddr,
		Reason: reasonPerfTool,
	},
	{
		Path:   pathPerfBenchmark,
		Symbol: symNetDialer,
		Reason: reasonPerfTool,
	},
	{
		Path:   pathPerfBenchmark,
		Symbol: symNetListenConfig,
		Reason: reasonPerfTool,
	},
}

// vendorAllowlist lists every permanent justified exception inside vendored
// packages linked by shipped Ze binaries (see docs/architecture/resolve.md).
// gokrazy's packer lookup was patched out and carries no exception.
var vendorAllowlist = []AllowEntry{
	{
		Path:   "vendor/github.com/packetcap/go-pcap/filter/primitive.go",
		Symbol: symNetResolver,
		Reason: "Ze refuses host names in capture filters before compiling (Section 3)",
	},
	{
		Path:   "vendor/google.golang.org/grpc/internal/resolver/dns/dns_resolver.go",
		Symbol: symNetDefaultResolver,
		Reason: "Ze serves gRPC and opens no gRPC client connections",
	},
	{
		Path:   "vendor/google.golang.org/grpc/internal/resolver/dns/dns_resolver.go",
		Symbol: symNetResolver,
		Reason: "Ze serves gRPC and opens no gRPC client connections",
	},
	{
		Path:   "vendor/github.com/beevik/ntp/ntp.go",
		Symbol: symNetResolveUDPAddr,
		Reason: "reached only when caller provides no dialer; Ze supplies its shared dialer",
	},
	{
		Path:   "vendor/golang.zx2c4.com/wireguard/wgctrl/internal/wguser/parse.go",
		Symbol: symNetResolveUDPAddr,
		Reason: "parses userspace WireGuard device endpoints, which are always IP addresses and never host names",
	},
}
