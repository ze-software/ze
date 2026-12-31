// Design: docs/research/l2tpv2-ze-integration.md -- subsystem config extraction
// Related: subsystem.go -- consumes Parameters returned by ExtractParameters
// RFC: standards/rfc/short/rfc2661.md -- RFC 2661 Section 5.1.1 (shared secret)

package l2tp

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/pppconfig"
	zepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

var (
	errL2tpAuthMethodNoneRequiresAllow  = errors.New("l2tp auth-method none requires allow-no-auth true")
	errL2tpHelloIntervalMustBe0         = errors.New("l2tp hello-interval: must be > 0")
	errL2tpMaxLoginsMustBe1             = errors.New("l2tp max-logins: must be 1-1000000")
	errL2tpEventRingSizePerSession      = errors.New("l2tp event-ring-size-per-session: must be 16-4096")
	errL2tpSampleRetentionSecondsMustBe = errors.New("l2tp sample-retention-seconds: must be 100-86400")
	errL2tpRemoteMissingAddress         = errors.New("l2tp remote: address is required")
	errL2tpRemoteDuplicate              = errors.New("l2tp remote: duplicate name")
	errL2tpRelayUnknownRemote           = errors.New("l2tp relay: references unknown remote")
	errL2tpRelayRealmInvalid            = errors.New("l2tp relay-realm: invalid realm")
	errL2tpRelayRealmDuplicate          = errors.New("l2tp relay-realm: duplicate realm")
)

// Env var registrations. Each YANG leaf under `environment/l2tp/` that has
// a runtime-visible counterpart is listed here; the env value overrides the
// YANG default when both are present. See `rules/config-design.md`.
var (
	_ = env.MustRegister(env.EnvEntry{
		Key:         "ze.log.l2tp",
		Type:        "string",
		Default:     "warn",
		Description: "Log level for the L2TP subsystem",
		Private:     true,
	})
	// Test-only: build no kernel worker at all, so a session establishes on the
	// control plane and nothing is programmed into the kernel. This is what lets
	// the CLI-surface tests (show l2tp session/history/session-detail, teardown
	// session) run without CAP_NET_ADMIN on a host where l2tp_netlink IS loaded,
	// because genl tunnel creation requires net-admin privilege.
	_ = env.MustRegister(env.EnvEntry{
		Key:         "ze.l2tp.disable-kernel-dataplane",
		Type:        "bool",
		Default:     configFalse,
		Description: "Build no kernel worker, so sessions establish on the control plane only (test-only; L2TP CLI tests without CAP_NET_ADMIN)",
		Private:     true,
	})
	_ = env.MustRegister(env.EnvEntry{
		Key:         "ze.l2tp.metrics.poll-interval",
		Type:        "string",
		Default:     "30s",
		Description: "Interval between pppN interface stats reads for Prometheus counters",
	})
	// Read by Subsystem.cqmEchoInterval on the start path when CQM is enabled.
	// env.Get returns "" when unset, so the 1s fallback there stays and
	// matches this Default.
	_ = env.MustRegister(env.EnvEntry{
		Key:         "ze.l2tp.cqm.echo-interval",
		Type:        "duration",
		Default:     "1s",
		Description: "LCP echo interval used for CQM RTT and loss sampling when CQM is enabled",
	})
)

// Default listener and protocol values.
const (
	DefaultListenIP   = "0.0.0.0"
	DefaultListenPort = 1701
	DefaultHelloSecs  = 60
	// DefaultHelloRetries is the number of consecutive unanswered HELLO
	// keepalive intervals tolerated before an Established tunnel's peer is
	// declared dead. Effective dead-peer detection time is
	// DefaultHelloRetries * hello-interval. Zero disables dead-peer
	// detection (retransmit exhaustion remains the only signal).
	DefaultHelloRetries uint8  = 2
	DefaultMaxTunnels   uint16 = 1024
	// DefaultMaxSessions is the session limit of one tunnel. A provider can
	// carry thousands of lines in one tunnel. The limit stays finite because a
	// peer that acknowledges nothing makes the send queue grow with the sessions
	// (sendQueueLimit).
	DefaultMaxSessions uint16 = 8192
	DefaultAuthMethod         = ppp.AuthMethodCHAPMD5
	DefaultMRU         uint16 = 1500

	DefaultAuthTimeoutSecs    = 30
	DefaultReauthIntervalSecs = 0
	DefaultNCPTimeoutSecs     = 30

	configTrue  = "true"
	configFalse = "false"
)

// Parameters is the parsed L2TP subsystem configuration.
//
// The zero value is a disabled subsystem. Start is safe to call on the zero
// value and is a no-op (returns nil) until Enabled is true.
type Parameters struct {
	Enabled     bool
	ListenAddrs []netip.AddrPort
	// ListenNames[i] is the `environment l2tp server` key that declared
	// ListenAddrs[i]. Both producers append the two together, so the
	// indexes stay aligned; an error that tells the operator which server
	// to change reads the name from here.
	ListenNames []string
	MaxTunnels  uint16
	MaxSessions uint16
	AuthMethod  ppp.AuthMethod
	MRU         uint16
	AuthAllow   []ppp.AuthMethod
	AllowNoAuth bool
	LCP         ppp.LCPConfig
	// ProxyLCP is the LNS policy for the proxy LCP AVPs of ICCN
	// (`l2tp proxy-lcp`). ExtractParameters sets ProxyLCPAccept when the
	// leaf is absent; only the disabled zero value holds Unspecified.
	ProxyLCP      ProxyLCPPolicy
	HelloInterval time.Duration
	// HelloRetries is the number of consecutive unanswered HELLO keepalive
	// intervals tolerated before an Established tunnel's peer is declared
	// dead and the tunnel is torn down. Effective dead-peer detection time
	// is HelloRetries * HelloInterval, measured from the last proof of peer
	// liveness (a delivered control message OR an acknowledgement of one of
	// our outstanding messages, including a ZLB ACK of a HELLO). Zero
	// disables dead-peer detection. See spec-l2tp-dead-peer-detection.
	HelloRetries uint8
	// MaxRetransmit is the number of retransmissions of an unacknowledged
	// control message before the tunnel and all its sessions are cleared
	// (RFC 2661 Section 5.8, `l2tp max-retransmit`). New tunnels read it;
	// established ones keep the value they started with.
	MaxRetransmit uint8
	// SharedSecret is the CHAP-MD5 tunnel authentication secret (RFC 2661
	// S5.1.1). Empty means peers that include a Challenge AVP in SCCRQ will
	// be rejected with StopCCN Result Code 4 (Not Authorized).
	SharedSecret string

	// PPP authentication phase settings.
	AuthTimeout    time.Duration
	ReauthInterval time.Duration

	// NCP settings.
	EnableIPCP   bool
	EnableIPv6CP bool
	NCPTimeout   time.Duration

	// CQM observer parameters (spec-l2tp-9-observer).
	CQMEnabled              bool
	MaxLogins               int
	EventRingSizePerSession int
	SampleRetentionSeconds  int

	// Remotes are configured L2TP dial targets (spec-followup-l2tp-call
	// AC-6). Each names a remote LNS/LAC endpoint ze can initiate a tunnel
	// toward. Referenced by name from the outgoing-call RPC and PPPoE relay
	// bindings. Empty when no `remote` blocks are configured.
	Remotes []Remote
	// Relays bind a PPPoE Service-Name to the remote its subscribers are
	// relayed to (LAC incoming call). Empty when no `relay` blocks exist.
	Relays []RelayBinding
	// RelayRealms bind the realm of a PPP username to the remote its
	// subscribers are relayed to (wholesale LAC). Empty when no
	// `relay-realm` blocks exist; with none, a PPPoE session is terminated
	// locally exactly as before.
	RelayRealms []RealmRelayBinding

	// SourceAccess gates inbound datagrams on the listening UDP sockets
	// (`environment l2tp allow-from` and `deny-from`). Nil on a struct
	// literal constructed without ExtractParameters means unrestricted.
	SourceAccess *sourceaccess.Policy
}

// Remote is a configured L2TP dial target: a remote LNS/LAC endpoint ze
// initiates tunnels toward (sends SCCRQ to). Address carries the resolved
// control-plane endpoint (IP + port, RFC 2661 default 1701).
type Remote struct {
	Name          string
	Address       netip.AddrPort
	SharedSecret  string
	OutgoingCalls bool
}

// RelayBinding maps a PPPoE Service-Name to the L2TP remote its subscribers
// are relayed to. Service is the PPPoE Service-Name to match (empty string
// matches a request with no service-name); Remote references a Remote.Name.
type RelayBinding struct {
	Service string
	Remote  string
}

// realmLengthMax is the longest realm a binding accepts: a DNS name.
const realmLengthMax = 253

// RealmRelayBinding maps the realm of a PPP username (the text after its last
// '@') to the L2TP remote its subscribers are relayed to. Realm is stored case
// folded, so the match against a username's realm is exact after folding.
type RealmRelayBinding struct {
	Realm  string
	Remote string
}

// ExtractParameters pulls L2TP configuration out of the parsed config tree.
//
// Protocol settings (enabled, shared-secret, auth-method, allow-no-auth,
// hello-interval, max-tunnels, max-sessions) live under the root-level
// `l2tp {}` block. Listener endpoints live under `environment { l2tp {
// server <name> { ip ...; port ...; } } }`.
//
// Returns a zero-value Parameters (Enabled=false) if no `l2tp {}` block is
// present.
func ExtractParameters(tree *config.Tree) (Parameters, error) {
	return extractParameters(tree, true)
}

func extractParameters(tree *config.Tree, checkSourceAccess bool) (Parameters, error) {
	if tree == nil {
		return Parameters{}, nil
	}

	// Protocol settings from root-level l2tp{}.
	l2tpRoot := tree.GetContainer("l2tp")
	if l2tpRoot == nil {
		return Parameters{}, nil
	}

	p := Parameters{
		Enabled:        true, // presence of l2tp{} implies enabled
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

	if v, ok := l2tpRoot.Get("enabled"); ok {
		p.Enabled = v == configTrue
	}
	lcp, err := pppconfig.ParseLCP("l2tp", l2tpRoot.ToMap()["lcp"])
	if err != nil {
		return Parameters{}, err
	}
	p.LCP = lcp

	if v, ok := l2tpRoot.Get("max-tunnels"); ok {
		n, err := strconv.ParseUint(v, 10, 16)
		if err != nil {
			return Parameters{}, fmt.Errorf("l2tp max-tunnels: %w", err)
		}
		p.MaxTunnels = uint16(n)
	}

	if v, ok := l2tpRoot.Get("max-sessions"); ok {
		n, err := strconv.ParseUint(v, 10, 16)
		if err != nil {
			return Parameters{}, fmt.Errorf("l2tp max-sessions: %w", err)
		}
		p.MaxSessions = uint16(n)
	}

	if v, ok := l2tpRoot.Get("auth-method"); ok {
		m, err := ppp.ParseAuthMethod(v)
		if err != nil {
			return Parameters{}, fmt.Errorf("l2tp auth-method: %w", err)
		}
		p.AuthMethod = m
	}

	if v, ok := l2tpRoot.Get("mru"); ok {
		mru, err := parseMRU(v)
		if err != nil {
			return Parameters{}, err
		}
		p.MRU = mru
	}
	var allow []string
	if auth := l2tpRoot.GetContainer("authentication"); auth != nil {
		allow = auth.GetSlice("allow")
	}
	policy, err := ppp.ResolveAuthAllow(p.AuthMethod, allow)
	if err != nil {
		return Parameters{}, fmt.Errorf("l2tp authentication allow %v: %w; run 'delete l2tp authentication allow' to restore the method-dependent default", allow, err)
	}
	p.AuthAllow = policy

	if v, ok := l2tpRoot.Get("allow-no-auth"); ok {
		p.AllowNoAuth = v == configTrue
	}
	if p.AuthMethod == ppp.AuthMethodNone && !p.AllowNoAuth {
		return Parameters{}, errL2tpAuthMethodNoneRequiresAllow
	}

	p.ProxyLCP = ProxyLCPAccept
	if v, ok := l2tpRoot.Get("proxy-lcp"); ok {
		policy, err := parseProxyLCPPolicy(v)
		if err != nil {
			return Parameters{}, err
		}
		p.ProxyLCP = policy
	}

	if v, ok := l2tpRoot.Get("hello-interval"); ok {
		n, err := strconv.ParseUint(v, 10, 16)
		if err != nil {
			return Parameters{}, fmt.Errorf("l2tp hello-interval: %w", err)
		}
		if n == 0 {
			return Parameters{}, errL2tpHelloIntervalMustBe0
		}
		p.HelloInterval = time.Duration(n) * time.Second
	}

	if v, ok := l2tpRoot.Get("hello-retries"); ok {
		n, err := strconv.ParseUint(v, 10, 8)
		if err != nil {
			return Parameters{}, fmt.Errorf("l2tp hello-retries: %w", err)
		}
		p.HelloRetries = uint8(n)
	}

	if v, ok := l2tpRoot.Get("max-retransmit"); ok {
		n, err := strconv.ParseUint(v, 10, 8)
		if err != nil {
			return Parameters{}, fmt.Errorf("l2tp max-retransmit: %w", err)
		}
		p.MaxRetransmit = uint8(n)
	}

	if v, ok := l2tpRoot.Get("shared-secret"); ok {
		p.SharedSecret = v
	}

	// Authentication container.
	if authC := l2tpRoot.GetContainer("authentication"); authC != nil {
		if v, ok := authC.Get("timeout"); ok {
			n, err := strconv.ParseUint(v, 10, 16)
			if err != nil {
				return Parameters{}, fmt.Errorf("l2tp authentication timeout: %w", err)
			}
			p.AuthTimeout = time.Duration(n) * time.Second
		}
		if v, ok := authC.Get("reauth-interval"); ok {
			n, err := strconv.ParseUint(v, 10, 32)
			if err != nil {
				return Parameters{}, fmt.Errorf("l2tp authentication reauth-interval: %w", err)
			}
			p.ReauthInterval = time.Duration(n) * time.Second
		}
	}

	// NCP container.
	if ncpC := l2tpRoot.GetContainer("ncp"); ncpC != nil {
		if v, ok := ncpC.Get("enable-ipcp"); ok {
			p.EnableIPCP = v == configTrue
		}
		if v, ok := ncpC.Get("enable-ipv6cp"); ok {
			p.EnableIPv6CP = v == configTrue
		}
		if v, ok := ncpC.Get("timeout"); ok {
			n, err := strconv.ParseUint(v, 10, 16)
			if err != nil {
				return Parameters{}, fmt.Errorf("l2tp ncp timeout: %w", err)
			}
			p.NCPTimeout = time.Duration(n) * time.Second
		}
	}

	// CQM observer (spec-l2tp-9-observer).
	// RFC 791 Section 3.2 and RFC 5072 Section 2: validate the enabled protocols' MRU floors.
	if err := validateMRUNCP(p.MRU, p.EnableIPv6CP); err != nil {
		return Parameters{}, err
	}
	if v, ok := l2tpRoot.Get("cqm-enabled"); ok {
		p.CQMEnabled = v == configTrue
	}
	p.MaxLogins = 1000
	if v, ok := l2tpRoot.Get("max-logins"); ok {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return Parameters{}, fmt.Errorf("l2tp max-logins: %w", err)
		}
		if n == 0 || n > 1000000 {
			return Parameters{}, errL2tpMaxLoginsMustBe1
		}
		p.MaxLogins = int(n)
	}
	p.EventRingSizePerSession = 256
	if v, ok := l2tpRoot.Get("event-ring-size-per-session"); ok {
		n, err := strconv.ParseUint(v, 10, 16)
		if err != nil {
			return Parameters{}, fmt.Errorf("l2tp event-ring-size-per-session: %w", err)
		}
		if n < 16 || n > 4096 {
			return Parameters{}, errL2tpEventRingSizePerSession
		}
		p.EventRingSizePerSession = int(n)
	}
	p.SampleRetentionSeconds = 86400
	if v, ok := l2tpRoot.Get("sample-retention-seconds"); ok {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return Parameters{}, fmt.Errorf("l2tp sample-retention-seconds: %w", err)
		}
		if n < 100 || n > 86400 {
			return Parameters{}, errL2tpSampleRetentionSecondsMustBe
		}
		p.SampleRetentionSeconds = int(n)
	}

	// Dial targets (spec-followup-l2tp-call AC-6): remote list under root
	// l2tp{}. Each `remote <name>` names an endpoint ze can dial.
	remotes := l2tpRoot.GetListOrdered("remote")
	for _, r := range remotes {
		addr, _ := r.Value.Get("address")
		port := strconv.Itoa(DefaultListenPort)
		if v, ok := r.Value.Get("port"); ok && v != "" {
			port = v
		}
		secret, _ := r.Value.Get("shared-secret")
		outgoing := false
		if v, ok := r.Value.Get("outgoing-calls"); ok {
			outgoing = v == configTrue
		}
		rem, err := buildRemote(r.Key, addr, port, secret, outgoing)
		if err != nil {
			return Parameters{}, err
		}
		if err := appendRemote(&p, rem); err != nil {
			return Parameters{}, err
		}
	}

	// Relay bindings: relay list under root l2tp{}. Each binds a PPPoE
	// Service-Name to a remote declared above.
	for _, rl := range l2tpRoot.GetListOrdered("relay") {
		remoteName, _ := rl.Value.Get("remote")
		p.Relays = append(p.Relays, RelayBinding{Service: rl.Key, Remote: remoteName})
	}
	if err := validateRelays(&p); err != nil {
		return Parameters{}, err
	}

	// Realm relay bindings: relay-realm list under root l2tp{}. Each binds a
	// username realm to a remote declared above.
	for _, rl := range l2tpRoot.GetListOrdered("relay-realm") {
		remoteName, _ := rl.Value.Get("remote")
		p.RelayRealms = append(p.RelayRealms, RealmRelayBinding{Realm: rl.Key, Remote: remoteName})
	}
	if err := validateRelayRealms(&p); err != nil {
		return Parameters{}, err
	}

	// Listener endpoints and source access lists from environment { l2tp { ... } }.
	var l2tpEnv *config.Tree
	if envC := tree.GetContainer("environment"); envC != nil {
		l2tpEnv = envC.GetContainer("l2tp")
	}
	if l2tpEnv != nil {
		servers := l2tpEnv.GetListOrdered("server")
		for _, s := range servers {
			ip := DefaultListenIP
			port := strconv.Itoa(DefaultListenPort)
			if v, ok := s.Value.Get("ip"); ok && v != "" {
				ip = v
			}
			if v, ok := s.Value.Get("port"); ok && v != "" {
				port = v
			}
			addr, err := parseListen(ip, port)
			if err != nil {
				return Parameters{}, fmt.Errorf("l2tp server %q: %w; run 'set environment l2tp server %s port 1701'", s.Key, err, s.Key)
			}
			p.ListenAddrs = append(p.ListenAddrs, addr)
			p.ListenNames = append(p.ListenNames, s.Key)
		}
	}
	if checkSourceAccess {
		var allow, deny []string
		if l2tpEnv != nil {
			envMap := l2tpEnv.ToPluginMap()
			allow = sourceaccess.Members(envMap, "allow-from")
			deny = sourceaccess.Members(envMap, "deny-from")
		}
		if allow != nil || deny != nil {
			policyMap := map[string]any{}
			if policyRoot := tree.GetContainer(zepolicy.RootName); policyRoot != nil {
				policyMap = policyRoot.ToPluginMap()
			}
			access, err := sourceaccess.Build("environment l2tp", allow, deny, policygroup.FromSection(policyMap))
			if err != nil {
				return Parameters{}, err
			}
			p.SourceAccess = access
		}
	}
	if err := validateDialSources(&p); err != nil {
		return Parameters{}, err
	}

	return p, nil
}

func parseListen(ip, port string) (netip.AddrPort, error) {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return netip.AddrPort{}, fmt.Errorf("ip %q: %w", ip, err)
	}
	p, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return netip.AddrPort{}, fmt.Errorf("port %q: %w", port, err)
	}
	if p == 0 {
		return netip.AddrPort{}, fmt.Errorf("port %q: must be 1-65535", port)
	}
	return netip.AddrPortFrom(addr, uint16(p)), nil
}

// buildRemote validates and assembles a Remote from its raw config fields.
// address is mandatory (a dial target with no address is meaningless);
// port defaults to 1701 upstream when absent. The parsed endpoint reuses
// parseListen's IP+port validation.
func buildRemote(name, address, port, secret string, outgoing bool) (Remote, error) {
	if address == "" {
		return Remote{}, fmt.Errorf("%w: l2tp/remote[%s]/address is missing; run 'set l2tp remote %s address <ip>'", errL2tpRemoteMissingAddress, name, name)
	}
	addr, err := parseListen(address, port)
	if err != nil {
		return Remote{}, fmt.Errorf("l2tp remote %q: %w", name, err)
	}
	return Remote{
		Name:          name,
		Address:       addr,
		SharedSecret:  secret,
		OutgoingCalls: outgoing,
	}, nil
}

// appendRemote adds rem to p.Remotes, rejecting a duplicate name. The YANG
// list key already enforces uniqueness in the config tree; this guards the
// provider-map path (which is not key-deduplicated) and documents intent.
func appendRemote(p *Parameters, rem Remote) error {
	for i := range p.Remotes {
		if p.Remotes[i].Name == rem.Name {
			return fmt.Errorf("%w %q", errL2tpRemoteDuplicate, rem.Name)
		}
	}
	p.Remotes = append(p.Remotes, rem)
	return nil
}

// validateRelayRealms checks every realm binding and folds its realm to lower
// case. A realm is a DNS-style name: 1 to 253 octets, no '@' (the username
// splits at its last '@', so a realm holding one could never match) and no
// whitespace. Two bindings that differ only in case would make the match
// ambiguous, so they are refused. Each binding MUST name a declared remote,
// for the same reason validateRelays gives.
func validateRelayRealms(p *Parameters) error {
	seen := make(map[string]struct{}, len(p.RelayRealms))
	for i := range p.RelayRealms {
		rl := &p.RelayRealms[i]
		if err := checkRealmSyntax(rl.Realm); err != nil {
			return err
		}
		folded := strings.ToLower(rl.Realm)
		if _, dup := seen[folded]; dup {
			return fmt.Errorf("%w: %q appears twice once case is ignored; keep one `l2tp relay-realm %s` block", errL2tpRelayRealmDuplicate, rl.Realm, folded)
		}
		seen[folded] = struct{}{}
		rl.Realm = folded
		if _, ok := p.LookupRemote(rl.Remote); !ok {
			return fmt.Errorf("%w: relay-realm %q -> remote %q; declare it with `l2tp remote %s { address <ip> }` or name a declared remote", errL2tpRelayUnknownRemote, rl.Realm, rl.Remote, rl.Remote)
		}
	}
	// The reload path reads the list from a map, so its order is random. A
	// sorted list lets a reload compare the old and new bindings directly.
	slices.SortFunc(p.RelayRealms, func(a, b RealmRelayBinding) int { return strings.Compare(a.Realm, b.Realm) })
	return nil
}

// checkRealmSyntax refuses a realm no username could carry. The YANG pattern
// refuses the same values on the editor path; this check is the one the daemon
// and `ze config validate` both run, so a hand-written file is judged too.
func checkRealmSyntax(realm string) error {
	if realm == "" {
		return fmt.Errorf("%w: the realm is empty; write the domain after the '@' of the usernames, such as `l2tp relay-realm example.net`", errL2tpRelayRealmInvalid)
	}
	if len(realm) > realmLengthMax {
		return fmt.Errorf("%w: %q is %d octets, longer than a DNS name (%d); shorten it", errL2tpRelayRealmInvalid, realm, len(realm), realmLengthMax)
	}
	if strings.Contains(realm, "@") {
		return fmt.Errorf("%w: %q holds '@'; a realm is the text after the last '@' of the username, so write only that part, such as `l2tp relay-realm %s`", errL2tpRelayRealmInvalid, realm, realm[strings.LastIndex(realm, "@")+1:])
	}
	if strings.IndexFunc(realm, unicode.IsSpace) >= 0 {
		return fmt.Errorf("%w: %q holds whitespace; a realm is a domain name such as example.net", errL2tpRelayRealmInvalid, realm)
	}
	return nil
}

// lookupRealmRelay returns the binding whose realm equals realm after case
// folding, and false when none does. The match is exact: x.example.net never
// matches example.net, so a longer name cannot borrow another network's LNS.
func (p *Parameters) lookupRealmRelay(realm string) (RealmRelayBinding, bool) {
	for i := range p.RelayRealms {
		if strings.EqualFold(p.RelayRealms[i].Realm, realm) {
			return p.RelayRealms[i], true
		}
	}
	return RealmRelayBinding{}, false
}

// validateRelays confirms every relay binding references a declared remote.
// The relay's remote leaf is a plain string, not a leafref, so referential
// integrity is enforced here (config-load time) rather than by the schema.
func validateRelays(p *Parameters) error {
	for _, rl := range p.Relays {
		found := false
		for i := range p.Remotes {
			if p.Remotes[i].Name == rl.Remote {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%w: relay service %q -> remote %q", errL2tpRelayUnknownRemote, rl.Service, rl.Remote)
		}
	}
	return nil
}

// validateDialSources refuses a config when a configured remote cannot be
// reached by any configured listener. Outgoing calls (outgoing_call.go) and
// PPPoE relays (relay_sink.go) pick the reactor whose listener reaches the
// remote (matching IP address family and loopback compatibility), so a remote
// is accepted when at least one listener reaches it and refused when none can.
// The runtime refusal in reactorForRemoteLocked and handleDial is the backstop
// for listeners this check never saw.
func validateDialSources(p *Parameters) error {
	return checkDialSources(p.Remotes, p.ListenAddrs, p.ListenNames)
}

// checkDialSources verifies every remote in remotes can be reached by at least
// one listener in listens. When listens is empty nothing is refused here
// (Start with no listeners is a no-op). Returns ErrDialFromLoopback when a
// same-family loopback listener is the only blocker, or ErrNoReachingListener
// when no listener matches the remote's IP address family.
func checkDialSources(remotes []Remote, listens []netip.AddrPort, names []string) error {
	if len(listens) == 0 {
		return nil
	}
	for i := range remotes {
		if err := checkRemoteReachable(remotes[i], listens, names); err != nil {
			return err
		}
	}
	return nil
}

// checkRemoteReachable returns nil when at least one listener in listens can
// reach remote. Otherwise it returns ErrDialFromLoopback for the first
// same-family loopback listener, or ErrNoReachingListener when no listener
// matches the remote's IP address family.
func checkRemoteReachable(remote Remote, listens []netip.AddrPort, names []string) error {
	remoteAddr := remote.Address.Addr()
	sameFamilyIdx := -1
	for i, listen := range listens {
		if listenerCanReach(listen.Addr(), remoteAddr) {
			return nil
		}
		if sameFamilyIdx < 0 {
			if sameIPFamily(listen.Addr(), remoteAddr) {
				sameFamilyIdx = i
			}
		}
	}
	label := "remote " + strconv.Quote(remote.Name) + " at " + remote.Address.String()
	if sameFamilyIdx >= 0 {
		return dialFromLoopbackError(label, listens[sameFamilyIdx], listenNameAt(names, sameFamilyIdx), remoteAddr)
	}
	return noReachingListenerError(label, listens, remoteAddr)
}

// listenNameAt returns names[index], or the placeholder `<name>` when names is
// shorter than the listener slice (Parameters built without names in tests).
func listenNameAt(names []string, index int) string {
	if index < len(names) {
		return names[index]
	}
	return "<name>"
}

// listenName returns the server key that declared ListenAddrs[index], or
// the placeholder `<name>` for Parameters built without names (tests).
func listenName(p *Parameters, index int) string {
	return listenNameAt(p.ListenNames, index)
}

// LookupRemote returns the configured remote with the given name and true,
// or a zero Remote and false when no such remote is configured.
func (p *Parameters) LookupRemote(name string) (Remote, bool) {
	for i := range p.Remotes {
		if p.Remotes[i].Name == name {
			return p.Remotes[i], true
		}
	}
	return Remote{}, false
}

// ProxyLCPPolicy is what an LNS does with the proxy LCP AVPs (26, 27 and 28)
// a LAC sends in ICCN: the `l2tp proxy-lcp` leaf. The zero value is
// Unspecified, which only a disabled Parameters holds.
type ProxyLCPPolicy uint8

const (
	// ProxyLCPUnspecified is the zero value of a disabled subsystem.
	ProxyLCPUnspecified ProxyLCPPolicy = iota
	// ProxyLCPAccept opens LCP on valid proxied values, then re-challenges.
	ProxyLCPAccept
	// ProxyLCPRenegotiate ignores the proxy LCP and negotiates LCP afresh.
	ProxyLCPRenegotiate
)

// String returns the YANG enumeration name of the policy.
func (p ProxyLCPPolicy) String() string {
	switch p {
	case ProxyLCPAccept:
		return "accept"
	case ProxyLCPRenegotiate:
		return "renegotiate"
	case ProxyLCPUnspecified:
		return "unspecified"
	}
	return "unspecified"
}

// parseProxyLCPPolicy converts the `l2tp proxy-lcp` leaf value. The YANG
// enumeration refuses any other value first; this error is the second check.
func parseProxyLCPPolicy(v string) (ProxyLCPPolicy, error) {
	switch v {
	case "accept":
		return ProxyLCPAccept, nil
	case "renegotiate":
		return ProxyLCPRenegotiate, nil
	}
	return ProxyLCPUnspecified, fmt.Errorf("l2tp proxy-lcp %q: want accept or renegotiate; run 'set l2tp proxy-lcp accept' to restore the default", v)
}
