// Design: docs/research/l2tpv2-ze-integration.md -- RADIUS admin AAA config
// Overview: aaa.go -- backend Build consuming this config
// RFC: standards/rfc/short/rfc2865.md -- Filter-Id (Section 5.11)

// RADIUS admin-authentication configuration extraction from the YANG tree.
// Reads system/authentication/radius; separate from the L2TP subscriber
// RADIUS path (l2tp/plugins/authradius), which owns the l2tp config root.
package radius

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/eap"
	"github.com/ze-software/ze/internal/core/network"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	defaultAdminPort = 1812
	defaultTimeout   = 3 * time.Second
	defaultRetries   = 3
)

// ExtractedConfig holds RADIUS admin-auth configuration read from the tree.
type ExtractedConfig struct {
	Servers         []Server
	Timeout         time.Duration
	Retries         int
	ProfileAttr     uint8    // Access-Accept reply attribute carrying profile names
	DefaultProfiles []string // profiles applied when the reply carries no ProfileAttr
	LoginSet        string   // login-service set restricting admin login doors; empty means unrestricted
	AuthMethod      AuthMethod
}

// HasServers reports whether at least one RADIUS server is configured.
func (c *ExtractedConfig) HasServers() bool { return len(c.Servers) > 0 }

// HasUsableServers reports whether at least one configured RADIUS server has a
// valid source address and can be contacted.
func (c *ExtractedConfig) HasUsableServers() bool {
	for _, srv := range c.Servers {
		if srv.SourceErr == nil && srv.SourceAddress.IsStated() {
			return true
		}
	}
	return false
}

// ExtractConfig reads system/authentication/radius from the config tree.
// Safe with a nil tree (returns zero config). Defaults mirror the YANG
// defaults so an operator who omits a leaf gets the schema's advertised value.
//
// It returns an error, and no config, when a server row carries no shared
// secret. RFC 2865 forbids the empty secret outright, so there is no partial
// answer to give: a Server built from such a row would sign nothing, and a
// caller cannot tell that Server from a good one.
func ExtractConfig(tree *config.Tree) (ExtractedConfig, error) {
	cfg := ExtractedConfig{
		Timeout:     defaultTimeout,
		Retries:     defaultRetries,
		ProfileAttr: AttrFilterID,
	}
	if tree == nil {
		return cfg, nil
	}
	sys := tree.GetContainer("system")
	if sys == nil {
		return cfg, nil
	}
	auth := sys.GetContainer("authentication")
	if auth == nil {
		return cfg, nil
	}
	radiusTree := auth.GetContainer("radius")
	if radiusTree == nil {
		return cfg, nil
	}

	// GetListOrdered preserves configured failover order (YANG ordered-by user).
	for _, item := range radiusTree.GetListOrdered("server") {
		port := uint16(defaultAdminPort)
		if v, ok := item.Value.Get("port"); ok {
			if n, err := strconv.ParseUint(v, 10, 16); err == nil {
				port = uint16(n)
			}
		}
		// net.JoinHostPort produces a host:port the client's net.ResolveUDPAddr
		// can split. NOTE: the shared radius.Client binds and resolves with
		// "udp4" (client.go), so an IPv6 server literal will fail to resolve and
		// read as unreachable (fail-safe: login falls through to local, and
		// doctor-radius-admin-unreachable flags it). RADIUS admin auth is IPv4
		// only; see the YANG address leaf and docs/guide/radius.md.
		niRaw, _ := item.Value.Get("network-instance")
		srv := Server{
			Address:         net.JoinHostPort(item.Key, strconv.Itoa(int(port))),
			NetworkInstance: normalizeNetworkInstance(niRaw),
			ConfigPath:      "system authentication radius server " + item.Key,
		}
		v, ok := item.Value.Get("key")
		// RFC 2865 Section 3: "The secret MUST NOT be empty (length 0) since this
		// would allow packets to be trivially forged."
		//
		// The YANG `key` leaf carries length "1..max", so a config that reaches
		// here with an empty secret already failed schema validation. This is the
		// paired check on the other side of that boundary, and it fails the whole
		// extraction rather than dropping one row: a silently shorter server list
		// reads to the caller exactly like a correct one.
		if !ok || v == "" {
			return ExtractedConfig{}, fmt.Errorf(
				"radius: server %s has no shared secret; RFC 2865 Section 3 forbids an empty secret", item.Key)
		}
		srv.SharedKey = []byte(v)
		require, err := ParseRequireMessageAuthenticator(item.Value.Get("require-message-authenticator"))
		if err != nil {
			return ExtractedConfig{}, fmt.Errorf("radius: server %s: %w", item.Key, err)
		}
		srv.AllowUnsignedResponse = !require
		src, srcErr := parseServerSource(srv.ConfigPath, item.Key, item.Value)
		srv.SourceAddress = src
		srv.SourceErr = srcErr
		cfg.Servers = append(cfg.Servers, srv)
	}

	if v, ok := radiusTree.Get("timeout"); ok {
		if n, err := strconv.ParseUint(v, 10, 16); err == nil && n > 0 {
			cfg.Timeout = time.Duration(n) * time.Second
		}
	}
	if v, ok := radiusTree.Get("retries"); ok {
		if n, err := strconv.ParseUint(v, 10, 8); err == nil {
			cfg.Retries = int(n)
		}
	}
	if v, ok := radiusTree.Get("profile-attribute"); ok {
		cfg.ProfileAttr = profileAttrType(v)
	}
	// An empty value is an absent leaf and leaves the PAP default in place.
	if v, ok := radiusTree.Get("auth-method"); ok && v != "" {
		method, err := parseAuthMethod(v)
		if err != nil {
			return ExtractedConfig{}, err
		}
		cfg.AuthMethod = method
	}
	cfg.DefaultProfiles = radiusTree.GetSlice("default-profile")
	if v, ok := radiusTree.Get("login-service"); ok && v != "" {
		cfg.LoginSet = v
	}

	return cfg, nil
}

// parseServerSource parses one server entry's mandatory IPv4 source-address.
// A missing or invalid value is returned as an operator error so ExtractConfig
// can keep the entry in cfg.Servers without contacting it at startup.
func parseServerSource(configPath, serverKey string, node *config.Tree) (network.SourceAddress, error) {
	raw, ok := node.Get("source-address")
	if !ok {
		return network.SourceAddress{}, missingServerSourceErr(configPath)
	}
	if raw == "" {
		return network.SourceAddress{}, missingServerSourceErr(configPath)
	}
	src, err := network.ParseSourceAddress(raw)
	if err != nil {
		if errors.Is(err, network.ErrUnspecifiedSource) {
			return network.SourceAddress{}, opererr.New(
				configPath+": source-address "+raw+" is not an address Ze can send from",
				"it means any address, and the word for that is auto",
				"set "+configPath+" source-address auto, or give an address of this router",
			)
		}
		return network.SourceAddress{}, opererr.New(
			configPath+": source-address "+raw+" is not a valid source address",
			err.Error(),
			"set "+configPath+" source-address auto, or give an address of this router",
		)
	}
	if src.IsListener() {
		return network.SourceAddress{}, opererr.New(
			configPath+": source-address listener is not supported on system authentication radius",
			"this service binds no listener of its own to reuse as an outbound source address",
			"set "+configPath+" source-address auto, or give an IPv4 address of this router",
		)
	}
	if src.IsAddr() && !src.Addr().Is4() {
		return network.SourceAddress{}, opererr.New(
			configPath+": source-address "+src.Addr().String()+" is not an IPv4 address",
			"RADIUS operator authentication sends IPv4 packets only",
			"set "+configPath+" source-address auto, or give an IPv4 address of this router",
		)
	}
	if err := network.CheckSourceFamily(src, serverKey); err != nil {
		return network.SourceAddress{}, opererr.New(
			configPath+": "+err.Error(),
			"source-address and target must use the same IP address family",
			"set "+configPath+" source-address auto, or give an address of the same family as "+serverKey,
		)
	}
	return src, nil
}

func missingServerSourceErr(configPath string) error {
	return opererr.New(
		configPath+": source-address is not set",
		"Ze opens this connection, so the configuration states the address it sends from",
		"set "+configPath+" source-address auto",
	)
}

func normalizeNetworkInstance(raw string) string {
	if raw == "" {
		return ni.DefaultName
	}
	return raw
}

// profileAttrType maps the YANG profile-attribute enum to a RADIUS attribute
// type. Filter-Id is the only enum value and the only conformant carrier, so an
// unknown value lands there too.
//
// RFC 2865 Section 5.25 rules Class out: "The client MUST NOT interpret the
// attribute locally." Section 5.11 gives Filter-Id the opposite job, naming "the
// filter list for this user", which is what a ze authorization profile is.
func profileAttrType(_ string) uint8 {
	return AttrFilterID
}

// AuthMethod names the credential an Access-Request carries for an operator
// login. RFC 2865 Section 4.1: "An Access-Request MUST contain either a
// User-Password or a CHAP-Password or a State.  An Access-Request MUST NOT
// contain both a User-Password and a CHAP-Password." RFC 3579 Section 3.3
// Note 1 extends the same exclusion to EAP: "An Access-Request that contains
// either a User-Password or CHAP-Password or ARAP-Password or one or more
// EAP-Message attributes MUST NOT contain more than one type of those four
// attributes." The values are therefore exclusive, and the authenticator builds
// exactly one of them.
//
// The zero value is AuthMethodPAP, which is the YANG default and the behavior
// ze shipped before the auth-method leaf existed.
type AuthMethod uint8

const (
	// AuthMethodPAP sends User-Password, hidden per RFC 2865 Section 5.2.
	AuthMethodPAP AuthMethod = iota
	// AuthMethodCHAP sends CHAP-Password and CHAP-Challenge, RFC 2865
	// Sections 5.3 and 5.40.
	AuthMethodCHAP
	// AuthMethodEAPMD5 runs an EAP conversation with MD5-Challenge
	// (RFC 3748 Section 5.4) inside EAP-Message attributes.
	AuthMethodEAPMD5
	// AuthMethodEAPMSCHAPv2 runs an EAP conversation with MS-CHAPv2
	// (RFC 2759) inside EAP-Message attributes.
	AuthMethodEAPMSCHAPv2
)

// authMethodNames spells each method as the YANG enum spells it. It is the one
// declaration both String and parseAuthMethod read, so the two can never name
// different sets.
// enumeration: gated by TestAuthMethodVocabularyMatchesModel
var authMethodNames = map[AuthMethod]string{
	AuthMethodPAP:         "pap",
	AuthMethodCHAP:        "chap",
	AuthMethodEAPMD5:      "eap-md5",
	AuthMethodEAPMSCHAPv2: "eap-mschapv2",
}

// String names the method as the YANG enum spells it. A value the map does not
// hold answers "unknown", which is not a word the enum accepts, so a reader
// cannot mistake it for a configured method.
func (m AuthMethod) String() string {
	if name, ok := authMethodNames[m]; ok {
		return name
	}
	return "unknown"
}

// EAPType reports the EAP method Type this credential runs, and whether it runs
// EAP at all. The Type is what internal/core/eap builds a peer session for, and
// the peer NAKs toward it rather than accepting whatever the server offers.
func (m AuthMethod) EAPType() (uint8, bool) {
	// Only EAP authentication methods have an EAP type.
	//exhaustive:ignore
	switch m {
	case AuthMethodEAPMD5:
		return eap.TypeMD5Challenge, true
	case AuthMethodEAPMSCHAPv2:
		return eap.TypeMSCHAPv2, true
	default:
		return 0, false
	}
}

// parseAuthMethod maps the YANG auth-method enum to a typed method.
//
// An unknown word is refused rather than defaulted. The YANG enumeration
// already rejects it at config load, so this is the paired check on the other
// side of that boundary: a config reaching here with a word the schema does not
// define means the two disagree, and picking a credential for the operator
// would send one he did not choose. ExtractConfig returns the error, Build logs
// it and contributes nothing, and login falls through to the local backend.
//
// The error names the words authMethodNames holds rather than a second list of
// them, so it cannot advertise a method the parser refuses.
func parseAuthMethod(s string) (AuthMethod, error) {
	for method, name := range authMethodNames {
		if name == s {
			return method, nil
		}
	}
	return AuthMethodPAP, fmt.Errorf(
		"radius: auth-method %q is not one of %s", s, textbuf.Join(authMethodWords(), ", "))
}

// authMethodWords answers every word authMethodNames holds, sorted, so an error
// message and a test read the one declaration.
func authMethodWords() []string {
	words := make([]string, 0, len(authMethodNames))
	for _, name := range authMethodNames {
		words = append(words, name)
	}
	slices.Sort(words)
	return words
}

// ParseRequireMessageAuthenticator reads a server row's
// require-message-authenticator leaf. An absent leaf is true, the YANG
// default: draft-ietf-radext-deprecating-radius-10 Section 4.1 lets an
// implementer "set the default value for these values to "true" instead", and
// Ze does so because false leaves BlastRADIUS (CVE-2024-3596) open. Any value
// other than true or false is refused, never read as either.
func ParseRequireMessageAuthenticator(value string, present bool) (bool, error) {
	if !present {
		return true, nil
	}
	switch value {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, fmt.Errorf("require-message-authenticator is %q; it takes true or false", value)
}
