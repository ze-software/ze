// Design: docs/architecture/config/syntax.md -- config file loading and plugin extraction
// Related: loader_extract.go -- environment service config extraction (web, mcp, lg, hub)

package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var errPluginAutoNotYetImplemented = errors.New("plugin 'auto' not yet implemented")

// LoadConfigResult holds the output of LoadConfig: a parsed config tree,
// resolved plugin list, judged candidate plugin selection, startup schema
// selectors, and derived config directory.
type LoadConfigResult struct {
	Tree       *Tree
	Plugins    []plugin.PluginConfig
	ConfigDir  string
	CLIPlugins []string
	// CandidateSelection is the exact candidate plugin selection loadConfig
	// computed through candidatePluginSelection and handed to
	// refuseDataPlaneMismatches: declared bus endpoints merged with the
	// process-recorded and caller --plugin lists, with no dependencies
	// expanded. HasCandidateSelection distinguishes an explicitly empty
	// selection from a LoadConfigResult constructed without one.
	CandidateSelection    []plugin.PluginConfig
	HasCandidateSelection bool
	// StampRelease is the release in the `# ze-schema:` stamp of the content
	// LoadConfig parsed, empty when that content carries none. Schema evolution
	// reads it, never the stamp of the bytes on disk afterwards: RecoverConfig
	// publishes a recovered rollback re-stamped with this binary's release, so
	// only this field still says which release saved the rollback.
	StampRelease string
	// ExcludedBlocks records each block LoadConfigForStart found refused by
	// validation: a service or definition block it dropped from the in-memory
	// Tree, or a closed block it kept there (ExcludedBlock.KeptEffect). Always
	// nil for LoadConfig and ReadConfig.
	ExcludedBlocks []ExcludedBlock
	// ExcludedDataPlane records every data-plane-mismatched feature
	// LoadConfigForStart left off in memory so the daemon starts on its active
	// data plane and reports the mismatch under doctor-dataplane-mismatch.
	// Always nil for LoadConfig and ReadConfig.
	ExcludedDataPlane []ExcludedDataPlane
}

// LoadConfig parses config with CLI plugin YANG schemas, extracts and resolves
// the plugin list, and returns the parsed tree + plugins without creating a reactor.
//
// It is the loader of the config this process RUNS: once the tree passes the
// validators it publishes the file's `environment { }` block into this
// process's log and env layers. A caller that only reads a config (a show
// command, a doctor or support report, a candidate's validation) calls
// ReadConfig instead, or a read changes the running process's settings.
func LoadConfig(input, configPath string, cliPlugins []string) (*LoadConfigResult, error) {
	return loadConfig(input, configPath, cliPlugins, PublishEnvironment, false, generatePasswordHash)
}

// LoadReloadConfig keeps an accepted verifier when the same plaintext input
// still occupies the same credential path in the daemon's source. It leaves
// running syslog outputs untouched until restart while recording the file's
// pre-override `system { log { ... } }` on the returned tree.
//
// Reload also refuses listener port conflicts, including addresses opened by a
// service enabled with an empty server list (AC-25); startup keeps empty-list
// addresses out of the load check so a conflicting service stays down instead
// of stopping ze from starting.
func LoadReloadConfig(input, configPath string, cliPlugins []string, running map[string]any) (*LoadConfigResult, error) {
	hash := func(path []string, plaintext string) (string, error) {
		return reusePasswordHash(runningVerifier(running, path), path, plaintext)
	}
	res, err := loadConfig(input, configPath, cliPlugins, publishReloadEnvironment, false, hash)
	if err != nil {
		return nil, err
	}
	if schema, schemaErr := YANGSchema(); schemaErr == nil {
		if c := FindListenerConflict(CollectListenersWithDefaults(res.Tree, schema)); c != nil {
			return nil, &CodedError{Code: CodeConfigListenerConflict, Err: c.Err}
		}
	}
	return res, nil
}

// LoadConfigForStart parses and validates config for daemon startup. Unlike
// LoadConfig, a validation failure scoped to a service or definition block drops
// only that block from the returned in-memory tree and records it in
// LoadConfigResult.ExcludedBlocks. One scoped to a closed block
// (RegisterClosedBlock) is recorded there too, and the block stays in the tree. A
// data-plane-mismatched feature is left off in memory and recorded in
// LoadConfigResult.ExcludedDataPlane. The daemon therefore starts its remaining
// services and reports the refused blocks. Unscoped
// validation failures and hard data-plane refusals (unreadable or retired
// selectors, fib dummy conflicts, empty-backend host verdicts) still refuse
// the load with the same error LoadConfig returns.
func LoadConfigForStart(input, configPath string, cliPlugins []string) (*LoadConfigResult, error) {
	return loadConfig(input, configPath, cliPlugins, PublishEnvironment, true, generatePasswordHash)
}

// ReadConfigForStart uses the daemon's startup validation and service exclusions
// without publishing environment settings. The caller MUST publish only the
// configuration selected for startup, after any recovery promotion.
func ReadConfigForStart(input, configPath string, cliPlugins []string) (*LoadConfigResult, error) {
	return loadConfig(input, configPath, cliPlugins, nil, true, generatePasswordHash)
}

// ReadConfig answers what LoadConfig answers for the same input, through the
// same validators, hashing and plugin resolution, and applies nothing to the
// running process: the file's `environment { }` block stays in the returned
// tree and never reaches this process's log or env layers.
func ReadConfig(input, configPath string, cliPlugins []string) (*LoadConfigResult, error) {
	return loadConfig(input, configPath, cliPlugins, nil, false, generatePasswordHash)
}

// LoadRunningConfig reconstructs an already validated canonical running map and
// resolves its plugins through the ordinary loader finalizer. It MUST NOT parse
// file bytes, publish environment settings or hash canonical credentials again.
// No source stamp exists for a map; StampRelease is empty.
func LoadRunningConfig(running map[string]any, configPath string, cliPlugins []string) (*LoadConfigResult, error) {
	if running == nil {
		return nil, errors.New("running configuration authority is missing")
	}
	tree, err := TreeFromPluginMap(running)
	if err != nil {
		return nil, fmt.Errorf("reconstruct running configuration: %w", err)
	}
	selection, selErr := candidatePluginSelection(tree, cliPlugins)
	if selErr != nil {
		return nil, selErr
	}
	result, err := finalizeConfigLoad(tree, configPath, cliPlugins)
	if err != nil {
		return nil, err
	}
	result.CandidateSelection = selection
	result.HasCandidateSelection = true
	return result, nil
}

// loadConfig is the shared parser and finalizer for file configuration.
// publish is called with the validated tree at the point where refusal by the
// validators is no longer possible; nil publishes nothing, which is
// ReadConfig's whole difference. When startMode is true, failures scoped to a
// registered block drop that block from the in-memory tree, or keep it there when
// it is a closed block, instead of refusing the whole load.
func loadConfig(input, configPath string, cliPlugins []string, publish func(*Tree), startMode bool, hash passwordHasher) (*LoadConfigResult, error) {
	// Keep the schema used to parse the tree for later transformations.
	tree, schema, err := parseTreeWithYANG(input, nil)
	if err != nil {
		return nil, err
	}

	// Apply the registered ze:validate custom validators. Until this call
	// existed, ValidateTreeAllModules had exactly one non-test caller
	// (`ze config validate`), so every custom validator was bypassed at daemon
	// start and at SIGHUP reload and a hand-edited value reached the wire
	// unvalidated (spec-fixit-config-validators-bypassed-at-startup).
	//
	// Refusing here when startMode is false is also what makes the reload
	// refuse, with no machinery of its own: runReload (cmd/ze/hub/main_reload.go)
	// turns this error into "reload: ", clears the staged candidate and returns
	// before ReloadConfig, the provider refresh and engine.Reload run, so the
	// daemon keeps serving the config it already has (Thomas, 2026-08-11).
	//
	// When startMode is true (LoadConfigForStart), failures scoped to a
	// service or definition block drop only that block from the in-memory tree and
	// record it in ExcludedBlocks. A closed block is recorded and stays in the
	// tree. Unscoped failures still refuse identically.
	var excluded []ExcludedBlock
	if startMode {
		excluded, err = excludeInvalidServiceBlocks(tree)
		if err != nil {
			return nil, err
		}
	} else {
		if err := refuseInvalidCustomSections(tree); err != nil {
			return nil, err
		}
	}
	// A config that needs a plugin this build lacks is refused here, before any
	// plugin starts, by the same check the validate and commit doors run
	// (VerifyPluginConfigMapTransition). The tree is lowered only when some
	// registration declares a config need.
	if err := refuseAbsentOptionalProviders(tree.ToPluginMap); err != nil {
		return nil, err
	}
	// Check data-plane compatibility before publishing environment settings or
	// hashing credentials, using the candidate plugin selection (declared
	// plugin blocks merged with process-wide recorded and caller CLI plugins).
	// At daemon start (startMode == true), excludable data-plane mismatches
	// are left off in memory and reported under doctor-dataplane-mismatch,
	// except one that would leave out a plugin that holds the boot (the
	// firewall), which refuses the start; LoadConfig and ReadConfig stay
	// strictly refusing.
	var selection []plugin.PluginConfig
	var excludedDataPlane []ExcludedDataPlane
	effectiveCLI := cliPlugins
	if startMode {
		var dpErr error
		effectiveCLI, selection, excludedDataPlane, dpErr = excludeDataPlaneMismatches(tree, schema, cliPlugins)
		if dpErr != nil {
			return nil, dpErr
		}
	} else {
		var selErr error
		selection, selErr = candidatePluginSelection(tree, cliPlugins)
		if selErr != nil {
			return nil, selErr
		}
		if err := refuseDataPlaneMismatches(tree, schema, selection); err != nil {
			return nil, err
		}
	}
	// A redistribute rule that cannot act is refused here, before any plugin
	// starts, by the same check the validate and commit doors run.
	if err := RefuseRedistributeRules(tree); err != nil {
		return nil, err
	}
	// Validators use supplied values and registries, not candidate environment.
	// Publish only after refusal is impossible at this validation boundary.
	// Record the file's `system { log { ... } }` before overlaying
	// ze.<config-path> so reload restart checks can compare the configured file
	// against running boot outputs even when env overrides are active.
	// refuse-by-default: guards ReadConfig -- a nil publish is the read that applies nothing
	if publish != nil {
		tree.SetConfiguredSystemLog(ExtractSystemLogConfig(tree))
		ApplyConfigPathOverrides(tree, schema)
		publish(tree)
	}

	// Refuse a ze:bcrypt leaf holding the display placeholder, then hash the
	// plaintext- sibling of every such leaf. The two calls are ONE pair, and the
	// commit path makes both in this order (internal/component/cli/editor_commit.go,
	// internal/component/cli/editor_commands.go). Taking only the second half
	// leaves the placeholder in the tree, where CheckPassword
	// (internal/component/authz/auth.go) accepts the literal placeholder string as
	// the credential on a trusted-local transport.
	//
	// This is the same defect class as the validation call above, one leaf further
	// on: ApplyPasswordHashing had callers only on the commit path, so a config
	// FILE carrying `plaintext-password` loaded with an EMPTY canonical leaf,
	// CheckPassword refused every login for that user, and `ze config validate`
	// called the file valid (plan/journal/silent-fall-through.md, 2026-08-14).
	//
	// Both run AFTER the validators, so they judge the tree the operator wrote,
	// and BEFORE plugin extraction and everything downstream that reads a
	// credential.
	if err := RejectMaskedSecretLeaves(tree, schema); err != nil {
		return nil, err
	}

	hashed, err := applyPasswordHashing(tree, schema, hash)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}
	warnPlaintextOnDisk(configPath, hashed)
	warnWeakPassword(hashed)

	if _, err := ExpandRouteTargetBoth(tree, schema); err != nil {
		return nil, err
	}

	result, err := finalizeConfigLoad(tree, configPath, effectiveCLI)
	if err != nil {
		return nil, err
	}
	result.CandidateSelection = selection
	result.HasCandidateSelection = true
	result.StampRelease = ScanStampRelease([]byte(input))
	result.ExcludedBlocks = excluded
	result.ExcludedDataPlane = excludedDataPlane
	return result, nil
}

func finalizeConfigLoad(tree *Tree, configPath string, cliPlugins []string) (*LoadConfigResult, error) {
	plugins, err := ExtractPluginsFromTree(tree)
	if err != nil {
		return nil, err
	}

	plugins, err = MergeCliPlugins(plugins, cliPlugins)
	if err != nil {
		return nil, fmt.Errorf("resolve plugins: %w", err)
	}

	// The tree decides which optional providers are pulled: a provider that a
	// ConfigNeed names loads only when this config holds that need.
	plugins, err = ExpandDependencies(plugins, ConfigNeedHolds(tree.ToMap()))
	if err != nil {
		return nil, err
	}

	configDir, err := configDirOf(configPath)
	if err != nil {
		return nil, err
	}

	return &LoadConfigResult{
		Tree:       tree,
		Plugins:    plugins,
		ConfigDir:  configDir,
		CLIPlugins: slices.Clone(cliPlugins),
	}, nil
}

// configDirOf answers the directory a config's relative paths and its plugins'
// work directory resolve against: the directory of configPath, or the
// process's working directory for a config that came from no file ("" or "-").
// The full load and the first pass both ask here, so a plugin the first pass
// forks runs where the full load says it runs.
func configDirOf(configPath string) (string, error) {
	// refuse-by-default: guards finalizeConfigLoad -- a file path needs no working-directory lookup; filepath.Dir below is its complete answer
	switch configPath {
	case "", "-":
		cwd, err := os.Getwd()
		if err != nil {
			return "", fmt.Errorf("get working directory: %w", err)
		}
		return cwd, nil
	}
	return filepath.Dir(configPath), nil
}

// ParseTreeWithYANG parses config against an explicit linked schema or the process schema.
// Returns the parsed tree for further processing by callers. It publishes the
// file's `environment { }` block into this process's log and env layers, as
// LoadConfig does, so a caller that only reads a config calls
// ParseTreeForValidation (or ReadConfig) instead.
func ParseTreeWithYANG(input string, resolved *yang.Resolved) (*Tree, error) {
	tree, schema, err := parseTreeWithYANG(input, resolved)
	if err != nil {
		return nil, err
	}

	ApplyConfigPathOverrides(tree, schema)
	PublishEnvironment(tree)

	return tree, nil
}

// PublishEnvironment pushes the selected tree's `system { log { ... } }` and
// `environment { ... }` blocks into the process's logging and env layers.
func PublishEnvironment(tree *Tree) {
	sysLog := ExtractSystemLogConfig(tree)
	slogutil.ApplySystemLogConfig(&sysLog)
	envValues := ExtractEnvironment(tree)
	ApplyEnvConfig(envValues)
}

// publishReloadEnvironment applies environment-block settings during reload
// without replacing live syslog outputs (which stay on their boot connections
// until restart, reported via doctor-log-syslog-restart).
func publishReloadEnvironment(tree *Tree) {
	envValues := ExtractEnvironment(tree)
	ApplyEnvConfig(envValues)
}

// warnPlaintextOnDisk warns once that the config source still holds the
// plaintext the load just hashed. LoadConfig itself writes no file, so this
// warning is the only thing that tells the operator the secret stays readable
// where they wrote it.
//
// Two boot paths DO rewrite that file afterwards, and both replace the plaintext
// with the hash: applyEvolutions (cmd/ze/hub/main_evolve.go) re-serializes the
// loaded tree when a schema evolution applies, and RecoverConfig
// (internal/component/config/stamp.go) does the same on the rollback path.
// applyEvolutions also calls store.WriteVersion FIRST, so the archived version
// keeps the ORIGINAL plaintext.
//
// The source name is in the MESSAGE rather than an attribute because the log
// ring keeps only the message: LogEntry (internal/core/slogutil/ring.go) has
// fields for time, level, component and message and none for attributes, so a
// path carried as an attribute is invisible to `show log recent`. The leaf list
// stays an attribute deliberately, and is therefore visible in a structured sink
// and not in `show log recent`: the operator needs the FILE to act, and the leaf
// names only say which users to re-enter.
//
// A caller that names no source gets no invented name. Naming stdin for a
// caller that simply passed no path told the operator to look at the wrong
// place, and four production call sites pass none.
//
// The leaf paths are NOT redacted, and they need no redaction: hashed carries
// schema dot-paths, never values, because hashPlaintextSibling deletes the
// plaintext leaf before this runs. redact.Command would also do nothing here,
// because it blanks the token AFTER a credential key and a whole dot-path is
// one token.
func warnPlaintextOnDisk(configPath string, hashed []HashedPassword) {
	if len(hashed) == 0 {
		return
	}
	leaves := make([]string, 0, len(hashed))
	for _, h := range hashed {
		leaves = append(leaves, h.Path)
	}
	var tb textbuf.Buffer
	var msg string
	switch configPath {
	case "", "-":
		msg = tb.Str("plaintext password in the loaded config").
			Str(": ze hashed it at load, and the source still holds the secret").String()
	default:
		msg = tb.Str("plaintext password in ").Str(configPath).
			Str(": ze hashed it at load, and the file still holds the secret").String()
	}
	loaderLogger().Warn(msg, "leaves", textbuf.Join(leaves, " "))
}

// warnWeakPassword warns once for each weak password the load just hashed. The
// load path sets the password whatever the policy says, so this warning is the
// only trace a weak credential leaves: a config file that ze accepted keeps
// working, and the operator learns which account to re-enter.
//
// The reason names the rule and never the password (password_strength.go), so
// the line is safe in a log ring an operator can read.
func warnWeakPassword(hashed []HashedPassword) {
	for _, warning := range PasswordWeaknessWarnings(hashed) {
		loaderLogger().Warn(warning)
	}
}

// parseTreeWithYANG parses config text and returns the tree together with the
// schema it was parsed against. The schema is returned because a caller that
// transforms the tree needs the same one (LoadConfig -> ApplyPasswordHashing),
// and rebuilding it means resolving the module set again.
// A nil resolved value uses the published process schema.
func parseTreeWithYANG(input string, resolved *yang.Resolved) (*Tree, *Schema, error) {
	var schema *Schema
	var schemaErr error
	if resolved == nil {
		schema, schemaErr = YANGSchema()
	} else {
		schema, schemaErr = SchemaOf(resolved)
	}
	if schemaErr != nil {
		return nil, nil, fmt.Errorf("YANG schema: %w", schemaErr)
	}

	format := DetectFormat(input)

	var tree *Tree
	var err error
	switch format {
	case FormatSetMeta:
		tree, err = parseSetConfig(schema, input, true)
	case FormatSet:
		tree, err = parseSetConfig(schema, input, false)
	case FormatHierarchical:
		p := NewParser(schema)
		tree, err = p.Parse(input)
		if err != nil {
			if hint := detectLegacySyntaxHint(input, err); hint != "" {
				return nil, nil, &parseConfigError{cause: err, hint: hint}
			}
		}
	default:
		panic("BUG: invalid detected config format")
	}
	if err != nil {
		return nil, nil, &parseConfigError{cause: err}
	}

	// Prune inactive containers and list entries before extracting environment
	// values: `inactive:` is the operator's way to comment out a subtree, and
	// extracting it here would set env vars the operator explicitly disabled.
	// Env-level plumbing that depends on the full tree happens downstream in
	// CreateReactorFromTree (and runs after this prune).
	PruneInactive(tree, schema)

	return tree, schema, nil
}

// ParseSetFormat parses a set or set-meta config as the loader does
// (parseSetConfig) and answers the parser's own refusal, with no "parse
// config" context: that segment is the loader's (parseConfigError), written
// for daemon start and reload. `ze config validate` names the line and the
// refusal alone, as it does for a hierarchical file, which it parses with
// Parser.Parse directly. format MUST be FormatSet or FormatSetMeta, the
// answer of DetectFormat for input.
func ParseSetFormat(schema *Schema, input string, format ConfigFormat) (*Tree, error) {
	switch format {
	case FormatSet:
		return parseSetConfig(schema, input, false)
	case FormatSetMeta:
		return parseSetConfig(schema, input, true)
	case FormatHierarchical:
		panic("BUG: ParseSetFormat called with a hierarchical config")
	}
	panic("BUG: ParseSetFormat called with an unknown config format")
}

// parseSetConfig parses set-format config and fails closed on every field the
// schema does not know.
//
// The strict parse answers first. When it refuses, a second, lenient parse
// collects every unknown field rather than stopping at the first, so the
// refusal names them all and says why a field the operator wrote can be
// unknown. A build with a feature compiled out (feature-gates.txt) would
// otherwise boot a committed set-meta config minus its gated blocks:
// tacacs/radius authentication silently degrading to local auth was the
// concrete fail-open this closes (feature-gate-12 review). The lenient tree is
// never returned: the strict parse already refused the config. A tree the
// strict parse accepts passes through the registered conversions
// (convertLoaded).
func parseSetConfig(schema *Schema, input string, hasMeta bool) (*Tree, error) {
	sp := NewSetParser(schema)
	var strictErr error
	if hasMeta {
		tree, _, err := sp.ParseWithMeta(input)
		if err == nil {
			return convertLoaded(tree)
		}
		strictErr = err
	} else {
		tree, err := sp.Parse(input)
		if err == nil {
			return convertLoaded(tree)
		}
		strictErr = err
	}

	lenient := NewSetParser(schema)
	lenient.SetPreMigration(true)
	var err error
	if hasMeta {
		_, _, err = lenient.ParseWithMeta(input)
	} else {
		_, err = lenient.Parse(input)
	}
	if err != nil {
		return nil, err
	}

	if fields := lenient.UnknownFields(); len(fields) > 0 {
		// The strict refusal names the first field with its hint, and the
		// other fields follow, each line named once (unknownFieldsError).
		return nil, opererr.Wrap(newUnknownFieldsError(strictErr, fields),
			"config contains fields unknown to this build",
			"a feature compiled out of this binary owns them, or this schema no longer defines them, and loading would silently drop them",
			"remove or correct each field named above, or rebuild ze with the build tag a field names")
	}

	return nil, strictErr
}

// convertLoaded applies the registered config conversions to a tree the strict
// parse accepted, and answers the converted tree. A conversion that refuses
// refuses the load: answering the unconverted tree would run a config this
// release reads differently from what its author wrote.
func convertLoaded(tree *Tree) (*Tree, error) {
	fn := getMigrateFunc()
	if fn == nil {
		return tree, nil
	}
	converted, applied, err := fn(tree)
	if err != nil {
		return nil, opererr.Wrap(err, "the config could not be converted to this release's format",
			"a registered conversion refused it, and loading it unconverted would change its meaning",
			"run ze config migrate --dry-run <file> to see the failing conversion")
	}
	if len(applied) > 0 {
		loaderLogger().Info("applied config migrations", "count", len(applied), "migrations", applied)
	}
	return converted, nil
}

// detectLegacySyntaxHint checks if a parse error is likely due to ExaBGP syntax
// and returns a hint naming the ExaBGP migration, which converts it.
func detectLegacySyntaxHint(input string, parseErr error) string {
	errMsg := parseErr.Error()

	hasNeighborKeyword := strings.Contains(errMsg, "unknown top-level keyword: neighbor")
	hasTemplateNeighbor := strings.Contains(errMsg, "unknown field in template: neighbor")

	lines := strings.SplitSeq(input, "\n")
	for line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "neighbor ") {
			hasNeighborKeyword = true
			break
		}
	}

	if hasNeighborKeyword || hasTemplateNeighbor {
		return "Hint: This config appears to use ExaBGP syntax.\n" +
			"Run 'ze exabgp migrate <file>' to convert it to Ze's syntax."
	}

	return ""
}

// ExtractPluginsFromTree extracts endpoint plugin configurations from a parsed
// config tree. It reads explicit endpoints from `bus { endpoint <name> { ... } }`
// and merges any additional plugins supplied by registered plugin extractors.
//
// Declared endpoints are answered in config order so diagnostics and refusal
// messages are deterministic.
func ExtractPluginsFromTree(tree *Tree) ([]plugin.PluginConfig, error) {
	plugins, _, _, err := parseBusEndpoints(tree)
	if err != nil {
		return nil, err
	}

	// Additional plugins from registered extractors.
	pluginExtractorMu.RLock()
	extractors := pluginExtractors
	pluginExtractorMu.RUnlock()

	explicit := make(map[string]bool, len(plugins))
	for i := range plugins {
		explicit[plugins[i].Name] = true
	}

	for _, extractor := range extractors {
		inline, err := extractor.extract(tree)
		if err != nil {
			return nil, &PluginExtractionError{Section: extractor.section, Err: err}
		}
		for i := range inline {
			if !explicit[inline[i].Name] {
				plugins = append(plugins, inline[i])
				explicit[inline[i].Name] = true
			}
		}
	}

	return plugins, nil
}

// PluginExtractorFunc extracts additional plugin configs from a parsed tree.
type PluginExtractorFunc func(tree *Tree) ([]plugin.PluginConfig, error)

// PluginExtractionError is the refusal ExtractPluginsFromTree answers when a
// registered extractor fails. Section names the config section that extractor
// reads, so a door whose own check of that section already reports the
// failure (the editor's bgp pass, `ze config validate`'s bgp resolve) can tell
// the relayed copy from a failure nobody else reports.
type PluginExtractionError struct {
	Section string
	Err     error
}

func (e *PluginExtractionError) Error() string { return e.Err.Error() }

func (e *PluginExtractionError) Unwrap() error { return e.Err }

// sectionExtractor is one registered extractor and the section it reads.
type sectionExtractor struct {
	section string
	extract PluginExtractorFunc
}

var (
	pluginExtractorMu sync.RWMutex
	pluginExtractors  []sectionExtractor
)

// RegisterPluginExtractor registers a function that extracts inline plugin configs
// from the named section of a parsed config tree. Called from init() in
// component packages. The section is carried on the extractor's failure
// (PluginExtractionError) so the section's own check can own the report.
func RegisterPluginExtractor(section string, fn PluginExtractorFunc) {
	pluginExtractorMu.Lock()
	defer pluginExtractorMu.Unlock()
	pluginExtractors = append(pluginExtractors, sectionExtractor{section: section, extract: fn})
}

// MergeCliPlugins resolves CLI plugin strings and merges them with extracted plugins.
func MergeCliPlugins(plugins []plugin.PluginConfig, cliPlugins []string) ([]plugin.PluginConfig, error) {
	if len(cliPlugins) == 0 {
		return plugins, nil
	}

	existing := make(map[string]bool)
	for i := range plugins {
		existing[plugins[i].Name] = true
	}

	var newPlugins []plugin.PluginConfig
	for _, ps := range cliPlugins {
		resolved, err := plugin.ResolvePlugin(ps)
		if err != nil {
			return nil, fmt.Errorf("plugin %q: %w", ps, err)
		}
		if resolved.Type == plugin.PluginTypeAuto {
			return nil, errPluginAutoNotYetImplemented
		}
		if existing[resolved.Name] {
			continue
		}
		existing[resolved.Name] = true

		pc := plugin.PluginConfig{
			Name:    resolved.Name,
			Encoder: "json",
		}
		if resolved.Type == plugin.PluginTypeInternal {
			pc.CompiledPlugin = resolved.Name
			pc.Internal = true
		} else {
			pc.Run = textbuf.Join(resolved.Command, " ")
		}
		newPlugins = append(newPlugins, pc)
	}

	return append(newPlugins, plugins...), nil
}

// ExpandDependencies resolves plugin dependencies from the registry and adds
// missing dependency plugins to the list, each marked Implied because the
// operator wrote no endpoint for it: the server lists it as implied by the
// written endpoint that pulled it. needHolds answers the config needs
// for the config the plugins come from (ConfigNeedHolds over its tree); it
// MUST NOT be nil, and registry.ResolveDependencies refuses a nil one.
func ExpandDependencies(plugins []plugin.PluginConfig, needHolds registry.NeedHolds) ([]plugin.PluginConfig, error) {
	names, external := dependencyRequest(plugins)
	existing := make(map[string]bool, len(names))
	for _, name := range names {
		existing[name] = true
	}

	resolved, err := registry.ResolveDependencies(names, external, needHolds)
	if err != nil {
		return nil, fmt.Errorf("expand dependencies: %w", err)
	}

	for _, name := range resolved {
		if existing[name] {
			continue
		}
		loaderLogger().Info("auto-adding dependency plugin", "name", name)
		plugins = append(plugins, plugin.PluginConfig{
			Name:           name,
			CompiledPlugin: name,
			Internal:       true,
			Encoder:        "json",
			Implied:        true,
		})
		existing[name] = true
	}

	return plugins, nil
}

// dependencyRequest answers what registry.ResolveDependencies is asked for the
// plugins a config declares in its `bus { }` block: each one's registered
// name, and the names an `external` block runs as another program. Boot
// (ExpandDependencies) and the validate and commit doors
// (refuseUnresolvableDependencies) both ask through it, so they resolve the
// same set.
func dependencyRequest(plugins []plugin.PluginConfig) (names []string, external map[string]bool) {
	names = make([]string, 0, len(plugins))
	external = make(map[string]bool, len(plugins))
	for i := range plugins {
		p := &plugins[i]
		// An `external` block names a foreign program, and that program declares
		// its own dependencies over the protocol. Where this binary also carries
		// a plugin of that name, the registration is NOT this block's: expanding
		// it starts plugins the program never asked for, and the operator sees a
		// plugin they did not configure fail on a platform they never named.
		if p.RunsExternalProgram() {
			names = append(names, p.Name)
			external[p.Name] = true
			continue
		}
		// Keyed on the compiled registration identity, not the operator's label,
		// so aliased compiled plugins (in-daemon or separate-process) still
		// pull in their Dependencies and OptionalDependencies.
		name := p.CompiledIdentity()
		names = append(names, name)
	}

	return names, external
}

// MarkInternalPlugin sets CompiledPlugin and Internal=true if Run resolves to
// an internal plugin.
//
// It asks ResolvePlugin for the TRANSPORT, which is a different question from
// the one CompiledIdentity answers: this decides whether the engine runs the
// plugin in a goroutine or forks it.
func MarkInternalPlugin(pc *plugin.PluginConfig) {
	if pc.Run == "" {
		return
	}
	resolved, err := plugin.ResolvePlugin(pc.Run)
	if err != nil {
		return
	}
	if resolved.Type == plugin.PluginTypeInternal {
		pc.CompiledPlugin = resolved.Name
		pc.Internal = true
	}
}

// MigrateFunc applies the registered config conversions to a parsed tree.
// It answers the converted tree (tree itself when nothing applied), the names
// of the conversions it applied, and the error of a conversion that refused.
type MigrateFunc func(tree *Tree) (converted *Tree, applied []string, err error)

var (
	migrateMu   sync.RWMutex
	migrateFunc MigrateFunc
)

// RegisterMigrateFunc sets the config migration function. Called from
// config/migration's init() to break the import cycle between config and
// config/migration (migration imports config for Tree manipulation).
func RegisterMigrateFunc(fn MigrateFunc) {
	migrateMu.Lock()
	defer migrateMu.Unlock()
	migrateFunc = fn
}

func getMigrateFunc() MigrateFunc {
	migrateMu.RLock()
	defer migrateMu.RUnlock()
	return migrateFunc
}
