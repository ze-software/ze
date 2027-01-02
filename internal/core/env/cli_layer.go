// Design: docs/architecture/config/environment.md -- CLI override layer, derived flag names, and startup env scan
// Overview: env.go -- centralized env var lookup

package env

import (
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// cliFlagSeparators rewrites env-key separators to hyphens for GNU long flags.
var cliFlagSeparators = strings.NewReplacer(".", "-", "_", "-")

// CLIFlagName derives the canonical GNU long option name ("--<kebab>") for a
// registered environment key: strips a leading "ze." prefix, lowercases, and
// replaces "." and "_" with "-". Keys carrying "<" template markers (such as
// "ze.log.<subsystem>") and empty keys have no static flag name and return "".
// Safe for concurrent use: it touches no package state.
func CLIFlagName(key string) string {
	if key == "" {
		return ""
	}
	if strings.ContainsRune(key, '<') {
		return ""
	}
	trimmed := strings.TrimPrefix(strings.ToLower(key), "ze.")
	if trimmed == "" {
		return ""
	}
	var tb textbuf.Buffer
	return tb.Str("--").Str(cliFlagSeparators.Replace(trimmed)).String()
}

// ShellName returns the canonical POSIX shell variable spelling for key (e.g.
// "ZE_MCP_SECRET" for "ze.mcp.secret" or "exabgp_api_ack" for "exabgp.api.ack").
// Safe for concurrent use.
func ShellName(key string) string {
	if name, ok := shellName(key); ok {
		return name
	}
	norm := normalize(key)
	if strings.HasPrefix(norm, zeNamespace) {
		return strings.ToUpper(norm)
	}
	return norm
}

var (
	cliMu            sync.RWMutex
	cliOverrides     = make(map[string]string)
	cliCanonicalKeys = make(map[string]string)
	// cliSecrets holds what the last call for a key said of its value: true
	// after SetCLISecret. ShellSafe reads it.
	cliSecrets = make(map[string]bool)

	crossLayerMu        sync.RWMutex
	crossLayerOverrides []CrossLayerOverride
)

// SetCLI records a command-line override for key under the CLI layer
// (CLI > env > config > default). When the inherited OS environment also holds
// a non-empty value for key, SetCLI records a CrossLayerOverride (omitting
// values for Secret keys) without clearing secrets from the OS environment.
// A caller that knows the value can hold a secret although no registered entry
// says so (a configuration path) MUST call SetCLISecret instead.
// Safe for concurrent use.
func SetCLI(key, value string) {
	setCLI(key, value, false)
}

// SetCLISecret records a command-line override as SetCLI does. It never puts
// the value in the CrossLayerOverride record, and ShellSafe never gives it to a
// child process.
// Safe for concurrent use.
func SetCLISecret(key, value string) {
	setCLI(key, value, true)
}

func setCLI(key, value string, secret bool) {
	canonical := resolveAlias(key)
	norm := normalize(canonical)
	overrodeEnv := hasEnvValue(canonical)

	cliMu.Lock()
	cliOverrides[norm] = value
	cliCanonicalKeys[norm] = canonical
	cliSecrets[norm] = secret
	cliMu.Unlock()

	if overrodeEnv {
		RecordCrossLayerOverride(CrossLayerOverride{
			Key:             canonical,
			WinningLayer:    "cli",
			OverriddenLayer: "env",
			Value:           value,
			Secret:          secret || IsSecret(canonical),
		})
	}
}

// lookupCLI returns the CLI-layer value for canonical key, if any.
func lookupCLI(canonical string) (string, bool) {
	norm := normalize(canonical)
	cliMu.RLock()
	val, ok := cliOverrides[norm]
	cliMu.RUnlock()
	return val, ok
}

// ClearCLI removes all recorded command-line overrides and cross-layer
// override records. Intended for tests that invoke CLI flag parsing repeatedly
// in one process.
// Safe for concurrent use.
func ClearCLI() {
	cliMu.Lock()
	clear(cliOverrides)
	clear(cliCanonicalKeys)
	clear(cliSecrets)
	cliMu.Unlock()
	clearCrossLayerOverrides()
}

// HasCLI reports whether key currently holds a recorded command-line override.
// Safe for concurrent use.
func HasCLI(key string) bool {
	canonical := resolveAlias(key)
	norm := normalize(canonical)
	cliMu.RLock()
	_, ok := cliOverrides[norm]
	cliMu.RUnlock()
	return ok
}

// CLIOverrideEntries returns all recorded command-line overrides with their
// canonical key names, sorted by Name.
// Safe for concurrent use.
func CLIOverrideEntries() []RawEntry {
	cliMu.RLock()
	defer cliMu.RUnlock()
	if len(cliOverrides) == 0 {
		return nil
	}
	entries := make([]RawEntry, 0, len(cliOverrides))
	for norm, val := range cliOverrides {
		name := cliCanonicalKeys[norm]
		if name == "" {
			name = norm
		}
		entries = append(entries, RawEntry{Name: name, Value: val})
	}
	slices.SortFunc(entries, func(a, b RawEntry) int {
		return strings.Compare(a.Name, b.Name)
	})
	return entries
}

// RecordCrossLayerOverride records a normal override where a higher-priority
// layer replaced a value from a lower layer (CLI over env, CLI over config, or
// env over config). Repeated recordings for the same normalized key,
// WinningLayer, and OverriddenLayer update the existing entry in place. Values
// for Secret keys are always stripped before storage.
// Safe for concurrent use.
func RecordCrossLayerOverride(o CrossLayerOverride) {
	canonical, norm := crossLayerKey(o.Key)
	if isCrossLayerSecret(o, canonical) {
		o.Secret = true
		o.Value = ""
	}
	crossLayerMu.Lock()
	defer crossLayerMu.Unlock()
	for i := range crossLayerOverrides {
		if sameCrossLayerTarget(crossLayerOverrides[i], norm, o.WinningLayer, o.OverriddenLayer) {
			crossLayerOverrides[i] = o
			return
		}
	}
	crossLayerOverrides = append(crossLayerOverrides, o)
}

// RemoveCrossLayerOverride removes any recorded cross-layer override matching
// key (after alias and spelling normalization) and overriddenLayer.
// Safe for concurrent use.
func RemoveCrossLayerOverride(key, overriddenLayer string) {
	_, norm := crossLayerKey(key)
	crossLayerMu.Lock()
	defer crossLayerMu.Unlock()
	crossLayerOverrides = slices.DeleteFunc(crossLayerOverrides, func(o CrossLayerOverride) bool {
		if o.OverriddenLayer != overriddenLayer {
			return false
		}
		_, existingNorm := crossLayerKey(o.Key)
		return existingNorm == norm
	})
}

func crossLayerKey(key string) (canonical, norm string) {
	canonical = resolveAlias(key)
	norm = normalize(canonical)
	if owner, ok := spellings[norm]; ok {
		canonical = owner
		norm = normalize(canonical)
	}
	return canonical, norm
}

func isCrossLayerSecret(o CrossLayerOverride, canonical string) bool {
	if o.Secret {
		return true
	}
	if IsSecret(o.Key) {
		return true
	}
	return IsSecret(canonical)
}

func sameCrossLayerTarget(existing CrossLayerOverride, norm, winningLayer, overriddenLayer string) bool {
	if existing.WinningLayer != winningLayer {
		return false
	}
	if existing.OverriddenLayer != overriddenLayer {
		return false
	}
	_, existingNorm := crossLayerKey(existing.Key)
	return existingNorm == norm
}

// CrossLayerOverrides returns a snapshot copy of recorded cross-layer overrides.
// Safe for concurrent use.
func CrossLayerOverrides() []CrossLayerOverride {
	crossLayerMu.RLock()
	defer crossLayerMu.RUnlock()
	if len(crossLayerOverrides) == 0 {
		return nil
	}
	return slices.Clone(crossLayerOverrides)
}

// clearCrossLayerOverrides forgets all recorded cross-layer overrides.
// Safe for concurrent use.
func clearCrossLayerOverrides() {
	crossLayerMu.Lock()
	crossLayerOverrides = nil
	crossLayerMu.Unlock()
}

// hasEnvValue reports whether the OS environment cache holds a non-empty value
// for canonical or any of its registered aliases, without clearing Secret keys.
func hasEnvValue(canonical string) bool {
	ensureCache()
	cacheMu.RLock()
	defer cacheMu.RUnlock()
	if v := cache[normalize(canonical)]; v != "" {
		return true
	}
	if e, ok := registered[canonical]; ok {
		for _, alias := range e.Aliases {
			if v := cache[normalize(alias)]; v != "" {
				return true
			}
		}
	}
	return false
}

// ScanFindingKind classifies a boot-time environment scan diagnostic.
type ScanFindingKind uint8

const (
	// ScanFindingUnspecified is the zero value; no finding carries it.
	ScanFindingUnspecified ScanFindingKind = iota
	// ScanFindingUnknownKey names a ze.* / ZE_* variable matching no entry, subsystem, or YANG path.
	ScanFindingUnknownKey
	// ScanFindingNonOverridable names a ze.* / ZE_* variable targeting a read-only or non-overridable path.
	ScanFindingNonOverridable
	// ScanFindingKeyOverlap names two or more OS variables targeting the same setting.
	ScanFindingKeyOverlap
	// ScanFindingInvalidValue names a variable whose value fails type or constraint validation.
	ScanFindingInvalidValue
)

// OverlapFinding records two or more inherited OS environment spellings that
// resolve to the same canonical setting (such as dotted and underscore
// spellings, or canonical and alias keys).
type OverlapFinding struct {
	CanonicalKey string
	WinnerName   string
	Shadowed     []string
	Reason       string
}

// ScanFinding records one diagnostic produced by startup scanning of ze.* / ZE_*
// environment variables.
type ScanFinding struct {
	Kind       ScanFindingKind
	Key        string
	RawName    string
	Suggestion string
	Detail     string
	Fix        string
}

// CrossLayerOverride records a normal override where a higher-priority layer
// replaced a value set in a lower-priority layer (CLI over env, CLI over
// config, or env over config). Logged at INFO level only.
type CrossLayerOverride struct {
	Key             string
	WinningLayer    string
	OverriddenLayer string
	Value           string
	Secret          bool
}

// RawEntry is one raw name=value entry read from StartupEnviron.
type RawEntry struct {
	Name  string
	Value string
}

// ScanResult holds overlap findings and deferred ze.* entries discovered by
// ScanInherited for downstream schema and subsystem catalog classification.
type ScanResult struct {
	Overlaps []OverlapFinding
	Deferred []RawEntry
}

// ScanInherited inspects StartupEnviron for overlapping spellings and deferred
// ze.* / ZE_* entries to classify once the YANG schema and subsystem catalog
// are linked.
// Safe for concurrent use.
func ScanInherited() ScanResult {
	return scanEnviron(StartupEnviron())
}

// leNamespace is the normalized prefix of development launcher variables,
// which are outside Ze's product env scan.
const (
	leNamespace   = "le_"
	zeLENamespace = "ze_le_"
)

// leOrchestrationVars lists normalized ZE_* variables exported by the ./le
// development launcher, job admission layer, and toolchain into child test and
// build processes. They belong to the ./le harness rather than the ze daemon
// configuration surface, so ScanInherited ignores them rather than flagging
// them as unrecognized daemon settings.
var leOrchestrationVars = map[string]bool{
	"ze_run_job":               true,
	"ze_repo_root":             true,
	"ze_le_build_name":         true,
	"ze_bin":                   true,
	"ze_agent_id":              true,
	"ze_session_id":            true,
	"ze_admit_raw":             true,
	"ze_run_slots":             true,
	"ze_job_stall_seconds":     true,
	"ze_verify_max_lock_age":   true,
	"ze_verify_scope_packages": true,
	"ze_verify_scope_tags":     true,
	"ze_spec_wip_cap":          true,
	"ze_lint_jobs":             true,
	"ze_lint_memlimit":         true,
	"ze_vet_jobs":              true,
	"ze_tags":                  true,
	"ze_skip_suites":           true,
	"ze_verify_mode":           true,
	"ze_test_budget":           true,
	"ze_test_parallel_factor":  true,
}

type scanCandidate struct {
	name        string
	value       string
	isCanonical bool
	hasDot      bool
	index       int
}

type scanGroup struct {
	canonicalKey string
	exactReg     bool
	candidates   []scanCandidate
}

// scanEnviron classifies every ze.* / ZE_* variable and registered non-ze.
// variable in environ: groups spellings targeting the same setting to detect
// overlaps (canonical > alias, dot > underscore, last wins on tie), and places
// non-concrete entries (ze.<config-path> and prefix patterns like
// ze.log.<subsystem>) into Deferred for downstream YANG and subsystem-catalog
// resolution. Parent and child keys (e.g. ze.log and ze.log.bgp) normalize to
// distinct groups and are never reported as overlaps.
func scanEnviron(environ []string) ScanResult {
	groups := make(map[string]*scanGroup)

	for idx, entry := range environ {
		name, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if name == "" {
			continue
		}
		norm := normalize(name)
		if strings.HasPrefix(norm, leNamespace) {
			continue
		}
		if strings.HasPrefix(norm, zeLENamespace) {
			continue
		}
		if leOrchestrationVars[norm] {
			continue
		}
		inZe := strings.HasPrefix(norm, zeNamespace)
		isReg := isRegisteredSpelling(norm)
		if !inZe && !isReg {
			continue
		}

		owner, exactReg := spellings[norm]
		groupKey := norm
		isCanonical := true
		if exactReg {
			groupKey = owner
			isCanonical = norm == normalize(owner)
		}

		g, exists := groups[groupKey]
		if !exists {
			canonical := owner
			if !exactReg {
				canonical = strings.ReplaceAll(norm, "_", ".")
			}
			g = &scanGroup{
				canonicalKey: canonical,
				exactReg:     exactReg,
			}
			groups[groupKey] = g
		}
		g.candidates = append(g.candidates, scanCandidate{
			name:        name,
			value:       value,
			isCanonical: isCanonical,
			hasDot:      strings.ContainsRune(name, '.'),
			index:       idx,
		})
	}

	var result ScanResult
	for _, g := range groups {
		winner, reason := pickScanWinner(g.candidates)
		if !g.exactReg && winner.hasDot {
			g.canonicalKey = strings.ToLower(winner.name)
		}

		distinct := distinctCandidateNames(g.candidates, winner.name)
		if len(distinct) > 0 {
			result.Overlaps = append(result.Overlaps, OverlapFinding{
				CanonicalKey: g.canonicalKey,
				WinnerName:   winner.name,
				Shadowed:     distinct,
				Reason:       reason,
			})
		}
		if !g.exactReg {
			result.Deferred = append(result.Deferred, RawEntry{
				Name:  winner.name,
				Value: winner.value,
			})
		}
	}

	slices.SortFunc(result.Overlaps, func(a, b OverlapFinding) int {
		return strings.Compare(a.CanonicalKey, b.CanonicalKey)
	})
	slices.SortFunc(result.Deferred, func(a, b RawEntry) int {
		return strings.Compare(a.Name, b.Name)
	})
	return result
}

// pickScanWinner selects the winning environment entry from candidates under
// Ze's precedence rules: canonical > alias, then dot > underscore, then last
// entry on tie.
func pickScanWinner(candidates []scanCandidate) (winner scanCandidate, reason string) {
	winner = candidates[0]
	for _, c := range candidates[1:] {
		if candidateBeats(c, winner) {
			winner = c
		}
	}

	// Determine the decisive precedence rule against all other distinct names.
	wonByCanonical := false
	wonByDot := false
	for _, c := range candidates {
		if c.name == winner.name {
			continue
		}
		if winner.isCanonical && !c.isCanonical {
			wonByCanonical = true
		}
		if winner.isCanonical == c.isCanonical && winner.hasDot && !c.hasDot {
			wonByDot = true
		}
	}
	switch {
	case wonByCanonical:
		reason = "canonical key takes precedence over alias"
	case wonByDot:
		reason = "dotted spelling takes precedence over underscore spelling"
	default:
		reason = "last spelling in environment takes precedence"
	}
	return winner, reason
}

func candidateBeats(challenger, incumbent scanCandidate) bool {
	if challenger.isCanonical != incumbent.isCanonical {
		return challenger.isCanonical
	}
	if challenger.hasDot != incumbent.hasDot {
		return challenger.hasDot
	}
	return challenger.index > incumbent.index
}

func distinctCandidateNames(candidates []scanCandidate, winnerName string) []string {
	seen := make(map[string]bool)
	var shadowed []string
	for _, c := range candidates {
		if c.name == winnerName {
			continue
		}
		if seen[c.name] {
			continue
		}
		seen[c.name] = true
		shadowed = append(shadowed, c.name)
	}
	slices.Sort(shadowed)
	return shadowed
}
