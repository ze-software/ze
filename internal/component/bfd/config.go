// Design: standards/rfc/short/rfc5880.md -- BFD configuration model
// RFC: standards/rfc/short/rfc5881.md -- Section 3 (a single-hop session is bound to its interface)
// Related: bfd.go -- plugin lifecycle that consumes the parsed config
//
// BFD plugin config parser. Consumes the JSON-encoded `bfd` section
// delivered to the SDK Configure callback and returns a validated
// in-memory representation that the lifecycle code drives the engine
// from.
//
// The plugin config tree stringifies every leaf value before sending
// it across the SDK boundary, so this parser walks a
// `map[string]any` tree (mirroring `internal/component/iface/config.go`)
// rather than json-tagging into typed structs. Structural errors
// (missing peer, malformed address) abort verify with a descriptive
// message so the operator sees the failure at config-validate time. A
// session profile naming no declared profile is a YANG leafref, which
// config validation refuses before this parser runs.
package bfd

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/packet"
	"github.com/ze-software/ze/internal/component/bfd/session"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

var (
	errBfdSingleHopSessionMissingPeer = errors.New("bfd: single-hop-session: missing peer")
	errBfdMultiHopSessionMissingPeer  = errors.New("bfd: multi-hop-session: missing peer")
)

// pluginConfig is the validated, in-memory shape of a `bfd { ... }` block.
type pluginConfig struct {
	enabled bool
	// persistDir is vestigial back-compat: its value no longer names a
	// directory (Meticulous TX sequences persist to the shared zefs store
	// via internal/core/statestore, see ai/rules/architecture.md), but
	// a non-empty value still opts a session into persistence. The
	// persist-dir YANG leaf is retained for compatibility and flagged for
	// later deprecation.
	persistDir string
	bindV6     bool
	profiles   map[string]profileConfig
	sessions   []sessionConfig
}

// profileConfig holds the timer parameters reusable across sessions.
type profileConfig struct {
	name            string
	detectMult      uint8
	desiredMinTxUs  uint32
	requiredMinRxUs uint32
	passive         bool
	auth            *authConfig
	echo            *echoConfig
}

// echoConfig captures the resolved RFC 5880 §6.4 Echo mode settings.
// An empty pointer means echo is disabled for sessions using this
// profile; a non-nil pointer means the engine schedules echo TX on
// UDP port 3785 at max(DesiredMinEchoTxUs, peer.RequiredMinEchoRx).
type echoConfig struct {
	desiredMinEchoTxUs uint32
}

// authConfig captures the resolved authentication parameters from a
// profile's `auth { ... }` block. The Secret is held as raw bytes so
// logs and the config show RPC can redact it without parsing the
// profile again.
type authConfig struct {
	authType   uint8
	keyID      uint8
	secret     []byte //nolint:gosec // BFD auth key; pluginConfig is never serialized
	meticulous bool
}

// sessionConfig is one pinned session entry from `single-hop-session` or
// `multi-hop-session`. The mode disambiguates the two list types so the
// lifecycle code can route them to the correct engine.Loop.
type sessionConfig struct {
	mode     api.HopMode
	peer     netip.Addr
	local    netip.Addr // unspecified == not configured
	iface    string     // single-hop only
	vrf      string
	profile  string
	shutdown bool
	minTTL   uint8 // multi-hop only; zero means default 254
}

// parseSections walks the SDK ConfigSection slice and parses the first
// section whose Root matches "bfd". Returns an empty disabled config if
// the section list does not contain a bfd block, so callers never have
// to nil-check the result.
func parseSections(sections []sdk.ConfigSection) (*pluginConfig, error) {
	for _, section := range sections {
		if section.Root != configRoot {
			continue
		}
		return parseBFDSection(section.Data)
	}
	return &pluginConfig{profiles: map[string]profileConfig{}}, nil
}

// parseBFDSection unmarshals the JSON-encoded bfd container and validates
// it. The JSON shape is `{"bfd": { "enabled": "true", "profile": {
// "<name>": {...} }, "single-hop-session": { "<key>": {...} } }}` --
// every leaf value is a string regardless of the YANG type because the
// config tree serializer is type-erased over the SDK boundary.
func parseBFDSection(data string) (*pluginConfig, error) {
	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return nil, fmt.Errorf("bfd: parse config json: %w", err)
	}

	cfg := &pluginConfig{
		enabled:  true,
		profiles: make(map[string]profileConfig),
	}

	bfdMap, ok := root[configRoot].(map[string]any)
	if !ok {
		return cfg, nil
	}

	if v, ok := bfdMap["enabled"].(string); ok {
		cfg.enabled = parseBool(v, true)
	}
	// persist-dir is parsed for back-compat only; its value is no longer a
	// directory. See pluginConfig.persistDir. A non-empty value opts a
	// session into TX-sequence persistence, which routes to the shared zefs
	// store rather than to this path.
	if v, ok := bfdMap["persist-dir"].(string); ok {
		cfg.persistDir = v
	}
	if v, ok := bfdMap["bind-v6"].(string); ok {
		cfg.bindV6 = parseBool(v, false)
	}

	if profMap, ok := bfdMap["profile"].(map[string]any); ok {
		for name, raw := range profMap {
			fields, _ := raw.(map[string]any)
			p, err := parseProfile(name, fields)
			if err != nil {
				return nil, err
			}
			cfg.profiles[name] = p
		}
	}

	written := make(map[sessionIdentity]string)
	if singleMap, ok := bfdMap["single-hop-session"].(map[string]any); ok {
		for key, raw := range singleMap {
			fields, _ := raw.(map[string]any)
			s, err := parseSingleHopSession(key, fields)
			if err != nil {
				return nil, err
			}
			if err := refuseSecondEntryForSession(written, "single-hop-session", key, s); err != nil {
				return nil, err
			}
			cfg.sessions = append(cfg.sessions, s)
		}
	}

	if multiMap, ok := bfdMap["multi-hop-session"].(map[string]any); ok {
		for key, raw := range multiMap {
			fields, _ := raw.(map[string]any)
			s, err := parseMultiHopSession(key, fields)
			if err != nil {
				return nil, err
			}
			if err := refuseSecondEntryForSession(written, "multi-hop-session", key, s); err != nil {
				return nil, err
			}
			cfg.sessions = append(cfg.sessions, s)
		}
	}

	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// parseProfile decodes a single profile entry. Defaults mirror the YANG
// `default` clauses so callers can rely on every field being populated
// even when the operator omitted optional leaves.
func parseProfile(name string, fields map[string]any) (profileConfig, error) {
	p := profileConfig{
		name:            name,
		detectMult:      session.DefaultDetectMult,
		desiredMinTxUs:  300_000,
		requiredMinRxUs: 300_000,
	}
	if v, ok := fields["detect-multiplier"].(string); ok && v != "" {
		n, err := strconv.ParseUint(v, 10, 8)
		if err != nil || n == 0 {
			return profileConfig{}, fmt.Errorf("bfd: profile %q: detect-multiplier must be 1..255 (got %q)", name, v)
		}
		p.detectMult = uint8(n)
	}
	if v, ok := fields["desired-min-tx"].(string); ok && v != "" {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return profileConfig{}, fmt.Errorf("bfd: profile %q: desired-min-tx %q: %w", name, v, err)
		}
		p.desiredMinTxUs = uint32(n)
	}
	if v, ok := fields["required-min-rx"].(string); ok && v != "" {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return profileConfig{}, fmt.Errorf("bfd: profile %q: required-min-rx %q: %w", name, v, err)
		}
		p.requiredMinRxUs = uint32(n)
	}
	if v, ok := fields["passive"].(string); ok {
		p.passive = parseBool(v, false)
	}
	if authRaw, ok := fields["auth"].(map[string]any); ok {
		ac, err := parseAuthConfig(name, authRaw)
		if err != nil {
			return profileConfig{}, err
		}
		p.auth = ac
	}
	if echoRaw, ok := fields["echo"].(map[string]any); ok {
		ec, err := parseEchoConfig(name, echoRaw)
		if err != nil {
			return profileConfig{}, err
		}
		p.echo = ec
	}
	return p, nil
}

// parseEchoConfig decodes the `echo { ... }` block inside a profile.
// The block's presence alone enables echo for sessions inheriting
// this profile; the single leaf is the target TX rate. The parser
// defends against zero by rejecting it because `max(0, peer.min-rx)`
// degenerates to "send as fast as possible" if the peer leaves its
// echo-rx at zero.
func parseEchoConfig(profileName string, fields map[string]any) (*echoConfig, error) {
	ec := &echoConfig{desiredMinEchoTxUs: 50_000}
	if v, ok := fields["desired-min-echo-tx"].(string); ok && v != "" {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return nil, fmt.Errorf("bfd: profile %q: echo desired-min-echo-tx %q: %w", profileName, v, err)
		}
		if n == 0 {
			return nil, fmt.Errorf("bfd: profile %q: echo desired-min-echo-tx must be > 0", profileName)
		}
		ec.desiredMinEchoTxUs = uint32(n)
	}
	return ec, nil
}

// authTypeFromEnum resolves the YANG `auth type` enum string to the
// RFC 5880 wire type and the meticulous flag. The enum is the sole
// source of truth for the accepted names; an unknown one returns
// ok=false so the caller fails the load instead of defaulting.
func authTypeFromEnum(s string) (wire uint8, meticulous, ok bool) {
	if s == "simple-password" {
		return packet.AuthTypeSimplePassword, false, true
	}
	if s == "keyed-md5" {
		return packet.AuthTypeKeyedMD5, false, true
	}
	if s == "meticulous-keyed-md5" {
		return packet.AuthTypeMeticulousKeyedMD5, true, true
	}
	if s == "keyed-sha1" {
		return packet.AuthTypeKeyedSHA1, false, true
	}
	if s == "meticulous-keyed-sha1" {
		return packet.AuthTypeMeticulousKeyedSHA1, true, true
	}
	return 0, false, false
}

// parseAuthConfig decodes the `auth { ... }` block inside a profile.
// Every leaf is mandatory, the secret in exactly one of its two forms, and
// every failure returns an error: a profile
// that names authentication and cannot build a usable key stops the
// load rather than running unauthenticated.
func parseAuthConfig(profileName string, fields map[string]any) (*authConfig, error) {
	typeStr := stringField(fields, "type")
	if typeStr == "" {
		return nil, fmt.Errorf("bfd: profile %q: auth block missing type", profileName)
	}
	wire, meticulous, ok := authTypeFromEnum(typeStr)
	if !ok {
		return nil, fmt.Errorf("bfd: profile %q: unknown auth type %q", profileName, typeStr)
	}
	keyIDStr := stringField(fields, "key-id")
	if keyIDStr == "" {
		return nil, fmt.Errorf("bfd: profile %q: auth block missing key-id", profileName)
	}
	keyID, err := strconv.ParseUint(keyIDStr, 10, 8)
	if err != nil {
		return nil, fmt.Errorf("bfd: profile %q: auth key-id %q: %w", profileName, keyIDStr, err)
	}
	// RFC 5880 Sections 6.7.2, 6.7.3 and 6.7.4: the ASCII and the
	// hexadecimal management forms of the password or key.
	secret, err := parseAuthSecret(profileName, fields)
	if err != nil {
		return nil, err
	}
	// RFC 5880 Section 6.7.2: "The password is a binary string, and MUST
	// be 1 to 16 bytes in length." The Auth Len field is one byte holding
	// the password length plus three, so a longer password has no wire
	// encoding.
	if wire == packet.AuthTypeSimplePassword && len(secret) > packet.SimplePasswordLenMax {
		return nil, fmt.Errorf(
			"bfd: profile %q: auth type simple-password secret is %d bytes, RFC 5880 Section 6.7.2 allows %d to %d",
			profileName, len(secret), packet.SimplePasswordLenMin, packet.SimplePasswordLenMax)
	}
	// RFC 5880 Section 6.7.3: "The authentication key value is a binary
	// string of up to 16 bytes, and MUST be placed into the Auth Key/Digest
	// field, padded with trailing zero bytes as necessary." A longer key
	// does not fit the slot, and truncating it would authenticate with a
	// key the operator never configured.
	if keyedMD5(wire) && len(secret) > packet.KeyedMD5KeyLenMax {
		return nil, fmt.Errorf(
			"bfd: profile %q: auth type %s secret is %d bytes, RFC 5880 Section 6.7.3 allows up to %d",
			profileName, typeStr, len(secret), packet.KeyedMD5KeyLenMax)
	}
	// RFC 5880 Section 6.7.4: "The authentication key value is a binary
	// string of up to 20 bytes, and MUST be placed into the Auth Key/Hash
	// field, padding with trailing zero bytes as necessary."
	if keyedSHA1(wire) && len(secret) > packet.KeyedSHA1KeyLenMax {
		return nil, fmt.Errorf(
			"bfd: profile %q: auth type %s secret is %d bytes, RFC 5880 Section 6.7.4 allows up to %d",
			profileName, typeStr, len(secret), packet.KeyedSHA1KeyLenMax)
	}
	return &authConfig{
		authType:   wire,
		keyID:      uint8(keyID),
		secret:     secret,
		meticulous: meticulous,
	}, nil
}

// parseAuthSecret reads the shared secret from the one form the auth block
// names: `secret`, whose ASCII bytes are the key, or `secret-hex`, a binary
// string in hexadecimal. The YANG choice already admits only one form; the
// parser checks again because it is the boundary the plugin owns.
//
// RFC 5880 Section 6.7.2: "For interoperability, the management interface by
// which the password is configured MUST accept ASCII strings, and SHOULD also
// allow for the configuration of any arbitrary binary string in hexadecimal
// form."
// RFC 5880 Section 6.7.3 and Section 6.7.4: "For interoperability, the
// management interface by which the key is configured MUST accept ASCII
// strings, and SHOULD also allow for the configuration of any arbitrary
// binary string in hexadecimal form."
// Both forms are accepted here.
func parseAuthSecret(profileName string, fields map[string]any) ([]byte, error) {
	ascii := stringField(fields, "secret")
	written := stringField(fields, "secret-hex")
	if written == "" {
		if ascii == "" {
			return nil, fmt.Errorf("bfd: profile %q: auth block names no secret: "+
				"add `secret \"<ascii>\"` or `secret-hex \"<hex digits>\"` to the auth block", profileName)
		}
		return []byte(ascii), nil
	}
	if ascii != "" {
		return nil, fmt.Errorf("bfd: profile %q: auth block names both secret and secret-hex, "+
			"so the key is ambiguous: delete one of the two", profileName)
	}
	key, err := hex.DecodeString(written)
	if err != nil {
		return nil, fmt.Errorf("bfd: profile %q: auth secret-hex is not a binary string in hexadecimal "+
			"(%w): write two hex digits for each byte, with no 0x prefix and no separator", profileName, err)
	}
	return key, nil
}

// keyedMD5 reports whether wire is one of the two MD5 Auth Types.
func keyedMD5(wire uint8) bool {
	if wire == packet.AuthTypeKeyedMD5 {
		return true
	}
	return wire == packet.AuthTypeMeticulousKeyedMD5
}

// keyedSHA1 reports whether wire is one of the two SHA1 Auth Types.
func keyedSHA1(wire uint8) bool {
	if wire == packet.AuthTypeKeyedSHA1 {
		return true
	}
	return wire == packet.AuthTypeMeticulousKeyedSHA1
}

// sessionIdentity is what makes two config entries one BFD session: the
// fields the session key is built from.
type sessionIdentity struct {
	mode  api.HopMode
	peer  netip.Addr
	local netip.Addr
	iface string
	vrf   string
}

// refuseSecondEntryForSession refuses an entry that resolves to the same
// session as an entry already read. The config component keys a list entry
// on its address as written, and `peer` is a string there, so `fe80::b` and
// `fe80:0::b` are two entries that netip.ParseAddr reads as one peer.
func refuseSecondEntryForSession(written map[sessionIdentity]string, list, key string, s sessionConfig) error {
	id := sessionIdentity{mode: s.mode, peer: s.peer, local: s.local, iface: s.iface, vrf: s.vrf}
	first, seen := written[id]
	if !seen {
		written[id] = key
		return nil
	}
	where := ""
	if s.iface != "" {
		where = " on interface " + s.iface
	}
	return fmt.Errorf("bfd: %s entries %s and %s%s name one session: remove one of them",
		list, addressFirstValue(first), addressFirstValue(key), where)
}

// addressFirstValue returns the first key value of a list entry's address.
// The config component delivers a multi-leaf-key entry under its canonical
// address, the first key value (`peer`) followed by `name value` pairs for
// the other key leaves that are not at their default
// (`fe80::b interface zbl1`); the pairs are also leaves of the entry.
func addressFirstValue(listKey string) string {
	first, _, _ := strings.Cut(listKey, " ")
	return first
}

// keyNetworkInstance is the word an operator writes and reads for the network
// instance of a session: the leaf of both session lists, and the key of a log
// line. The Go names say VRF, as in api.Key.
const keyNetworkInstance = "network-instance"

// parseSingleHopSession decodes one entry under `single-hop-session`. The
// YANG list key is "peer network-instance interface"; the entry arrives under its
// address (`fe80::b interface zbl1`), whose first value is the peer, and
// its `interface` and `network-instance` leaves. Fall back to fields["peer"] when the
// config is delivered via an API writer that populated the leaves directly.
func parseSingleHopSession(listKey string, fields map[string]any) (sessionConfig, error) {
	peerStr, _ := fields["peer"].(string)
	if peerStr == "" {
		peerStr = addressFirstValue(listKey)
	}
	if peerStr == "" {
		return sessionConfig{}, errBfdSingleHopSessionMissingPeer
	}
	peer, err := netip.ParseAddr(peerStr)
	if err != nil {
		return sessionConfig{}, fmt.Errorf("bfd: single-hop-session: invalid peer %q: %w", peerStr, err)
	}
	s := sessionConfig{
		mode:    api.SingleHop,
		peer:    peer,
		vrf:     defaultVRF(stringField(fields, keyNetworkInstance)),
		profile: stringField(fields, "profile"),
	}
	// The link is held once, in `interface`: a zone on `peer` or `local`
	// would be a second spelling of it that could disagree.
	if peer.Zone() != "" {
		return sessionConfig{}, refuseZone(peerStr, "peer", peerStr, peer)
	}
	if v := stringField(fields, "interface"); v != "" {
		s.iface = v
	}
	if v := stringField(fields, "local"); v != "" {
		local, lerr := netip.ParseAddr(v)
		if lerr != nil {
			return sessionConfig{}, fmt.Errorf("bfd: single-hop-session %s: invalid local %q: %w", peer, v, lerr)
		}
		if local.Zone() != "" {
			return sessionConfig{}, refuseZone(peerStr, "local", v, local)
		}
		s.local = local
	}
	// RFC 5881 Section 3: "The BFD session must be bound to this interface."
	// A link-local peer exists on every link at once, so the interface is
	// the only thing that says which one. The VRF does not: a VRF device
	// can enslave several links.
	if s.iface == "" && isIPv6LinkLocal(peer) {
		return sessionConfig{}, fmt.Errorf(
			"bfd: single-hop-session %s: a link-local peer is on one link only: add interface naming the link it is on", peerStr)
	}
	if v, ok := fields["shutdown"].(string); ok {
		s.shutdown = parseBool(v, false)
	}
	return s, nil
}

// refuseZone builds the refusal of a single-hop `peer` or `local` written
// with an IPv6 zone. entry is the peer as the entry writes it, leaf the leaf
// that carries the zone, and written that leaf's value as the config writes
// it.
func refuseZone(entry, leaf, written string, addr netip.Addr) error {
	return fmt.Errorf("bfd: single-hop-session %s: %s %q carries a zone: write the address as %s and the link in interface",
		entry, leaf, written, addr.WithZone(""))
}

// isIPv6LinkLocal reports whether addr is an IPv6 link-local unicast address
// (fe80::/10). An IPv4 link-local address, mapped or not, is not one: it
// carries no zone, and the subnet check routes it like any IPv4 peer.
func isIPv6LinkLocal(addr netip.Addr) bool {
	return addr.Is6() && !addr.Is4In6() && addr.IsLinkLocalUnicast()
}

// parseMultiHopSession decodes one entry under `multi-hop-session`. Same
// address/peer fallback as parseSingleHopSession; the YANG key is
// "peer local network-instance", so the address carries `local` too
// (`198.51.100.9 local 10.0.0.1`).
func parseMultiHopSession(listKey string, fields map[string]any) (sessionConfig, error) {
	peerStr, _ := fields["peer"].(string)
	if peerStr == "" {
		peerStr = addressFirstValue(listKey)
	}
	if peerStr == "" {
		return sessionConfig{}, errBfdMultiHopSessionMissingPeer
	}
	peer, err := netip.ParseAddr(peerStr)
	if err != nil {
		return sessionConfig{}, fmt.Errorf("bfd: multi-hop-session: invalid peer %q: %w", peerStr, err)
	}
	localStr := stringField(fields, "local")
	if localStr == "" {
		return sessionConfig{}, fmt.Errorf("bfd: multi-hop-session %s: local source address is required (RFC 5883 §5)", peer)
	}
	local, err := netip.ParseAddr(localStr)
	if err != nil {
		return sessionConfig{}, fmt.Errorf("bfd: multi-hop-session %s: invalid local %q: %w", peer, localStr, err)
	}
	s := sessionConfig{
		mode:    api.MultiHop,
		peer:    peer,
		local:   local,
		vrf:     defaultVRF(stringField(fields, keyNetworkInstance)),
		profile: stringField(fields, "profile"),
	}
	if v, ok := fields["min-ttl"].(string); ok && v != "" {
		n, perr := strconv.ParseUint(v, 10, 8)
		if perr != nil {
			return sessionConfig{}, fmt.Errorf("bfd: multi-hop-session %s: invalid min-ttl %q: %w", peer, v, perr)
		}
		s.minTTL = uint8(n)
	}
	if v, ok := fields["shutdown"].(string); ok {
		s.shutdown = parseBool(v, false)
	}
	return s, nil
}

// stringField returns a leaf value as a string, or "" if the key is
// missing or not a string. Used by the parsers to read optional fields
// without per-call type assertions.
func stringField(fields map[string]any, key string) string {
	if v, ok := fields[key].(string); ok {
		return v
	}
	return ""
}

// parseBool returns true for "true"/"1"/"yes"/"on" (case-sensitive,
// matching the YANG canonical encoding), false for "false"/"0"/"no"/"off",
// and the supplied default for any other input.
func parseBool(v string, def bool) bool {
	switch v {
	case bfdBoolTrue, "1", "yes", "on":
		return true
	case bfdBoolFalse, "0", "no", "off":
		return false
	}
	return def
}

// defaultVRF normalises an unset VRF to api.DefaultVRF so the rest of
// the plugin compares VRF names without special-casing the empty
// string.
func defaultVRF(v string) string {
	if v == "" {
		return api.DefaultVRF
	}
	return v
}

// toSessionRequest builds an api.SessionRequest from a parsed entry,
// inheriting timer parameters from the named profile when one is set.
// Profiles are looked up by name; an unknown name was already refused at
// commit by the YANG leafref on the session's profile leaf.
func (s sessionConfig) toSessionRequest(profiles map[string]profileConfig) api.SessionRequest {
	req := api.SessionRequest{
		Peer:      s.peer,
		Local:     s.local,
		Interface: s.iface,
		VRF:       s.vrf,
		Mode:      s.mode,
		MinTTL:    s.minTTL,
		Profile:   s.profile,
	}
	if s.profile != "" {
		if p, ok := profiles[s.profile]; ok {
			p.applyTo(&req)
		}
	}
	return req
}

// resolveProfile fills req from the profile it names. A request that names
// no profile is returned as it came, so the session runs at the BFD defaults.
// A request that names a profile the config does not define is an error naming
// the profiles that exist, because answering with defaults would run the
// session at timers the operator never asked for.
func resolveProfile(req api.SessionRequest, profiles map[string]profileConfig) (api.SessionRequest, error) {
	if req.Profile == "" {
		return req, nil
	}
	p, ok := profiles[req.Profile]
	if !ok {
		if len(profiles) == 0 {
			return req, fmt.Errorf("bfd: profile %q is not defined under bfd { profile ... } (no profiles defined)", req.Profile)
		}
		names := make([]string, 0, len(profiles))
		for name := range profiles {
			names = append(names, name)
		}
		slices.Sort(names)
		return req, fmt.Errorf("bfd: profile %q is not defined under bfd { profile ... } (defined: %s)", req.Profile, strings.Join(names, ", "))
	}
	// RFC 5881 Section 3 and RFC 5883 Section 3: a client request passes the
	// same hop-mode check a pinned session passes in validate.
	if err := p.permitsMode(req.Mode); err != nil {
		return req, fmt.Errorf("bfd: %s session: %w", req.Mode, err)
	}
	p.applyTo(&req)
	return req, nil
}

// checkClientProfile answers the api.CheckProfile seam: a client names a
// profile at commit and the candidate bfd section decides, through
// resolveProfile, the same function EnsureSession runs at session start.
// authenticated is read from the request resolveProfile returns, so it is the
// authentication the session would carry.
func checkClientProfile(bfdData, profile string, mode api.HopMode) (authenticated bool, err error) {
	if bfdData == "" {
		return false, fmt.Errorf("bfd: profile %q is not defined: the config has no bfd section", profile)
	}
	cfg, err := parseBFDSection(bfdData)
	if err != nil {
		return false, err
	}
	resolved, err := resolveProfile(api.SessionRequest{Profile: profile, Mode: mode}, cfg.profiles)
	if err != nil {
		return false, err
	}
	return resolved.Auth != nil, nil
}

// checkClientsEnabled answers the api.CheckOptIns seam: a client opting into
// BFD needs the candidate bfd section present and not `enabled false`, the two
// states in which no client session can open. The enabled leaf is read by
// parseBFDSection, the parser the running plugin applies.
func checkClientsEnabled(bfdData string) error {
	if bfdData == "" {
		return errors.New("the config has no bfd section")
	}
	cfg, err := parseBFDSection(bfdData)
	if err != nil {
		return err
	}
	if !cfg.enabled {
		return errors.New("bfd { enabled false } is set")
	}
	return nil
}

// permitsMode answers whether a session in mode may use this profile. It is
// the one hop-mode check, shared by validate (pinned sessions) and
// resolveProfile (every client request), so the two paths cannot drift apart.
func (p *profileConfig) permitsMode(mode api.HopMode) error {
	if mode == api.SingleHop {
		// RFC 5881 Section 3: "In this application, there will be
		// only a single BFD session between two systems over a given
		// interface (logical or physical) for a particular protocol.
		// The BFD session must be bound to this interface. As such,
		// both sides of a session MUST take the "Active" role".
		if p.passive {
			return fmt.Errorf("profile %q sets passive, and RFC 5881 Section 3 requires both sides of a single-hop session to take the Active role", p.name)
		}
		return nil
	}
	// RFC 5883 Section 3: "Finally, the Echo function MUST NOT be used
	// over multiple hops."
	if p.echo != nil {
		return fmt.Errorf("profile %q enables echo, and RFC 5883 Section 3 forbids the Echo function over multiple hops", p.name)
	}
	return nil
}

// applyTo copies the profile's timers, role, authentication and echo
// interval into req, overwriting what the request carried.
func (p *profileConfig) applyTo(req *api.SessionRequest) {
	req.DesiredMinTxInterval = p.desiredMinTxUs
	req.RequiredMinRxInterval = p.requiredMinRxUs
	req.DetectMult = p.detectMult
	req.Passive = p.passive
	req.Auth = nil
	if p.auth != nil {
		req.Auth = &api.AuthSettings{
			Type:       p.auth.authType,
			KeyID:      p.auth.keyID,
			Secret:     p.auth.secret,
			Meticulous: p.auth.meticulous,
		}
	}
	req.DesiredMinEchoTxInterval = 0
	if p.echo != nil {
		req.DesiredMinEchoTxInterval = p.echo.desiredMinEchoTxUs
	}
}

// validate checks a parsed pluginConfig for post-parse constraints
// that cross profile/session boundaries: a pinned session whose profile
// its hop mode forbids is refused at load (profileConfig.permitsMode).
func (cfg *pluginConfig) validate() error {
	for _, s := range cfg.sessions {
		if s.profile == "" {
			continue
		}
		p, ok := cfg.profiles[s.profile]
		// refuse-by-default: guards permitsMode -- a dangling profile is refused at commit by the YANG leafref on the session's profile leaf, naming the profiles that exist; only a defined profile has a mode to judge
		if !ok {
			continue
		}
		// RFC 5881 Section 3, RFC 5883 Section 3.
		if err := p.permitsMode(s.mode); err != nil {
			return fmt.Errorf("bfd: %s-session %s: %w", s.mode, s.peer, err)
		}
	}
	return nil
}
