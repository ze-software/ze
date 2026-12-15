// Design: docs/architecture/address-group-owner.md -- sourced address-group configuration parsing and identity
// Related: register.go -- registers url and dns member sources with policygroup
// Related: schedule.go -- interval precedence and refresh schedules

package addressgroup

import (
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// configRootSystem is the YANG root for system-wide address-group defaults.
	configRootSystem = "system"
	// configPathSystem is the owned nested config root for system defaults.
	configPathSystem = "system/address-group"

	// Source node names registered in policygroup.
	sourceKindURL = "url"
	sourceKindDNS = "dns"

	// YANG leaf names under policy/address-group and system/address-group.
	leafAddressGroup    = "address-group"
	leafRefreshInterval = "refresh-interval"
	leafRetryInterval   = "retry-interval"
	leafTTLFloor        = "ttl-floor"

	// Default and boundary intervals in seconds, matching ze-address-group-conf.yang.
	defaultRefreshInterval uint32 = 3600
	minRefreshInterval     uint32 = 60
	maxRefreshIntervalSec  uint32 = 604800

	defaultRetryInterval uint32 = 60
	minRetryInterval     uint32 = 10
	maxRetryIntervalSec  uint32 = 86400

	defaultTTLFloor uint32 = 60
	minTTLFloor     uint32 = 1
	maxTTLFloor     uint32 = 86400

	maxURLLength     = 2048
	maxDNSNameLength = 253
)

// ownerConfig holds the parsed running configuration for the address-group
// owner plugin: system-wide default intervals and every configured URL- or
// DNS-sourced policy address-group.
type ownerConfig struct {
	systemRefresh uint32
	systemRetry   uint32
	groups        []groupConfig
}

// groupConfig is one URL- or DNS-sourced policy address-group definition.
type groupConfig struct {
	Name            string
	Source          policygroup.SourceIdentity
	RefreshInterval uint32 // 0 means inherit systemRefresh (or defaultRefreshInterval)
	RetryInterval   uint32 // 0 means inherit systemRetry (or defaultRetryInterval)
	TTLFloor        uint32 // DNS only; 0 defaults to defaultTTLFloor
	DNSNames        []string
	URL             string
}

// defaultOwnerConfig returns an empty configuration with the schema defaults.
func defaultOwnerConfig() ownerConfig {
	return ownerConfig{
		systemRefresh: defaultRefreshInterval,
		systemRetry:   defaultRetryInterval,
	}
}

// effectiveRefresh returns the effective refresh interval for g in c.
// Precedence: group refresh-interval -> system address-group refresh-interval -> 3600s.
func (c ownerConfig) effectiveRefresh(g groupConfig) time.Duration {
	if g.RefreshInterval > 0 {
		return time.Duration(g.RefreshInterval) * time.Second
	}
	if c.systemRefresh > 0 {
		return time.Duration(c.systemRefresh) * time.Second
	}
	return time.Duration(defaultRefreshInterval) * time.Second
}

// effectiveRetry returns the effective initial retry interval for g in c.
// Precedence: group retry-interval -> system address-group retry-interval -> 60s.
func (c ownerConfig) effectiveRetry(g groupConfig) time.Duration {
	if g.RetryInterval > 0 {
		return time.Duration(g.RetryInterval) * time.Second
	}
	if c.systemRetry > 0 {
		return time.Duration(c.systemRetry) * time.Second
	}
	return time.Duration(defaultRetryInterval) * time.Second
}

// effectiveTTLFloor returns the effective DNS TTL floor in seconds for g.
func (g groupConfig) effectiveTTLFloor() uint32 {
	if g.TTLFloor > 0 {
		return g.TTLFloor
	}
	return defaultTTLFloor
}

// groupByName returns the configured sourced group with name, or false.
func (c ownerConfig) groupByName(name string) (groupConfig, bool) {
	for _, g := range c.groups {
		if g.Name == name {
			return g, true
		}
	}
	return groupConfig{}, false
}

// groupNames returns a sorted slice of all configured sourced group names.
func (c ownerConfig) groupNames() []string {
	out := make([]string, len(c.groups))
	for i, g := range c.groups {
		out[i] = g.Name
	}
	return out
}

// equal reports whether c and other describe the exact same system defaults
// and sourced groups.
func (c ownerConfig) equal(other ownerConfig) bool {
	if c.systemRefresh != other.systemRefresh {
		return false
	}
	if c.systemRetry != other.systemRetry {
		return false
	}
	if len(c.groups) != len(other.groups) {
		return false
	}
	for i := range c.groups {
		if !c.groups[i].equal(other.groups[i]) {
			return false
		}
	}
	return true
}

func (g groupConfig) equal(other groupConfig) bool {
	if g.Name != other.Name {
		return false
	}
	if !g.Source.Equal(other.Source) {
		return false
	}
	if g.RefreshInterval != other.RefreshInterval {
		return false
	}
	if g.RetryInterval != other.RetryInterval {
		return false
	}
	if g.TTLFloor != other.TTLFloor {
		return false
	}
	if g.URL != other.URL {
		return false
	}
	return slices.Equal(g.DNSNames, other.DNSNames)
}

// parseOwnerConfig parses the system and policy sections delivered to the
// address-group plugin. It validates all sourced address-group entries and
// skips static cidr-only or empty placeholder groups.
func parseOwnerConfig(sections []rpc.ConfigSection) (ownerConfig, error) {
	cfg := defaultOwnerConfig()
	var policyMap map[string]any
	var systemMap map[string]any

	for _, sec := range sections {
		if sec.Data == "" {
			continue
		}
		var raw map[string]any
		if err := json.Unmarshal([]byte(sec.Data), &raw); err != nil {
			var tb textbuf.Buffer
			return ownerConfig{}, opererr.Wrap(err,
				tb.Str("address-group: failed to decode ").Str(sec.Root).Str(" configuration section").String(),
				"The delivered configuration JSON could not be parsed.",
				"ze config validate",
			)
		}
		switch sec.Root {
		case configRootSystem:
			if unwrapped := configvalue.Section(configRootSystem, raw); unwrapped != nil {
				systemMap = unwrapped
			} else {
				systemMap = raw
			}
		case configPathSystem:
			if unwrapped := configvalue.Section(configPathSystem, raw); unwrapped != nil {
				systemMap = map[string]any{leafAddressGroup: unwrapped}
			} else if unwrapped := configvalue.Section(configRootSystem, raw); unwrapped != nil {
				systemMap = unwrapped
			} else {
				systemMap = map[string]any{leafAddressGroup: raw}
			}
		case policy.RootName:
			if unwrapped := configvalue.Section(policy.RootName, raw); unwrapped != nil {
				policyMap = unwrapped
			} else {
				policyMap = raw
			}
		}
	}

	if err := parseSystemDefaults(&cfg, systemMap); err != nil {
		return ownerConfig{}, err
	}
	if err := parsePolicyGroups(&cfg, policyMap); err != nil {
		return ownerConfig{}, err
	}
	return cfg, nil
}

// parseSystemDefaults reads system address-group refresh-interval and
// retry-interval into cfg.
func parseSystemDefaults(cfg *ownerConfig, systemMap map[string]any) error {
	if systemMap == nil {
		return nil
	}
	agRaw, ok := systemMap[leafAddressGroup]
	// refuse-by-default: guards parseOwnerConfig -- omitted system address-group container inherits schema defaults
	if !ok {
		return nil
	}
	agMap, ok := agRaw.(map[string]any)
	// refuse-by-default: guards parseOwnerConfig -- non-map system address-group inherits schema defaults
	if !ok {
		return nil
	}
	if raw, present := agMap[leafRefreshInterval]; present {
		val, err := parseUint32Range(raw, minRefreshInterval, maxRefreshIntervalSec,
			"system address-group refresh-interval", "set system address-group refresh-interval 3600")
		if err != nil {
			return err
		}
		cfg.systemRefresh = val
	}
	if raw, present := agMap[leafRetryInterval]; present {
		val, err := parseUint32Range(raw, minRetryInterval, maxRetryIntervalSec,
			"system address-group retry-interval", "set system address-group retry-interval 60")
		if err != nil {
			return err
		}
		cfg.systemRetry = val
	}
	return nil
}

// parsePolicyGroups extracts all URL- and DNS-sourced groups from policyMap.
func parsePolicyGroups(cfg *ownerConfig, policyMap map[string]any) error {
	if policyMap == nil {
		return nil
	}
	groupsRaw, ok := policyMap[leafAddressGroup]
	// refuse-by-default: guards parseOwnerConfig -- omitted policy address-group map means no sourced groups configured
	if !ok {
		return nil
	}
	groupsMap, ok := groupsRaw.(map[string]any)
	// refuse-by-default: guards parseOwnerConfig -- non-map policy address-group means no sourced groups configured
	if !ok {
		return nil
	}
	names := make([]string, 0, len(groupsMap))
	for name := range groupsMap {
		names = append(names, name)
	}
	slices.Sort(names)

	for _, name := range names {
		entryMap, ok := groupsMap[name].(map[string]any)
		if !ok {
			continue
		}
		sourceNode, sourced, err := policygroup.IsSourced(name, entryMap)
		if err != nil {
			return err
		}
		if !sourced {
			continue
		}
		switch sourceNode {
		case sourceKindURL:
			g, err := parseURLGroup(name, entryMap)
			if err != nil {
				return err
			}
			cfg.groups = append(cfg.groups, g)
		case sourceKindDNS:
			g, err := parseDNSGroup(name, entryMap)
			if err != nil {
				return err
			}
			cfg.groups = append(cfg.groups, g)
		}
	}
	return nil
}

// extractSourcedGroupsFromTree parses all URL- and DNS-sourced groups from a
// full daemon active config map (used by daemon-side completion and doctor).
func extractSourcedGroupsFromTree(tree map[string]any) (ownerConfig, error) {
	cfg := defaultOwnerConfig()
	if tree == nil {
		return cfg, nil
	}
	if sysRaw, ok := tree[configRootSystem].(map[string]any); ok {
		if err := parseSystemDefaults(&cfg, sysRaw); err != nil {
			return ownerConfig{}, err
		}
	}
	if polRaw, ok := tree[policy.RootName].(map[string]any); ok {
		if err := parsePolicyGroups(&cfg, polRaw); err != nil {
			return ownerConfig{}, err
		}
	}
	return cfg, nil
}

func parseURLGroup(name string, entry map[string]any) (groupConfig, error) {
	id, err := urlSourceIdentity(entry)
	if err != nil {
		return groupConfig{}, err
	}
	g := groupConfig{
		Name:   name,
		Source: id,
		URL:    id.URL,
	}
	if raw, present := entry[leafRefreshInterval]; present {
		var pathBuf, fixBuf textbuf.Buffer
		path := pathBuf.Str("policy address-group ").Str(name).Str(" refresh-interval").String()
		fix := fixBuf.Str("set policy address-group ").Str(name).Str(" refresh-interval 3600").String()
		val, err := parseUint32Range(raw, minRefreshInterval, maxRefreshIntervalSec, path, fix)
		if err != nil {
			return groupConfig{}, err
		}
		g.RefreshInterval = val
	}
	if raw, present := entry[leafRetryInterval]; present {
		var pathBuf, fixBuf textbuf.Buffer
		path := pathBuf.Str("policy address-group ").Str(name).Str(" retry-interval").String()
		fix := fixBuf.Str("set policy address-group ").Str(name).Str(" retry-interval 60").String()
		val, err := parseUint32Range(raw, minRetryInterval, maxRetryIntervalSec, path, fix)
		if err != nil {
			return groupConfig{}, err
		}
		g.RetryInterval = val
	}
	return g, nil
}

func parseDNSGroup(name string, entry map[string]any) (groupConfig, error) {
	id, err := dnsSourceIdentity(entry)
	if err != nil {
		return groupConfig{}, err
	}
	g := groupConfig{
		Name:     name,
		Source:   id,
		DNSNames: id.DNSNames,
		TTLFloor: defaultTTLFloor,
	}
	if raw, present := entry[leafTTLFloor]; present {
		var pathBuf, fixBuf textbuf.Buffer
		path := pathBuf.Str("policy address-group ").Str(name).Str(" ttl-floor").String()
		fix := fixBuf.Str("set policy address-group ").Str(name).Str(" ttl-floor 60").String()
		val, err := parseUint32Range(raw, minTTLFloor, maxTTLFloor, path, fix)
		if err != nil {
			return groupConfig{}, err
		}
		g.TTLFloor = val
	}
	return g, nil
}

// validateURL checks that rawURL is an absolute HTTP or HTTPS URL with a host,
// within length bounds, and carrying no userinfo credentials. Loopback and
// private/local addresses are permitted for operator mirrors and test fixtures.
func validateURL(rawURL string) error {
	if rawURL == "" {
		return opererr.New(
			"address-group url is empty",
			"A URL-sourced address group requires an absolute http:// or https:// URL.",
			"set policy address-group <name> url https://lists.example.net/list.txt",
		)
	}
	if len(rawURL) > maxURLLength {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str("address-group url exceeds ").Int(maxURLLength).Str(" bytes").String(),
			"Configured URLs are bounded to 2048 bytes.",
			"use a shorter http:// or https:// URL",
		)
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return opererr.Wrap(err,
			"address-group url is not a valid URL",
			"A URL-sourced address group requires a well-formed absolute http:// or https:// URL.",
			"set policy address-group <name> url https://lists.example.net/list.txt",
		)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		var tb textbuf.Buffer
		return opererr.New(
			tb.Str("address-group url scheme ").Quoted(parsed.Scheme).Str(" is not supported").String(),
			"Only http:// and https:// URLs are supported for address-group downloads.",
			"set policy address-group <name> url https://lists.example.net/list.txt",
		)
	}
	if parsed.Host == "" {
		return opererr.New(
			"address-group url is missing a host",
			"A URL-sourced address group requires an absolute URL with a hostname or IP address.",
			"set policy address-group <name> url https://lists.example.net/list.txt",
		)
	}
	if parsed.User != nil {
		return opererr.New(
			"address-group url must not contain userinfo credentials",
			"Embedded username or password credentials in URLs are refused to prevent credential leakage.",
			"remove user:password@ from the address-group url",
		)
	}
	return nil
}

// urlSourceIdentity extracts and validates the SourceIdentity for a URL group.
func urlSourceIdentity(group map[string]any) (policygroup.SourceIdentity, error) {
	raw, ok := group[sourceKindURL].(string)
	if !ok {
		return policygroup.SourceIdentity{}, opererr.New(
			"address-group url must be a string",
			"The url leaf carries a single http:// or https:// URL.",
			"set policy address-group <name> url https://lists.example.net/list.txt",
		)
	}
	if err := validateURL(raw); err != nil {
		return policygroup.SourceIdentity{}, err
	}
	return policygroup.SourceIdentity{
		Kind: sourceKindURL,
		URL:  raw,
	}, nil
}

// dnsSourceIdentity extracts and normalizes the SourceIdentity for a DNS group.
func dnsSourceIdentity(group map[string]any) (policygroup.SourceIdentity, error) {
	raw, ok := group[sourceKindDNS]
	if !ok {
		return policygroup.SourceIdentity{}, opererr.New(
			"address-group dns list is missing",
			"A DNS-sourced address group requires at least one DNS name.",
			"set policy address-group <name> dns [ example.net ]",
		)
	}
	names, err := normalizeDNSNames(configvalue.LeafList(raw))
	if err != nil {
		return policygroup.SourceIdentity{}, err
	}
	return policygroup.SourceIdentity{
		Kind:     sourceKindDNS,
		DNSNames: names,
	}, nil
}

// normalizeDNSNames validates, lowercases, strips trailing dots, sorts, and
// deduplicates configured DNS names.
func normalizeDNSNames(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, opererr.New(
			"address-group dns list is empty",
			"A DNS-sourced address group requires at least one valid DNS name.",
			"set policy address-group <name> dns [ example.net ]",
		)
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		trimmed := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(entry)), ".")
		if !validDNSName(trimmed) {
			var tb textbuf.Buffer
			return nil, opererr.New(
				tb.Str("address-group dns name ").Quoted(entry).Str(" is not a valid hostname").String(),
				"Each dns entry must be a valid DNS hostname of 1..253 ASCII label characters.",
				"delete the invalid dns entry and set a valid hostname",
			)
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	slices.Sort(out)
	return out, nil
}

func validDNSName(name string) bool {
	if name == "" {
		return false
	}
	if len(name) > maxDNSNameLength {
		return false
	}
	for label := range strings.SplitSeq(name, ".") {
		if label == "" {
			return false
		}
		if len(label) > 63 {
			return false
		}
		if label[0] == '-' {
			return false
		}
		if label[len(label)-1] == '-' {
			return false
		}
		for i := range len(label) {
			c := label[i]
			if c >= 'a' && c <= 'z' {
				continue
			}
			if c >= '0' && c <= '9' {
				continue
			}
			if c == '-' {
				continue
			}
			return false
		}
	}
	return true
}

func parseUint32Range(raw any, lo, hi uint32, field, fix string) (uint32, error) {
	var parsed uint64
	switch v := raw.(type) {
	case string:
		n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 32)
		if err != nil {
			return 0, outOfRangeError(field, lo, hi, fix)
		}
		parsed = n
	case float64:
		if v < 0 {
			return 0, outOfRangeError(field, lo, hi, fix)
		}
		if v > float64(hi) {
			return 0, outOfRangeError(field, lo, hi, fix)
		}
		if v != float64(uint64(v)) {
			return 0, outOfRangeError(field, lo, hi, fix)
		}
		parsed = uint64(v)
	case int:
		if v < 0 {
			return 0, outOfRangeError(field, lo, hi, fix)
		}
		parsed = uint64(v)
	case int64:
		if v < 0 {
			return 0, outOfRangeError(field, lo, hi, fix)
		}
		parsed = uint64(v)
	case uint32:
		parsed = uint64(v)
	case uint64:
		parsed = v
	case json.Number:
		n, err := v.Int64()
		if err != nil {
			return 0, outOfRangeError(field, lo, hi, fix)
		}
		if n < 0 {
			return 0, outOfRangeError(field, lo, hi, fix)
		}
		parsed = uint64(n)
	default:
		return 0, outOfRangeError(field, lo, hi, fix)
	}
	if parsed < uint64(lo) {
		return 0, outOfRangeError(field, lo, hi, fix)
	}
	if parsed > uint64(hi) {
		return 0, outOfRangeError(field, lo, hi, fix)
	}
	return uint32(parsed), nil
}

func outOfRangeError(field string, lo, hi uint32, fix string) error {
	var prob, why textbuf.Buffer
	prob.Str(field).Str(" is out of range")
	why.Str("Valid values are ").Int(int64(lo)).Str("..").Int(int64(hi)).Str(" seconds.")
	return opererr.New(prob.String(), why.String(), fix)
}
