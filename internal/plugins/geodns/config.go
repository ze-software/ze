// Design: docs/architecture/dns/geodns.md -- geodns config parse + validation
// RFC: standards/rfc/short/rfc2181.md -- TTL bounds (section 8); standards/rfc/short/rfc2782.md -- SRV records

package geodns

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/dnsserver"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// maxTTL is the largest TTL permitted by RFC 2181 section 8 (2^31 - 1): the
// RFC 1035 TTL field is 32 bits but RFC 2181 narrows it to a 31-bit unsigned
// range so the sign bit is never set on the wire.
const maxTTL = 2147483647

const (
	defaultListenPort = 5300
	defaultTTLSeconds = 300
	maxNameservers    = 9
)

// The loopback addresses this resolver listens on when the operator names none.
const (
	loopbackIPv4 = "127.0.0.1"
	loopbackIPv6 = "::1"
)

// maxLabelOctets and maxNameOctets are the two bounds RFC 1035 section 3.1 puts
// on a domain name's wire form.
//
// A label is written as one length octet followed by that many octets, and the
// high two bits of the length octet are the compression-pointer marker, so six
// bits are left and a label cannot exceed 63 octets. A whole name, counting
// every label octet AND every length octet AND the zero octet of the root
// label, cannot exceed 255.
//
// Both are counted in WIRE octets, which is why the YANG `length "1..255"` on
// each name leaf does not cover them: that bound counts presentation
// characters, and the wire form of "a.b." is two octets longer than its text.
const (
	maxLabelOctets = 63
	maxNameOctets  = 255
)

// nameWireOctets returns the length of the fully-qualified name in the wire
// form of RFC 1035 section 3.1: one length octet plus its own octets per label,
// then the zero octet that terminates every name at the root.
func nameWireOctets(name string) int {
	n := 1 // the root label's zero length octet
	for label := range strings.SplitSeq(strings.TrimSuffix(name, "."), ".") {
		n += 1 + len(label)
	}
	return n
}

// checkName rejects a configured name whose wire form breaks either RFC 1035
// section 3.1 bound, naming what the value is for and what it was.
//
// Rejecting at config time is what keeps the failure visible. The packer
// refuses such a name at send time, and the harness discards that error, so an
// unchecked name reaching the answer path is a silent drop with no log, no
// metric and no SERVFAIL -- one query in the zone answers nothing, forever.
func checkName(what, name string) error {
	if name == "" {
		return nil
	}
	labels := strings.TrimSuffix(name, ".")
	if labels == "" {
		return nil // the root name: its one label is the terminating empty one
	}
	for label := range strings.SplitSeq(labels, ".") {
		// RFC 2181 Section 11: "The length of any one label is limited to
		// between 1 and 63 octets." An empty label inside a name is how
		// "www..t.example." would reach the wire, and no codec can pack it.
		if label == "" {
			return fmt.Errorf("geodns: %s %q has an empty label, each label is 1 to %d octets (RFC 2181 section 11)",
				what, name, maxLabelOctets)
		}
		if len(label) > maxLabelOctets {
			return fmt.Errorf("geodns: %s %q has a %d-octet label %q, max %d (RFC 1035 section 3.1)",
				what, name, len(label), label, maxLabelOctets)
		}
	}
	if n := nameWireOctets(name); n > maxNameOctets {
		return fmt.Errorf("geodns: %s %q is %d wire octets, max %d (RFC 1035 section 3.1)",
			what, name, n, maxNameOctets)
	}
	return nil
}

// checkGlueNames rejects a zone whose synthesized nameserver glue name breaks
// an RFC 1035 section 3.1 bound. appendNS builds one `ns<N>.<zone>` per zone per
// configured nameserver, so the longest is the last index, and it is four wire
// octets longer than the zone itself.
//
// The check has to run over the SYNTHESIZED name rather than the configured
// one. A 252-octet zone is a legal name, and every glue record Ze would answer
// with for it is not.
func checkGlueNames(zones []string, nameservers int) error {
	if nameservers < 1 {
		return nil
	}
	var tb textbuf.Buffer
	for _, z := range zones {
		glue := tb.Reset().Str("ns").Int(int64(nameservers)).Byte('.').Str(z).String()
		if err := checkName("synthesized nameserver glue name", glue); err != nil {
			return err
		}
	}
	return nil
}

// configValueTrue is the canonical boolean-true spelling in config leaf values.
const configValueTrue = "true"

// The client IP sources, each selecting where dnsserver.ClientIP reads the
// client from, and the SOA serial modes, each selecting how computeSerial
// numbers a generation. Both sets are declared here once and the words below
// are the words those two branch on.
// enumeration: gated by TestSerialModesMatchTheModel
const (
	clientIPSourceEDNS0           = "edns0"
	clientIPSourcePacket          = "packet"
	clientIPSourceEDNS0ThenPacket = "edns0-then-packet"

	serialModeAutoEpoch    = "auto-epoch"
	serialModeAutoDatetime = "auto-datetime"
	serialModeFixed        = "fixed"
)

const defaultClientIPSource = clientIPSourceEDNS0ThenPacket

// validClientIPSources and validSerialModes are the one place Go names each
// set. The enumerations at service/geodns/client-ip-source and
// service/geodns/soa/serial-mode in ze-geodns-conf.yang offer the same words to
// an operator, and TestClientIPSourcesMatchTheModel and
// TestSerialModesMatchTheModel hold the two sides together, because neither
// can be derived from the other (ai/rules/principles.md).
var validClientIPSources = map[string]bool{
	clientIPSourceEDNS0:           true,
	clientIPSourcePacket:          true,
	clientIPSourceEDNS0ThenPacket: true,
}

var validSerialModes = map[string]bool{
	serialModeAutoEpoch:    true,
	serialModeAutoDatetime: true,
	serialModeFixed:        true,
}

// sortedWords answers the words a set holds, sorted, for a refusal that names
// what an operator may write.
func sortedWords(set map[string]bool) []string {
	return slices.Sorted(maps.Keys(set))
}

// soaConfig holds the configurable SOA fields. Serial generation per SerialMode
// happens at reload (see resolver state), not here.
type soaConfig struct {
	MName      string
	Contact    string
	SerialMode string
	Serial     uint32
	Refresh    uint32
	Retry      uint32
	Expire     uint32
	Minimum    uint32
}

// hostSet is a named, reusable set of records keyed by fully-qualified host name.
type hostSet struct {
	Name  string
	Hosts map[string][]dnsRecord
}

// sourceEntry maps a client-IP prefix to a host-set name (longest prefix wins).
type sourceEntry struct {
	Prefix  netip.Prefix
	HostSet string
}

// listenerEndpoint is one bound UDP+TCP endpoint (ze zt:listener model).
type listenerEndpoint struct {
	IP   netip.Addr
	Port uint16
}

// geodnsConfig is the parsed, validated configuration.
type geodnsConfig struct {
	Enabled        bool
	DefaultTTL     uint32
	Listeners      []listenerEndpoint
	Access         *geodnsAccess
	ClientIPSource string
	Zones          []string
	Nameservers    []netip.Addr
	SOA            soaConfig
	HostSets       map[string]*hostSet
	Sources        []sourceEntry
	// Secure holds the optional DoT (RFC 7858) / DoH (RFC 8484) listener config;
	// both bind the configured listener IPs on their own ports and share the tls
	// cert material.
	Secure dnsserver.SecureConfig
}

// defaultConfig is what an absent section runs: disabled, with the YANG
// defaults and an unrestricted source access policy.
func defaultConfig() geodnsConfig {
	return geodnsConfig{
		Access:         defaultGeoDNSAccess(),
		DefaultTTL:     defaultTTLSeconds,
		ClientIPSource: defaultClientIPSource,
		HostSets:       map[string]*hostSet{},
		SOA:            soaConfig{Contact: "hostmaster", SerialMode: serialModeAutoEpoch, Refresh: 3600, Retry: 600, Expire: 300, Minimum: 300},
		Secure:         dnsserver.DefaultSecureConfig(),
	}
}

// parseConfig reads a single combined JSON snapshot (used by doctor and unit
// tests). A running plugin receives service and policy as separate sections in
// parseGeoDNSSections.
func parseConfig(data string) (geodnsConfig, error) {
	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return defaultConfig(), fmt.Errorf("geodns config: unmarshal: %w", err)
	}
	return parseGeoDNS(root, policygroup.FromSection(configvalue.Section(policy.RootName, root)))
}

// parseGeoDNS validates every field of service.geodns against groups. An
// empty/missing service.geodns container yields defaultConfig (disabled).
func parseGeoDNS(root map[string]any, groups policygroup.Lookup) (geodnsConfig, error) {
	cfg := defaultConfig()
	svc, ok := asMap(root, configRootService)
	if !ok {
		return cfg, nil
	}
	g, ok := asMap(svc, "geodns")
	if !ok {
		return cfg, nil
	}

	if v, ok := asString(g, "enabled"); ok {
		cfg.Enabled = v == configValueTrue
	}

	// tls (DoT) + doh (DoH) listener config: shared parse, native-mirror port
	// validation. Defaults seeded above via DefaultSecureConfig. It runs before
	// the cleartext listeners, which must keep off the DoT port it reads.
	if err := dnsserver.ParseSecureLeaves(g, &cfg.Secure, "geodns"); err != nil {
		return cfg, err
	}

	listeners, err := parseListeners(g, cfg.Secure)
	if err != nil {
		return cfg, err
	}
	cfg.Listeners = listeners

	access, err := buildGeoDNSAccess(g, groups)
	if err != nil {
		return cfg, err
	}
	cfg.Access = access

	if v, ok := asString(g, "default-ttl"); ok {
		ttl, err := parseTTL(v)
		if err != nil {
			return cfg, fmt.Errorf("geodns: default-ttl: %w", err)
		}
		// A per-record TTL may be 0 (RFC 2181 section 8), but the daemon default
		// must be >= 1 so an unspecified host TTL is never zero (matches the
		// reference daemon).
		if ttl < 1 {
			return cfg, fmt.Errorf("geodns: default-ttl must be 1..%d, 0 is not allowed for the default", maxTTL)
		}
		cfg.DefaultTTL = ttl
	}

	if v, ok := asString(g, "client-ip-source"); ok {
		if !validClientIPSources[v] {
			return cfg, fmt.Errorf("geodns: client-ip-source %q invalid (%s)", v, strings.Join(sortedWords(validClientIPSources), "|"))
		}
		cfg.ClientIPSource = v
	}

	for _, z := range asStringList(g, "zone") {
		z := fqdn(z)
		if err := checkName("zone", z); err != nil {
			return cfg, err
		}
		cfg.Zones = append(cfg.Zones, z)
	}

	ns, err := parseAddrList(g, "nameserver", true)
	if err != nil {
		return cfg, err
	}
	if len(ns) > maxNameservers {
		return cfg, fmt.Errorf("geodns: %d nameserver entries, max %d", len(ns), maxNameservers)
	}
	cfg.Nameservers = ns

	// The glue names are synthesized, never configured, so a zone that fits the
	// bound on its own can still produce an `nsN.<zone>` that does not. appendNS
	// builds these at answer time from exactly these two lists.
	if err := checkGlueNames(cfg.Zones, len(ns)); err != nil {
		return cfg, err
	}

	if soaMap, ok := asMap(g, "soa"); ok {
		if err := parseSOA(soaMap, &cfg.SOA); err != nil {
			return cfg, err
		}
	}

	if hsMap, ok := asMap(g, "host-set"); ok {
		names := sortedKeys(hsMap)
		for _, name := range names {
			hm, ok := hsMap[name].(map[string]any)
			if !ok {
				continue
			}
			hs, err := parseHostSet(name, hm, cfg.Zones, cfg.DefaultTTL)
			if err != nil {
				return cfg, err
			}
			cfg.HostSets[name] = hs
		}
	}

	// RFC 2782 "Target": every SRV target geodns answers for has an address.
	if err := checkSRVTargets(cfg); err != nil {
		return cfg, err
	}

	if srcMap, ok := asMap(g, "source"); ok {
		prefixes := sortedKeys(srcMap)
		for _, pfx := range prefixes {
			sm, ok := srcMap[pfx].(map[string]any)
			if !ok {
				continue
			}
			prefix, err := netip.ParsePrefix(pfx)
			if err != nil {
				return cfg, fmt.Errorf("geodns: source prefix %q invalid: %w", pfx, err)
			}
			setName, _ := asString(sm, "host-set")
			if setName == "" {
				return cfg, fmt.Errorf("geodns: source %q has no host-set", pfx)
			}
			// The YANG leafref on source/host-set (ze-geodns-conf.yang) refuses a
			// set no host-set entry declares before this parse runs.
			cfg.Sources = append(cfg.Sources, sourceEntry{Prefix: prefix.Masked(), HostSet: setName})
		}
	}

	return cfg, nil
}

func parseSOA(m map[string]any, soa *soaConfig) error {
	if v, ok := asString(m, "mname"); ok {
		soa.MName = fqdn(v)
		if err := checkName("soa mname", soa.MName); err != nil {
			return err
		}
	}
	if v, ok := asString(m, "contact"); ok {
		soa.Contact = v
	}
	if v, ok := asString(m, "serial-mode"); ok {
		if !validSerialModes[v] {
			return fmt.Errorf("geodns: soa serial-mode %q invalid (%s)", v, strings.Join(sortedWords(validSerialModes), "|"))
		}
		soa.SerialMode = v
	}
	for _, f := range []struct {
		key string
		dst *uint32
	}{
		{"serial", &soa.Serial}, {"refresh", &soa.Refresh}, {"retry", &soa.Retry},
		{"expire", &soa.Expire}, {"minimum", &soa.Minimum},
	} {
		if v, ok := asString(m, f.key); ok {
			n, err := strconv.ParseUint(v, 10, 32)
			if err != nil {
				return fmt.Errorf("geodns: soa %s %q invalid: %w", f.key, v, err)
			}
			*f.dst = uint32(n)
		}
	}
	// MINIMUM is a TTL and the other four fields are not: buildSOA stamps it as
	// the SOA record's own TTL and as its MINTTL, so RFC 1035 section 2.3.4's
	// TTL size limit binds it. SERIAL is 32-bit serial arithmetic (RFC 1982) and
	// REFRESH, RETRY and EXPIRE are 32-bit time intervals, none of which that
	// limit reaches.
	if soa.Minimum > maxTTL {
		return fmt.Errorf("geodns: soa minimum %d out of range, must be 0..%d", soa.Minimum, maxTTL)
	}
	return nil
}

func parseHostSet(name string, m map[string]any, zones []string, defaultTTL uint32) (*hostSet, error) {
	hs := &hostSet{Name: name, Hosts: map[string][]dnsRecord{}}
	hostMap, ok := asMap(m, "host")
	if !ok {
		return hs, nil
	}
	for _, hn := range sortedKeys(hostMap) {
		hm, ok := hostMap[hn].(map[string]any)
		if !ok {
			continue
		}
		host := fqdn(hn)
		if err := checkName("host", host); err != nil {
			return nil, err
		}
		if !hasZoneSuffix(host, zones) {
			return nil, fmt.Errorf("geodns: host %q (set %q) is not in any configured zone", host, name)
		}
		recs, err := parseHost(host, hm, defaultTTL)
		if err != nil {
			return nil, fmt.Errorf("geodns: host-set %q: %w", name, err)
		}
		hs.Hosts[host] = recs
	}
	return hs, nil
}

func parseHost(host string, m map[string]any, defaultTTL uint32) ([]dnsRecord, error) {
	ttl := defaultTTL
	if v, ok := asString(m, "ttl"); ok {
		t, err := parseTTL(v)
		if err != nil {
			return nil, fmt.Errorf("host %q ttl: %w", host, err)
		}
		ttl = t
	}

	rtype, _ := asString(m, "type")
	rtype = strings.ToUpper(rtype)

	if rtype == "SRV" {
		rec, err := parseSRV(host, m, ttl)
		if err != nil {
			return nil, err
		}
		return []dnsRecord{rec}, nil
	}

	var recs []dnsRecord
	for _, a := range asStringList(m, "address") {
		addr, err := netip.ParseAddr(a)
		if err != nil {
			return nil, fmt.Errorf("host %q address %q is not a valid IP", host, a)
		}
		switch rtype {
		case "A":
			if !addr.Is4() {
				return nil, fmt.Errorf("host %q type A but address %q is not IPv4", host, a)
			}
		case "AAAA":
			if addr.Is4() {
				return nil, fmt.Errorf("host %q type AAAA but address %q is not IPv6", host, a)
			}
		case "":
			// auto-detect per address
		default:
			return nil, fmt.Errorf("host %q has unknown record type %q", host, rtype)
		}
		recs = append(recs, addrRecord(ttl, addr))
	}
	if len(recs) == 0 {
		return nil, fmt.Errorf("host %q has no address records", host)
	}
	return recs, nil
}

func parseSRV(host string, m map[string]any, ttl uint32) (dnsRecord, error) {
	srv, ok := asMap(m, "srv")
	if !ok {
		return dnsRecord{}, fmt.Errorf("host %q type SRV but no srv block", host)
	}
	var fields [3]uint16
	for i, key := range []string{"priority", "weight", "port"} {
		v, ok := asString(srv, key)
		if !ok {
			return dnsRecord{}, fmt.Errorf("host %q srv missing %s (need priority weight port target)", host, key)
		}
		n, err := strconv.ParseUint(v, 10, 16)
		if err != nil {
			return dnsRecord{}, fmt.Errorf("host %q srv %s %q is not a number in 0..65535", host, key, v)
		}
		fields[i] = uint16(n)
	}
	target, ok := asString(srv, "target")
	if !ok || target == "" {
		return dnsRecord{}, fmt.Errorf("host %q srv missing target (need priority weight port target)", host)
	}
	name := fqdn(target)
	if err := checkName("srv target", name); err != nil {
		return dnsRecord{}, err
	}
	return srvRecord(ttl, fields[0], fields[1], fields[2], name), nil
}

// checkSRVTargets refuses an SRV record whose target lies in a zone geodns
// serves and has no address record there.
//
// RFC 2782, "Target": "There MUST be one or more address records for this
// name, the name MUST NOT be an alias (in the sense of RFC 1034 or RFC 2181)."
//
// geodns answers every name inside its zones, so it is the server that has to
// hold the target's addresses. A client that drew the SRV record from one host
// set draws the target's addresses from the same host set, so the address
// record has to be in that set. The one exception is a synthesized
// ns<n>.<zone> name, whose A record every client gets. A target outside every
// served zone belongs to another zone's operator, and geodns cannot see it.
func checkSRVTargets(cfg geodnsConfig) error {
	for _, setName := range slices.Sorted(maps.Keys(cfg.HostSets)) {
		hosts := cfg.HostSets[setName].Hosts
		for _, host := range slices.Sorted(maps.Keys(hosts)) {
			for _, rec := range hosts[host] {
				if rec.Kind != kindSRV {
					continue
				}
				if srvTargetResolves(cfg, hosts, rec.Target) {
					continue
				}
				return fmt.Errorf("geodns: host-set %q host %q: srv target %q has no address record in host-set %q; "+
					"RFC 2782 requires one for an SRV target, and geodns answers that name; "+
					"add host %q with an address to host-set %q, or point the target at a name that has one",
					setName, host, rec.Target, setName, rec.Target, setName)
			}
		}
	}
	return nil
}

// srvTargetResolves reports whether a client that drew an SRV record from the
// host set holding hosts finds an address record for target: target lies
// outside every served zone, is a synthesized ns<n>.<zone> glue name, or is a
// host of the same set with an A or AAAA record.
func srvTargetResolves(cfg geodnsConfig, hosts map[string][]dnsRecord, target string) bool {
	zone := matchZone(target, cfg.Zones)
	if zone == "" {
		return true
	}
	if nsID(target, zone, cfg.Nameservers) > 0 {
		return true
	}
	for _, rec := range hosts[target] {
		if rec.Kind != kindSRV {
			return true
		}
	}
	return false
}

// parseTTL parses a decimal TTL and bounds it to RFC 2181 section 8 (0..maxTTL).
func parseTTL(v string) (uint32, error) {
	n, err := strconv.ParseUint(v, 10, 32)
	if err != nil || n > maxTTL {
		return 0, fmt.Errorf("ttl %q out of range, must be 0..%d", v, maxTTL)
	}
	return uint32(n), nil
}

// fqdn lower-cases and adds a trailing dot.
func fqdn(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return s
	}
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}

// hasZoneSuffix reports whether host falls inside one of the configured zones.
// It runs the same label-aware test the answer path runs (inZone), so a host
// the parser accepts is a host matchZone can later place: a character-suffix
// test here would accept "evilexample.com." under the zone "example.com." and
// leave it permanently unanswerable.
func hasZoneSuffix(host string, zones []string) bool {
	for _, z := range zones {
		if z != "" && inZone(host, z) {
			return true
		}
	}
	return false
}

func asMap(m map[string]any, key string) (map[string]any, bool) {
	v, ok := m[key].(map[string]any)
	return v, ok
}

func asString(m map[string]any, key string) (string, bool) {
	v, ok := m[key].(string)
	return v, ok
}

// asStringList reads a leaf-list, which arrives as a JSON array of strings or a
// single string.
func asStringList(m map[string]any, key string) []string {
	switch v := m[key].(type) {
	case []any:
		var out []string
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		if v != "" {
			return []string{v}
		}
	}
	return nil
}

// parseAddrList reads a leaf-list of IP addresses; v4Only rejects IPv6.
func parseAddrList(m map[string]any, key string, v4Only bool) ([]netip.Addr, error) {
	var out []netip.Addr
	for _, s := range asStringList(m, key) {
		addr, err := netip.ParseAddr(s)
		if err != nil {
			return nil, fmt.Errorf("geodns: %s %q is not a valid IP", key, s)
		}
		if v4Only && !addr.Is4() {
			return nil, fmt.Errorf("geodns: %s %q must be IPv4", key, s)
		}
		out = append(out, addr)
	}
	return out, nil
}

// parseListeners reads the listener list (keyed by name, each with ip + port).
// When no entry is configured it defaults to 127.0.0.1:5300 and ::1:5300. A
// per-listener port of 0 is rejected (a DNS server needs a fixed port even
// though the zt:listener type permits 0 for OS-assigned). A port of 853, or the
// DoT listen-port while DoT is enabled, is refused: the listener speaks
// cleartext DNS (RFC 7858 Section 3.1). The default 5300 is neither, unless the
// operator set the DoT listen-port to 5300, so the default list is checked too.
func parseListeners(g map[string]any, secure dnsserver.SecureConfig) ([]listenerEndpoint, error) {
	lm, ok := asMap(g, "listener")
	if !ok || len(lm) == 0 {
		// RFC 7858 Section 3.1
		if err := dnsserver.RefuseCleartextOnConfiguredDoTPort("geodns", "(default)", defaultListenPort, secure); err != nil {
			return nil, err
		}
		return []listenerEndpoint{
			{IP: netip.MustParseAddr(loopbackIPv4), Port: defaultListenPort},
			{IP: netip.MustParseAddr(loopbackIPv6), Port: defaultListenPort},
		}, nil
	}
	var out []listenerEndpoint
	for _, name := range sortedKeys(lm) {
		em, ok := lm[name].(map[string]any)
		if !ok {
			continue
		}
		ipStr, _ := asString(em, "ip")
		if ipStr == "" {
			ipStr = loopbackIPv4
		}
		ip, err := netip.ParseAddr(ipStr)
		if err != nil {
			return nil, fmt.Errorf("geodns: listener %q ip %q is not a valid IP", name, ipStr)
		}
		port := uint16(defaultListenPort)
		if ps, ok := asString(em, "port"); ok {
			p, perr := strconv.ParseUint(ps, 10, 16)
			if perr != nil || p == 0 {
				return nil, fmt.Errorf("geodns: listener %q port %q invalid, must be 1..65535", name, ps)
			}
			port = uint16(p)
		}
		// RFC 7858 Section 3.1: a geodns listener answers cleartext DNS, so
		// none may sit on port 853, nor on the port the DoT listener binds.
		if err := dnsserver.RefuseCleartextOnDoTPort("geodns: listener \""+name+"\"", port,
			"set service geodns listener "+name+" port 5300"); err != nil {
			return nil, err
		}
		if err := dnsserver.RefuseCleartextOnConfiguredDoTPort("geodns", name, port, secure); err != nil {
			return nil, err
		}
		out = append(out, listenerEndpoint{IP: ip, Port: port})
	}
	return out, nil
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
