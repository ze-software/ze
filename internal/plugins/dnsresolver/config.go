// Design: docs/architecture/dns/server-harness.md -- the resolver's listener and policy config
// Related: config_tx.go -- the transaction that verifies and applies a parsed config

package dnsresolver

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/dnsserver"
	"github.com/ze-software/ze/internal/core/dnssource"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/policygroup"
)

const (
	configRootService = "service"
	configRootPolicy  = "policy"
	resolverBlock     = "service/dns-resolver"
	cfgKeyForward     = "forward"
	cfgKeyCache       = "cache"
	cfgKeyPort        = "port"

	defaultPort               = 53
	defaultCacheSize          = 100000
	defaultCacheMaxTTL        = 86400
	defaultCacheMaxNegTTL     = 3600
	defaultTimeoutSeconds     = 10
	defaultLimitOutstanding   = 2048
	defaultLimitPerClientRate = 0

	// forwardServersMax mirrors the YANG max-elements on forward server.
	forwardServersMax = 8
)

// resolveMode is how the resolver finds an answer it has not cached. Zero is
// unspecified, so an unparsed config never reads as a mode.
type resolveMode uint8

const (
	modeUnspecified resolveMode = iota
	modeForward
)

// listenerEndpoint is one configured listener.
type listenerEndpoint struct {
	Name            string
	IP              netip.Addr
	Port            uint16
	NetworkInstance string
}

// upstream is one forward server, tried in configured order. Source holds the
// resolved outbound source address (concrete IP or auto). When SourceErr is
// non-nil the entry stays in cfg.Forward so configured holds its class under
// first-usable, but Ze never contacts it.
type upstream struct {
	IP              netip.Addr
	Port            uint16
	Source          network.SourceAddress
	NetworkInstance string
	SourceErr       error
}

// usable reports whether u carries a valid stated outbound source address.
func (u upstream) usable() bool {
	return u.SourceErr == nil && u.Source.IsStated()
}

// firstSourceErr returns the first forward server source-address error in cfg,
// or nil when every forward server has a usable source.
func firstSourceErr(cfg resolverConfig) error {
	for _, u := range cfg.Forward {
		if u.SourceErr != nil {
			return u.SourceErr
		}
	}
	return nil
}

// resolverConfig is one parsed service dns-resolver section. Every field is
// a typed value converted once from the YANG leaf.
type resolverConfig struct {
	Enabled   bool
	Listeners []listenerEndpoint
	Access    resolverAccess
	Mode      resolveMode
	Forward   []upstream
	// Sources is the forward dns-source list: the written one, or
	// forwardDefault while the container is absent.
	Sources            dnssource.List
	CacheSize          uint32
	CacheMaxTTL        uint32
	CacheMaxNegTTL     uint32
	Timeout            time.Duration
	LimitOutstanding   uint32
	LimitPerClientRate uint32
}

// defaultConfig is what an absent section runs: disabled, with the YANG
// defaults.
func defaultConfig() resolverConfig {
	return resolverConfig{
		Mode:               modeForward,
		Sources:            forwardDefault,
		CacheSize:          defaultCacheSize,
		CacheMaxTTL:        defaultCacheMaxTTL,
		CacheMaxNegTTL:     defaultCacheMaxNegTTL,
		Timeout:            defaultTimeoutSeconds * time.Second,
		LimitOutstanding:   defaultLimitOutstanding,
		LimitPerClientRate: defaultLimitPerClientRate,
	}
}

// parseConfig reads the doctor's complete snapshot. A plugin receives
// the same two roots as separate sections in parseResolverSections.
func parseConfig(data string) (resolverConfig, error) {
	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return resolverConfig{}, fmt.Errorf("config: unmarshal: %w", err)
	}
	return parseResolver(root, policygroup.FromSection(configvalue.Section(configRootPolicy, root)))
}

func parseResolver(root map[string]any, groups policygroup.Lookup) (resolverConfig, error) {
	cfg := defaultConfig()
	svc, ok := asMap(root, configRootService)
	if !ok {
		return cfg, nil
	}
	r, ok := asMap(svc, "dns-resolver")
	if !ok {
		return cfg, nil
	}

	if v, ok := configvalue.Bool(r["enabled"]); ok {
		cfg.Enabled = v
	}
	listeners, err := parseListeners(r)
	if err != nil {
		return cfg, err
	}
	cfg.Listeners = listeners
	cfg.Access, err = buildResolverAccess(r, groups)
	if err != nil {
		return cfg, err
	}
	if v, ok := asString(r, "mode"); ok {
		if v != cfgKeyForward {
			return cfg, fmt.Errorf("mode %q is not a resolution mode Ze has; set `mode forward`", v)
		}
		cfg.Mode = modeForward
	}
	forward, err := parseForward(r, listeners)
	if err != nil {
		return cfg, err
	}
	cfg.Forward = forward
	sources, err := parseForwardSources(r)
	if err != nil {
		return cfg, err
	}
	cfg.Sources = sources
	if err := parseBounds(r, &cfg); err != nil {
		return cfg, err
	}
	if err := checkEnabled(cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// parseListeners reads the listener list in name order. A wildcard address
// is refused whether or not the resolver is enabled: it would answer on
// every address of the host, the WAN side included.
func parseListeners(r map[string]any) ([]listenerEndpoint, error) {
	entries := configvalue.ListEntries(r["listener"])
	out := make([]listenerEndpoint, 0, len(entries))
	for _, entry := range entries {
		ep, err := parseListener(entry.Key, entry.Fields)
		if err != nil {
			return nil, err
		}
		out = append(out, ep)
	}
	return out, nil
}

func parseListener(name string, em map[string]any) (listenerEndpoint, error) {
	ipText, ok := asString(em, "ip")
	if !ok {
		return listenerEndpoint{}, fmt.Errorf("listener %q has no ip; set `listener %s ip <LAN or loopback address>`", name, name)
	}
	ip, err := netip.ParseAddr(ipText)
	if err != nil {
		return listenerEndpoint{}, fmt.Errorf("listener %q ip %q is not an IP address", name, ipText)
	}
	// The IPv4-mapped form of 0.0.0.0 (::ffff:0:0) is a wildcard too: Go's
	// listener binds it as the IPv4 any address, while netip calls it
	// specified until it is unmapped.
	if ip.Unmap().IsUnspecified() {
		return listenerEndpoint{}, fmt.Errorf("listener %q ip %s is a wildcard address: the resolver would also answer "+
			"on the WAN side and serve the whole internet; set `listener %s ip` to a LAN or loopback address", name, ip, name)
	}
	port := uint16(defaultPort)
	if text, ok := asString(em, cfgKeyPort); ok {
		p, perr := strconv.ParseUint(text, 10, 16)
		if perr != nil {
			return listenerEndpoint{}, fmt.Errorf("listener %q port %q is not a port number 1-65535", name, text)
		}
		if p == 0 {
			return listenerEndpoint{}, fmt.Errorf("listener %q port 0 asks the system for any port, and no client could find "+
				"it; set `listener %s port 53` or another fixed port", name, name)
		}
		port = uint16(p)
	}
	// RFC 7858 Section 3.1: the resolver has no DNS over TLS listener, so every
	// listener answers cleartext DNS, and none may sit on port 853.
	if err := dnsserver.RefuseCleartextOnDoTPort("listener \""+name+"\"", port,
		"set service dns-resolver listener "+name+" port 53"); err != nil {
		return listenerEndpoint{}, err
	}
	networkInstance, _ := asString(em, "network-instance")
	return listenerEndpoint{
		Name:            name,
		IP:              ip,
		Port:            port,
		NetworkInstance: network.NormalizeDevice(networkInstance),
	}, nil
}

// parseForward reads the forward server list in the order the operator wrote
// it, which is the failover order: the first entry is asked first. The list is
// `ordered-by user` (yang/ze-dns-resolver-conf.yang), as Unbound's
// forward-addr and dnsmasq's server lines are tried in the order written.
// configorder.Entries carries that order across the JSON boundary, and
// refuses a multi-entry list delivered without one rather than inventing an
// order nobody chose.
//
// Each entry's source-address / source-listener is resolved against listeners;
// an entry without a usable source is kept with SourceErr set so configured
// holds its class at start without contacting the server.
func parseForward(r map[string]any, listeners []listenerEndpoint) ([]upstream, error) {
	fm, ok := asMap(r, cfgKeyForward)
	if !ok {
		return nil, nil
	}
	entries, err := configorder.Entries(fm, "server", "ip")
	if err != nil {
		return nil, fmt.Errorf("forward: %w", err)
	}
	if len(entries) > forwardServersMax {
		return nil, fmt.Errorf("forward has %d servers, at most %d; delete `forward server` entries until %d remain",
			len(entries), forwardServersMax, forwardServersMax)
	}
	candidates := make([]config.ListenerCandidate, 0, len(listeners))
	for _, l := range listeners {
		candidates = append(candidates, config.ListenerCandidate{
			Name:            l.Name,
			IP:              l.IP.String(),
			NetworkInstance: l.NetworkInstance,
		})
	}
	out := make([]upstream, 0, len(entries))
	for _, entry := range entries {
		u, uerr := parseUpstream(entry, candidates)
		if uerr != nil {
			return nil, uerr
		}
		out = append(out, u)
	}
	return out, nil
}

// parseUpstream reads one forward server entry: its key is the address, its
// port defaults to 53, port 853 is refused, and its outbound source is
// resolved against candidates. A missing or unusable source is stored in
// SourceErr rather than failing parse so startup keeps the entry uncontacted.
func parseUpstream(entry configorder.Entry, candidates []config.ListenerCandidate) (upstream, error) {
	ip, err := netip.ParseAddr(entry.Key)
	if err != nil {
		return upstream{}, fmt.Errorf("forward server %q is not an IP address", entry.Key)
	}
	u := upstream{IP: ip, Port: defaultPort}
	if text, ok := asString(entry.Map, "port"); ok {
		p, err := strconv.ParseUint(text, 10, 16)
		if err != nil {
			return upstream{}, fmt.Errorf("forward server %s port %q is not a port number 1-65535", entry.Key, text)
		}
		if p == 0 {
			return upstream{}, fmt.Errorf("forward server %s port 0 is not a port a resolver answers on; set `port 53`", entry.Key)
		}
		// RFC 7858 Section 3.1: the forwarder sends cleartext DNS only (exchange in
		// forward.go), so no forward server may be on port 853.
		if err := dnsserver.RefuseCleartextOnDoTPort("forward server "+entry.Key, uint16(p),
			"set service dns-resolver forward server "+entry.Key+" port 53"); err != nil {
			return upstream{}, err
		}
		u.Port = uint16(p)
	}
	sourceAddr, _ := asString(entry.Map, "source-address")
	sourceListener, _ := asString(entry.Map, "source-listener")
	networkInstance, _ := asString(entry.Map, "network-instance")
	u.NetworkInstance = network.NormalizeDevice(networkInstance)
	cliPath := "service dns-resolver forward server " + entry.Key
	src, srcErr := config.ResolveListenerSourceInInstance(cliPath, networkInstance, sourceAddr, sourceListener, entry.Key, dnsResolverListenerSourceSpec, candidates)
	if srcErr != nil {
		u.SourceErr = srcErr
		// Keep the entry so configured holds its class at start (AC-23); verify refuses firstSourceErr.
		return u, nil //nolint:nilerr // intentional soft-hold; error stored in u.SourceErr
	}
	u.Source = src
	return u, nil
}

// parseBounds reads the cache, timeout and limit leaves. YANG holds each to
// its range; the parse refuses a value that does not fit its Go type rather
// than truncating it.
func parseBounds(r map[string]any, cfg *resolverConfig) error {
	if cm, ok := asMap(r, cfgKeyCache); ok {
		if err := parseUint32(cm, "cache size", "size", &cfg.CacheSize); err != nil {
			return err
		}
		if err := parseUint32(cm, "cache max-ttl", "max-ttl", &cfg.CacheMaxTTL); err != nil {
			return err
		}
		if err := parseUint32(cm, "cache max-negative-ttl", "max-negative-ttl", &cfg.CacheMaxNegTTL); err != nil {
			return err
		}
	}
	if text, ok := asString(r, "timeout"); ok {
		s, err := strconv.ParseUint(text, 10, 8)
		if err != nil {
			return fmt.Errorf("timeout %q is not a number of seconds 1-60", text)
		}
		if s == 0 {
			return errors.New("timeout 0 would answer every query SERVFAIL; set `timeout` to 1-60 seconds")
		}
		cfg.Timeout = time.Duration(s) * time.Second
	}
	if lm, ok := asMap(r, "limit"); ok {
		if err := parseUint32(lm, "limit outstanding", "outstanding", &cfg.LimitOutstanding); err != nil {
			return err
		}
		if cfg.LimitOutstanding == 0 {
			return errors.New("limit outstanding 0 would drop every query; set it to 1-65535")
		}
		if err := parseUint32(lm, "limit per-client-rate", "per-client-rate", &cfg.LimitPerClientRate); err != nil {
			return err
		}
	}
	return nil
}

func parseUint32(m map[string]any, leaf, key string, out *uint32) error {
	text, ok := asString(m, key)
	if !ok {
		return nil
	}
	v, err := strconv.ParseUint(text, 10, 32)
	if err != nil {
		return fmt.Errorf("%s %q is not a number 0-4294967295", leaf, text)
	}
	*out = uint32(v)
	return nil
}

// checkEnabled refuses an enabled resolver that could answer nobody, or
// everybody. A disabled one may be staged incomplete.
func checkEnabled(cfg resolverConfig) error {
	if !cfg.Enabled {
		return nil
	}
	if len(cfg.Listeners) == 0 {
		return errors.New("enabled with no listener, so it would answer on no address; " +
			"add `listener <name> ip <LAN or loopback address>`")
	}
	if err := cfg.Access.requireAddress(); err != nil {
		return err
	}
	if cfg.Mode != modeForward {
		return nil
	}
	if len(cfg.Forward) > 0 {
		return nil
	}
	// A list naming received may forward to learned servers once a lease
	// arrives; until then the resolver answers SERVFAIL, as with no lease.
	if slices.Contains(cfg.Sources.Sources(), dnssource.ClassReceived) {
		return nil
	}
	return errors.New("mode forward with no forward server and a " + forwardDNSSourcePath +
		" that names no received source, so the resolver has nowhere to resolve; " +
		"add `forward server <upstream resolver address> { source-address auto; }`, or `forward dns-source source received`")
}

// forwardDNSSourcePath is the config path of the LAN resolver's dns-source
// container, as an operator types it.
const forwardDNSSourcePath = "service dns-resolver forward dns-source"

// forwardDefault is the LAN resolver's built-in default list (D-5): the
// forward server entries when any are set, else the learned resolvers. Its
// servers are Ze's own upstreams, so a loopback server stays usable.
var forwardDefault = dnssource.StatedDefault(forwardDNSSourcePath, dnssource.FamilyAll, dnssource.AudienceZe,
	dnssource.ModeFirstUsable, dnssource.ClassConfigured, dnssource.ClassReceived)

// forwardRefusals are the classes the LAN resolver's list cannot name.
var forwardRefusals = []dnssource.Refusal{
	{
		Class: dnssource.ClassSelf,
		Why:   "self is Ze's own LAN resolver, and the resolver cannot be its own upstream: its queries would loop back to itself",
		Fix: func(path string) string {
			return "delete " + path + " source self, and set service dns-resolver forward server <address> source-address auto " +
				"or take the upstreams from the network with set " + path + " source received"
		},
	},
	{
		Class: dnssource.ClassRadius,
		Why:   "radius names the resolvers a RADIUS server gives one PPP subscriber, and the LAN resolver is not a subscriber",
		Fix: func(path string) string {
			return "delete " + path + " source radius; the resolver takes configured (forward server) and received"
		},
	},
}

// parseForwardSources reads forward dns-source: the built-in default while
// the container is absent, else the written list, refused with the what,
// why and fix when the resolver cannot use it.
func parseForwardSources(r map[string]any) (dnssource.List, error) {
	raw, present := r[cfgKeyForward]
	// refuse-by-default: guards checkEnabled -- an absent forward container leaves the built-in list (D-5) in force; forwardDefault is a stated default, so checkEnabled and the selection read it as the default, never as a miss
	if !present {
		return forwardDefault, nil
	}
	fm, isContainer := raw.(map[string]any)
	if !isContainer {
		return dnssource.List{}, errors.New("service dns-resolver forward is not a container, so Ze cannot read its dns-source list\n" +
			"run ze config validate, and write service dns-resolver forward { server <address> { source-address auto; } } or delete service dns-resolver forward")
	}
	return dnssource.ParseContainer(fm, forwardDNSSourcePath, forwardDefault, dnssource.FamilyAll, dnssource.AudienceZe,
		forwardRefusals...)
}

func asMap(m map[string]any, key string) (map[string]any, bool) {
	v, ok := m[key].(map[string]any)
	return v, ok
}

func asString(m map[string]any, key string) (string, bool) {
	v, ok := m[key].(string)
	return v, ok
}
