// Design: docs/architecture/config/syntax.md — system identity config extraction
// Design: docs/architecture/resolve.md -- system DNS config defaults (resolv-conf-path empty)
// Related: diagnostics.go -- extractDriftInterval, the system diagnostics part of SystemConfig

package system

import (
	"fmt"
	"os"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/config"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/core/dnssource"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// SystemConfig holds system-wide identity configuration.
// Extracted from the system {} block in config.
type SystemConfig struct {
	Host   string
	Domain string

	// Static DNS name servers (from system { name-server <address> { source-address ...; } }).
	NameServers []NameServer

	// DNSSource is the router's resolver source list (system { dns-source }),
	// or the built-in default when the container is absent. It is the zero
	// List only when the written list is refused, which the system-dns-source
	// tree validator refuses first on every load path; Resolvers.Configure
	// refuses the zero List.
	DNSSource dnssource.List

	// DNS resolver tuning (from system { dns {} }).
	DNSTimeout       uint16
	DNSCacheSize     uint32
	DNSCacheTTL      uint32
	ResolvConfPath   string
	DNSSECValidation string // off | permissive | strict (from system { dns { dnssec-validation } })

	// PeeringDB API settings for prefix data and AS-SET lookups.
	PeeringDBURL           string
	PeeringDBSourceAddress string
	PeeringDBMargin        uint8

	// Delegation file URLs, keyed by the registry token the delegation files
	// themselves write (from system { rir { delegation-source ... } }).
	RIRDelegationSources map[string]string

	// Full per-registry delegation-source entries (url, file, source-address),
	// keyed by registry token, for active entries under system rir.
	RIRDelegationEntries map[string]RIRDelegationEntry

	// DNS zone for AS name and origin lookups (from system { asn-lookup { zone ...; } }).
	ASNLookupZone string

	// Hardware tuning (from system { tuning {} }).
	Tuning TuningSystemConfig

	// Console devices (from system { console { device ... } }).
	ConsoleDevices []ConsoleDeviceEntry

	// Update check (from system { update-check {} }).
	UpdateCheckURL           string
	UpdateCheckSourceAddress string
	UpdateCheckInterval      uint32
	UpdateSelfUpdate         SelfUpdateConfig

	// Connection tracking (from system { conntrack {} }).
	Conntrack ConntrackConfig

	// Kernel crash capture (from system { crash-dump {} }).
	CrashDump CrashDumpConfig

	// Config archive pruning (from system { commit-revisions N }).
	CommitRevisions uint16

	// Seconds between two background dataplane drift checks, 0 for none (from
	// system { diagnostics { drift-interval N } }).
	DiagnosticsDriftInterval uint32

	// Structured logging, output streams, ring buffer, and multi-host syslog (from system { log {} }).
	Log slogutil.SystemLogConfig
}

// RIRDelegationEntry holds one active system/rir/delegation-source entry.
type RIRDelegationEntry struct {
	URL           string
	File          string
	SourceAddress string
}

// TuningSystemConfig holds hardware tuning settings from config.
type TuningSystemConfig struct {
	CPUGovernor  string
	IRQAffinity  []IRQAffinityEntry
	EthtoolRings []EthtoolRingEntry
}

// IRQAffinityEntry maps a NIC to its desired CPU affinity.
type IRQAffinityEntry struct {
	Interface string
	CPUs      string
}

// EthtoolRingEntry holds per-interface ring buffer config.
type EthtoolRingEntry struct {
	Interface string
	RingRx    int
	RingTx    int
}

// ToHostTuningConfig converts config-extracted tuning into the host
// package's TuningConfig for ApplyTuning.
func (tc TuningSystemConfig) ToHostTuningConfig() host.TuningConfig {
	cfg := host.TuningConfig{CPUGovernor: tc.CPUGovernor}
	for _, irq := range tc.IRQAffinity {
		cfg.IRQAffinity = append(cfg.IRQAffinity, host.IRQAffinityConfig{
			Interface: irq.Interface,
			CPUs:      irq.CPUs,
		})
	}
	for _, eth := range tc.EthtoolRings {
		cfg.Ethtool = append(cfg.Ethtool, host.EthtoolConfig{
			Interface: eth.Interface,
			RingRx:    eth.RingRx,
			RingTx:    eth.RingTx,
		})
	}
	return cfg
}

// ExtractTuningFromMap extracts tuning config from a map[string]any
// tree (used by the reload path which has no *config.Tree).
func ExtractTuningFromMap(tree map[string]any) TuningSystemConfig {
	var tc TuningSystemConfig
	sys, _ := tree["system"].(map[string]any)
	if sys == nil {
		return tc
	}
	tuning, _ := sys["tuning"].(map[string]any)
	if tuning == nil {
		return tc
	}
	if cpu, _ := tuning["cpu"].(map[string]any); cpu != nil {
		if gov, _ := cpu["governor"].(string); gov != "" {
			tc.CPUGovernor = gov
		}
	}
	if irqList, _ := tuning["irq-affinity"].(map[string]any); irqList != nil {
		for iface, entry := range irqList {
			if m, _ := entry.(map[string]any); m != nil {
				if cpus, _ := m["cpus"].(string); cpus != "" {
					tc.IRQAffinity = append(tc.IRQAffinity, IRQAffinityEntry{
						Interface: iface,
						CPUs:      cpus,
					})
				}
			}
		}
	}
	if ethList, _ := tuning["ethtool"].(map[string]any); ethList != nil {
		for iface, entry := range ethList {
			if m, _ := entry.(map[string]any); m != nil {
				e := EthtoolRingEntry{Interface: iface}
				if ring, _ := m["ring"].(map[string]any); ring != nil {
					if rx, _ := ring["rx"].(string); rx != "" {
						var n int
						if _, err := fmt.Sscanf(rx, "%d", &n); err == nil && n >= 1 && n <= 65535 {
							e.RingRx = n
						}
					}
					if tx, _ := ring["tx"].(string); tx != "" {
						var n int
						if _, err := fmt.Sscanf(tx, "%d", &n); err == nil && n >= 1 && n <= 65535 {
							e.RingTx = n
						}
					}
				}
				if e.RingRx > 0 || e.RingTx > 0 {
					tc.EthtoolRings = append(tc.EthtoolRings, e)
				}
			}
		}
	}
	return tc
}

// ExpandEnvValue resolves $ENV_VAR references in config values.
// If the value starts with $, the remainder is treated as an OS environment
// variable name. If the env var is empty or unset, the literal string is returned.
// Non-$ values are returned as-is.
func ExpandEnvValue(s string) string {
	if s == "" || s[0] != '$' {
		return s
	}

	envName := s[1:]
	if v := os.Getenv(envName); v != "" {
		return v
	}

	return s
}

const unknownLabel = "unknown"

// ExtractSystemConfig extracts system identity config from a parsed Tree.
// Reads system.host and system.domain, applying $ENV expansion.
// Defaults host to os.Hostname() (or "unknown" if that fails) when unset.
func ExtractSystemConfig(tree *config.Tree) SystemConfig {
	host := unknownLabel
	if h, err := os.Hostname(); err == nil && h != "" {
		host = h
	}

	sc := SystemConfig{
		Host:             host,
		DNSTimeout:       5,
		DNSCacheSize:     10000,
		DNSCacheTTL:      86400,
		ResolvConfPath:   "",
		DNSSECValidation: "off",
		PeeringDBMargin:  10,
		DNSSource:        routerDefault,
		Log:              config.ExtractSystemLogConfig(tree),

		DiagnosticsDriftInterval: driftIntervalDefault,
	}

	sys := tree.GetContainer("system")
	if sys == nil {
		return sc
	}

	if list, err := RouterDNSSource(sys); err != nil {
		sc.DNSSource = dnssource.List{}
		slogutil.Logger("dns.resolv").Error("system dns-source refused; the router keeps its current resolvers", "code", CodeDoctorDNSSourceEmpty, "err", err)
	} else {
		sc.DNSSource = list
	}

	if host, ok := sys.Get("host"); ok {
		sc.Host = ExpandEnvValue(host)
	}

	if domain, ok := sys.Get("domain"); ok {
		sc.Domain = ExpandEnvValue(domain)
	}

	if servers := extractNameServers(sys); len(servers) > 0 {
		sc.NameServers = servers
	}

	if dns := sys.GetContainer("dns"); dns != nil {
		if v, ok := dns.Get("resolv-conf-path"); ok {
			// The resolv-conf-path validator refused a relative or unclean
			// path at commit, so the value is the operator's, unchanged.
			sc.ResolvConfPath = v
		}
		if v, ok := dns.Get("timeout"); ok {
			var n int
			if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n >= 1 && n <= 60 {
				sc.DNSTimeout = uint16(n) //nolint:gosec // Bounded by range check above
			}
		}
		if v, ok := dns.Get("cache-size"); ok {
			var n int
			if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n >= 0 && n <= 1000000 {
				sc.DNSCacheSize = uint32(n) //nolint:gosec // Bounded by range check above
			}
		}
		if v, ok := dns.Get("cache-ttl"); ok {
			var n int
			if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n >= 0 && n <= 604800 {
				sc.DNSCacheTTL = uint32(n) //nolint:gosec // Bounded by range check above
			}
		}
		if v, ok := dns.Get("dnssec-validation"); ok {
			sc.DNSSECValidation = acceptedDNSSECValidation(v, sc.DNSSECValidation)
		}
	}

	sc.Tuning = extractTuning(sys)
	sc.CrashDump = extractCrashDump(sys)
	sc.ConsoleDevices = extractConsole(sys)
	sc.Conntrack = extractConntrack(sys)
	sc.DiagnosticsDriftInterval = extractDriftInterval(sys)

	if v, ok := sys.Get("commit-revisions"); ok {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n >= 0 && n <= 1000 {
			sc.CommitRevisions = uint16(n) //nolint:gosec // Bounded by range check above
		}
	}

	if uc := sys.GetContainer("update-check"); uc != nil {
		if url, ok := uc.Get("url"); ok {
			sc.UpdateCheckURL = url
		}
		if src, ok := uc.Get("source-address"); ok {
			sc.UpdateCheckSourceAddress = src
		}
		sc.UpdateCheckInterval = 86400
		if v, ok := uc.Get("interval"); ok {
			var n int
			if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n >= 60 && n <= 604800 {
				sc.UpdateCheckInterval = uint32(n) //nolint:gosec // Bounded by range check above
			}
		}
		sc.UpdateSelfUpdate = extractSelfUpdateConfig(uc)
	}

	if rir := sys.GetContainer("rir"); rir != nil {
		sc.RIRDelegationSources = extractDelegationSources(rir)
		sc.RIRDelegationEntries = extractDelegationEntries(rir)
	}

	if asnLookup := sys.GetContainer("asn-lookup"); asnLookup != nil {
		if zone, ok := asnLookup.Get("zone"); ok {
			sc.ASNLookupZone = zone
		}
	}

	pdb := sys.GetContainer("peeringdb")
	if pdb == nil {
		return sc
	}

	if url, ok := pdb.Get("url"); ok {
		sc.PeeringDBURL = url
	}

	if src, ok := pdb.Get("source-address"); ok {
		sc.PeeringDBSourceAddress = src
	}

	if margin, ok := pdb.Get("margin"); ok {
		var v int
		if _, err := fmt.Sscanf(margin, "%d", &v); err == nil && v >= 0 && v <= 100 {
			sc.PeeringDBMargin = uint8(v) //nolint:gosec // Bounded by range check above
		}
	}

	return sc
}

// extractNameServers reads system/name-server list entries in operator-written
// order, carrying each entry's address and source-address. Entries without a
// usable source-address are preserved so startup holds the configured class
// under first-usable and diagnostics report the exact entry to fix.
func extractNameServers(sys *config.Tree) []NameServer {
	entries := sys.GetListOrdered("name-server")
	if len(entries) == 0 {
		return nil
	}
	servers := make([]NameServer, 0, len(entries))
	for _, entry := range entries {
		addr := sys.ListEntryKey("name-server", entry.Key)
		if addr == "" {
			continue
		}
		source := ""
		networkInstance := ""
		if entry.Value != nil {
			source, _ = entry.Value.Get("source-address")
			networkInstance, _ = entry.Value.Get("network-instance")
		}
		servers = append(servers, NameServer{
			Address:         addr,
			SourceAddress:   source,
			NetworkInstance: network.NormalizeDevice(networkInstance),
		})
	}
	if len(servers) == 0 {
		return nil
	}
	return servers
}

// dnssecValidationPath is the leaf the model declares the DNSSEC modes at.
const dnssecValidationPath = "system/dns/dnssec-validation"

// dnssecValidationModes answers the DNSSEC modes the model declares, once.
var dnssecValidationModes = sync.OnceValues(func() ([]string, error) {
	return configyang.EnumValues(dnssecValidationPath)
})

// acceptedDNSSECValidation answers configured when the model declares it as a
// DNSSEC mode, and fallback with a warning otherwise.
//
// The validator refuses a value outside the enumeration before extraction
// reaches it, so this is the second of the pair: it keeps a value that reached
// the resolver through an unvalidated path from being passed on. The warning is
// what the earlier code did not have, and the reason it is owed is the
// direction of the fallback -- "off" asks for no DNSSEC at all, so a mode that
// is dropped in silence weakens the answer the operator asked for.
func acceptedDNSSECValidation(configured, fallback string) string {
	modes, err := dnssecValidationModes()
	if err != nil {
		slogutil.Logger("config.system").Warn("dnssec-validation: the YANG model did not answer, keeping the current mode",
			"configured", configured, "mode", fallback, "error", err)
		return fallback
	}
	if !slices.Contains(modes, configured) {
		slogutil.Logger("config.system").Warn("dnssec-validation: the model declares no such mode, keeping the current mode",
			"configured", configured, "mode", fallback, "declared", modes)
		return fallback
	}
	return configured
}

// extractDelegationSources reads the per-registry delegation file URLs an
// operator committed. The key is the registry token, so a source names which
// of the five files it replaces, and a registry nobody named keeps the file
// that registry publishes.
//
// A block with no url names no source, so it is passed over rather than
// stored as an empty URL: a refresh reading "" would fetch nothing and report
// the registry unreadable, where the operator wrote no source at all.
func extractDelegationSources(rir *config.Tree) map[string]string {
	entries := rir.GetList("delegation-source")
	if len(entries) == 0 {
		return nil
	}

	sources := make(map[string]string, len(entries))
	for registry, entry := range entries {
		if registry == "" {
			continue
		}
		url, ok := entry.Get("url")
		if !ok || url == "" {
			continue
		}
		sources[registry] = url
	}
	if len(sources) == 0 {
		return nil
	}
	return sources
}

// extractDelegationEntries reads all active system/rir/delegation-source
// entries with their url, file, and source-address leaves.
func extractDelegationEntries(rir *config.Tree) map[string]RIRDelegationEntry {
	entries := rir.GetList("delegation-source")
	if len(entries) == 0 {
		return nil
	}

	out := make(map[string]RIRDelegationEntry, len(entries))
	for registry, entry := range entries {
		if registry == "" {
			continue
		}
		if entry == nil {
			continue
		}
		var e RIRDelegationEntry
		e.URL, _ = entry.Get("url")
		e.File, _ = entry.Get("file")
		e.SourceAddress, _ = entry.Get("source-address")
		out[registry] = e
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func extractTuning(sys *config.Tree) TuningSystemConfig {
	var tc TuningSystemConfig

	tuning := sys.GetContainer("tuning")
	if tuning == nil {
		return tc
	}

	if cpu := tuning.GetContainer("cpu"); cpu != nil {
		if gov, ok := cpu.Get("governor"); ok {
			tc.CPUGovernor = gov
		}
	}

	for key, irq := range tuning.GetList("irq-affinity") {
		cpus, _ := irq.Get("cpus")
		if key != "" && cpus != "" {
			tc.IRQAffinity = append(tc.IRQAffinity, IRQAffinityEntry{
				Interface: key,
				CPUs:      cpus,
			})
		}
	}

	for key, eth := range tuning.GetList("ethtool") {
		if key == "" {
			continue
		}
		entry := EthtoolRingEntry{Interface: key}
		if ring := eth.GetContainer("ring"); ring != nil {
			if rx, ok := ring.Get("rx"); ok {
				var n int
				if _, err := fmt.Sscanf(rx, "%d", &n); err == nil && n >= 1 && n <= 65535 {
					entry.RingRx = n
				}
			}
			if tx, ok := ring.Get("tx"); ok {
				var n int
				if _, err := fmt.Sscanf(tx, "%d", &n); err == nil && n >= 1 && n <= 65535 {
					entry.RingTx = n
				}
			}
		}
		if entry.RingRx > 0 || entry.RingTx > 0 {
			tc.EthtoolRings = append(tc.EthtoolRings, entry)
		}
	}

	return tc
}

func extractSelfUpdateConfig(uc *config.Tree) SelfUpdateConfig {
	var cfg SelfUpdateConfig

	if keys := uc.GetSlice("trusted-key"); len(keys) > 0 {
		cfg.TrustedKeys = keys
	}

	if v, ok := uc.Get("auto-apply"); ok && v == "true" {
		cfg.AutoApply = true
	}

	cfg.Spread = 3600
	if v, ok := uc.Get("spread"); ok {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n >= 0 && n <= 86400 {
			cfg.Spread = uint32(n) //nolint:gosec // Bounded by range check above
		}
	}

	if mw := uc.GetContainer("maintenance-window"); mw != nil {
		if v, ok := mw.Get("start"); ok {
			cfg.MaintenanceStart = v
		}
		if v, ok := mw.Get("end"); ok {
			cfg.MaintenanceEnd = v
		}
	}

	if restart := uc.GetContainer("restart"); restart != nil {
		if _, ok := restart.Get("immediate"); ok {
			cfg.RestartImmediate = true
		}
		if v, ok := restart.Get("time"); ok {
			cfg.RestartTime = v
		}
	}

	return cfg
}
