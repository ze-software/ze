// Design: docs/guide/l2tp.md -- subsystem Reload semantics
// Related: subsystem.go -- owns the Parameters field Reload mutates
// Related: config.go -- ExtractParameters produces the diff input

package l2tp

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/pppconfig"
	zepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/ze"
)

var (
	errNilConfigProvider               = errors.New("nil config provider")
	errHelloIntervalMustBe0            = errors.New("hello-interval: must be > 0")
	errAuthMethodNoneRequiresAllowNo   = errors.New("auth-method none requires allow-no-auth true")
	errMaxLoginsMustBe11000000         = errors.New("max-logins: must be 1-1000000")
	errEventRingSizePerSessionMust     = errors.New("event-ring-size-per-session: must be 16-4096")
	errSampleRetentionSecondsMustBe100 = errors.New("sample-retention-seconds: must be 100-86400")
)

// Reload re-reads L2TP configuration from the supplied ConfigProvider
// and applies each changed knob according to the spec-l2tp-7 diff-apply
// policy:
//
//   - shared-secret, hello-interval, max-tunnels, max-sessions,
//     auth-method, allow-no-auth, proxy-lcp, environment/l2tp allow-from and
//     deny-from (and referenced policy address-groups): hot-apply. Source
//     access policies swap atomically on every bound listener without
//     rebinding; established tunnels already adopted onto connected kernel
//     sockets keep flowing. Live tunnels are not re-keyed or re-timed.
//   - enabled flip (true<->false): rejected with WARN. Operator must
//     restart.
//   - environment/l2tp/server/* listener endpoints: rejected with WARN.
//     Binding new UDP sockets mid-run without disturbing live tunnels
//     is out of scope; restart is acceptable.
//
// Reload never tears down a live tunnel simply because the config text
// changed. Operator-visible WARN lines name the rejected field.
//
// After a refused Start nothing runs to apply a change to: see reloadRefused.
//
// MUST be called after Start; calling before Start is a programmer
// error and returns ErrSubsystemNotStarted.
func (s *Subsystem) Reload(_ context.Context, cfg ze.ConfigProvider) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.started {
		if s.startRefused {
			return s.reloadRefused(cfg)
		}
		return ErrSubsystemNotStarted
	}

	next, err := extractFromProvider(cfg)
	if err != nil {
		return fmt.Errorf("l2tp reload: %w", err)
	}
	// Reload checks remotes against every effective listener (the address next
	// declares for each bound server, falling back to the bound address when a
	// server was removed from next, plus any newly declared server in next).
	// Dials pick whichever bound reactor can reach the remote; a listener moved
	// off loopback in next is accepted here and reactorForRemoteLocked names
	// the restart until ze rebinds.
	listens, names := reloadDialSources(&s.params, &next)
	if err := checkDialSources(next.Remotes, listens, names); err != nil {
		return fmt.Errorf("l2tp reload: %w", err)
	}

	prev := s.params
	applied := 0
	rejected := 0

	// enabled flip is a restart-only change.
	if prev.Enabled != next.Enabled {
		s.logger.Warn("l2tp reload: 'enabled' flip ignored; restart ze to apply",
			"previous", prev.Enabled, "requested", next.Enabled)
		rejected++
	}

	// listener endpoints (ip/port) are restart-only.
	if !listenAddrsEqual(prev.ListenAddrs, next.ListenAddrs) {
		s.logger.Warn("l2tp reload: listener endpoint change ignored; restart ze to apply",
			"previous", formatListenAddrs(prev.ListenAddrs),
			"requested", formatListenAddrs(next.ListenAddrs))
		rejected++
	}
	// The sockets stay where Start bound them, but each reactor learns where
	// its server now points, so a refused dial names the restart. This runs
	// on every reload, so a config moved back to the bound endpoint clears it.
	for i, r := range s.reactors {
		if i >= len(prev.ListenNames) {
			break
		}
		if addr, ok := configuredListen(&next, prev.ListenNames[i]); ok {
			r.setConfiguredListen(addr)
		}
	}

	// CQM observer parameters are restart-only (pools pre-allocated at Start).
	if prev.CQMEnabled != next.CQMEnabled {
		s.logger.Warn("l2tp reload: 'cqm-enabled' change ignored; restart ze to apply")
		rejected++
	}
	if prev.MaxLogins != next.MaxLogins {
		s.logger.Warn("l2tp reload: 'max-logins' change ignored; restart ze to apply")
		rejected++
	}
	if prev.EventRingSizePerSession != next.EventRingSizePerSession {
		s.logger.Warn("l2tp reload: 'event-ring-size-per-session' change ignored; restart ze to apply")
		rejected++
	}
	if prev.SampleRetentionSeconds != next.SampleRetentionSeconds {
		s.logger.Warn("l2tp reload: 'sample-retention-seconds' change ignored; restart ze to apply")
		rejected++
	}

	// Hot-apply: shared-secret.
	if prev.SharedSecret != next.SharedSecret {
		s.params.SharedSecret = next.SharedSecret
		for _, r := range s.reactors {
			r.setSharedSecret(next.SharedSecret)
		}
		s.logger.Info("l2tp reload: shared-secret updated (applies to new tunnels only)",
			"now-set", next.SharedSecret != "")
		applied++
	}

	// Hot-apply: hello-interval.
	if prev.HelloInterval != next.HelloInterval {
		s.params.HelloInterval = next.HelloInterval
		for _, r := range s.reactors {
			r.setHelloInterval(next.HelloInterval)
		}
		s.logger.Info("l2tp reload: hello-interval updated (applies to new tunnels only)",
			"previous", prev.HelloInterval.String(), "new", next.HelloInterval.String())
		applied++
	}

	// Hot-apply: hello-retries (dead-peer detection threshold).
	if prev.HelloRetries != next.HelloRetries {
		s.params.HelloRetries = next.HelloRetries
		for _, r := range s.reactors {
			r.setHelloRetries(next.HelloRetries)
		}
		s.logger.Info("l2tp reload: hello-retries updated",
			"previous", prev.HelloRetries, "new", next.HelloRetries)
		applied++
	}

	// Hot-apply: max-retransmit (new tunnels only).
	if prev.MaxRetransmit != next.MaxRetransmit {
		s.params.MaxRetransmit = next.MaxRetransmit
		for _, r := range s.reactors {
			r.setMaxRetransmit(int(next.MaxRetransmit))
		}
		s.logger.Info("l2tp reload: max-retransmit updated (applies to new tunnels only)",
			"previous", prev.MaxRetransmit, "new", next.MaxRetransmit)
		applied++
	}

	// Hot-apply: max-tunnels.
	if prev.MaxTunnels != next.MaxTunnels {
		s.params.MaxTunnels = next.MaxTunnels
		for _, r := range s.reactors {
			r.setMaxTunnels(next.MaxTunnels)
		}
		s.logger.Info("l2tp reload: max-tunnels updated",
			"previous", prev.MaxTunnels, "new", next.MaxTunnels)
		applied++
	}

	// Hot-apply: max-sessions.
	if prev.MaxSessions != next.MaxSessions {
		s.params.MaxSessions = next.MaxSessions
		for _, r := range s.reactors {
			r.setMaxSessions(next.MaxSessions)
		}
		s.logger.Info("l2tp reload: max-sessions updated",
			"previous", prev.MaxSessions, "new", next.MaxSessions)
		applied++
	}

	// Hot-apply: PPP auth policy for new sessions.
	if prev.AuthMethod != next.AuthMethod || prev.AllowNoAuth != next.AllowNoAuth ||
		prev.MRU != next.MRU || !slices.Equal(prev.AuthAllow, next.AuthAllow) {
		s.params.AuthMethod = next.AuthMethod
		s.params.AllowNoAuth = next.AllowNoAuth
		s.params.MRU = next.MRU
		s.params.AuthAllow = next.AuthAllow
		for _, r := range s.reactors {
			r.setPPPPolicy(next.MRU, next.AuthAllow, next.AuthMethod, !next.AllowNoAuth)
		}
		s.logger.Info("l2tp reload: PPP policy updated (applies to new sessions only)")
		applied++
	}

	// Hot-apply: the proxy LCP policy for new sessions. A session already
	// past its LCP start keeps the outcome it had.
	if prev.ProxyLCP != next.ProxyLCP {
		s.params.ProxyLCP = next.ProxyLCP
		for _, r := range s.reactors {
			r.setProxyLCPPolicy(next.ProxyLCP)
		}
		s.logger.Info("l2tp reload: proxy-lcp updated (applies to new sessions only)",
			"previous", prev.ProxyLCP.String(), "new", next.ProxyLCP.String())
		applied++
	}

	// Hot-apply: auth/NCP settings for new sessions.
	if prev.LCP != next.LCP {
		s.params.LCP = next.LCP
		for _, r := range s.reactors {
			r.setLCPConfig(next.LCP)
		}
		s.logger.Info("l2tp reload: LCP retransmission settings updated for new sessions")
		applied++
	}
	if prev.AuthTimeout != next.AuthTimeout {
		s.params.AuthTimeout = next.AuthTimeout
		for _, r := range s.reactors {
			r.setAuthTimeout(next.AuthTimeout)
		}
		s.logger.Info("l2tp reload: authentication timeout updated",
			"previous", prev.AuthTimeout.String(), "new", next.AuthTimeout.String())
		applied++
	}
	if prev.ReauthInterval != next.ReauthInterval {
		s.params.ReauthInterval = next.ReauthInterval
		for _, r := range s.reactors {
			r.setReauthInterval(next.ReauthInterval)
		}
		s.logger.Info("l2tp reload: reauth-interval updated",
			"previous", prev.ReauthInterval.String(), "new", next.ReauthInterval.String())
		applied++
	}
	if prev.EnableIPCP != next.EnableIPCP {
		s.params.EnableIPCP = next.EnableIPCP
		for _, r := range s.reactors {
			r.setEnableIPCP(next.EnableIPCP)
		}
		s.logger.Info("l2tp reload: enable-ipcp updated",
			"previous", prev.EnableIPCP, "new", next.EnableIPCP)
		applied++
	}
	if prev.EnableIPv6CP != next.EnableIPv6CP {
		s.params.EnableIPv6CP = next.EnableIPv6CP
		for _, r := range s.reactors {
			r.setEnableIPv6CP(next.EnableIPv6CP)
		}
		s.logger.Info("l2tp reload: enable-ipv6cp updated",
			"previous", prev.EnableIPv6CP, "new", next.EnableIPv6CP)
		applied++
	}
	if prev.NCPTimeout != next.NCPTimeout {
		s.params.NCPTimeout = next.NCPTimeout
		for _, r := range s.reactors {
			r.setNCPTimeout(next.NCPTimeout)
		}
		s.logger.Info("l2tp reload: ncp timeout updated",
			"previous", prev.NCPTimeout.String(), "new", next.NCPTimeout.String())
		applied++
	}

	// Hot-apply: dial targets (remotes) and PPPoE relay bindings. Both are
	// declarative capability consulted only when a NEW dial or relay decision
	// is made; live tunnels are untouched. Updating s.params re-points the
	// resolver the outgoing-call RPC and the relay call-sink read.
	if !remotesEqual(prev.Remotes, next.Remotes) {
		s.params.Remotes = next.Remotes
		s.logger.Info("l2tp reload: dial targets updated (applies to new dials only)",
			"previous", len(prev.Remotes), "new", len(next.Remotes))
		applied++
	}
	if !relaysEqual(prev.Relays, next.Relays) {
		s.params.Relays = next.Relays
		s.logger.Info("l2tp reload: relay bindings updated (applies to new subscribers only)",
			"previous", len(prev.Relays), "new", len(next.Relays))
		applied++
	}
	// A realm binding is read when a subscriber authenticates, so the next
	// authentication sees the change and relayed sessions stay up.
	if !slices.Equal(prev.RelayRealms, next.RelayRealms) {
		s.params.RelayRealms = next.RelayRealms
		s.logger.Info("l2tp reload: relay-realm bindings updated (applies to the next authentication)",
			"previous", len(prev.RelayRealms), "new", len(next.RelayRealms))
		applied++
	}

	// Hot-apply: source access policy (allow-from, deny-from, and referenced
	// policy address-groups). Atomically swapped on every listening socket
	// without rebinding; established tunnels keep their connected sockets.
	if !sourceAccessEqual(prev.SourceAccess, next.SourceAccess) {
		s.params.SourceAccess = next.SourceAccess
		for _, ln := range s.listeners {
			ln.setSourceAccess(next.SourceAccess)
		}
		s.logger.Info("l2tp reload: source access policy updated",
			"restricted", next.SourceAccess != nil)
		applied++
	}

	if applied == 0 && rejected == 0 {
		s.logger.Debug("l2tp reload: no changes detected")
	}
	return nil
}

// reloadRefused answers a Reload after a refused Start. L2TP binds its
// listeners only at Start, so a configuration that still serves L2TP is
// answered with ze.ErrSubsystemAwaitsRestart once it can be read. Neither the
// bind nor the kernel is tried: a listen address that still does not bind is
// accepted, as a running L2TP accepts one. A configuration that no longer
// serves L2TP is answered with ze.ErrSubsystemNotConfigured. The subsystem
// stays not started in both cases, so Stop finishes what Start could not.
//
// MUST be called with mu held.
func (s *Subsystem) reloadRefused(cfg ze.ConfigProvider) error {
	next, err := extractFromProvider(cfg)
	if err != nil {
		return fmt.Errorf("l2tp reload: %w", err)
	}
	if err := checkDialSources(next.Remotes, next.ListenAddrs, next.ListenNames); err != nil {
		return fmt.Errorf("l2tp reload: %w", err)
	}
	if next.Enabled && len(next.ListenAddrs) > 0 {
		warnAwaitsRestart(s.logger, formatListenAddrs(next.ListenAddrs))
		return ze.ErrSubsystemAwaitsRestart
	}
	s.logger.Info("l2tp reload: the configuration no longer serves L2TP; nothing is left to start")
	return ze.ErrSubsystemNotConfigured
}

// extractFromProvider pulls Parameters out of a ConfigProvider.
// ConfigProvider exposes config subtrees as map[string]any (Get("l2tp"),
// Get("environment")); this helper walks the maps and builds Parameters
// without going through config.Tree.
func extractFromProvider(cfg ze.ConfigProvider) (Parameters, error) {
	if cfg == nil {
		return Parameters{}, errNilConfigProvider
	}
	l2tpRoot, err := cfg.Get("l2tp")
	if err != nil {
		return Parameters{}, fmt.Errorf("get l2tp root: %w", err)
	}
	if len(l2tpRoot) == 0 {
		return Parameters{}, nil
	}
	lcp, err := pppconfig.ParseLCP("l2tp", l2tpRoot["lcp"])
	if err != nil {
		return Parameters{}, err
	}
	p := Parameters{
		LCP:            lcp,
		Enabled:        true,
		HelloInterval:  time.Duration(DefaultHelloSecs) * time.Second,
		HelloRetries:   DefaultHelloRetries,
		MaxRetransmit:  DefaultMaxRetransmit,
		MaxTunnels:     DefaultMaxTunnels,
		MaxSessions:    DefaultMaxSessions,
		AuthMethod:     DefaultAuthMethod,
		MRU:            DefaultMRU,
		AuthTimeout:    DefaultAuthTimeoutSecs * time.Second,
		ReauthInterval: DefaultReauthIntervalSecs * time.Second,
		EnableIPCP:     true,
		EnableIPv6CP:   true,
		NCPTimeout:     DefaultNCPTimeoutSecs * time.Second,
	}
	if v, ok := l2tpRoot["enabled"].(string); ok {
		p.Enabled = v == configTrue
	}
	if v, ok := l2tpRoot["shared-secret"].(string); ok {
		p.SharedSecret = v
	}
	if v, ok := l2tpRoot["hello-interval"].(string); ok {
		n, perr := strconv.ParseUint(v, 10, 16)
		if perr != nil {
			return Parameters{}, fmt.Errorf("hello-interval: %w", perr)
		}
		if n == 0 {
			return Parameters{}, errHelloIntervalMustBe0
		}
		p.HelloInterval = time.Duration(n) * time.Second
	}
	if v, ok := l2tpRoot["hello-retries"].(string); ok {
		n, perr := strconv.ParseUint(v, 10, 8)
		if perr != nil {
			return Parameters{}, fmt.Errorf("hello-retries: %w", perr)
		}
		p.HelloRetries = uint8(n)
	}
	if v, ok := l2tpRoot["max-retransmit"].(string); ok {
		n, perr := strconv.ParseUint(v, 10, 8)
		if perr != nil {
			return Parameters{}, fmt.Errorf("max-retransmit: %w", perr)
		}
		p.MaxRetransmit = uint8(n)
	}
	if v, ok := l2tpRoot["max-tunnels"].(string); ok {
		n, perr := strconv.ParseUint(v, 10, 16)
		if perr != nil {
			return Parameters{}, fmt.Errorf("max-tunnels: %w", perr)
		}
		p.MaxTunnels = uint16(n)
	}
	if v, ok := l2tpRoot["max-sessions"].(string); ok {
		n, perr := strconv.ParseUint(v, 10, 16)
		if perr != nil {
			return Parameters{}, fmt.Errorf("max-sessions: %w", perr)
		}
		p.MaxSessions = uint16(n)
	}
	if raw, present := l2tpRoot["auth-method"]; present {
		v, ok := raw.(string)
		if !ok {
			return Parameters{}, fmt.Errorf("l2tp auth-method value %#v is not a method name; run 'set l2tp auth-method chap-md5'", raw)
		}
		m, perr := ppp.ParseAuthMethod(v)
		if perr != nil {
			return Parameters{}, fmt.Errorf("auth-method: %w", perr)
		}
		p.AuthMethod = m
	}
	if raw, present := l2tpRoot["mru"]; present {
		value, ok := raw.(string)
		if !ok {
			return Parameters{}, fmt.Errorf("l2tp mru value %#v is not an integer string from 68 to 1500; run 'set l2tp mru 1500'", raw)
		}
		mru, err := parseMRU(value)
		if err != nil {
			return Parameters{}, err
		}
		p.MRU = mru
	}
	names, err := providerAuthAllow(l2tpRoot)
	if err != nil {
		return Parameters{}, err
	}
	policy, err := ppp.ResolveAuthAllow(p.AuthMethod, names)
	if err != nil {
		return Parameters{}, fmt.Errorf("l2tp authentication allow %v: %w; run 'delete l2tp authentication allow' to restore the method-dependent default", names, err)
	}
	p.AuthAllow = policy
	if v, ok := l2tpRoot["allow-no-auth"].(string); ok {
		p.AllowNoAuth = v == configTrue
	}
	if p.AuthMethod == ppp.AuthMethodNone && !p.AllowNoAuth {
		return Parameters{}, errAuthMethodNoneRequiresAllowNo
	}
	p.ProxyLCP = ProxyLCPAccept
	if v, ok := l2tpRoot["proxy-lcp"].(string); ok {
		policy, perr := parseProxyLCPPolicy(v)
		if perr != nil {
			return Parameters{}, perr
		}
		p.ProxyLCP = policy
	}
	if authC, ok := l2tpRoot["authentication"].(map[string]any); ok {
		if v, ok := authC["timeout"].(string); ok {
			n, perr := strconv.ParseUint(v, 10, 16)
			if perr != nil {
				return Parameters{}, fmt.Errorf("authentication timeout: %w", perr)
			}
			p.AuthTimeout = time.Duration(n) * time.Second
		}
		if v, ok := authC["reauth-interval"].(string); ok {
			n, perr := strconv.ParseUint(v, 10, 32)
			if perr != nil {
				return Parameters{}, fmt.Errorf("authentication reauth-interval: %w", perr)
			}
			p.ReauthInterval = time.Duration(n) * time.Second
		}
	}
	if ncpC, ok := l2tpRoot["ncp"].(map[string]any); ok {
		if v, ok := ncpC["enable-ipcp"].(string); ok {
			p.EnableIPCP = v == configTrue
		}
		if v, ok := ncpC["enable-ipv6cp"].(string); ok {
			p.EnableIPv6CP = v == configTrue
		}
		if v, ok := ncpC["timeout"].(string); ok {
			n, perr := strconv.ParseUint(v, 10, 16)
			if perr != nil {
				return Parameters{}, fmt.Errorf("ncp timeout: %w", perr)
			}
			p.NCPTimeout = time.Duration(n) * time.Second
		}
	}
	// RFC 791 Section 3.2 and RFC 5072 Section 2: validate protocol floors before reload.
	if err := validateMRUNCP(p.MRU, p.EnableIPv6CP); err != nil {
		return Parameters{}, err
	}
	if v, ok := l2tpRoot["cqm-enabled"].(string); ok {
		p.CQMEnabled = v == configTrue
	}
	p.MaxLogins = 1000
	if v, ok := l2tpRoot["max-logins"].(string); ok {
		n, perr := strconv.ParseUint(v, 10, 32)
		if perr != nil {
			return Parameters{}, fmt.Errorf("max-logins: %w", perr)
		}
		if n == 0 || n > 1000000 {
			return Parameters{}, errMaxLoginsMustBe11000000
		}
		p.MaxLogins = int(n)
	}
	p.EventRingSizePerSession = 256
	if v, ok := l2tpRoot["event-ring-size-per-session"].(string); ok {
		n, perr := strconv.ParseUint(v, 10, 16)
		if perr != nil {
			return Parameters{}, fmt.Errorf("event-ring-size-per-session: %w", perr)
		}
		if n < 16 || n > 4096 {
			return Parameters{}, errEventRingSizePerSessionMust
		}
		p.EventRingSizePerSession = int(n)
	}
	p.SampleRetentionSeconds = 86400
	if v, ok := l2tpRoot["sample-retention-seconds"].(string); ok {
		n, perr := strconv.ParseUint(v, 10, 32)
		if perr != nil {
			return Parameters{}, fmt.Errorf("sample-retention-seconds: %w", perr)
		}
		if n < 100 || n > 86400 {
			return Parameters{}, errSampleRetentionSecondsMustBe100
		}
		p.SampleRetentionSeconds = int(n)
	}
	if err := appendRemotesFromProvider(&p, l2tpRoot); err != nil {
		return Parameters{}, err
	}
	env, err := cfg.Get("environment")
	if err != nil {
		return Parameters{}, fmt.Errorf("get environment root: %w", err)
	}
	policyRoot, err := cfg.Get(zepolicy.RootName)
	if err != nil {
		return Parameters{}, fmt.Errorf("get policy root: %w", err)
	}
	if err := appendListenersFromEnv(&p, env, policyRoot); err != nil {
		return Parameters{}, err
	}
	return p, nil
}

// appendRemotesFromProvider parses the l2tp/remote and l2tp/relay lists out
// of the provider-map form of the config (Reload path), mirroring the
// config.Tree parse in ExtractParameters. Lists arrive as a map keyed by the
// list key (name for remote, service for relay).
func appendRemotesFromProvider(p *Parameters, l2tpRoot map[string]any) error {
	if remotes, ok := l2tpRoot["remote"].(map[string]any); ok {
		for name, v := range remotes {
			entry, _ := v.(map[string]any)
			if entry == nil {
				return fmt.Errorf("l2tp remote %q: unexpected shape", name)
			}
			address, _ := entry["address"].(string)
			port := strconv.Itoa(DefaultListenPort)
			if s, ok := entry["port"].(string); ok && s != "" {
				port = s
			}
			secret, _ := entry["shared-secret"].(string)
			outgoing := false
			if s, ok := entry["outgoing-calls"].(string); ok {
				outgoing = s == configTrue
			}
			rem, err := buildRemote(name, address, port, secret, outgoing)
			if err != nil {
				return err
			}
			if err := appendRemote(p, rem); err != nil {
				return err
			}
		}
	}
	if relays, ok := l2tpRoot["relay"].(map[string]any); ok {
		for service, v := range relays {
			entry, _ := v.(map[string]any)
			if entry == nil {
				return fmt.Errorf("l2tp relay %q: unexpected shape", service)
			}
			remoteName, _ := entry["remote"].(string)
			p.Relays = append(p.Relays, RelayBinding{Service: service, Remote: remoteName})
		}
	}
	if err := validateRelays(p); err != nil {
		return err
	}
	if realms, ok := l2tpRoot["relay-realm"].(map[string]any); ok {
		for realm, v := range realms {
			entry, _ := v.(map[string]any)
			if entry == nil {
				return fmt.Errorf("l2tp relay-realm %q: unexpected shape", realm)
			}
			remoteName, _ := entry["remote"].(string)
			p.RelayRealms = append(p.RelayRealms, RealmRelayBinding{Realm: realm, Remote: remoteName})
		}
	}
	return validateRelayRealms(p)
}

// reloadDialSources returns the listener endpoints and server keys a reload
// checks its remotes against, or nil when nothing was bound at Start and no
// dial can happen. Each bound server uses the address next declares for it (so
// moving a loopback listener to 0.0.0.0 in the same reload as an off-host
// remote is accepted, and runtime dial names the restart), falling back to its
// bound endpoint if next removed that server. Any new server next added is
// included too so a valid next-start config is not refused here.
func reloadDialSources(prev, next *Parameters) ([]netip.AddrPort, []string) {
	if len(prev.ListenAddrs) == 0 {
		return nil, nil
	}
	listens := make([]netip.AddrPort, 0, len(prev.ListenAddrs)+len(next.ListenAddrs))
	names := make([]string, 0, len(prev.ListenAddrs)+len(next.ListenAddrs))
	seen := make(map[string]struct{}, len(prev.ListenAddrs))
	for i, bound := range prev.ListenAddrs {
		server := listenName(prev, i)
		seen[server] = struct{}{}
		if addr, ok := configuredListen(next, server); ok {
			listens = append(listens, addr)
		} else {
			listens = append(listens, bound)
		}
		names = append(names, server)
	}
	for i, addr := range next.ListenAddrs {
		server := listenName(next, i)
		if _, ok := seen[server]; ok {
			continue
		}
		listens = append(listens, addr)
		names = append(names, server)
	}
	return listens, names
}

// configuredListen returns the endpoint p declares for the server key, and
// false when p declares no such server.
func configuredListen(p *Parameters, server string) (netip.AddrPort, bool) {
	for i, name := range p.ListenNames {
		if name == server {
			return p.ListenAddrs[i], true
		}
	}
	return netip.AddrPort{}, false
}

// appendListenersFromEnv reads environment/l2tp/server entries and the
// environment/l2tp source access policy out of the environment and policy roots.
func appendListenersFromEnv(p *Parameters, env, policyRoot map[string]any) error {
	var l2tpEnv map[string]any
	if len(env) > 0 {
		l2tpEnv, _ = env["l2tp"].(map[string]any)
	}
	if policyRoot == nil {
		policyRoot = map[string]any{}
	}
	var allow, deny []string
	if l2tpEnv != nil {
		allow = sourceaccess.Members(l2tpEnv, "allow-from")
		deny = sourceaccess.Members(l2tpEnv, "deny-from")
	}
	if allow != nil || deny != nil {
		access, err := sourceaccess.Build("environment l2tp", allow, deny, policygroup.FromSection(policyRoot))
		if err != nil {
			return err
		}
		p.SourceAccess = access
	}

	if len(l2tpEnv) == 0 {
		return nil
	}
	servers, _ := l2tpEnv["server"].(map[string]any)
	if len(servers) == 0 {
		return nil
	}
	for name, v := range servers {
		entry, _ := v.(map[string]any)
		if entry == nil {
			return fmt.Errorf("l2tp server %q: unexpected shape", name)
		}
		ip := DefaultListenIP
		port := strconv.Itoa(DefaultListenPort)
		if s, ok := entry["ip"].(string); ok && s != "" {
			ip = s
		}
		if s, ok := entry["port"].(string); ok && s != "" {
			port = s
		}
		addr, err := parseListen(ip, port)
		if err != nil {
			return fmt.Errorf("l2tp server %q: %w; run 'set environment l2tp server %s port 1701'", name, err, name)
		}
		p.ListenAddrs = append(p.ListenAddrs, addr)
		p.ListenNames = append(p.ListenNames, name)
	}
	return nil
}

// remotesEqual returns true when both remote slices are identical (same
// entries, same order). Dial targets are keyed by name; the config tree
// preserves declaration order, so a positional comparison is sufficient and
// avoids sorting a secret-bearing struct.
func remotesEqual(a, b []Remote) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// relaysEqual returns true when both relay-binding slices are identical
// (same entries, same order).
func relaysEqual(a, b []RelayBinding) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// sourceAccessEqual reports whether two compiled source access policies admit
// and deny the exact same address regions (including nil for unrestricted).
func sourceAccessEqual(a, b *sourceaccess.Policy) bool {
	if a == b {
		return true
	}
	if a == nil {
		return false
	}
	if b == nil {
		return false
	}
	ra, okA := a.Regions()
	if !okA {
		return false
	}
	rb, okB := b.Regions()
	if !okB {
		return false
	}
	return ra.AllowWritten == rb.AllowWritten &&
		ra.DenyWritten == rb.DenyWritten &&
		slices.Equal(ra.IPv4.Allow, rb.IPv4.Allow) &&
		slices.Equal(ra.IPv4.Deny, rb.IPv4.Deny) &&
		slices.Equal(ra.IPv6.Allow, rb.IPv6.Allow) &&
		slices.Equal(ra.IPv6.Deny, rb.IPv6.Deny)
}

// listenAddrsEqual returns true when both slices contain the same set
// of endpoints regardless of order.
func listenAddrsEqual(a, b []netip.AddrPort) bool {
	if len(a) != len(b) {
		return false
	}
	as := append([]netip.AddrPort(nil), a...)
	bs := append([]netip.AddrPort(nil), b...)
	slices.SortFunc(as, compareAddrPort)
	slices.SortFunc(bs, compareAddrPort)
	return slices.Equal(as, bs)
}

// compareAddrPort orders netip.AddrPort by address then port.
func compareAddrPort(a, b netip.AddrPort) int {
	if c := a.Addr().Compare(b.Addr()); c != 0 {
		return c
	}
	switch {
	case a.Port() < b.Port():
		return -1
	case a.Port() > b.Port():
		return 1
	}
	return 0
}

// formatListenAddrs renders a slice of endpoints as a readable string
// for log output. The Parameters comparison uses the raw slice.
func formatListenAddrs(addrs []netip.AddrPort) string {
	if len(addrs) == 0 {
		return "<none>"
	}
	parts := make([]string, 0, len(addrs))
	for _, a := range addrs {
		parts = append(parts, a.String())
	}
	return textbuf.Join(parts, ",")
}
