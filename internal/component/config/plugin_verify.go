// Design: docs/architecture/config/yang-config-design.md -- static plugin config verification
// Related: ../plugin/server/startup.go -- runtime ConfigSection extraction
// Related: previous_config.go -- ParsePreviousForValidation, the config a candidate is compared with

package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/naming"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// CandidateVerifier validates a whole configuration tree transition. previous
// is nil during static single-tree validation, for a previous config that cannot
// be read, and on the return to an earlier config after a confirm timeout, an
// abort or a rejected commit. Implementations MUST be pure, safe for concurrent
// calls, and MUST NOT mutate either map.
type CandidateVerifier func(previous, candidate map[string]any) error

type candidateVerifierRegistry struct {
	mu        sync.RWMutex
	verifiers map[string]CandidateVerifier
}

var candidateVerifiers candidateVerifierRegistry

// RegisterCandidateVerifier registers a named whole-tree candidate verifier
// invoked by VerifyPluginConfigMapTransition and daemon reloadConfig. Rejects
// empty or invalid names, nil functions, and duplicate registrations. Safe for
// concurrent use.
func RegisterCandidateVerifier(name string, fn CandidateVerifier) error {
	if err := naming.ValidateNodeName("candidate verifier", name, 63); err != nil {
		return err
	}
	if fn == nil {
		return fmt.Errorf("candidate verifier %q: verifier function is nil", name)
	}
	candidateVerifiers.mu.Lock()
	defer candidateVerifiers.mu.Unlock()
	if _, exists := candidateVerifiers.verifiers[name]; exists {
		return fmt.Errorf("candidate verifier %q is already registered", name)
	}
	if candidateVerifiers.verifiers == nil {
		candidateVerifiers.verifiers = make(map[string]CandidateVerifier)
	}
	candidateVerifiers.verifiers[name] = fn
	return nil
}

// RunCandidateVerifiers snapshots registered candidate verifiers in sorted
// name order, invokes each over (previous, candidate), and returns all non-nil
// errors. Safe for concurrent use.
func RunCandidateVerifiers(previous, candidate map[string]any) []error {
	candidateVerifiers.mu.RLock()
	names := make([]string, 0, len(candidateVerifiers.verifiers))
	for name := range candidateVerifiers.verifiers {
		names = append(names, name)
	}
	slices.Sort(names)
	fns := make([]CandidateVerifier, len(names))
	for i, name := range names {
		fns[i] = candidateVerifiers.verifiers[name]
	}
	candidateVerifiers.mu.RUnlock()

	var errs []error
	for _, fn := range fns {
		if err := fn(previous, candidate); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

func snapshotCandidateVerifiers() func() {
	candidateVerifiers.mu.Lock()
	saved := make(map[string]CandidateVerifier, len(candidateVerifiers.verifiers))
	maps.Copy(saved, candidateVerifiers.verifiers)
	candidateVerifiers.mu.Unlock()
	return func() {
		candidateVerifiers.mu.Lock()
		candidateVerifiers.verifiers = saved
		candidateVerifiers.mu.Unlock()
	}
}

// ParseTreeForValidation parses config text without applying environment/log
// side effects. It is for every caller that only reads a config tree: static
// validation paths, the web service re-reading the committed config, and a
// local tool reading an operator's file. Each must inspect the same tree shape
// as LoadConfig without mutating process state.
func ParseTreeForValidation(input string) (*Tree, error) {
	tree, _, err := parseTreeWithYANG(input, nil)
	return tree, err
}

// VerifyPluginConfigContent parses content and runs registered in-process,
// side-effect-free plugin config verifiers. It does not call live external
// plugin OnConfigVerify callbacks or plugin OnConfigure callbacks.
func VerifyPluginConfigContent(input string) error {
	tree, err := ParseTreeForValidation(input)
	if err != nil {
		return err
	}
	return JoinPluginConfigVerifyErrors(VerifyPluginConfig(tree))
}

// VerifyPluginConfigContentTransition verifies a candidate config against the
// previous config, including roots deleted by the candidate. Deleted roots are
// delivered as "{}", matching runtime reload's OnConfigVerify payload. A
// previous config that cannot be read is no refusal: the log says that the
// candidate was not compared with it.
func VerifyPluginConfigContentTransition(previous, candidate string) error {
	newTree, err := ParseTreeForValidation(candidate)
	if err != nil {
		return err
	}
	oldTree, unreadable := ParsePreviousForValidation(previous)
	if unreadable != nil {
		logUncomparedCommit(unreadable)
	}
	return JoinPluginConfigVerifyErrors(VerifyPluginConfigTransition(oldTree, newTree))
}

// VerifyPluginConfig runs side-effect-free in-process verifiers for plugins
// whose config roots are present in the candidate tree. Live external plugin
// OnConfigVerify callbacks participate only in daemon reload/commit.
//
// It lowers with ToPluginMap, not ToMap, so a verifier reads the payload the
// configure callback will read. A verifier handed a list with no order would
// refuse a config the daemon then loads, or accept one the daemon then refuses.
func VerifyPluginConfig(tree *Tree) []error {
	if tree == nil {
		return nil
	}
	return verifyTree(nil, tree)
}

// verifyTree runs the map door, merges the candidate's plugin selection once
// (ExtractPluginsFromTree plus recorded command-line plugins via
// candidatePluginSelection), and checks both unresolvable dependencies and
// data-plane compatibility over that merged selection.
//
// An extraction or command-line plugin resolution failure is reported here,
// once, as a *PluginExtractionError, and the dependency and data-plane checks
// are then not asked: the set of plugins boot would start is unknown, so they
// cannot answer, and the failure already refuses the config, as LoadConfig
// refuses it. A failure ExtractPluginsFromTree produced in the `bus { }`
// block carries no Section. Doors whose own check of a section reports that
// section's failure skip the relayed copy by its Section; every other door
// reports it from here.
func verifyTree(previous map[string]any, candidate *Tree) []error {
	errs := VerifyPluginConfigMapTransition(previous, candidate.ToPluginMap())
	selected, err := candidatePluginSelection(candidate, nil)
	if err != nil {
		var extractErr *PluginExtractionError
		if !errors.As(err, &extractErr) {
			extractErr = &PluginExtractionError{Err: err}
		}
		return append([]error{extractErr}, errs...)
	}
	if err := refuseUnresolvableDependencies(candidate, selected); err != nil {
		errs = append([]error{err}, errs...)
	}
	schema, schemaErr := YANGSchema()
	if schemaErr != nil {
		errs = append([]error{fmt.Errorf("YANG schema: %w", schemaErr)}, errs...)
	} else if err := refuseDataPlaneMismatches(candidate, schema, selected); err != nil {
		errs = append([]error{err}, errs...)
	}
	return errs
}

// refuseUnresolvableDependencies refuses a config whose plugins cannot all
// start in this build, with the error boot refuses it with.
//
// It asks registry.ResolveDependencies for the set boot starts: the plugins
// selected, which verifyTree built with candidatePluginSelection from the
// `bus { }` block, the registered extractors, and any recorded command-line
// `--plugin` arguments (dependencyRequest, as ExpandDependencies asks at
// LoadConfig) and the plugins the config's roots select
// (registry.PluginsForConfigPaths, as boot auto-load asks in plugin/server
// getConfigPathPlugins), less the declared ones, which boot also skips. A hard
// dependency this build lacks answers *registry.MissingDependencyError, naming
// the plugin, the dependency and the build tag, so `ze config validate`, the
// editor and API commit, and doctor refuse what boot refuses, in the same
// words. Without it they called a config valid that the daemon then refused to
// start.
//
// Not covered: the FIB plugin boot adds for the configured data plane
// (appendDataPlaneWriterWithReason), because the data plane is read by the iface
// component, which config does not import.
func refuseUnresolvableDependencies(tree *Tree, declared []plugin.PluginConfig) error {
	names, external := dependencyRequest(declared)
	configured := make(map[string]bool, len(declared))
	for i := range declared {
		for _, name := range plugin.RegistryNames(declared[i]) {
			configured[name] = true
		}
	}
	for _, name := range registry.PluginsForConfigPaths(CollectContainerPaths(tree)) {
		if configured[name] {
			continue
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil
	}

	_, err := registry.ResolveDependencies(names, external, ConfigNeedHolds(tree.ToMap()))
	return err
}

// VerifyPluginConfigTransition is VerifyPluginConfig with deletion awareness.
// If a registered root existed in previous but is absent from candidate, its
// verifier receives an empty JSON object for that root, matching reload.go.
func VerifyPluginConfigTransition(previous, candidate *Tree) []error {
	var oldMap map[string]any
	if previous != nil {
		oldMap = previous.ToPluginMap()
	}
	if candidate == nil {
		return nil
	}
	return verifyTree(oldMap, candidate)
}

// refuseRedistributeRulesMap runs RefuseRedistributeRules over a lowered
// config. A config with no `redistribute` block, at the top level or in a network
// instance, costs no rebuild.
func refuseRedistributeRulesMap(configTree map[string]any) error {
	_, held := configTree[redistributeRoot]
	if !held {
		held = len(DeclaredRootPaths(configTree, redistributeInstanceRoot)) > 0
	}
	// refuse-by-default: guards RefuseRedistributeRules -- a config with no redistribute block holds no rule to refuse
	if !held {
		return nil
	}
	tree, err := TreeFromPluginMap(configTree)
	if err != nil {
		return fmt.Errorf("redistribute: rebuild the config to check its rules: %w", err)
	}
	return RefuseRedistributeRules(tree)
}

// VerifyPluginConfigMap is the map-form equivalent of VerifyPluginConfig.
func VerifyPluginConfigMap(configTree map[string]any) []error {
	return VerifyPluginConfigMapTransition(nil, configTree)
}

// VerifyPluginConfigMapTransition is the map-form equivalent of
// VerifyPluginConfigTransition.
func VerifyPluginConfigMapTransition(previousTree, configTree map[string]any) []error {
	if configTree == nil {
		return nil
	}

	var errs []error
	// The same check LoadConfig runs at boot and reload, so validate, commit
	// and load agree on a config that needs a plugin this build lacks.
	if err := refuseAbsentOptionalProviders(func() map[string]any { return configTree }); err != nil {
		errs = append(errs, err)
	}
	// The same redistribute check LoadConfig runs, so validate and commit
	// refuse a rule the daemon would refuse at boot.
	if err := refuseRedistributeRulesMap(configTree); err != nil {
		errs = append(errs, err)
	}
	if err := CheckEndpointSections(previousTree, configTree); err != nil {
		errs = append(errs, err)
	}
	for _, reg := range registry.AllWithoutYANG() {
		if reg.InProcessConfigVerifier == nil || len(reg.ConfigRoots) == 0 {
			continue
		}
		// Compiled-in verifiers receive their explicit read sections.
		sections, err := BuildEndpointSections(nil, previousTree, configTree, reg.ConfigSectionRoots())
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", reg.Name, err))
			continue
		}
		if len(sections) == 0 {
			continue
		}
		if err := reg.InProcessConfigVerifier(sections); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", reg.Name, err))
		}
	}
	errs = append(errs, RunCandidateVerifiers(previousTree, configTree)...)
	return errs
}

// CheckEndpointSections validates external projections without running plugin
// callbacks. Static verification and restore MUST use the candidate snapshot.
func CheckEndpointSections(previous, candidate map[string]any) error {
	schema, err := yang.DefaultLoader()
	if err != nil {
		return err
	}
	for _, endpoint := range schema.ProjectionEndpoints() {
		plan := schema.Projection(endpoint)
		if _, err := BuildEndpointSections(plan, previous, candidate, plan.Roots()); err != nil {
			return fmt.Errorf("%s: %w", endpoint, err)
		}
	}
	return nil
}

// JoinPluginConfigVerifyErrors converts verifier errors into a single message
// suitable for API commit hooks.
func JoinPluginConfigVerifyErrors(errs []error) error {
	if len(errs) == 0 {
		return nil
	}
	if len(errs) == 1 {
		return errs[0]
	}
	var b textbuf.Buffer
	b.Str("plugin config verify failed:")
	for _, err := range errs {
		b.Str("\n  ").Err(err)
	}
	return errors.New(b.String())
}

// BuildPluginConfigSections builds initial sections for a compiled-in reader.
// External endpoints MUST use BuildEndpointSections with their held plan.
func BuildPluginConfigSections(configTree map[string]any, roots []string) ([]rpc.ConfigSection, error) {
	return BuildEndpointSections(nil, nil, configTree, roots)
}

// BuildEndpointSections pairs each requested section with answers from the
// same immutable snapshot. Callers MUST pass the endpoint's plan from the
// joined schema, nil for no contract. A nil previous means initial delivery.
func BuildEndpointSections(plan *yang.ProjectionPlan, previous, candidate map[string]any, roots []string) ([]rpc.ConfigSection, error) {
	return BuildReloadSections(plan, previous, candidate, roots, nil)
}

// BuildReloadSections also delivers changed roots that are absent from both
// visible trees. Editing only inactive members still selects the leaf owner.
// Callers MUST supply the held plan and mark only effective changes.
//
// A root that crosses the list of network instances gives one section for each
// instance that has the block (DeclaredRootEntries), and an empty one for an
// instance whose block went.
func BuildReloadSections(plan *yang.ProjectionPlan, previous, candidate map[string]any, roots []string, changed map[rpc.SectionKey]bool) ([]rpc.ConfigSection, error) {
	active := PluginConfigMap(candidate)
	before := PluginConfigMap(previous)
	entries, err := visibleRootEntries(before, active, roots)
	if err != nil {
		return nil, err
	}
	sections := make([]rpc.ConfigSection, 0, len(entries))
	for i := range entries {
		entry := &entries[i]
		subtree := extractVisibleSubtree(active, entry.Path)
		section := rpc.ConfigSection{
			Root:            entry.Root,
			NetworkInstance: entry.NetworkInstance,
			Table:           entry.Table,
			Interfaces:      entry.Interfaces,
		}
		section.Resolved, err = entry.Resolve(plan, active)
		if err != nil {
			return nil, err
		}
		if subtree == nil {
			if !changed[entry.Key()] {
				// The key of the entry can differ in the previous tree, so ask
				// the entry and not its path.
				if !entry.InPrevious {
					continue
				}
			}
			section.Data = "{}"
		} else {
			data, err := json.Marshal(subtree)
			if err != nil {
				return nil, fmt.Errorf("marshal %s config: %w", entry.Path, err)
			}
			section.Data = string(data)
		}
		sections = append(sections, section)
	}
	return sections, nil
}

// BuildEndpointDiffs merges projected changes into one endpoint's ordinary
// diffs. Pass nil ordinary to select changed projections alone. Callers MUST
// pass the same plan for both snapshots and swap snapshots for undo. Two diffs
// with one root and one network instance are refused.
func BuildEndpointDiffs(plan *yang.ProjectionPlan, previous, candidate map[string]any, roots []string, ordinary []rpc.ConfigDiffSection) ([]rpc.ConfigDiffSection, error) {
	requested := make(map[string]bool, len(roots))
	for _, root := range roots {
		requested[root] = true
	}
	indices := make(map[rpc.SectionKey]int, len(ordinary))
	var diffs []rpc.ConfigDiffSection
	for _, raw := range ordinary {
		if !requested[raw.Root] {
			continue
		}
		key := raw.Key()
		if _, duplicate := indices[key]; duplicate {
			if key.NetworkInstance != "" {
				return nil, fmt.Errorf("duplicate configuration diff for root %q in network instance %q", key.Root, key.NetworkInstance)
			}
			return nil, fmt.Errorf("duplicate configuration diff for root %q", key.Root)
		}
		raw.Resolved = ""
		indices[key] = len(diffs)
		diffs = append(diffs, raw)
	}
	if plan == nil {
		return diffs, nil
	}
	before := PluginConfigMap(previous)
	active := PluginConfigMap(candidate)
	entries, err := visibleRootEntries(before, active, roots)
	if err != nil {
		return nil, err
	}
	answered := make(map[rpc.SectionKey]bool, len(entries))
	for i := range entries {
		entry := &entries[i]
		key := entry.Key()
		if answered[key] {
			continue
		}
		answered[key] = true
		resolved, err := entry.Resolve(plan, active)
		if err != nil {
			return nil, err
		}
		if at, changed := indices[key]; changed {
			diffs[at].Resolved = resolved
			continue
		}
		old, err := entry.Resolve(plan, before)
		if err != nil {
			return nil, err
		}
		if old != resolved {
			diffs = append(diffs, rpc.ConfigDiffSection{
				Root: entry.Root, Resolved: resolved,
				NetworkInstance: entry.NetworkInstance, Table: entry.Table, Interfaces: entry.Interfaces,
			})
		}
	}
	return diffs, nil
}

// ExtractConfigSubtree extracts a subtree visible to plugins and wraps it in
// its full path, matching the runtime plugin server's ConfigSection shape.
//
// When the extracted node is itself a list whose order was lowered
// (Tree.ToPluginMap), the order travels with it. The order of a list lives
// beside the list rather than inside it, so extracting the list alone would
// leave the order behind in the parent and hand the plugin a multi-entry list
// it has to refuse. Every list NESTED in the extracted subtree already carries
// its own order, because the subtree carries the container that holds both.
func ExtractConfigSubtree(configTree map[string]any, path string) any {
	return extractVisibleSubtree(PluginConfigMap(configTree), path)
}

func extractVisibleSubtree(configTree map[string]any, path string) any {
	if path == wildcardRoot {
		return configTree
	}

	parts := strings.FieldsFunc(path, func(r rune) bool { return r == '/' })
	if len(parts) == 0 {
		return configTree
	}

	var parent map[string]any
	var current any = configTree
	for _, part := range parts {
		m, ok := current.(map[string]any)
		if !ok {
			return nil
		}
		parent = m
		current = m[part]
		// refuse-by-default: guards BuildReloadSections -- nil marks an absent root so the caller omits it initially and sends {} on removal
		if current == nil {
			return nil
		}
	}

	leaf := map[string]any{parts[len(parts)-1]: current}
	orderKey := configorder.OrderKey(parts[len(parts)-1])
	if order, ok := parent[orderKey]; ok {
		leaf[orderKey] = order
	}

	var result any = leaf
	for i := len(parts) - 2; i >= 0; i-- {
		result = map[string]any{parts[i]: result}
	}
	return result
}
