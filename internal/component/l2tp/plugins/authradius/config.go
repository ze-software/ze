// Design: docs/research/l2tpv2-ze-integration.md -- RADIUS plugin config
// RFC: standards/rfc/short/rfc2869.md -- NAS-Port-Id (Section 5.17)
// RFC: standards/rfc/short/rfc5176.md -- CoA/Disconnect listener port
// Related: register.go -- plugin lifecycle callbacks
// Related: nasportid.go -- nas-port-id-format validation

package l2tpauthradius

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// radiusConfig holds parsed RADIUS server configuration.
type radiusConfig struct {
	// Servers is where an Access-Request goes: each entry's address joined to
	// its `port`. AccountingServers is the same entries in the same failover
	// order, joined to `accounting-port`, and only an Accounting-Request goes
	// there. The two lists always have the same length and order.
	Servers           []radius.Server
	AccountingServers []radius.Server
	Timeout           time.Duration
	Retries           int
	NASIdentifier     string

	// AcctInterval is the acct-interval leaf. Zero means the operator set
	// nothing. Neither the leaf nor this parser writes a default, so the absent
	// case reaches acctInterval (acct.go) intact. RFC 2869 Section 2.1 needs
	// that: it tells an absent leaf apart from a value an operator chose.
	AcctInterval time.Duration

	CoAPort         int    // RFC 5176 CoA/DM listener port; 0 = disabled
	NASPortIDFormat string // RFC 2869 Section 5.17 template; "" = no attribute

	// CoARequireMessageAuthenticator discards a CoA/Disconnect-Request that
	// carries no Message-Authenticator attribute. RFC 5176 Section 3.4 makes
	// the attribute optional, so the default is false.
	CoARequireMessageAuthenticator bool

	// Exclusions is the `attributes exclude` container: the attributes this
	// deployment holds back, each with the packet kinds it is held back from.
	// A nil map is the deployment that named none, and it holds nothing back.
	Exclusions attributeExclusions

	// SourceAccess is the operator's `allow-from` and `deny-from` policy for
	// the CoA listener. Composed with the configured RADIUS servers policy so
	// it can only narrow, never widen, trusted CoA sources (RFC 5176 §6.1).
	SourceAccess *sourceaccess.Policy
}

// errNoRADIUSConfig is returned when the config tree has no auth.radius block.
var errNoRADIUSConfig = fmt.Errorf("%s: no auth.radius block in config", Name)

func parseConfigFromTree(tree map[string]any) (*radiusConfig, error) {
	return parseConfigFromTreeWithGroups(tree, policygroup.FromSection(configvalue.Section(policy.RootName, tree)))
}

func parseConfigFromTreeWithGroups(tree map[string]any, groups policygroup.Lookup) (*radiusConfig, error) {
	listeners, err := l2tpListenerCandidatesFromMap(tree)
	if err != nil {
		return nil, err
	}
	return parseConfigFromTreeWithListeners(tree, groups, listeners)
}

func l2tpListenerCandidatesFromMap(root map[string]any) ([]config.ListenerCandidate, error) {
	l2tpEnv := configvalue.Section("environment/l2tp", root)
	if l2tpEnv == nil {
		l2tpEnv = configvalue.Section("l2tp", root)
	}
	if l2tpEnv == nil {
		return nil, nil
	}
	entries, err := configorder.Entries(l2tpEnv, "server", "name")
	if err != nil {
		return nil, fmt.Errorf("%s: environment l2tp server: %w", Name, err)
	}
	out := make([]config.ListenerCandidate, 0, len(entries))
	for _, entry := range entries {
		ip := "0.0.0.0" // YANG default for environment l2tp server ip
		if v, ok := entry.Map["ip"].(string); ok && v != "" {
			ip = v
		}
		out = append(out, config.ListenerCandidate{Name: entry.Key, IP: ip})
	}
	return out, nil
}

func parseConfigFromTreeWithListeners(tree map[string]any, groups policygroup.Lookup, listeners []config.ListenerCandidate) (*radiusConfig, error) {
	l2tpBlock, ok := tree[configRootL2TP].(map[string]any)
	if !ok {
		return nil, errNoRADIUSConfig
	}
	authBlock, ok := l2tpBlock["auth"].(map[string]any)
	if !ok {
		return nil, errNoRADIUSConfig
	}
	radiusBlock, ok := authBlock["radius"].(map[string]any)
	if !ok {
		return nil, errNoRADIUSConfig
	}

	// AcctInterval stays at zero here. A default written in makes every
	// deployment look locally configured, and RFC 2869 Section 2.1 then silences
	// the Access-Accept of every session. The leaf declares no default either,
	// so the schema and this parser say the same thing to an operator.
	cfg := &radiusConfig{
		Timeout: 3 * time.Second,
		Retries: 3,
	}

	if nasID, ok := radiusBlock["nas-identifier"].(string); ok {
		cfg.NASIdentifier = nasID
	}

	// RFC 2869 Section 5.17: NAS-Port-Id is free text, so ze can only refuse
	// what it cannot resolve. A format naming an unknown placeholder is
	// rejected here, at commit time, rather than sent to the RADIUS server
	// with its own syntax still in it.
	if format, ok := radiusBlock["nas-port-id-format"].(string); ok {
		if err := validateNASPortIDFormat(format); err != nil {
			return nil, fmt.Errorf("%s: nas-port-id-format: %w", Name, err)
		}
		// A template whose only content is a placeholder ze will always resolve
		// to nothing sends no attribute at all. Refuse it here rather than leave
		// an operator looking for a NAS-Port-Id that never arrives.
		if strings.Contains(format, "{nas-id}") && cfg.NASIdentifier == "" {
			return nil, fmt.Errorf("%s: nas-port-id-format uses {nas-id} but nas-identifier is not set", Name)
		}
		// The template fits the attribute; what it RESOLVES to has to fit too.
		// nas-identifier has no length bound, so {nas-id} can carry a template
		// of nine characters past the limit a value can reach.
		if err := validateNASPortIDResolution(format, cfg.NASIdentifier); err != nil {
			return nil, fmt.Errorf("%s: nas-port-id-format: %w", Name, err)
		}
		cfg.NASPortIDFormat = format
	}

	if v, present, err := intFromAny(radiusBlock["timeout"]); err != nil {
		return nil, fmt.Errorf("%s: timeout: %w", Name, err)
	} else if present {
		if v < 1 || v > 30 {
			return nil, fmt.Errorf("%s: timeout must be 1-30, got %d", Name, v)
		}
		cfg.Timeout = time.Duration(v) * time.Second
	}

	if v, present, err := intFromAny(radiusBlock["retries"]); err != nil {
		return nil, fmt.Errorf("%s: retries: %w", Name, err)
	} else if present {
		if v < 1 || v > 10 {
			return nil, fmt.Errorf("%s: retries must be 1-10, got %d", Name, v)
		}
		cfg.Retries = v
	}

	if v, present, err := intFromAny(radiusBlock["acct-interval"]); err != nil {
		return nil, fmt.Errorf("%s: acct-interval: %w", Name, err)
	} else if present {
		if v < 60 || v > 3600 {
			return nil, fmt.Errorf("%s: acct-interval must be 60-3600, got %d", Name, v)
		}
		cfg.AcctInterval = time.Duration(v) * time.Second
	}

	if v, present, err := intFromAny(radiusBlock["coa-port"]); err != nil {
		return nil, fmt.Errorf("%s: coa-port: %w", Name, err)
	} else if present {
		if v < 1 || v > 65535 {
			return nil, fmt.Errorf("%s: coa-port must be 1-65535, got %d", Name, v)
		}
		cfg.CoAPort = v
	}

	// The schema is what refuses an attribute Ze must always send and a packet
	// kind an attribute cannot reach (yang/ze-l2tp-auth-radius-conf.yang), so
	// this reads a container the loader has already checked.
	exclusions, err := parseAttributeExclusions(radiusBlock)
	if err != nil {
		return nil, err
	}
	cfg.Exclusions = exclusions

	requireMA, err := boolFromAny(radiusBlock["coa-require-message-authenticator"])
	if err != nil {
		return nil, fmt.Errorf("%s: coa-require-message-authenticator: %w", Name, err)
	}
	cfg.CoARequireMessageAuthenticator = requireMA

	allow := sourceaccess.Members(radiusBlock, "allow-from")
	deny := sourceaccess.Members(radiusBlock, "deny-from")
	sourceAccess, err := sourceaccess.Build("l2tp auth radius", allow, deny, groups)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Name, err)
	}
	cfg.SourceAccess = sourceAccess

	// The `server` list is `ordered-by user` (yang/ze-l2tp-auth-radius-conf.yang)
	// because the configured order IS the failover order: Servers[0] is tried
	// first. configorder.Entries carries that order across the JSON boundary.
	// Sorting the keyed map, which is what this did until 2026-08-23, made the
	// operator's primary whichever server name sorted first, and said nothing.
	entries, err := configorder.Entries(radiusBlock, "server", "name")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Name, err)
	}

	for _, entry := range entries {
		m := entry.Map
		address, _ := m["address"].(string)
		if address == "" {
			return nil, fmt.Errorf("%s: server entry missing address", Name)
		}
		port, err := serverPort(m, "port", authenticationPortDefault)
		if err != nil {
			return nil, err
		}
		accountingPort, err := serverPort(m, "accounting-port", accountingPortDefault)
		if err != nil {
			return nil, err
		}
		sharedKey, _ := m["key"].(string)
		if sharedKey == "" {
			return nil, fmt.Errorf("%s: server %s missing key", Name, address)
		}
		// draft-ietf-radext-deprecating-radius-10 Section 4.1: "Clients MUST
		// have a per-server boolean configuration flag, which we call “require
		// Message-Authenticator”." An absent leaf is the YANG default, true.
		requireResponseMA := true
		if raw, present := m["require-message-authenticator"]; present {
			requireResponseMA, err = boolFromAny(raw)
			if err != nil {
				return nil, fmt.Errorf("%s: server %s: require-message-authenticator: %w", Name, entry.Key, err)
			}
		}
		configPath := "l2tp auth radius server " + entry.Key
		sourceRaw, _ := m["source-address"].(string)
		sourceListener, _ := m["source-listener"].(string)
		src, srcErr := config.ResolveListenerSource(configPath, sourceRaw, sourceListener, address, l2tpListenerSourceSpec, listeners)
		cfg.Servers = append(cfg.Servers, radius.Server{
			Address:               serverAddress(address, port),
			SharedKey:             []byte(sharedKey),
			SourceAddress:         src,
			SourceErr:             srcErr,
			AllowUnsignedResponse: !requireResponseMA,
			ConfigPath:            configPath,
		})
		// RFC 2866 Section 3: "Exactly one RADIUS Accounting packet is
		// encapsulated in the UDP Data field [4], where the UDP Destination Port
		// field indicates 1813 (decimal)." Accounting therefore has its own
		// destination per entry, accounting-port, defaulting to 1813, and an
		// Accounting-Request never goes to the authentication port unless the
		// operator wrote that port into this leaf.
		cfg.AccountingServers = append(cfg.AccountingServers, radius.Server{
			Address:       serverAddress(address, accountingPort),
			SharedKey:     []byte(sharedKey),
			SourceAddress: src,
			SourceErr:     srcErr,
			ConfigPath:    configPath,
		})
	}

	if len(cfg.Servers) == 0 {
		return nil, fmt.Errorf("%s: no valid servers configured", Name)
	}

	return cfg, nil
}

// firstSourceErr returns the first server source-address error in cfg, or nil
// when every configured server has a usable source address.
func firstSourceErr(cfg *radiusConfig) error {
	if cfg == nil {
		return nil
	}
	for _, srv := range cfg.Servers {
		if srv.SourceErr != nil {
			return srv.SourceErr
		}
	}
	return nil
}

// The destination ports of a server entry when the operator writes neither
// leaf. RFC 2865 Section 3 names 1812 for authentication and RFC 2866 Section 3
// names 1813 for accounting; the YANG leaves carry the same defaults.
const (
	authenticationPortDefault = 1812
	accountingPortDefault     = 1813
)

// serverPort reads one port leaf of a server entry, portDefault when absent.
func serverPort(entry map[string]any, leaf string, portDefault int) (int, error) {
	port, present, err := intFromAny(entry[leaf])
	if err != nil {
		return 0, fmt.Errorf("%s: %s: %w", Name, leaf, err)
	}
	if !present {
		return portDefault, nil
	}
	if port < 1 || port > 65535 {
		return 0, fmt.Errorf("%s: %s must be 1-65535, got %d", Name, leaf, port)
	}
	return port, nil
}

// serverAddress joins a server host and a port into the "host:port" form
// radius.Server carries.
func serverAddress(host string, port int) string {
	var b textbuf.Buffer
	return b.Reset().Str(host).Byte(':').Int(int64(port)).String()
}

// intFromAny coerces a config scalar to an int. Tree.ToMap() emits scalars as
// strings; JSON-delivered config and unit tests use float64. Returns
// (value, present, error): present is false when the field is absent.
func intFromAny(raw any) (int, bool, error) {
	switch v := raw.(type) {
	case nil:
		return 0, false, nil
	case float64:
		return int(v), true, nil
	case string:
		n, err := strconv.Atoi(v)
		if err != nil {
			return 0, true, fmt.Errorf("invalid integer %q", v)
		}
		return n, true, nil
	default:
		return 0, false, fmt.Errorf("unexpected type %T", raw)
	}
}

// boolFromAny coerces a config scalar to a bool. Tree.ToMap() emits scalars as
// strings; JSON-delivered config and unit tests use a real bool. An absent
// field reads as false, which is the YANG default of every boolean leaf this
// plugin declares. A value that is neither form is an error rather than a
// silent false, so an operator who writes one learns it at commit time.
func boolFromAny(raw any) (bool, error) {
	switch v := raw.(type) {
	case nil:
		return false, nil
	case bool:
		return v, nil
	case string:
		b, err := strconv.ParseBool(v)
		if err != nil {
			return false, fmt.Errorf("invalid boolean %q", v)
		}
		return b, nil
	default:
		return false, fmt.Errorf("unexpected type %T", raw)
	}
}
