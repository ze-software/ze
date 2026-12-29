// Design: docs/architecture/config/environment.md -- schema-driven ze.<config-path> overrides and boot-time env scan
// Related: apply_env.go -- ApplyEnvConfig for environment/* plumbing
// Related: loader.go -- PublishEnvironment and loadConfig
// Related: schema.go -- Schema, LeafNode, ListNode, ContainerNode

package config

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/suggest"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// envPrefixLog is the normalized prefix for ze.log.<subsystem> entries.
	envPrefixLog = "ze_log_"
	// envPrefixLogSyslog is the normalized prefix for ze.log.syslog.<subsystem> entries.
	envPrefixLogSyslog = "ze_log_syslog_"
	// envPrefixSysLogSub is the normalized prefix for ze.system.log.subsystem.<subsystem> entries.
	envPrefixSysLogSub = "ze_system_log_subsystem_"
	// envPrefixSysLogSyslogSub is the normalized prefix for ze.system.log.syslog.subsystem.<subsystem> entries.
	envPrefixSysLogSyslogSub = "ze_system_log_syslog_subsystem_"

	layerCLI      = "cli"
	layerEnv      = "env"
	layerConfig   = "config"
	sectionSystem = "system"
)

// CLIConfigFlag describes a GNU --<config-path> option derived from the linked
// YANG configuration schema (for example --system-dns-timeout -> ze.system.dns.timeout).
type CLIConfigFlag struct {
	EnvKey string
	IsBool bool
	Negate bool
	// Secret says that the value can hold a secret, so no report prints it.
	Secret bool
	// Refusal is set with CLIOptionRefused only. It names the option and where
	// to write the setting, and holds no value.
	Refusal *opererr.Error
}

// CLIOptionAnswer says what a lookup of an option name found.
type CLIOptionAnswer uint8

const (
	// CLIOptionUnspecified is the zero value; no lookup answers it.
	CLIOptionUnspecified CLIOptionAnswer = iota
	// CLIOptionUnknown says that the name is no option.
	CLIOptionUnknown
	// CLIOptionSettable says that the option sets the setting it names.
	CLIOptionSettable
	// CLIOptionRefused says that the option names a list marked ze:no-override,
	// one entry of it, or a leaf of an entry. The caller MUST refuse it, and
	// MUST NOT print the value typed with it.
	CLIOptionRefused
)

// LookupCLIConfigFlag resolves a GNU long option name ("--<config-path>" or
// "--no-<config-path>" for boolean/presence nodes) against the linked YANG
// configuration schema. The flag of CLIOptionUnknown is empty. The --no- form
// takes no value, a refused one included.
// Safe for concurrent use.
func LookupCLIConfigFlag(flagName string) (CLIConfigFlag, CLIOptionAnswer) {
	trimmed, ok := strings.CutPrefix(flagName, "--")
	if !ok {
		return CLIConfigFlag{}, CLIOptionUnknown
	}
	if trimmed == "" {
		return CLIConfigFlag{}, CLIOptionUnknown
	}
	schema, err := YANGSchema()
	if err != nil {
		return CLIConfigFlag{}, CLIOptionUnknown
	}
	if schema == nil {
		return CLIConfigFlag{}, CLIOptionUnknown
	}

	if path, node, ok := resolveConfigPath(schema, "ze."+trimmed); ok {
		if isOverridableSchemaNode(node) {
			return CLIConfigFlag{
				EnvKey: configPathEnvKey(path),
				IsBool: isBoolOrPresenceNode(node),
				Secret: isSecretSchemaNode(node),
			}, CLIOptionSettable
		}
	}

	base, negated := strings.CutPrefix(trimmed, "no-")
	if negated {
		if path, node, ok := resolveConfigPath(schema, "ze."+base); ok {
			if isBoolOrPresenceNode(node) {
				return CLIConfigFlag{
					EnvKey: configPathEnvKey(path),
					IsBool: true,
					Negate: true,
					Secret: isSecretSchemaNode(node),
				}, CLIOptionSettable
			}
		}
	}

	// The ordinary lookup found nothing.
	if listPath, marked := noOverrideList(schema, "ze."+trimmed); marked {
		return CLIConfigFlag{Secret: true, Refusal: noOverrideOptionRefusal(flagName, listPath)}, CLIOptionRefused
	}
	if negated {
		if listPath, marked := noOverrideList(schema, "ze."+base); marked {
			return CLIConfigFlag{
				IsBool:  true,
				Negate:  true,
				Secret:  true,
				Refusal: noOverrideOptionRefusal(flagName, listPath),
			}, CLIOptionRefused
		}
	}
	return CLIConfigFlag{}, CLIOptionUnknown
}

// ValidateCLIConfigFlagValue validates value for a YANG-derived CLI option
// resolved by LookupCLIConfigFlag before storing it in the CLI override layer.
// Safe for concurrent use.
func ValidateCLIConfigFlagValue(envKey, value string) error {
	schema, err := YANGSchema()
	if err != nil {
		return fmt.Errorf("load YANG schema: %w", err)
	}
	if schema == nil {
		return errors.New("YANG schema is unavailable")
	}
	path, node, ok := resolveConfigPath(schema, envKey)
	if !ok {
		return fmt.Errorf("unknown configuration path %s", envKey)
	}
	return validateConfigPathValue(schema, path, node, value)
}

// CLIConfigFlagExample returns a concrete example value derived from the linked
// YANG schema for a ze.<config-path> CLI flag, or "" when none applies.
func CLIConfigFlagExample(envKey string) string {
	schema, err := YANGSchema()
	if err != nil {
		return ""
	}
	_, node, ok := resolveConfigPath(schema, envKey)
	if !ok {
		return ""
	}
	return exampleForNode(node)
}

// ScanFindingCode maps an env.ScanFindingKind to its registered diagnostic code.
// Returns an empty string for ScanFindingUnspecified or unknown caller values.
// Safe for concurrent use.
func ScanFindingCode(kind env.ScanFindingKind) string {
	switch kind {
	case env.ScanFindingInvalidValue:
		return diagnostic.CodeDoctorEnvInvalidValue
	case env.ScanFindingUnknownKey:
		return diagnostic.CodeDoctorEnvUnknownKey
	case env.ScanFindingNonOverridable:
		return diagnostic.CodeDoctorEnvNonOverridable
	case env.ScanFindingKeyOverlap:
		return diagnostic.CodeDoctorEnvKeyOverlap
	case env.ScanFindingUnspecified:
		return ""
	default:
		// Open caller-supplied enum values map to no diagnostic code.
		return ""
	}
}

// ApplyConfigPathOverrides overlays valid CLI and OS environment ze.<config-path>
// overrides onto tree under CLI > env > config > default precedence. It validates
// every override against schema (scalar leaves, leaf-lists, presence containers,
// and lists with sub-leaves), emits INFO logs when a higher layer replaces a
// value set in tree (omitting Secret/Sensitive values), and returns any
// environment scan findings discovered while classifying deferred entries.
// When schema is nil, the linked YANGSchema() is used.
func ApplyConfigPathOverrides(tree *Tree, schema *Schema) []env.ScanFinding {
	resolvedSchema, resolvedYANG, err := overrideSchemas(schema)
	// refuse-by-default: guards loadConfig -- schema load failure is logged at WARN under doctor-internal-defect rather than aborting a daemon that already loaded its tree
	if err != nil {
		applyEnvLogger().Warn("cannot load YANG schema for ze.<config-path> overrides",
			"code", diagnostic.CodeDoctorInternalDefect, "err", err)
		return nil
	}
	scan := env.ScanInherited()
	cliEntries := env.CLIOverrideEntries()
	return applyAndScanConfigOverrides(tree, resolvedSchema, resolvedYANG, scan, env.StartupEnviron(), cliEntries, false)
}

// ApplyConfigPathOverridesReadOnly overlays valid CLI and OS environment
// ze.<config-path> overrides onto tree without mutating process env variables,
// recording cross-layer override history, or logging an override. Intended for
// read-only inspection paths (such as ze doctor) working on a cloned tree. A
// schema that cannot be loaded is logged at WARN, and tree then holds no
// override.
func ApplyConfigPathOverridesReadOnly(tree *Tree, schema *Schema) {
	if tree == nil {
		return
	}
	resolvedSchema, resolvedYANG, err := overrideSchemas(schema)
	if err != nil {
		applyEnvLogger().Warn("cannot load YANG schema for ze.<config-path> overrides",
			"code", diagnostic.CodeDoctorInternalDefect, "err", err)
		return
	}
	scan := env.ScanInherited()
	cliEntries := env.CLIOverrideEntries()
	applyAndScanConfigOverrides(tree, resolvedSchema, resolvedYANG, scan, env.StartupEnviron(), cliEntries, true)
}

// ScanEnvironmentFindings classifies every deferred ze.* / ZE_* variable and
// overlap in env.ScanInherited() against registered env entries, slogutil's
// subsystem catalog, the linked YANG config schema, and read-only (config false)
// YANG paths. It does not mutate any Tree.
// When schema is nil, the linked YANGSchema() is used.
func ScanEnvironmentFindings(schema *Schema) []env.ScanFinding {
	resolvedSchema, resolvedYANG, err := overrideSchemas(schema)
	// refuse-by-default: guards ReportBootEnvironmentScan -- schema load failure is logged at WARN under doctor-internal-defect so startup and doctor keep reporting other checks
	if err != nil {
		applyEnvLogger().Warn("cannot load YANG schema for environment scan",
			"code", diagnostic.CodeDoctorInternalDefect, "err", err)
		return nil
	}
	scan := env.ScanInherited()
	return applyAndScanConfigOverrides(nil, resolvedSchema, resolvedYANG, scan, env.StartupEnviron(), env.CLIOverrideEntries(), true)
}

// ReportBootEnvironmentScan logs recorded CLI-over-env overrides at INFO level
// (omitting secret values) and logs every startup environment scan finding and
// invalid registered env value at WARN level with its registered doctor code.
// Intended to be called once during daemon startup after the full YANG schema
// is loaded and before services dial or accept traffic.
func ReportBootEnvironmentScan(logger *slog.Logger, schema *Schema) []env.ScanFinding {
	if logger == nil {
		logger = applyEnvLogger()
	}

	// Log CLI-over-env overrides recorded during argv parsing before loggers existed.
	for _, ov := range env.CrossLayerOverrides() {
		if ov.OverriddenLayer != layerEnv {
			continue
		}
		logCrossLayerOverrideInfo(logger, ov)
	}

	findings := ScanEnvironmentFindings(schema)
	reportedInvalid := make(map[string]bool, len(findings))
	for i := range findings {
		f := &findings[i]
		code := ScanFindingCode(f.Kind)
		if code == "" {
			continue
		}
		if f.Kind == env.ScanFindingInvalidValue {
			reportedInvalid[env.Normalize(f.Key)] = true
		}
		attrs := []any{
			"code", code,
			"key", f.Key,
			"var", f.RawName,
			"fix", f.Fix,
		}
		if f.Suggestion != "" {
			attrs = append(attrs, "suggestion", f.Suggestion)
		}
		logger.Warn(f.Detail, attrs...)
	}

	// Surface invalid registered env values that ScanEnvironmentFindings did not already log.
	for _, inv := range env.InvalidValues() {
		if reportedInvalid[env.Normalize(inv.Key)] {
			continue
		}
		var tb textbuf.Buffer
		tb.Str("environment variable ").Str(inv.Key)
		if inv.Kind == env.InvalidOutOfRange {
			tb.Str(" is outside range ").Str(inv.Range).Str("; using ").Str(inv.Used)
		} else {
			tb.Str(" is not a valid ").Str(inv.Type).Str("; using default")
		}
		fix := "export " + env.ShellName(inv.Key) + "=" + inv.Example
		logger.Warn(tb.String(),
			"code", diagnostic.CodeDoctorEnvInvalidValue,
			"key", inv.Key,
			"fix", fix)
	}

	return findings
}

func logCrossLayerOverrideInfo(logger *slog.Logger, ov env.CrossLayerOverride) {
	isSecret := ov.Secret
	if !isSecret {
		isSecret = env.IsSecret(ov.Key)
	}
	if isSecret {
		logger.Info("setting overridden by higher-priority layer",
			"key", ov.Key,
			"winning_layer", ov.WinningLayer,
			"overridden_layer", ov.OverriddenLayer)
		return
	}
	logger.Info("setting overridden by higher-priority layer",
		"key", ov.Key,
		"winning_layer", ov.WinningLayer,
		"overridden_layer", ov.OverriddenLayer,
		"value", ov.Value)
}

func resolveSchemaArg(schema *Schema) (*Schema, error) {
	if schema != nil {
		return schema, nil
	}
	return YANGSchema()
}

// overrideSchemas answers the two readings of the schema an override is judged
// against: the configuration schema (the linked one when schema is nil), and the
// linked YANG modules, which also hold the read-only paths. Without the second,
// a variable that names a read-only path would be reported as an unknown name.
func overrideSchemas(schema *Schema) (*Schema, *yang.Resolved, error) {
	resolvedSchema, err := resolveSchemaArg(schema)
	if err != nil {
		return nil, nil, err
	}
	resolvedYANG, err := yang.DefaultLoader()
	if err != nil {
		return nil, nil, err
	}
	return resolvedSchema, resolvedYANG, nil
}

type envCandidate struct {
	rawName string
	value   string
	layer   string
	hasDot  bool
}

// applyAndScanConfigOverrides is the single classification and optional Tree
// overlay engine shared by ApplyConfigPathOverrides (tree != nil) and
// ScanEnvironmentFindings (tree == nil).
func applyAndScanConfigOverrides(
	tree *Tree,
	schema *Schema,
	resolvedYANG *yang.Resolved,
	scan env.ScanResult,
	startupEnviron []string,
	cliEntries []env.RawEntry,
	readOnly bool,
) []env.ScanFinding {
	var findings []env.ScanFinding

	// 1. Convert raw spelling/alias overlaps from env.ScanInherited into findings.
	for _, ov := range scan.Overlaps {
		findings = append(findings, overlapToScanFinding(ov))
	}

	knownSubs, subPrefixes := buildLogSubsystemCatalog()

	// Build merged candidate map keyed by normalized name; CLI beats env.
	candidates := make(map[string]envCandidate, len(scan.Deferred)+len(cliEntries))
	for _, d := range scan.Deferred {
		norm := env.Normalize(d.Name)
		candidates[norm] = envCandidate{
			rawName: d.Name,
			value:   d.Value,
			layer:   layerEnv,
			hasDot:  strings.ContainsRune(d.Name, '.'),
		}
	}
	for _, c := range cliEntries {
		if env.IsRegistered(c.Name) {
			continue
		}
		norm := env.Normalize(c.Name)
		candidates[norm] = envCandidate{
			rawName: c.Name,
			value:   c.Value,
			layer:   layerCLI,
			hasDot:  true,
		}
	}

	// Track shorthand vs config-path log overlaps across OS env variables:
	// - ze.log.<subsys> vs ze.system.log.subsystem.<subsys>
	// - ze.log.syslog.<subsys> vs ze.system.log.syslog.subsystem.<subsys>
	// - ze.log vs ze.system.log.level
	// - ze.log.relay vs ze.system.log.relay
	// - ze.log.syslog.facility vs ze.system.log.syslog.facility
	logShorthandEnv := make(map[string]envCandidate)
	logConfigEnv := make(map[string]envCandidate)
	syslogShorthandEnv := make(map[string]envCandidate)
	syslogConfigEnv := make(map[string]envCandidate)

	for _, d := range scan.Deferred {
		norm := env.Normalize(d.Name)
		cand := envCandidate{
			rawName: d.Name,
			value:   d.Value,
			layer:   layerEnv,
			hasDot:  strings.ContainsRune(d.Name, '.'),
		}
		switch {
		case strings.HasPrefix(norm, envPrefixSysLogSyslogSub):
			sub := strings.TrimPrefix(norm, envPrefixSysLogSyslogSub)
			if sub != "" {
				syslogConfigEnv[sub] = cand
			}
		case strings.HasPrefix(norm, envPrefixSysLogSub):
			sub := strings.TrimPrefix(norm, envPrefixSysLogSub)
			if sub != "" {
				logConfigEnv[sub] = cand
			}
		case strings.HasPrefix(norm, envPrefixLogSyslog):
			sub := strings.TrimPrefix(norm, envPrefixLogSyslog)
			if sub != "" {
				syslogShorthandEnv[sub] = cand
			}
		case strings.HasPrefix(norm, envPrefixLog):
			sub := strings.TrimPrefix(norm, envPrefixLog)
			if sub != "" {
				logShorthandEnv[sub] = cand
			}
		}
	}

	// Detect cross-spelling overlaps between shorthand and config-path log keys.
	shadowedNorms := make(map[string]bool)
	for sub, shortCand := range logShorthandEnv {
		if cfgCand, both := logConfigEnv[sub]; both {
			winner, loser, reason := pickLogPairWinner(shortCand, cfgCand)
			shadowedNorms[env.Normalize(loser.rawName)] = true
			canonicalSub := canonicalSubsystemName(sub, knownSubs)
			findings = append(findings, overlapToScanFinding(env.OverlapFinding{
				CanonicalKey: "ze.log." + canonicalSub,
				WinnerName:   winner.rawName,
				Shadowed:     []string{loser.rawName},
				Reason:       reason,
			}))
		}
	}
	for sub, shortCand := range syslogShorthandEnv {
		if cfgCand, both := syslogConfigEnv[sub]; both {
			winner, loser, reason := pickLogPairWinner(shortCand, cfgCand)
			shadowedNorms[env.Normalize(loser.rawName)] = true
			canonicalSub := canonicalSubsystemName(sub, knownSubs)
			findings = append(findings, overlapToScanFinding(env.OverlapFinding{
				CanonicalKey: "ze.log.syslog." + canonicalSub,
				WinnerName:   winner.rawName,
				Shadowed:     []string{loser.rawName},
				Reason:       reason,
			}))
		}
	}
	// Detect overlaps between exact registered keys (system.log and environment/*)
	// and their schema-driven config-path spellings.
	findings = append(findings, detectRegisteredConfigPathOverlaps(startupEnviron, candidates, shadowedNorms)...)

	var validKeysCache []string
	getValidKeys := func() []string {
		if validKeysCache == nil {
			validKeysCache = collectAllValidEnvKeys(schema, knownSubs)
		}
		return validKeysCache
	}

	// Process candidates in deterministic sorted order.
	norms := make([]string, 0, len(candidates))
	for norm := range candidates {
		norms = append(norms, norm)
	}
	slices.Sort(norms)

	for _, norm := range norms {
		cand := candidates[norm]

		// Classify log subsystem shorthand & config-path forms first.
		if handled, finding := classifyAndApplyLogSubsystem(tree, norm, cand, knownSubs, subPrefixes, shadowedNorms, getValidKeys, readOnly); handled {
			if finding != nil {
				findings = append(findings, *finding)
			}
			continue
		}

		// Classify against linked YANG configuration schema.
		if path, node, ok := resolveConfigPath(schema, cand.rawName); ok {
			if finding := classifyAndApplySchemaNode(tree, schema, path, node, cand, shadowedNorms, readOnly); finding != nil {
				findings = append(findings, *finding)
			}
			continue
		}

		// Check whether the name goes below a list no override can name: one entry, or a leaf of one.
		if listPath, marked := noOverrideList(schema, cand.rawName); marked {
			findings = append(findings, noOverrideListFinding(cand.rawName, listPath))
			continue
		}

		// Check whether the path names a read-only (config false) or operational YANG node.
		if roPath, isRO := findReadOnlyYANGPath(resolvedYANG, cand.rawName); isRO {
			findings = append(findings, nonOverridableReadOnlyFinding(cand.rawName, roPath))
			continue
		}

		// Otherwise it is unrecognized (matches no EnvEntry, no subsystem, no YANG path).
		if cand.layer == layerEnv {
			findings = append(findings, unknownEnvKeyFinding(cand.rawName, getValidKeys()))
		}
	}

	slices.SortFunc(findings, func(a, b env.ScanFinding) int {
		if a.Kind != b.Kind {
			if a.Kind < b.Kind {
				return -1
			}
			return 1
		}
		if cmp := strings.Compare(a.Key, b.Key); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.RawName, b.RawName)
	})
	return findings
}

func pickLogPairWinner(shorthand, configPath envCandidate) (winner, loser envCandidate, reason string) {
	if shorthand.hasDot != configPath.hasDot {
		if shorthand.hasDot {
			return shorthand, configPath, "dotted spelling takes precedence over underscore spelling"
		}
		return configPath, shorthand, "dotted spelling takes precedence over underscore spelling"
	}
	return shorthand, configPath, "canonical key takes precedence over alias"
}

func detectRegisteredConfigPathOverlaps(startupEnviron []string, candidates map[string]envCandidate, shadowedNorms map[string]bool) []env.ScanFinding {
	type linkedPair struct {
		regKey     string
		configNorm string
	}
	pairs := make([]linkedPair, 0, 3+len(envPlumbingTable))
	pairs = append(pairs,
		linkedPair{regKey: "ze.log", configNorm: "ze_system_log_level"},
		linkedPair{regKey: "ze.log.relay", configNorm: "ze_system_log_relay"},
		linkedPair{regKey: "ze.log.syslog.facility", configNorm: "ze_system_log_syslog_facility"},
	)
	for _, p := range envPlumbingTable {
		pairs = append(pairs, linkedPair{
			regKey:     p.envKey,
			configNorm: env.Normalize(envPlumbingConfigKey(p)),
		})
	}

	var findings []env.ScanFinding
	for _, pair := range pairs {
		cfgCand, hasCfg := candidates[pair.configNorm]
		if !hasCfg {
			continue
		}
		if cfgCand.layer != layerEnv {
			continue
		}
		regRawName, regHasDot, hasReg := findWinningStartupName(startupEnviron, pair.regKey)
		if !hasReg {
			continue
		}
		regCand := envCandidate{rawName: regRawName, layer: layerEnv, hasDot: regHasDot}
		winner, loser, reason := pickLogPairWinner(regCand, cfgCand)
		shadowedNorms[env.Normalize(loser.rawName)] = true
		findings = append(findings, overlapToScanFinding(env.OverlapFinding{
			CanonicalKey: pair.regKey,
			WinnerName:   winner.rawName,
			Shadowed:     []string{loser.rawName},
			Reason:       reason,
		}))
	}
	return findings
}

func findWinningStartupName(environ []string, canonicalKey string) (rawName string, hasDot, found bool) {
	target := env.Normalize(canonicalKey)
	for _, entry := range environ {
		name, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if name == "" {
			continue
		}
		if env.Normalize(name) != target {
			continue
		}
		dot := strings.ContainsRune(name, '.')
		if !found || (dot && !hasDot) || (dot == hasDot) {
			rawName = name
			hasDot = dot
			found = true
		}
	}
	return rawName, hasDot, found
}

// buildLogSubsystemCatalog collects every known logging subsystem name (mapped
// by env.Normalize(name) -> canonical name) and every dotted parent prefix
// (such as "bgp" from "bgp.config") from slogutil's startup and runtime catalogs.
func buildLogSubsystemCatalog() (exact, prefixes map[string]string) {
	exact = make(map[string]string)
	prefixes = make(map[string]string)

	addInfo := func(infos []slogutil.SubsystemInfo) {
		for _, info := range infos {
			if info.Name == "" {
				continue
			}
			exact[env.Normalize(info.Name)] = info.Name
			parts := strings.Split(info.Name, ".")
			for i := 1; i < len(parts); i++ {
				p := strings.Join(parts[:i], ".")
				pNorm := env.Normalize(p)
				if _, exists := prefixes[pNorm]; !exists {
					prefixes[pNorm] = p
				}
			}
		}
	}
	addInfo(slogutil.RegisteredSubsystems())
	addInfo(slogutil.Subsystems())
	return exact, prefixes
}

func canonicalSubsystemName(subNorm string, knownSubs map[string]string) string {
	if name, ok := knownSubs[subNorm]; ok {
		return name
	}
	return strings.ReplaceAll(subNorm, "_", ".")
}

func classifyAndApplyLogSubsystem(
	tree *Tree,
	norm string,
	cand envCandidate,
	knownSubs map[string]string,
	subPrefixes map[string]string,
	shadowedNorms map[string]bool,
	getValidKeys func() []string,
	readOnly bool,
) (handled bool, finding *env.ScanFinding) {
	shadowed := shadowedNorms[norm]
	var subNorm string
	var isSyslog bool
	var isConfigPath bool

	switch {
	case strings.HasPrefix(norm, envPrefixSysLogSyslogSub):
		subNorm = strings.TrimPrefix(norm, envPrefixSysLogSyslogSub)
		isSyslog = true
		isConfigPath = true
	case strings.HasPrefix(norm, envPrefixSysLogSub):
		subNorm = strings.TrimPrefix(norm, envPrefixSysLogSub)
		isConfigPath = true
	case strings.HasPrefix(norm, envPrefixLogSyslog):
		subNorm = strings.TrimPrefix(norm, envPrefixLogSyslog)
		isSyslog = true
	case strings.HasPrefix(norm, envPrefixLog):
		subNorm = strings.TrimPrefix(norm, envPrefixLog)
	default:
		return false, nil
	}

	if subNorm == "" {
		return false, nil
	}

	canonicalSub, known := lookupKnownSubsystem(subNorm, knownSubs, subPrefixes)
	// refuse-by-default: guards applyAndScanConfigOverrides -- unknown log subsystem returns an explicit ScanFindingUnknownKey rather than silently applying
	if !known {
		f := unknownEnvKeyFinding(cand.rawName, getValidKeys())
		return true, &f
	}
	if cand.value == "" {
		return true, nil
	}

	var canonicalKey string
	if isSyslog {
		canonicalKey = "ze.log.syslog." + canonicalSub
	} else {
		canonicalKey = "ze.log." + canonicalSub
	}

	// Validate the level or syslog facility value.
	if isSyslog {
		if !slices.Contains(slogutil.FacilityNames(), strings.ToLower(cand.value)) {
			var tb textbuf.Buffer
			tb.Str("syslog facility ").Str(strconv.Quote(cand.value)).
				Str(" is not a valid facility (expected one of ").
				Join(slogutil.FacilityNames(), ", ").Byte(')')
			f := invalidEnvValueFinding(cand.rawName, canonicalKey, false, tb.String(), "daemon")
			return true, &f
		}
	} else if !slogutil.ValidateLevel(cand.value) {
		var tb textbuf.Buffer
		tb.Str("log level ").Str(strconv.Quote(cand.value)).
			Str(" is not a valid level (expected one of ").
			Join(slogutil.LevelNames(), ", ").Byte(')')
		f := invalidEnvValueFinding(cand.rawName, canonicalKey, false, tb.String(), "info")
		return true, &f
	}

	// Overlay onto tree when requested and not shadowed by a winning sibling key.
	if tree != nil && !shadowed {
		applyLogSubsystemToTree(tree, canonicalSub, cand.value, canonicalKey, cand.layer, isSyslog, isConfigPath, readOnly)
	}
	return true, nil
}

func applyLogSubsystemToTree(tree *Tree, subName, value, canonicalKey, layer string, isSyslog, isConfigPath, readOnly bool) {
	if !isConfigPath && layer != layerCLI {
		// Shorthand ze.log.<subsys> is read directly by slogutil; still record
		// INFO if the config tree explicitly configured the same subsystem.
		if !readOnly && hasExistingLogSubsystem(tree, subName, isSyslog) {
			recordAndLogConfigOverride(canonicalKey, layer, value, false)
		}
		return
	}
	hadConfig := hasExistingLogSubsystem(tree, subName, isSyslog)
	var parent *Tree
	var leafName string
	if isSyslog {
		parent = ensurePathContainers(tree, []string{sectionSystem, "log", "syslog"})
		leafName = "facility"
	} else {
		parent = ensurePathContainers(tree, []string{sectionSystem, "log"})
		leafName = "level"
	}
	lowerVal := strings.ToLower(value)
	entry := NewTree()
	entry.Set(leafName, lowerVal)
	parent.AddListEntry("subsystem", subName, entry)
	if !readOnly {
		if isConfigPath {
			propagateWinningConfigPathToEnv(canonicalKey, lowerVal, layer)
		}
		if hadConfig {
			recordAndLogConfigOverride(canonicalKey, layer, value, false)
		}
	}
}

func hasExistingLogSubsystem(tree *Tree, subName string, isSyslog bool) bool {
	if tree == nil {
		return false
	}
	sys := tree.GetContainer(sectionSystem)
	if sys == nil {
		return false
	}
	logTree := sys.GetContainer("log")
	if logTree == nil {
		return false
	}
	target := logTree
	if isSyslog {
		target = logTree.GetContainer("syslog")
		if target == nil {
			return false
		}
	}
	entries := target.GetList("subsystem")
	if entries == nil {
		return false
	}
	_, exists := entries[subName]
	return exists
}

func classifyAndApplySchemaNode(
	tree *Tree,
	schema *Schema,
	path []string,
	node Node,
	cand envCandidate,
	shadowedNorms map[string]bool,
	readOnly bool,
) *env.ScanFinding {
	canonicalKey := configPathEnvKey(path)

	if !isOverridableSchemaNode(node) {
		if _, isList := node.(*ListNode); isList {
			f := noOverrideListFinding(cand.rawName, path)
			return &f
		}
		f := nonOverridableContainerFinding(cand.rawName, path, node)
		return &f
	}

	if err := validateConfigPathValue(schema, path, node, cand.value); err != nil {
		secret := isSecretSchemaNode(node)
		f := invalidEnvValueFinding(cand.rawName, canonicalKey, secret, err.Error(), exampleForNode(node))
		return &f
	}

	if tree == nil {
		return nil
	}
	if shadowedNorms[env.Normalize(cand.rawName)] {
		return nil
	}

	hadConfig := applyValidatedNodeOverride(tree, schema, path, node, cand.value)
	if !readOnly {
		if targetEnvKey := linkedEnvKeyForConfigPath(canonicalKey); targetEnvKey != "" {
			propagateWinningConfigPathToEnv(targetEnvKey, cand.value, cand.layer)
		}
		if hadConfig {
			recordAndLogConfigOverride(canonicalKey, cand.layer, cand.value, isSecretSchemaNode(node))
		}
	}
	return nil
}

func envPlumbingConfigKey(p envPlumbing) string {
	var tb textbuf.Buffer
	tb.Str("ze.environment.")
	if p.section != "" {
		tb.Str(p.section).Byte('.')
	}
	return tb.Str(p.option).String()
}

// linkedEnvKeyForConfigPath returns the registered shorthand env key backed by
// canonicalKey when one exists (for system/log/* and surviving environment/*
// plumbed settings), or "" otherwise.
func linkedEnvKeyForConfigPath(canonicalKey string) string {
	switch canonicalKey {
	case "ze.system.log.level":
		return "ze.log"
	case "ze.system.log.relay":
		return "ze.log.relay"
	case "ze.system.log.syslog.facility":
		return "ze.log.syslog.facility"
	}
	for _, p := range envPlumbingTable {
		if envPlumbingConfigKey(p) == canonicalKey {
			return p.envKey
		}
	}
	return ""
}

// propagateWinningConfigPathToEnv mirrors a non-shadowed CLI or OS env
// config-path override into its linked shorthand env key so ApplySystemLogConfig
// and ApplyEnvConfig apply the higher-layer value instead of a shadowed spelling
// or a previously published config value.
func propagateWinningConfigPathToEnv(targetEnvKey, value, layer string) {
	if targetEnvKey == "" {
		return
	}
	if value == "" {
		return
	}
	if layer == layerCLI {
		if !env.HasCLI(targetEnvKey) {
			env.SetCLI(targetEnvKey, value)
		}
		return
	}
	if layer == layerEnv {
		if !env.HasCLI(targetEnvKey) && env.IsRegistered(targetEnvKey) {
			_ = env.Set(targetEnvKey, value)
		}
	}
}

func recordAndLogConfigOverride(canonicalKey, winningLayer, value string, secret bool) {
	ov := env.CrossLayerOverride{
		Key:             canonicalKey,
		WinningLayer:    winningLayer,
		OverriddenLayer: layerConfig,
		Value:           value,
		Secret:          secret,
	}
	env.RecordCrossLayerOverride(ov)
	logCrossLayerOverrideInfo(applyEnvLogger(), ov)
}

func isOverridableSchemaNode(node Node) bool {
	switch n := node.(type) {
	case *LeafNode:
		return !n.ConfigTemplate
	case *ValueOrArrayNode, *BracketLeafListNode, *MultiLeafNode:
		return true
	case *ListNode:
		return !n.NoOverride && !nodeContainsConfigTemplate(n)
	case *ContainerNode:
		return n.Presence
	default:
		return false
	}
}

// nodeContainsConfigTemplate reports whether node or any descendant within schema
// depth holds a ze:config-template leaf.
func nodeContainsConfigTemplate(node ChildProvider) bool {
	for _, name := range node.Children() {
		switch child := node.Get(name).(type) {
		case *LeafNode:
			if child.ConfigTemplate {
				return true
			}
		case ChildProvider:
			if nodeContainsConfigTemplate(child) {
				return true
			}
		}
	}
	return false
}

func isBoolOrPresenceNode(node Node) bool {
	switch n := node.(type) {
	case *LeafNode:
		return n.Type == TypeBool || n.Type == TypeEmpty
	case *ContainerNode:
		return n.Presence
	default:
		return false
	}
}

// isSecretSchemaNode reports whether an override of node can hold a secret: node
// is a leaf that leafHidesLine names, or it holds one at any depth. Every report
// of an override asks this, because an override of a list carries whole entries.
// Recursion is bounded by YANG schema tree depth.
func isSecretSchemaNode(node Node) bool {
	if leaf, ok := node.(*LeafNode); ok {
		return leafHidesLine(leaf)
	}
	if list, ok := node.(*ListNode); ok && leafHidesLine(list.KeyLeaf) {
		return true
	}
	parent, hasChildren := node.(ChildProvider)
	if !hasChildren {
		return false
	}
	return slices.ContainsFunc(parent.Children(), func(name string) bool {
		return isSecretSchemaNode(parent.Get(name))
	})
}

func parseEnvBoolSpelling(raw string) (val, ok bool) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "enabled" {
		return true, true
	}
	if trimmed == "disabled" {
		return false, true
	}
	b, err := ParseBoolStrict(trimmed)
	if err != nil {
		return false, false
	}
	return b, true
}

func validateConfigPathValue(schema *Schema, path []string, node Node, raw string) error {
	switch n := node.(type) {
	case *LeafNode:
		if n.Type == TypeEmpty {
			if _, ok := parseEnvBoolSpelling(raw); !ok {
				return fmt.Errorf("presence flag %s expects a boolean value (true/false), got %q", strings.Join(path, " "), raw)
			}
			return nil
		}
		if n.Type == TypeBool {
			b, ok := parseEnvBoolSpelling(raw)
			if !ok {
				return fmt.Errorf("leaf %s expects a boolean value (true/false), got %q", strings.Join(path, " "), raw)
			}
			normVal := configFalse
			if b {
				normVal = configTrue
			}
			return ValidateLeafValue(n, path, normVal)
		}
		return ValidateLeafValue(n, path, raw)

	case *ValueOrArrayNode:
		return validateCommaLeafList(n.memberLeaf(), path, raw)
	case *BracketLeafListNode:
		return validateCommaLeafList(n.memberLeaf(), path, raw)
	case *MultiLeafNode:
		return validateCommaLeafList(n.memberLeaf(), path, raw)

	case *ContainerNode:
		if !n.Presence {
			return fmt.Errorf("%s is a container and holds no value", strings.Join(path, " "))
		}
		if _, ok := parseEnvBoolSpelling(raw); !ok {
			return fmt.Errorf("presence container %s expects a boolean value (true/false), got %q", strings.Join(path, " "), raw)
		}
		return nil

	case *ListNode:
		if isSystemNameServerPath(path) {
			if _, err := network.ParseNameServerSpecs(raw); err != nil {
				if opErr, ok := errors.AsType[*opererr.Error](err); ok {
					return errors.New(opErr.Problem())
				}
				return err
			}
			return nil
		}
		_, err := parseListOverrideEntries(schema, path, n, raw)
		return err

	default:
		return fmt.Errorf("%s cannot be overridden from the environment", strings.Join(path, " "))
	}
}

func validateCommaLeafList(member *LeafNode, path []string, raw string) error {
	items, err := splitCommaEntries(raw)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return fmt.Errorf("leaf-list %s expects at least one member", strings.Join(path, " "))
	}
	for _, item := range items {
		if err := ValidateLeafValue(member, path, item); err != nil {
			return err
		}
	}
	return nil
}

type parsedListOverride struct {
	key  string
	tree *Tree
}

// parseListOverrideEntries parses comma-separated Choice C-3 list entries using
// Ze's existing config entry parsers (Parser.ParseAt for braced entries, and
// splitQuotedTokens + ValidateListKey + ParseInlineArgs + YANG leaf/mandatory
// validation for inline entries). Never splits on dots or colons so IPv4, IPv6,
// and dotted hostnames work unambiguously.
func parseListOverrideEntries(schema *Schema, path []string, listNode *ListNode, raw string) ([]parsedListOverride, error) {
	specs, err := splitCommaEntries(raw)
	if err != nil {
		return nil, err
	}
	if len(specs) == 0 {
		return nil, fmt.Errorf("list %s expects at least one entry", strings.Join(path, " "))
	}

	parentPath := path[:len(path)-1]
	listName := path[len(path)-1]
	entries := make([]parsedListOverride, 0, len(specs))

	for _, spec := range specs {
		if strings.ContainsRune(spec, '{') {
			parsed, parseErr := parseBracedListEntry(schema, parentPath, listName, spec)
			if parseErr != nil {
				return nil, parseErr
			}
			entries = append(entries, parsed...)
			continue
		}
		entry, parseErr := parseInlineListOverrideEntry(path, listNode, spec)
		if parseErr != nil {
			return nil, parseErr
		}
		entries = append(entries, entry)
	}

	if err := validateListEntriesMandatory(path, entries); err != nil {
		return nil, err
	}
	return entries, nil
}

func parseBracedListEntry(schema *Schema, parentPath []string, listName, spec string) ([]parsedListOverride, error) {
	p := NewParser(schema)
	frag, err := p.ParseAt(listName+" "+spec, parentPath)
	if err != nil {
		return nil, err
	}
	ordered := frag.GetListOrdered(listName)
	if len(ordered) == 0 {
		return nil, fmt.Errorf("list %s entry %q produced no entries", listName, spec)
	}
	out := make([]parsedListOverride, 0, len(ordered))
	for _, entry := range ordered {
		if entry.Value != nil {
			out = append(out, parsedListOverride{key: entry.Key, tree: entry.Value})
		}
	}
	return out, nil
}

func parseInlineListOverrideEntry(path []string, listNode *ListNode, spec string) (parsedListOverride, error) {
	tokens, err := splitQuotedTokens(spec)
	if err != nil {
		return parsedListOverride{}, err
	}
	if len(tokens) == 0 {
		return parsedListOverride{}, fmt.Errorf("empty entry for list %s", strings.Join(path, " "))
	}

	key := tokens[0]
	if err := ValidateListKey(listNode, path, key); err != nil {
		return parsedListOverride{}, err
	}
	key = listNode.normalizeFirstKey(key)

	entryTree := NewTree()
	if len(tokens) > 1 {
		parsed, err := ParseInlineArgs(listNode, tokens[1:])
		if err != nil {
			return parsedListOverride{}, err
		}
		entryTree = parsed
	}

	entryPath := append(slices.Clip(path), key)
	if err := validateTreeAgainstChildren(listNode, entryTree, entryPath); err != nil {
		return parsedListOverride{}, err
	}
	return parsedListOverride{key: key, tree: entryTree}, nil
}

// validateTreeAgainstChildren validates every leaf and child subtree in entry
// against parent's YANG restrictions (ranges, enums, patterns, unions, lengths).
// Recursion is bounded by schema tree depth.
func validateTreeAgainstChildren(parent ChildProvider, entry *Tree, path []string) error {
	for _, name := range entry.Values() {
		child := parent.Get(name)
		if child == nil {
			return fmt.Errorf("unknown field %q under %s", name, strings.Join(path, " "))
		}
		childPath := append(slices.Clip(path), name)
		val, _ := entry.Get(name)
		if err := ValidateNodeValue(child, childPath, val); err != nil {
			return err
		}
	}
	for _, cname := range entry.ContainerNames() {
		child := parent.Get(cname)
		if child == nil {
			return fmt.Errorf("unknown container %q under %s", cname, strings.Join(path, " "))
		}
		cp, ok := child.(ChildProvider)
		if !ok {
			continue
		}
		if err := validateTreeAgainstChildren(cp, entry.GetContainer(cname), append(slices.Clip(path), cname)); err != nil {
			return err
		}
	}
	return nil
}

// validateListEntriesMandatory verifies mandatory sub-leaves and custom
// validators on parsed list entries using the linked YANGValidator.
func validateListEntriesMandatory(path []string, entries []parsedListOverride) error {
	if len(path) == 0 {
		return nil
	}
	validator, err := YANGValidator()
	if err != nil {
		return fmt.Errorf("load YANG validator: %w", err)
	}
	if validator == nil {
		return nil
	}

	tempRoot := NewTree()
	parent := ensurePathContainers(tempRoot, path[:len(path)-1])
	listName := path[len(path)-1]
	for _, e := range entries {
		parent.AddListEntry(listName, e.key, e.tree)
	}

	section := path[0]
	var sectionData map[string]any
	if len(path) == 1 {
		sectionData = tempRoot.ToMap()
	} else if secTree := tempRoot.GetContainer(section); secTree != nil {
		sectionData = secTree.ToMap()
	}
	if sectionData == nil {
		return nil
	}

	prefix := strings.Join(path, "/")
	for _, ve := range validator.ValidateTreeAllModules(section, sectionData) {
		if !strings.HasPrefix(ve.Path, prefix) {
			continue
		}
		return errors.New(ve.Message)
	}
	return nil
}

func applyValidatedNodeOverride(tree *Tree, schema *Schema, path []string, node Node, raw string) (hadConfig bool) {
	parent := ensurePathContainers(tree, path[:len(path)-1])
	name := path[len(path)-1]

	switch n := node.(type) {
	case *LeafNode:
		_, hadConfig = parent.Get(name)
		if n.Type == TypeEmpty {
			b, _ := parseEnvBoolSpelling(raw)
			if b {
				parent.Set(name, configTrue)
			} else {
				parent.removeValue(name)
			}
			return hadConfig
		}
		val := raw
		if n.Type == TypeBool {
			b, _ := parseEnvBoolSpelling(raw)
			if b {
				val = configTrue
			} else {
				val = configFalse
			}
		}
		parent.Set(name, NormalizeLeafNodeValue(n, val))
		return hadConfig

	case *ValueOrArrayNode:
		hadConfig = len(parent.GetSlice(name)) > 0
		items, _ := splitCommaEntries(raw)
		for i := range items {
			items[i] = NormalizeLeafListMember(n, items[i])
		}
		parent.SetLeafListMembers(name, items)
		return hadConfig

	case *BracketLeafListNode:
		hadConfig = len(parent.GetSlice(name)) > 0
		items, _ := splitCommaEntries(raw)
		for i := range items {
			items[i] = NormalizeLeafListMember(n, items[i])
		}
		parent.SetLeafListMembers(name, items)
		return hadConfig

	case *MultiLeafNode:
		hadConfig = len(parent.GetSlice(name)) > 0
		items, _ := splitCommaEntries(raw)
		parent.SetSlice(name, items)
		return hadConfig

	case *ContainerNode:
		_, hasVal := parent.Get(name)
		hadConfig = hasVal || parent.GetContainer(name) != nil
		b, _ := parseEnvBoolSpelling(raw)
		if b {
			parent.Set(name, configTrue)
		} else {
			parent.removeValue(name)
			parent.RemoveContainer(name)
		}
		return hadConfig

	case *ListNode:
		hadConfig = len(parent.GetList(name)) > 0
		if isSystemNameServerPath(path) {
			specs, err := network.ParseNameServerSpecs(raw)
			if err != nil {
				return false
			}
			parent.RemoveList(name)
			for _, s := range specs {
				entryTree := NewTree()
				src := s.Source
				if !src.IsStated() {
					src = network.SourceAddressAuto()
				}
				entryTree.Set("source-address", src.String())
				parent.AddListEntry(name, s.Address, entryTree)
			}
			return hadConfig
		}
		entries, err := parseListOverrideEntries(schema, path, n, raw)
		if err != nil {
			return false
		}
		parent.RemoveList(name)
		for _, e := range entries {
			parent.AddListEntry(name, e.key, e.tree)
		}
		return hadConfig
	}

	return false
}

func isSystemNameServerPath(path []string) bool {
	if len(path) != 2 {
		return false
	}
	if path[0] != "system" {
		return false
	}
	return path[1] == "name-server"
}

func ensurePathContainers(root *Tree, segments []string) *Tree {
	cur := root
	for _, seg := range segments {
		cur = cur.GetOrCreateContainer(seg)
	}
	return cur
}

// splitCommaEntries splits raw on commas outside double quotes, trimming
// whitespace around each entry. Preserves quoted content intact so values
// containing spaces, colons, dots, or commas stay intact.
func splitCommaEntries(raw string) ([]string, error) {
	var parts []string
	var cur textbuf.Buffer
	inQuotes := false
	escaped := false

	for i := range len(raw) {
		ch := raw[i]
		if escaped {
			cur.Byte(ch)
			escaped = false
			continue
		}
		if ch == '\\' && inQuotes {
			cur.Byte(ch)
			escaped = true
			continue
		}
		if ch == '"' {
			inQuotes = !inQuotes
			cur.Byte(ch)
			continue
		}
		if ch == ',' && !inQuotes {
			entry := strings.TrimSpace(cur.String())
			if entry == "" {
				return nil, fmt.Errorf("empty entry in comma-separated list %q", raw)
			}
			parts = append(parts, entry)
			cur.Reset()
			continue
		}
		cur.Byte(ch)
	}
	if inQuotes {
		return nil, fmt.Errorf("unterminated quote in %q", raw)
	}
	last := strings.TrimSpace(cur.String())
	if last == "" {
		if len(parts) > 0 {
			return nil, fmt.Errorf("trailing comma in comma-separated list %q", raw)
		}
		return nil, nil
	}
	parts = append(parts, last)
	return parts, nil
}

// resolveConfigPath resolves a ze.<config-path> / ZE_<CONFIG_PATH> variable
// against schema.root using separator-agnostic matching (dots, hyphens, and
// underscores fold to underscores).
func resolveConfigPath(schema *Schema, rawName string) ([]string, Node, bool) {
	if schema == nil {
		return nil, nil, false
	}
	if schema.root == nil {
		return nil, nil, false
	}
	norm := env.Normalize(rawName)
	if !strings.HasPrefix(norm, "ze_") {
		return nil, nil, false
	}
	rem := strings.TrimPrefix(norm, "ze_")
	if rem == "" {
		return nil, nil, false
	}
	return resolveSchemaSuffix(schema.root, rem, nil)
}

// resolveSchemaSuffix matches rem against children of cp, preferring exact
// matches and then longest container prefix matches. Recursion is bounded by
// YANG schema tree depth.
func resolveSchemaSuffix(cp ChildProvider, rem string, prefix []string) ([]string, Node, bool) {
	type containerCandidate struct {
		name string
		norm string
		node *ContainerNode
	}
	var containers []containerCandidate

	for _, childName := range cp.Children() {
		childNorm := env.Normalize(childName)
		child := cp.Get(childName)
		if rem == childNorm {
			return append(slices.Clip(prefix), childName), child, true
		}
		if strings.HasPrefix(rem, childNorm+"_") {
			if c, ok := child.(*ContainerNode); ok {
				containers = append(containers, containerCandidate{
					name: childName,
					norm: childNorm,
					node: c,
				})
			}
		}
	}

	// Prefer longest normalized segment match first to avoid prefix ambiguity.
	slices.SortFunc(containers, func(a, b containerCandidate) int {
		if len(a.norm) != len(b.norm) {
			if len(a.norm) > len(b.norm) {
				return -1
			}
			return 1
		}
		return strings.Compare(a.name, b.name)
	})

	for _, c := range containers {
		rest := rem[len(c.norm)+1:]
		if path, node, ok := resolveSchemaSuffix(c.node, rest, append(slices.Clip(prefix), c.name)); ok {
			return path, node, true
		}
	}
	return nil, nil, false
}

// noOverrideList answers the path of the list marked ze:no-override that rawName
// names, or names something below. resolveConfigPath stops at a list, so a name
// for one entry, or for a leaf of an entry, resolves to nothing there.
func noOverrideList(schema *Schema, rawName string) (path []string, marked bool) {
	if schema.root == nil {
		return nil, false
	}
	rem, inNamespace := strings.CutPrefix(env.Normalize(rawName), "ze_")
	if !inNamespace {
		return nil, false
	}
	return noOverrideListSuffix(schema.root, rem, nil)
}

// noOverrideListSuffix matches rem against the containers and lists below cp.
// Recursion is bounded by YANG schema tree depth.
func noOverrideListSuffix(cp ChildProvider, rem string, prefix []string) (path []string, marked bool) {
	for _, name := range cp.Children() {
		norm := env.Normalize(name)
		rest, below := strings.CutPrefix(rem, norm+"_")
		if !below && rem != norm {
			continue
		}
		childPath := append(slices.Clip(prefix), name)
		child := cp.Get(name)
		if list, ok := child.(*ListNode); ok && list.NoOverride {
			return childPath, true
		}
		if !below {
			continue
		}
		container, ok := child.(*ContainerNode)
		if !ok {
			continue
		}
		if found, ok := noOverrideListSuffix(container, rest, childPath); ok {
			return found, true
		}
	}
	return nil, false
}

// findReadOnlyYANGPath searches all linked YANG modules (including -cmd and
// config false subtrees) for a read-only or operational path matching rawName.
func findReadOnlyYANGPath(resolved *yang.Resolved, rawName string) ([]string, bool) {
	if resolved == nil {
		return nil, false
	}
	norm := env.Normalize(rawName)
	if !strings.HasPrefix(norm, "ze_") {
		return nil, false
	}
	rem := strings.TrimPrefix(norm, "ze_")
	if rem == "" {
		return nil, false
	}

	for _, modName := range resolved.ModuleNames() {
		root := resolved.ModuleRoot(modName)
		if path, node, ok := resolveYANGCursorSuffix(root, rem, nil); ok {
			if node != nil && (node.ReadOnly() || node.IsOperation() || node.IsOperationSection()) {
				return path, true
			}
		}
	}
	return nil, false
}

// resolveYANGCursorSuffix resolves rem against a yang.Cursor tree.
// Recursion is bounded by YANG schema tree depth.
func resolveYANGCursorSuffix(cur yang.Cursor, rem string, prefix []string) ([]string, *model.Node, bool) {
	type branchCandidate struct {
		name   string
		norm   string
		cursor yang.Cursor
	}
	var branches []branchCandidate

	for child := range cur.Children() {
		node := child.Node()
		if node == nil {
			continue
		}
		if isChoiceOrCaseNode(node.Kind) {
			if path, matched, ok := resolveYANGCursorSuffix(child, rem, prefix); ok {
				return path, matched, true
			}
			continue
		}
		childNorm := env.Normalize(node.Name)
		if rem == childNorm {
			return append(slices.Clip(prefix), node.Name), node, true
		}
		if strings.HasPrefix(rem, childNorm+"_") {
			branches = append(branches, branchCandidate{
				name:   node.Name,
				norm:   childNorm,
				cursor: child,
			})
		}
	}

	slices.SortFunc(branches, func(a, b branchCandidate) int {
		if len(a.norm) != len(b.norm) {
			if len(a.norm) > len(b.norm) {
				return -1
			}
			return 1
		}
		return strings.Compare(a.name, b.name)
	})

	for _, b := range branches {
		rest := rem[len(b.norm)+1:]
		if path, matched, ok := resolveYANGCursorSuffix(b.cursor, rest, append(slices.Clip(prefix), b.name)); ok {
			return path, matched, true
		}
	}
	return nil, nil, false
}

func isChoiceOrCaseNode(kind model.NodeKind) bool {
	if kind == model.NodeChoice {
		return true
	}
	return kind == model.NodeCase
}

func configPathEnvKey(path []string) string {
	var tb textbuf.Buffer
	return tb.Str("ze.").Join(path, ".").String()
}

// collectAllValidEnvKeys gathers every registered env key, concrete logging
// subsystem key, and overridable YANG config-path key for "did you mean?" hints.
func collectAllValidEnvKeys(schema *Schema, knownSubs map[string]string) []string {
	seen := make(map[string]bool)
	add := func(k string) {
		if k == "" {
			return
		}
		if strings.ContainsRune(k, '<') {
			return
		}
		seen[k] = true
	}

	for _, e := range env.Entries() {
		add(e.Key)
	}
	for _, sub := range knownSubs {
		add("ze.log." + sub)
		add("ze.log.syslog." + sub)
	}
	if schema != nil && schema.root != nil {
		collectOverridablePaths(schema.root, nil, add)
	}

	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// collectOverridablePaths walks schema containers to list all overridable
// ze.<config-path> keys. Recursion is bounded by YANG schema tree depth.
func collectOverridablePaths(cp ChildProvider, prefix []string, emit func(string)) {
	for _, childName := range cp.Children() {
		child := cp.Get(childName)
		childPath := append(slices.Clip(prefix), childName)
		if isOverridableSchemaNode(child) {
			emit(configPathEnvKey(childPath))
		}
		if c, ok := child.(*ContainerNode); ok {
			collectOverridablePaths(c, childPath, emit)
		}
	}
}

func overlapToScanFinding(ov env.OverlapFinding) env.ScanFinding {
	var detail textbuf.Buffer
	detail.Str("overlapping environment variables for ").Str(ov.CanonicalKey).
		Str(": ").Str(ov.WinnerName).Str(" shadows ").Join(ov.Shadowed, ", ").
		Str(" (").Str(ov.Reason).Str(")")

	var fix textbuf.Buffer
	for i, name := range ov.Shadowed {
		if i > 0 {
			fix.Str(" && ")
		}
		fix.Str("unset ").Str(name)
	}

	return env.ScanFinding{
		Kind:    env.ScanFindingKeyOverlap,
		Key:     ov.CanonicalKey,
		RawName: ov.WinnerName,
		Detail:  detail.String(),
		Fix:     fix.String(),
	}
}

func unknownEnvKeyFinding(rawName string, validKeys []string) env.ScanFinding {
	normalizedDot := strings.ReplaceAll(env.Normalize(rawName), "_", ".")
	suggestion := suggest.Command(normalizedDot, validKeys)

	var detail textbuf.Buffer
	detail.Str("unrecognized environment variable ").Str(rawName).
		Str(" matches no registered setting, logging subsystem, or writable configuration path, so it has no effect")
	if suggestion != "" {
		detail.Str("; did you mean ").Str(suggestion).Byte('?')
	}

	var fix textbuf.Buffer
	fix.Str("unset ").Str(rawName)
	if suggestion != "" {
		fix.Str(" # or use ").Str(env.ShellName(suggestion))
	}

	return env.ScanFinding{
		Kind:       env.ScanFindingUnknownKey,
		Key:        normalizedDot,
		RawName:    rawName,
		Suggestion: suggestion,
		Detail:     detail.String(),
		Fix:        fix.String(),
	}
}

func nonOverridableReadOnlyFinding(rawName string, path []string) env.ScanFinding {
	canonicalKey := configPathEnvKey(path)
	var detail textbuf.Buffer
	detail.Str("environment variable ").Str(rawName).
		Str(" targets read-only (config false) path ").Join(path, " ").
		Str(", which cannot be overridden from the environment, so it has no effect")

	var fix textbuf.Buffer
	fix.Str("unset ").Str(rawName).Str(" # operational path; run 'ze ").Join(path, " ").Str("' instead")

	return env.ScanFinding{
		Kind:    env.ScanFindingNonOverridable,
		Key:     canonicalKey,
		RawName: rawName,
		Detail:  detail.String(),
		Fix:     fix.String(),
	}
}

// configPlace says where in the configuration the entries of the list at path are
// written.
func configPlace(path []string) string {
	if len(path) < 2 {
		return "at the top level"
	}
	return "under " + strings.Join(path[:len(path)-1], " ")
}

// noOverrideListFinding reports a variable that names the ze:no-override list at
// listPath, or something below it. It holds no value.
func noOverrideListFinding(rawName string, listPath []string) env.ScanFinding {
	var detail textbuf.Buffer
	detail.Str("environment variable ").Str(rawName).
		Str(" names the list ").Join(listPath, " ").
		Str(", which only the configuration can hold, so it has no effect and Ze uses the list of the configuration")

	var fix textbuf.Buffer
	fix.Str("unset ").Str(rawName).
		Str(" # write the ").Str(listPath[len(listPath)-1]).
		Str(" in the configuration, ").Str(configPlace(listPath))

	return env.ScanFinding{
		Kind:    env.ScanFindingNonOverridable,
		Key:     configPathEnvKey(listPath),
		RawName: rawName,
		Detail:  detail.String(),
		Fix:     fix.String(),
	}
}

// noOverrideOptionRefusal refuses an option that names the ze:no-override list at
// listPath, or something below it. It holds no value.
func noOverrideOptionRefusal(flagName string, listPath []string) *opererr.Error {
	list := strings.Join(listPath, " ")
	return opererr.New(flagName+" cannot set the list "+list,
		"only the configuration can hold this list, because Ze checks its entries when it reads the configuration",
		"ze config edit   (write the "+listPath[len(listPath)-1]+" "+configPlace(listPath)+", then start ze without the option)")
}

func nonOverridableContainerFinding(rawName string, path []string, node Node) env.ScanFinding {
	canonicalKey := configPathEnvKey(path)
	var detail textbuf.Buffer
	detail.Str("environment variable ").Str(rawName).
		Str(" targets configuration container ").Join(path, " ").
		Str(", which holds child settings rather than a single value, so it has no effect")

	var fix textbuf.Buffer
	fix.Str("unset ").Str(rawName)
	if c, ok := node.(*ContainerNode); ok && len(c.Children()) > 0 {
		exampleChild := append(slices.Clip(path), c.Children()[0])
		fix.Str(" # set a child leaf such as ").Str(env.ShellName(configPathEnvKey(exampleChild)))
	}

	return env.ScanFinding{
		Kind:    env.ScanFindingNonOverridable,
		Key:     canonicalKey,
		RawName: rawName,
		Detail:  detail.String(),
		Fix:     fix.String(),
	}
}

func invalidEnvValueFinding(rawName, canonicalKey string, secret bool, reason, example string) env.ScanFinding {
	var detail textbuf.Buffer
	detail.Str("environment variable ").Str(rawName).Str(" (").Str(canonicalKey).Str(") has an invalid value")
	if secret {
		// The reason can quote a part of the value, so both stay out.
		detail.Str(" (the value and the reason are hidden, because the setting can hold a secret)")
	} else if reason != "" {
		detail.Str(": ").Str(reason)
	}
	detail.Str("; ze ignored the override")

	var fix textbuf.Buffer
	if example == "" {
		fix.Str("unset ").Str(rawName)
	} else {
		fix.Str("export ").Str(env.ShellName(canonicalKey)).Byte('=')
		if strings.ContainsAny(example, " \t") {
			fix.Str(strconv.Quote(example))
		} else {
			fix.Str(example)
		}
	}

	return env.ScanFinding{
		Kind:    env.ScanFindingInvalidValue,
		Key:     canonicalKey,
		RawName: rawName,
		Detail:  detail.String(),
		Fix:     fix.String(),
	}
}

func exampleForNode(node Node) string {
	switch n := node.(type) {
	case *LeafNode:
		if n.Default != "" {
			return n.Default
		}
		if len(n.Enums) > 0 {
			return n.Enums[0]
		}
		switch n.Type {
		case TypeBool, TypeEmpty:
			return configTrue
		case TypeDuration:
			return "5s"
		case TypeUint16, TypeUint32, TypeUint64, TypeInt:
			return "1"
		case TypeString, TypeIPv4, TypeIPv6, TypeIP, TypePrefix, TypeASN, TypeDecimal64:
			return ""
		default:
			return ""
		}
	case *ContainerNode:
		if n.Presence {
			return configTrue
		}
	case *ListNode:
		var keyEx string
		switch n.KeyType {
		case TypeIP, TypeIPv4:
			keyEx = "192.0.2.53"
		case TypeIPv6:
			keyEx = "2001:db8::53"
		case TypeString, TypePrefix, TypeASN, TypeUint16, TypeUint32, TypeUint64, TypeInt, TypeBool, TypeEmpty, TypeDuration, TypeDecimal64:
			return ""
		default:
			return ""
		}
		if _, ok := n.Get("source-address").(*LeafNode); ok {
			return keyEx + " source-address auto"
		}
		return keyEx
	}
	return ""
}

func lookupKnownSubsystem(subNorm string, knownSubs, subPrefixes map[string]string) (string, bool) {
	if canonical, ok := knownSubs[subNorm]; ok {
		return canonical, true
	}
	if canonical, ok := subPrefixes[subNorm]; ok {
		return canonical, true
	}
	return "", false
}
