// Design: docs/architecture/config/syntax.md — config parsing and loading
// Detail: environment_extract.go — extraction of environment values from config tree
// Detail: listener.go — listener conflict detection at config parse time
// Detail: apply_env.go — YANG environment block -> env var plumbing
//
// Package config provides configuration parsing for ze.
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var errEmptyListenAddress = errors.New("empty listen address")

// Env var registrations. YANG `environment/<name>` leaves that drive runtime
// behavior live here; domain-specific registrations (BGP reactor tuning,
// L2TP auth, privilege drop) stay in their owning package.
var (
	// Hub infrastructure.
	_ = env.MustRegister(env.EnvEntry{Key: "ze.ready.file", Type: env.TypeString, Description: "Write signal file when hub is ready (test infrastructure)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.ssh.ephemeral", Type: env.TypeString, Description: "Start SSH on port 0, write address to this file (config edit)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.pid.file", Type: env.TypeString, Description: "PID file path written at hub startup, removed at clean shutdown"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.pprof", Type: env.TypeString, Description: "pprof HTTP server address (e.g. 127.0.0.1:6060); the host must be loopback. Empty means disabled."})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.flight-recorder", Type: env.TypeBool, Default: configTrue, Description: "Enable Go execution trace flight recorder at daemon startup"})

	// Mirror of internal/core/privilege/drop.go registration so `environment
	// { daemon { user ...; } }` plumbing works even in builds that have not
	// imported the privilege package (e.g. unit tests for ApplyEnvConfig).
	_ = env.MustRegister(env.EnvEntry{Key: "ze.user", Type: env.TypeString, Description: "User to drop root privileges to early in ze start, before crashlog initialization, store open or create, plugin forks, engine start, and PID file creation (retains DaemonCapabilities on Linux)"})

	// BGP protocol knobs plumbed from YANG environment block.
	_ = env.MustRegister(env.EnvEntry{Key: "ze.bgp.openwait", Type: env.TypeInt, Default: "120", Description: "Seconds to wait for peer OPEN after TCP connect (1-3600)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.bgp.announce.delay", Type: env.TypeDuration, Default: "0s", Description: "Delay between reactor Ready and first UPDATE (staged announcement gate)"})

	// The ExaBGP bridge reads these through env.Get (every binary that links
	// the bridge links this package); ApplyEnvConfig writes them via env.Set,
	// so a bridge child inherits them via os.Environ().
	_ = env.MustRegister(env.EnvEntry{Key: "exabgp.api.ack", Type: env.TypeBool, Default: configTrue, Description: "ExaBGP bridge: emit done/error ack lines on plugin stdin after each dispatched command"})
	_ = env.MustRegister(env.EnvEntry{Key: "exabgp.api.version", Type: env.TypeString, Default: "auto", Description: "ExaBGP bridge: API version of the scripts, auto (detect per script), 4 or 6"})

	// Web server.
	_ = env.MustRegister(env.EnvEntry{Key: "ze.web.listen", Type: env.TypeString, Default: "0.0.0.0:3443", Description: "Web server listen address (ip:port[,ip:port])"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.web.enabled", Type: env.TypeBool, Description: "Enable web server"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.web.insecure", Type: env.TypeBool, Description: "Disable web authentication"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.web.certificate", Type: env.TypeString, Description: "Name of the PKI store certificate to serve on HTTPS (empty means self-signed)"})
	// The graphical YANG editor is primary; the unfinished Workbench is selected
	// explicitly. Keep this declaration aligned with web.parseUIMode and YANG.
	_ = env.MustRegister(env.EnvEntry{Key: "ze.web.ui-mode", Type: env.TypeString, Default: "finder", Description: "Web UI mode: finder (graphical YANG editor, default) or workbench (experimental)"})

	// MCP server.
	_ = env.MustRegister(env.EnvEntry{Key: "ze.mcp.listen", Type: env.TypeString, Default: "127.0.0.1:8080", Description: "MCP server listen address (ip:port)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.mcp.enabled", Type: env.TypeBool, Description: "Enable MCP server"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.mcp.secret", Type: env.TypeString, Description: "MCP shared secret (Authorization: Bearer header)", Secret: true})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.mcp.bind-remote", Type: env.TypeBool, Description: "Allow MCP to bind to non-loopback addresses (requires auth-mode != none)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.mcp.auth-mode", Type: env.TypeString, Description: "MCP authentication mode: none, secret, secret-list, oauth"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.mcp.oauth.authorization-server", Type: env.TypeString, Description: "OAuth 2.1 authorization server URL (auth-mode=oauth)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.mcp.oauth.audience", Type: env.TypeString, Description: "Canonical URL identifying this MCP resource (RFC 8707; auth-mode=oauth)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.mcp.oauth.required-scopes", Type: env.TypeString, Description: "Space-separated scopes required on every accepted token (auth-mode=oauth)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.mcp.tls.cert", Type: env.TypeString, Description: "PEM certificate file path (required on non-loopback listeners for secret, secret-list, and oauth)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.mcp.tls.key", Type: env.TypeString, Description: "PEM private-key file path", Secret: true})

	// API (REST + gRPC).
	_ = env.MustRegister(env.EnvEntry{Key: "ze.api-server.rest.enabled", Type: env.TypeBool, Description: "Enable REST API server"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.api-server.rest.listen", Type: env.TypeString, Default: APIDefaultRESTListen, Description: "REST API listen address (ip:port)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.api-server.grpc.enabled", Type: env.TypeBool, Description: "Enable gRPC API server"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.api-server.grpc.listen", Type: env.TypeString, Default: APIDefaultGRPCListen, Description: "gRPC API listen address (ip:port)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.api-server.token", Type: env.TypeString, Description: "API bearer token (shared by REST and gRPC)", Secret: true})

	// gNMI.
	_ = env.MustRegister(env.EnvEntry{Key: "ze.gnmi.enabled", Type: env.TypeBool, Description: "Enable gNMI server"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.gnmi.listen", Type: env.TypeString, Default: "0.0.0.0:9339", Description: "gNMI listen address (ip:port)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.gnmi.auth-mode", Type: env.TypeString, Description: "gNMI authentication mode: user (default), secret, none"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.gnmi.secret", Type: env.TypeString, Description: "gNMI shared secret (auth-mode=secret)", Secret: true})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.gnmi.tls.cert", Type: env.TypeString, Description: "gNMI TLS PEM certificate file path"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.gnmi.tls.key", Type: env.TypeString, Description: "gNMI TLS PEM private-key file path", Secret: true})

	// Looking glass.
	_ = env.MustRegister(env.EnvEntry{Key: "ze.looking-glass.listen", Type: env.TypeString, Default: "0.0.0.0:8443", Description: "Looking glass listen address (ip:port)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.looking-glass.enabled", Type: env.TypeBool, Description: "Enable looking glass server"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.looking-glass.auth-mode", Type: env.TypeString, Description: "Looking glass authentication mode: open, secret, user (required when enabled)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.looking-glass.secret", Type: env.TypeString, Description: "Looking glass shared secret (auth-mode=secret)", Secret: true})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.looking-glass.certificate", Type: env.TypeString, Description: "Name of the PKI store certificate to serve on the looking glass (empty means self-signed)"})

	// Gokrazy management proxy (mounted on ze web server at /gokrazy/).
	_ = env.MustRegister(env.EnvEntry{Key: "ze.gokrazy.enabled", Type: env.TypeBool, Description: "Enable gokrazy appliance mode: the work Ze does only on the gokrazy appliance, such as the management proxy on web at /gokrazy/ and the first-boot auto-init fallback"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.gokrazy.socket", Type: env.TypeString, Default: "/run/gokrazy-http.sock", Description: "Gokrazy management Unix socket path"})

	// BGP reactor tuning (YANG augment under `environment/reactor/`).
	_ = env.MustRegister(env.EnvEntry{Key: "ze.bgp.reactor.speed", Type: env.TypeString, Default: "1.0", Description: "Reactor loop time multiplier (0.1-10.0)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.bgp.reactor.cache-ttl", Type: env.TypeInt, Default: "60", Description: "Update cache TTL in seconds (0=immediate)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.bgp.reactor.cache-max", Type: env.TypeInt, Default: "1000000", Description: "Update cache max entries (0=unlimited)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.bgp.reactor.update-groups", Type: env.TypeBool, Default: configTrue, Description: "Cross-peer UPDATE grouping"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.bgp.reactor.coalesce", Type: env.TypeBool, Default: configTrue, Description: "Coalesce consecutive IPv4 unicast UPDATEs sharing identical attributes"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.bgp.reactor.forward-dedup", Type: env.TypeBool, Default: configTrue, Description: "Share one UPDATE rebuild between forward destinations whose edit sets are equal"})

	// Chaos (hub YANG `environment/chaos`).
	_ = env.MustRegister(env.EnvEntry{Key: "ze.bgp.chaos.seed", Type: env.TypeInt64, Description: "PRNG seed for chaos fault injection (0 = disabled)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.bgp.chaos.rate", Type: env.TypeString, Default: "0.1", Description: "Fault probability per operation (0.0-1.0)"})

	// Forward pool tuning (consumed in internal/component/bgp/reactor/).
	// Promoted to YANG: environment/reactor/forward-queue-size et al.
	_ = env.MustRegister(env.EnvEntry{Key: "ze.fwd.chan.size", Type: env.TypeInt, Default: "256", Description: "Per-destination forward worker channel capacity", Deprecated: "YANG reactor/forward-queue-size"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.fwd.write.deadline", Type: env.TypeDuration, Default: "30s", Description: "Write budget of every route write to a BGP session: a peer that accepts no data for this long has its session closed"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.fwd.pool.size", Type: env.TypeInt, Default: "0", Description: "Overflow MixedBufMux byte budget override (0 = auto-sized from peer prefix maximums)", Deprecated: "YANG reactor/forward-pool-max-bytes"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.fwd.pool.maxbytes", Type: env.TypeInt64, Default: "0", Description: "Combined byte budget for 4K+64K buffer pools (0 = unlimited)", Deprecated: "YANG reactor/forward-pool-max-bytes"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.fwd.batch.limit", Type: env.TypeInt, Default: "1024", Description: "Max items per forward batch, bounds writeMu hold time (0 = unlimited)", Deprecated: "YANG reactor/forward-batch-limit"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.fwd.teardown.grace", Type: env.TypeDuration, Default: "5s", Description: "Grace period at >95% pool + >2x weight before forced teardown", Deprecated: "YANG reactor/forward-teardown-grace"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.fwd.pool.headroom", Type: env.TypeInt64, Default: "0", Description: "Extra bytes beyond auto-sized pool baseline (0 = no extra)", Deprecated: "YANG reactor/forward-pool-headroom"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.fwd.dest.cap", Type: env.TypeInt, Default: "4096", Description: "Max destinations per Plugin.ForwardCached call (bounds per-call allocation)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.cache.safety.valve", Type: env.TypeDuration, Default: "5m", Description: "Safety valve duration for UPDATE cache gap-based eviction"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.cache.pressure.highwater", Type: env.TypeInt, Default: "0", Description: "Read-buffer pool utilization percent (0-100) at or above which passed-over UPDATE cache entries are reclaimed on the shorter ze.cache.pressure.valve (0 = disabled)"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.cache.pressure.valve", Type: env.TypeDuration, Default: "30s", Description: "Shortened safety-valve duration applied to passed-over UPDATE cache entries while pool utilization is at or above ze.cache.pressure.highwater"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.buf.read.size", Type: env.TypeInt, Default: "65536", Description: "Per-session TCP read buffer size (bytes)", Deprecated: "YANG reactor/read-buffer-size"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.buf.write.size", Type: env.TypeInt, Default: "16384", Description: "Per-session TCP write buffer size (bytes)", Deprecated: "YANG reactor/write-buffer-size"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.metrics.interval", Type: env.TypeDuration, Default: "10s", Description: "Periodic metrics refresh interval"})

	// Route server (consumed in internal/component/bgp/plugins/rs/).
	_ = env.MustRegister(env.EnvEntry{Key: "ze.bgp.route-server.worker-queue-size", Type: env.TypeInt, Default: "4096", Description: "Per-source-peer route server worker channel capacity (overrides YANG config)"})
)

// Plugin encoder type names (used by pc.Encoder and extracted from the
// per-plugin YANG `encoder` leaf).
const (
	EncoderJSON = "json"
	EncoderText = "text"
)

// ListenEndpoint represents a parsed ip:port pair from compound listen format.
type ListenEndpoint struct {
	IP   string
	Port int
}

// String returns the endpoint as "ip:port", using bracket notation for IPv6.
func (e ListenEndpoint) String() string {
	var b textbuf.Buffer
	if strings.Contains(e.IP, ":") {
		return b.Reset().Byte('[').Str(e.IP).Str("]:").Int(int64(e.Port)).String()
	}
	return b.Str(e.IP).Byte(':').Int(int64(e.Port)).String()
}

// ParseCompoundListen parses compound listen format "ip:port[,ip:port]..."
// into a list of endpoints. Supports IPv6 bracket notation: [::1]:3443.
// Port must be in range 1-65535.
func ParseCompoundListen(s string) ([]ListenEndpoint, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, errEmptyListenAddress
	}

	var endpoints []ListenEndpoint
	for part := range strings.SplitSeq(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, fmt.Errorf("empty endpoint in listen address %q", s)
		}

		ep, err := parseOneEndpoint(part)
		if err != nil {
			return nil, err
		}
		endpoints = append(endpoints, ep)
	}

	return endpoints, nil
}

// parseOneEndpoint parses a single "ip:port" or "[ipv6]:port" endpoint.
func parseOneEndpoint(s string) (ListenEndpoint, error) {
	var ip, portStr string

	if strings.HasPrefix(s, "[") {
		// IPv6 bracket notation: [::1]:3443
		closeBracket := strings.Index(s, "]")
		if closeBracket < 0 {
			return ListenEndpoint{}, fmt.Errorf("invalid IPv6 address %q: missing closing bracket", s)
		}
		ip = s[1:closeBracket]
		if ip == "" {
			return ListenEndpoint{}, fmt.Errorf("invalid IPv6 address %q: empty address in brackets", s)
		}
		rest := s[closeBracket+1:]
		if !strings.HasPrefix(rest, ":") {
			return ListenEndpoint{}, fmt.Errorf("invalid endpoint %q: expected ':port' after ']'", s)
		}
		portStr = rest[1:]
	} else {
		// IPv4 or hostname: last colon separates host from port
		host, port, found := strings.CutLast(s, ":")
		if !found {
			return ListenEndpoint{}, fmt.Errorf("invalid endpoint %q: missing port (expected ip:port)", s)
		}
		ip = host
		portStr = port
	}

	if ip != "" {
		if _, err := netip.ParseAddr(ip); err != nil {
			return ListenEndpoint{}, fmt.Errorf("invalid IP address %q in endpoint %q", ip, s)
		}
	}

	if portStr == "" {
		return ListenEndpoint{}, fmt.Errorf("invalid endpoint %q: empty port", s)
	}

	port, err := strconv.Atoi(portStr)
	if err != nil {
		return ListenEndpoint{}, fmt.Errorf("invalid port in %q: %w", s, err)
	}
	if port < 1 || port > 65535 {
		return ListenEndpoint{}, fmt.Errorf("port %d in %q out of range: must be 1-65535", port, s)
	}

	return ListenEndpoint{IP: ip, Port: port}, nil
}

// ParseBoolStrict parses a boolean value strictly (case-insensitive).
// Accepts: true/false/yes/no/on/off/enable/disable/1/0.
// Returns error for unrecognized values rather than silently defaulting.
//
// Public because `ze config validate` (cmd/ze/config/cmd_validate.go) walks
// tree values whose boolean variant is any of the tokens above. Internal
// parsing paths use YANG schema type checking instead.
func ParseBoolStrict(value string) (bool, error) {
	v := strings.ToLower(value)
	if v == "1" || v == "true" || v == "yes" || v == "on" || v == "enable" {
		return true, nil
	}
	if v == "0" || v == configFalse || v == "no" || v == "off" || v == "disable" {
		return false, nil
	}
	return false, fmt.Errorf("invalid boolean %q: must be true/false/yes/no/on/off/enable/disable/1/0", value)
}

// DefaultSocketPath returns the default socket path using XDG conventions.
// Resolution order:
//  1. $XDG_RUNTIME_DIR/ze.socket (per-user runtime dir)
//  2. /var/run/ze.socket (system runtime dir, when running as root)
//  3. /tmp/ze.socket (fallback, always writable)
func DefaultSocketPath() string {
	const socketName = "ze.socket"

	var tb textbuf.Buffer
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return tb.Str(dir).Byte('/').Str(socketName).String()
	}
	if os.Getuid() == 0 {
		return tb.Str("/var/run/").Str(socketName).String()
	}
	return tb.Str("/tmp/").Str(socketName).String()
}

// ResolveConfigPath searches for a config file using XDG conventions.
// Search order:
//  1. Path as given (absolute or relative to cwd)
//  2. $XDG_CONFIG_HOME/ze/<name> (defaults to ~/.config/ze/)
//  3. Each dir in $XDG_CONFIG_DIRS/ze/<name> (defaults to /etc/xdg/ze/)
//
// Returns the original path unchanged if no XDG match is found,
// letting the caller produce the appropriate "file not found" error.
func ResolveConfigPath(path string) string {
	// Absolute paths and stdin are used as-is.
	if path == "-" || strings.HasPrefix(path, "/") {
		return path
	}

	// If it exists relative to cwd, use it.
	if _, err := os.Stat(path); err == nil {
		return path
	}

	name := path // treat as a filename to search for

	// $XDG_CONFIG_HOME/ze/<name> (default: ~/.config/ze/)
	configHome := os.Getenv("XDG_CONFIG_HOME")
	if configHome == "" {
		if home := os.Getenv("HOME"); home != "" {
			configHome = home + "/.config"
		}
	}
	if configHome != "" {
		base := filepath.Join(configHome, "ze")
		candidate := filepath.Join(base, name)
		if strings.HasPrefix(candidate, base+string(filepath.Separator)) {
			if _, err := os.Stat(candidate); err == nil {
				return candidate
			}
		}
	}

	// $XDG_CONFIG_DIRS/ze/<name> (default: /etc/xdg/ze/)
	configDirs := os.Getenv("XDG_CONFIG_DIRS")
	if configDirs == "" {
		configDirs = "/etc/xdg"
	}
	for dir := range strings.SplitSeq(configDirs, ":") {
		if dir == "" {
			continue
		}
		base := filepath.Join(dir, "ze")
		candidate := filepath.Join(base, name)
		if strings.HasPrefix(candidate, base+string(filepath.Separator)) {
			if _, err := os.Stat(candidate); err == nil {
				return candidate
			}
		}
	}

	// Nothing found — return original so caller gets a clear error.
	return path
}
