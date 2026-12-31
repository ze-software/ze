// Design: docs/architecture/address-group-owner.md -- sourced address-group configuration parsing and identity
// Related: register.go -- registers url, dns, and country member sources with policygroup
// Related: schedule.go -- interval precedence and refresh schedules

package addressgroup

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// configRootSystem is the YANG root for system-wide address-group defaults.
	configRootSystem = "system"
	// configPathSystem is the owned nested config root for system defaults.
	configPathSystem = "system/address-group"
	// configPathSystemRIR is the read-only nested config root for RIR delegation sources.
	configPathSystemRIR = "system/rir"

	// Source node names registered in policygroup.
	sourceKindURL     = "url"
	sourceKindDNS     = "dns"
	sourceKindCountry = "country"

	// YANG leaf names under policy/address-group, system/address-group, and system/rir.
	leafAddressGroup           = "address-group"
	leafCountryRefreshInterval = "country-refresh-interval"
	leafRefreshInterval        = "refresh-interval"
	leafRetryInterval          = "retry-interval"
	leafTTLFloor               = "ttl-floor"
	leafRIR                    = "rir"
	leafDelegationSource       = "delegation-source"
	leafFile                   = "file"
	leafVerifyMD5              = "verify-md5"
	leafSourceAddress          = "source-address"

	// Default and boundary intervals in seconds, matching ze-address-group-conf.yang.
	defaultRefreshInterval        uint32 = 3600
	defaultCountryRefreshInterval uint32 = 86400
	minRefreshInterval            uint32 = 60
	maxRefreshIntervalSec         uint32 = 604800

	defaultRetryInterval uint32 = 60
	minRetryInterval     uint32 = 10
	maxRetryIntervalSec  uint32 = 86400

	defaultTTLFloor uint32 = 60
	minTTLFloor     uint32 = 1
	maxTTLFloor     uint32 = 86400

	maxURLLength     = 2048
	maxDNSNameLength = 253
)

// rirSourceSpec describes the resolved download or local-import source for one
// Regional Internet Registry (one of irr.RegistryTokens).
type rirSourceSpec struct {
	Registry      string
	URL           string
	File          string
	VerifyMD5     bool
	SourceAddress network.SourceAddress
	SourceRaw     string
	SourceErr     error
}

func (s rirSourceSpec) configured() bool {
	return s.URL != "" || s.File != ""
}

func (s rirSourceSpec) usable() bool {
	if s.File != "" {
		return true
	}
	if s.URL != "" {
		return s.SourceErr == nil
	}
	return false
}

func (s rirSourceSpec) redactedLocation() string {
	if s.File != "" {
		return "file:" + s.File
	}
	if s.URL == "" {
		return ""
	}
	return redact.URL(s.URL)
}

func (s rirSourceSpec) identityString() string {
	var tb textbuf.Buffer
	tb.Str(s.Registry).Byte('|')
	if s.File == "" {
		tb.Str("url=").Str(s.URL)
	} else {
		tb.Str("file=").Str(s.File)
	}
	tb.Str("|md5=")
	if s.VerifyMD5 {
		tb.Str("true")
	} else {
		tb.Str("false")
	}
	return tb.String()
}

// sourceDigest returns a 64-hex SHA-256 digest of identityString so persisted
// manifests compare exact source identity (including credentials or query
// parameters) without storing plaintext mirror credentials on disk.
func (s rirSourceSpec) sourceDigest() string {
	sum := sha256.Sum256([]byte(s.identityString()))
	return hex.EncodeToString(sum[:])
}

func (s rirSourceSpec) sameLocation(other rirSourceSpec) bool {
	if s.Registry != other.Registry {
		return false
	}
	if s.URL != other.URL {
		return false
	}
	if s.File != other.File {
		return false
	}
	return s.VerifyMD5 == other.VerifyMD5
}

func (s rirSourceSpec) equal(other rirSourceSpec) bool {
	if !s.sameLocation(other) {
		return false
	}
	if s.SourceAddress != other.SourceAddress {
		return false
	}
	if s.SourceRaw != other.SourceRaw {
		return false
	}
	if (s.SourceErr == nil) != (other.SourceErr == nil) {
		return false
	}
	if s.SourceErr != nil && s.SourceErr.Error() != other.SourceErr.Error() {
		return false
	}
	return true
}

// ownerConfig holds the parsed running configuration for the address-group
// owner plugin: system-wide default intervals, resolved RIR delegation sources,
// and every configured URL-, DNS-, or country-sourced policy address-group.
type ownerConfig struct {
	systemRefresh  uint32
	countryRefresh uint32
	systemRetry    uint32
	rirSources     map[string]rirSourceSpec
	groups         []groupConfig
}

// groupConfig is one URL-, DNS-, or country-sourced policy address-group definition.
type groupConfig struct {
	Name            string
	Source          policygroup.SourceIdentity
	RefreshInterval uint32 // 0 means inherit systemRefresh (or defaultRefreshInterval)
	RetryInterval   uint32 // 0 means inherit systemRetry (or defaultRetryInterval)
	TTLFloor        uint32 // DNS only; 0 defaults to defaultTTLFloor
	DNSNames        []string
	URL             string
	SourceAddress   network.SourceAddress
	SourceRaw       string
	SourceErr       error
	Countries       []string
}

// defaultOwnerConfig returns an empty configuration with the schema defaults
// and no built-in RIR delegation URLs.
func defaultOwnerConfig() ownerConfig {
	return ownerConfig{
		systemRefresh:  defaultRefreshInterval,
		countryRefresh: defaultCountryRefreshInterval,
		systemRetry:    defaultRetryInterval,
		rirSources:     emptyRIRSources(),
	}
}

func emptyRIRSources() map[string]rirSourceSpec {
	tokens := irr.RegistryTokens()
	out := make(map[string]rirSourceSpec, len(tokens))
	for _, token := range tokens {
		out[token] = rirSourceSpec{
			Registry:  token,
			VerifyMD5: true,
		}
	}
	return out
}

func (c ownerConfig) allRIRSourcesUsable() bool {
	for _, reg := range irr.RegistryTokens() {
		spec, ok := c.rirSources[reg]
		if !ok {
			return false
		}
		if !spec.usable() {
			return false
		}
	}
	return true
}

func (c ownerConfig) hasMissingRIRSources() bool {
	return !c.allRIRSourcesUsable()
}

func rirSourceDigests(sources map[string]rirSourceSpec) map[string]string {
	tokens := irr.RegistryTokens()
	out := make(map[string]string, len(tokens))
	for _, reg := range tokens {
		spec, ok := sources[reg]
		if !ok {
			continue
		}
		if !spec.configured() {
			continue
		}
		out[reg] = spec.sourceDigest()
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func missingRIRRegistries(sources map[string]rirSourceSpec) []string {
	var missing []string
	for _, reg := range irr.RegistryTokens() {
		spec, ok := sources[reg]
		if !ok || !spec.usable() {
			missing = append(missing, reg)
		}
	}
	return missing
}

func missingRegistriesFix(sources map[string]rirSourceSpec) string {
	missing := missingRIRRegistries(sources)
	var lines []string
	for _, reg := range missing {
		spec := sources[reg]
		if !spec.configured() {
			suggested := irr.SuggestedRIRDelegationURL(reg)
			var urlLine textbuf.Buffer
			urlLine.Str("set system rir delegation-source ").Str(reg).Str(" url ").Str(suggested)
			lines = append(lines, urlLine.String())
			if spec.SourceRaw == "" || spec.SourceErr != nil {
				var srcLine textbuf.Buffer
				srcLine.Str("set system rir delegation-source ").Str(reg).Str(" source-address auto")
				lines = append(lines, srcLine.String())
			}
			continue
		}
		if spec.URL != "" && spec.SourceErr != nil {
			var srcLine textbuf.Buffer
			srcLine.Str("set system rir delegation-source ").Str(reg).Str(" source-address auto")
			lines = append(lines, srcLine.String())
		}
	}
	return strings.Join(lines, "\n     ")
}

func joinRegistryNames(regs []string) string {
	switch len(regs) {
	case 0:
		return ""
	case 1:
		return regs[0]
	case 2:
		return regs[0] + " and " + regs[1]
	default:
		return strings.Join(regs[:len(regs)-1], ", ") + " and " + regs[len(regs)-1]
	}
}

func missingRegistriesError(groupName string, sources map[string]rirSourceSpec) error {
	missing := missingRIRRegistries(sources)
	pronoun := "them"
	if len(missing) == 1 {
		pronoun = "it"
	}
	var what textbuf.Buffer
	what.Str("policy address-group ").Str(groupName).Str(": country needs the files of ")
	what.Str(joinRegistryNames(missing)).Str(", and the configuration names no source for ").Str(pronoun)
	return opererr.New(
		what.String(),
		"Ze contacts no registry that the configuration does not name",
		missingRegistriesFix(sources),
	)
}

// verifyCountryGroupsHaveAllRIRSources is the whole-tree candidate verifier
// registered with config.RegisterCandidateVerifier. It runs at validate,
// commit, reload, restore, and doctor config-semantics (never at ze start) and
// refuses any active country address group unless all five RIR registries have
// an active usable source (url + valid source-address, or file).
func verifyCountryGroupsHaveAllRIRSources(_, candidate map[string]any) error {
	if candidate == nil {
		return nil
	}
	active := config.ActiveConfigMap(candidate)
	polRaw, ok := active[policy.RootName].(map[string]any)
	if !ok {
		return nil
	}
	groupsRaw, ok := polRaw[leafAddressGroup].(map[string]any)
	if !ok {
		return nil
	}
	var countryGroupNames []string
	for _, name := range slices.Sorted(maps.Keys(groupsRaw)) {
		entryMap, ok := groupsRaw[name].(map[string]any)
		if !ok {
			continue
		}
		if _, hasCountry := entryMap[sourceKindCountry]; hasCountry {
			countryGroupNames = append(countryGroupNames, name)
		}
	}
	if len(countryGroupNames) == 0 {
		return nil
	}

	var rirMap map[string]any
	if sysRaw, hasSys := active[configRootSystem].(map[string]any); hasSys {
		if r, hasRIR := sysRaw[leafRIR].(map[string]any); hasRIR {
			rirMap = r
		}
	}
	sources, err := resolveRIRSources(rirMap)
	if err != nil {
		return err
	}
	if len(missingRIRRegistries(sources)) == 0 {
		return nil
	}
	if len(countryGroupNames) == 1 {
		return missingRegistriesError(countryGroupNames[0], sources)
	}
	errs := make([]error, 0, len(countryGroupNames))
	for _, name := range countryGroupNames {
		errs = append(errs, missingRegistriesError(name, sources))
	}
	return errors.Join(errs...)
}

// effectiveCountryRefresh returns the refresh interval for RIR delegated feeds.
func (c ownerConfig) effectiveCountryRefresh() time.Duration {
	if c.countryRefresh > 0 {
		return time.Duration(c.countryRefresh) * time.Second
	}
	return time.Duration(defaultCountryRefreshInterval) * time.Second
}

// effectiveCountryRetry returns the initial retry interval after a failed RIR fetch.
func (c ownerConfig) effectiveCountryRetry() time.Duration {
	if c.systemRetry > 0 {
		return time.Duration(c.systemRetry) * time.Second
	}
	return time.Duration(defaultRetryInterval) * time.Second
}

// hasCountryGroups reports whether any country-sourced group is configured.
func (c ownerConfig) hasCountryGroups() bool {
	for i := range c.groups {
		if c.groups[i].Source.Kind == sourceKindCountry {
			return true
		}
	}
	return false
}

// countryGroups returns all configured country-sourced groups in sorted order.
func (c ownerConfig) countryGroups() []groupConfig {
	var out []groupConfig
	for i := range c.groups {
		if c.groups[i].Source.Kind == sourceKindCountry {
			out = append(out, c.groups[i])
		}
	}
	return out
}

// firstCountryGroupName returns the name of the first configured country group,
// or "<name>" when none is configured.
func (c ownerConfig) firstCountryGroupName() string {
	for i := range c.groups {
		if c.groups[i].Source.Kind == sourceKindCountry {
			return c.groups[i].Name
		}
	}
	return "<name>"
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
	for i := range c.groups {
		if c.groups[i].Name == name {
			return c.groups[i], true
		}
	}
	return groupConfig{}, false
}

// groupNames returns a sorted slice of all configured sourced group names.
func (c ownerConfig) groupNames() []string {
	out := make([]string, len(c.groups))
	for i := range c.groups {
		out[i] = c.groups[i].Name
	}
	return out
}

// equal reports whether c and other describe the exact same system defaults,
// RIR delegation sources, and sourced groups.
func (c ownerConfig) equal(other ownerConfig) bool {
	if c.systemRefresh != other.systemRefresh {
		return false
	}
	if c.countryRefresh != other.countryRefresh {
		return false
	}
	if c.systemRetry != other.systemRetry {
		return false
	}
	if !maps.EqualFunc(c.rirSources, other.rirSources, rirSourceSpec.equal) {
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
	if !policygroup.SameConfiguredSource(g.Source, other.Source) {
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
	if !g.sourceAddressEqual(other) {
		return false
	}
	if !slices.Equal(g.Countries, other.Countries) {
		return false
	}
	return slices.Equal(g.DNSNames, other.DNSNames)
}

func (g groupConfig) sourceAddressEqual(other groupConfig) bool {
	if g.SourceAddress != other.SourceAddress {
		return false
	}
	if g.SourceRaw != other.SourceRaw {
		return false
	}
	if (g.SourceErr == nil) != (other.SourceErr == nil) {
		return false
	}
	if g.SourceErr != nil && g.SourceErr.Error() != other.SourceErr.Error() {
		return false
	}
	return true
}

// parseOwnerConfig parses the system, system/rir, and policy sections delivered
// to the address-group plugin. It validates all sourced address-group entries
// and skips static cidr-only or empty placeholder groups.
func parseOwnerConfig(sections []rpc.ConfigSection) (ownerConfig, error) {
	cfg := defaultOwnerConfig()
	var policyMap map[string]any
	var systemMap map[string]any
	var rirMap map[string]any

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
			if rirRaw, ok := systemMap[leafRIR].(map[string]any); ok && rirMap == nil {
				rirMap = rirRaw
			}
		case configPathSystem:
			if unwrapped := configvalue.Section(configPathSystem, raw); unwrapped != nil {
				systemMap = map[string]any{leafAddressGroup: unwrapped}
			} else if unwrapped := configvalue.Section(configRootSystem, raw); unwrapped != nil {
				systemMap = unwrapped
			} else {
				systemMap = map[string]any{leafAddressGroup: raw}
			}
		case configPathSystemRIR:
			rirMap = extractRIRSection(raw)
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
	sources, err := resolveRIRSources(rirMap)
	if err != nil {
		return ownerConfig{}, err
	}
	cfg.rirSources = sources

	var extraSections map[string]map[string]any
	if rirMap != nil {
		extraSections = map[string]map[string]any{configPathSystemRIR: rirMap}
	}
	if err := parsePolicyGroups(&cfg, policyMap, extraSections); err != nil {
		return ownerConfig{}, err
	}
	return cfg, nil
}

// parseSystemDefaults reads system address-group refresh-interval,
// country-refresh-interval, and retry-interval into cfg.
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
	if raw, present := agMap[leafCountryRefreshInterval]; present {
		val, err := parseUint32Range(raw, minRefreshInterval, maxRefreshIntervalSec,
			"system address-group country-refresh-interval", "set system address-group country-refresh-interval 86400")
		if err != nil {
			return err
		}
		cfg.countryRefresh = val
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

// parsePolicyGroups extracts all URL-, DNS-, and country-sourced groups from policyMap.
func parsePolicyGroups(cfg *ownerConfig, policyMap map[string]any, extraSections map[string]map[string]any) error {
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
		case sourceKindCountry:
			g, err := parseCountryGroup(name, entryMap, extraSections)
			if err != nil {
				return err
			}
			cfg.groups = append(cfg.groups, g)
		}
	}
	return nil
}

// extractSourcedGroupsFromTree parses all URL-, DNS-, and country-sourced
// groups from a full daemon active config map (used by completion and doctor).
func extractSourcedGroupsFromTree(tree map[string]any) (ownerConfig, error) {
	cfg := defaultOwnerConfig()
	if tree == nil {
		return cfg, nil
	}
	var extraSections map[string]map[string]any
	if sysRaw, ok := tree[configRootSystem].(map[string]any); ok {
		if err := parseSystemDefaults(&cfg, sysRaw); err != nil {
			return ownerConfig{}, err
		}
		if rirRaw, hasRIR := sysRaw[leafRIR].(map[string]any); hasRIR {
			sources, err := resolveRIRSources(rirRaw)
			if err != nil {
				return ownerConfig{}, err
			}
			cfg.rirSources = sources
			extraSections = map[string]map[string]any{configPathSystemRIR: rirRaw}
		}
	}
	if polRaw, ok := tree[policy.RootName].(map[string]any); ok {
		if err := parsePolicyGroups(&cfg, polRaw, extraSections); err != nil {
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
	src, srcRaw, srcErr := parseURLSourceAddress(name, id.URL, entry)
	g := groupConfig{
		Name:          name,
		Source:        id,
		URL:           id.URL,
		SourceAddress: src,
		SourceRaw:     srcRaw,
		SourceErr:     srcErr,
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

func urlSourceTarget(node *config.Tree, _ string) string {
	raw, ok := node.Get(sourceKindURL)
	// refuse-by-default: guards config.RegisterSourceAddress -- groups without a url leaf have no remote host to check family against
	if !ok {
		return ""
	}
	return urlTargetHost(raw)
}

func urlTargetHost(rawURL string) string {
	if rawURL == "" {
		return ""
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return parsed.Hostname()
}

func urlSourceFix(name string) string {
	var tb textbuf.Buffer
	return tb.Str("set policy address-group ").Str(name).Str(" source-address auto").String()
}

// parseOutboundSourceAddress parses the source-address leaf of an outbound
// HTTP/HTTPS fetch entry (URL address-group or RIR delegation-source) without
// dropping the entry on missing, unspecified, listener, invalid, or
// family-mismatched values so startup keeps the entry defined while never
// starting a download.
func parseOutboundSourceAddress(cliPath, fix, rawURL string, entry map[string]any) (network.SourceAddress, string, error) {
	rawVal, present := entry[leafSourceAddress]
	if !present {
		return network.SourceAddress{}, "", opererr.New(
			cliPath+": source-address is not set",
			"Ze opens this connection, so the configuration states the address it sends from",
			fix,
		)
	}
	raw, ok := rawVal.(string)
	if !ok {
		return network.SourceAddress{}, "", opererr.New(
			cliPath+": source-address must be a string",
			"The source-address leaf accepts an IP address or auto.",
			fix+", or give an address of this router",
		)
	}
	if raw == "" {
		return network.SourceAddress{}, "", opererr.New(
			cliPath+": source-address is not set",
			"Ze opens this connection, so the configuration states the address it sends from",
			fix,
		)
	}
	src, err := network.ParseSourceAddress(raw)
	if err != nil {
		if errors.Is(err, network.ErrUnspecifiedSource) {
			return network.SourceAddress{}, raw, opererr.New(
				cliPath+": source-address "+raw+" is not an address Ze can send from",
				"it means any address, and the word for that is auto",
				fix+", or give an address of this router",
			)
		}
		return network.SourceAddress{}, raw, opererr.New(
			cliPath+": source-address "+raw+" is not a valid source address",
			err.Error(),
			fix+", or give an address of this router",
		)
	}
	if src.IsListener() {
		return network.SourceAddress{}, raw, opererr.New(
			cliPath+": source-address listener is not supported on this service",
			"this service binds no listener of its own to reuse as an outbound source address",
			fix+", or give an address of this router",
		)
	}
	target := urlTargetHost(rawURL)
	if err := network.CheckSourceFamily(src, target); err != nil {
		return network.SourceAddress{}, raw, opererr.New(
			cliPath+": "+err.Error(),
			"source-address and target must use the same IP address family",
			fix+", or give an address of the same family as "+target,
		)
	}
	return src, raw, nil
}

// parseURLSourceAddress parses the source-address leaf of a URL-sourced
// address group without dropping the group on missing, unspecified, listener,
// invalid, or family-mismatched values so startup keeps the group defined
// while never starting a download (AC-21).
func parseURLSourceAddress(name, rawURL string, entry map[string]any) (network.SourceAddress, string, error) {
	return parseOutboundSourceAddress("policy address-group "+name, urlSourceFix(name), rawURL, entry)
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

func parseCountryGroup(name string, entry map[string]any, extraSections map[string]map[string]any) (groupConfig, error) {
	raw, ok := entry[sourceKindCountry]
	if !ok {
		var fix textbuf.Buffer
		fix.Str("set policy address-group ").Str(name).Str(" country [ NL ]")
		return groupConfig{}, opererr.New(
			countryGroupPrefix(name)+"country list is missing",
			"A country-sourced address group requires at least one assigned uppercase ISO 3166-1 alpha-2 country code.",
			fix.String(),
		)
	}
	rawCodes, validList := extractStringLeafList(raw)
	if !validList {
		var fix textbuf.Buffer
		fix.Str("set policy address-group ").Str(name).Str(" country [ NL ]")
		return groupConfig{}, opererr.New(
			countryGroupPrefix(name)+"country must be a list of ISO 3166-1 alpha-2 country codes",
			"Every country entry must be a two-letter uppercase ISO 3166-1 alpha-2 country code.",
			fix.String(),
		)
	}
	codes, err := validateCountryCodes(name, rawCodes)
	if err != nil {
		return groupConfig{}, err
	}
	id, err := countrySourceIdentity(entry, extraSections)
	if err != nil {
		return groupConfig{}, err
	}
	return groupConfig{
		Name:      name,
		Source:    id,
		Countries: codes,
	}, nil
}

// countrySourceIdentity computes the deterministic SourceIdentity for a
// country-sourced address group from its sorted ISO country codes and the
// configured RIR delegation sources. When all five registries are configured
// and usable it returns the complete SourceIdentity; when any registry is
// omitted or lacks a usable source-address it returns a non-error Partial
// SourceIdentity carrying the group's base key, each written registry's source
// digest, and the missing registry names.
func countrySourceIdentity(group map[string]any, extraSections map[string]map[string]any) (policygroup.SourceIdentity, error) {
	raw, ok := group[sourceKindCountry]
	if !ok {
		return policygroup.SourceIdentity{}, opererr.New(
			"policy address-group: country list is missing",
			"A country-sourced address group requires at least one assigned uppercase ISO 3166-1 alpha-2 country code.",
			"set policy address-group <name> country [ NL ]",
		)
	}
	rawCodes, validList := extractStringLeafList(raw)
	if !validList {
		return policygroup.SourceIdentity{}, opererr.New(
			"policy address-group: country must be a list of ISO 3166-1 alpha-2 country codes",
			"Every country entry must be a two-letter uppercase ISO 3166-1 alpha-2 country code.",
			"set policy address-group <name> country [ NL ]",
		)
	}
	codes, err := validateCountryCodes("", rawCodes)
	if err != nil {
		return policygroup.SourceIdentity{}, err
	}
	var rirSection map[string]any
	if extraSections != nil {
		if sec, found := extraSections[configPathSystemRIR]; found {
			rirSection = extractRIRSection(sec)
		}
	}
	sources, err := resolveRIRSources(rirSection)
	if err != nil {
		return policygroup.SourceIdentity{}, err
	}

	var baseBuf textbuf.Buffer
	baseBuf.Str("countries=").Join(codes, ",")
	baseKey := baseBuf.String()

	missing := missingRIRRegistries(sources)
	if len(missing) > 0 {
		return policygroup.SourceIdentity{
			Kind: sourceKindCountry,
			Partial: &policygroup.PartialSource{
				BaseKey:           baseKey,
				WrittenSubSources: rirSourceDigests(sources),
				MissingSubSources: missing,
				Fix:               missingRegistriesFix(sources),
			},
		}, nil
	}

	var specBuf textbuf.Buffer
	for _, token := range irr.RegistryTokens() {
		specBuf.Str(sources[token].identityString()).Byte('\n')
	}
	sum := sha256.Sum256(specBuf.Bytes())
	var keyBuf textbuf.Buffer
	keyBuf.Str(baseKey).Str(";rir=").Str(hex.EncodeToString(sum[:]))
	return policygroup.SourceIdentity{
		Kind: sourceKindCountry,
		Key:  keyBuf.String(),
	}, nil
}

func extractRIRSection(raw map[string]any) map[string]any {
	if raw == nil {
		return nil
	}
	if unwrapped := configvalue.Section(configPathSystemRIR, raw); unwrapped != nil {
		return unwrapped
	}
	if sys := configvalue.Section(configRootSystem, raw); sys != nil {
		if rirMap, ok := sys[leafRIR].(map[string]any); ok {
			return rirMap
		}
	}
	if rirMap, ok := raw[leafRIR].(map[string]any); ok {
		return rirMap
	}
	return raw
}

// resolveRIRSources resolves the five RIR delegation sources from system/rir.
// An omitted registry stays unconfigured (empty URL and File); no built-in URL
// is supplied.
func resolveRIRSources(rirMap map[string]any) (map[string]rirSourceSpec, error) {
	resolved := emptyRIRSources()
	if rirMap == nil {
		return resolved, nil
	}
	rawSources, present := rirMap[leafDelegationSource]
	// refuse-by-default: guards parseOwnerConfig -- omitted delegation-source list leaves all five registries unconfigured
	if !present {
		return resolved, nil
	}
	for _, entry := range configvalue.ListEntries(rawSources) {
		spec, err := parseOneRIRSourceEntry(entry.Key, entry.Fields)
		if err != nil {
			return nil, err
		}
		resolved[entry.Key] = spec
	}
	return resolved, nil
}

func parseOneRIRSourceEntry(reg string, fields map[string]any) (rirSourceSpec, error) {
	tokens := irr.RegistryTokens()
	if !slices.Contains(tokens, reg) {
		var prob, why, fix textbuf.Buffer
		prob.Str("system rir delegation-source ").Quoted(reg).Str(" is not a known registry")
		why.Str("Valid RIR registry tokens are: ").Join(tokens, ", ").Byte('.')
		fix.Str("delete system rir delegation-source ").Str(reg)
		return rirSourceSpec{}, opererr.New(prob.String(), why.String(), fix.String())
	}
	suggestedURL := irr.SuggestedRIRDelegationURL(reg)
	spec := rirSourceSpec{
		Registry:  reg,
		VerifyMD5: true,
	}

	rawURL, hasURL := fields[sourceKindURL]
	rawFile, hasFile := fields[leafFile]
	var urlText string
	if hasURL {
		s, ok := rawURL.(string)
		if !ok {
			var prob, fix textbuf.Buffer
			prob.Str("system rir delegation-source ").Str(reg).Str(" url must be a string")
			fix.Str("set system rir delegation-source ").Str(reg).Str(" url ").Str(suggestedURL)
			return rirSourceSpec{}, opererr.New(prob.String(), "The url leaf carries one HTTPS (or loopback HTTP) URL.", fix.String())
		}
		urlText = s
		if urlText == "" {
			hasURL = false
		}
	}
	var fileText string
	if hasFile {
		s, ok := rawFile.(string)
		if !ok {
			var prob, fix textbuf.Buffer
			prob.Str("system rir delegation-source ").Str(reg).Str(" file must be a string")
			fix.Str("set system rir delegation-source ").Str(reg).Str(" file delegated-").Str(reg).Str("-extended-latest")
			return rirSourceSpec{}, opererr.New(prob.String(), "The file leaf carries a single clean filename under <config-dir>/rir-import/.", fix.String())
		}
		fileText = s
		if fileText == "" {
			hasFile = false
		}
	}

	if hasURL && hasFile {
		var prob, fix textbuf.Buffer
		prob.Str("system rir delegation-source ").Str(reg).Str(" sets both url and file")
		fix.Str("delete system rir delegation-source ").Str(reg).Str(" file or delete system rir delegation-source ").Str(reg).Str(" url")
		return rirSourceSpec{}, opererr.New(
			prob.String(),
			"A registry delegation-source may configure either a remote url or a local file under <config-dir>/rir-import/, not both.",
			fix.String(),
		)
	}
	if hasURL {
		if err := config.ValidateFetchURL(urlText); err != nil {
			var prob, fix textbuf.Buffer
			prob.Str("system rir delegation-source ").Str(reg).Str(" url is invalid")
			fix.Str("set system rir delegation-source ").Str(reg).Str(" url ").Str(suggestedURL)
			return rirSourceSpec{}, opererr.Wrap(err, prob.String(),
				"Delegation source URLs require https:// (or http:// on loopback)", fix.String())
		}
		spec.URL = urlText
		spec.File = ""
		spec.SourceAddress, spec.SourceRaw, spec.SourceErr = parseRIRSourceAddress(reg, urlText, fields)
	} else if hasFile {
		if err := validateRIRImportFilename(reg, fileText); err != nil {
			return rirSourceSpec{}, err
		}
		spec.URL = ""
		spec.File = fileText
	} else if rawSrc, ok := fields[leafSourceAddress].(string); ok && rawSrc != "" {
		spec.SourceRaw = rawSrc
	}
	if rawMD5, hasMD5 := fields[leafVerifyMD5]; hasMD5 {
		v, ok := configvalue.Bool(rawMD5)
		if !ok {
			var prob, fix textbuf.Buffer
			prob.Str("system rir delegation-source ").Str(reg).Str(" verify-md5 must be true or false")
			fix.Str("set system rir delegation-source ").Str(reg).Str(" verify-md5 true")
			return rirSourceSpec{}, opererr.New(prob.String(), "verify-md5 accepts true or false.", fix.String())
		}
		spec.VerifyMD5 = v
	}
	return spec, nil
}

func rirSourceFix(reg string) string {
	var tb textbuf.Buffer
	return tb.Str("set system rir delegation-source ").Str(reg).Str(" source-address auto").String()
}

// parseRIRSourceAddress parses the source-address leaf of a URL-backed RIR
// delegation-source entry non-fatally so ze start keeps the entry defined
// without attempting downloads when source-address is missing or unusable.
func parseRIRSourceAddress(reg, rawURL string, entry map[string]any) (network.SourceAddress, string, error) {
	return parseOutboundSourceAddress("system rir delegation-source "+reg, rirSourceFix(reg), rawURL, entry)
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
