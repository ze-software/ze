// Design: docs/architecture/config/syntax.md — config parsing and loading
// Related: schema.go — schema types and validation
// Related: prune.go — inactive node pruning
//
// Package config provides YANG-to-schema conversion.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/grammar"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// PluginOnlySchema answers the schema of the first pass (FirstPass), derived
// from the compiled -conf modules' ze:first-pass annotations. It contains the
// selected subtrees and the ancestors needed to reach them.
//
// The schema reuses the full schema's selected nodes. Only the paths from the
// top level to those nodes are copied and pruned. Callers MUST keep the shared
// nodes immutable.
//
// A path unavailable in this build's schema is left out.
func PluginOnlySchema() (*Schema, error) {
	resolved, err := yang.DefaultLoader()
	if err != nil {
		return nil, fmt.Errorf("resolve YANG modules: %w", err)
	}
	return firstPassSchemaOf(resolved, resolved.FirstPassPaths())
}

func firstPassSchemaOf(resolved *yang.Resolved, paths []string) (*Schema, error) {
	full, err := SchemaOf(resolved)
	if err != nil {
		return nil, err
	}
	schema := NewSchema()
	for _, path := range paths {
		parts := SplitPath(path)
		if full.LookupTokenPath(parts) == nil {
			continue
		}
		if err := projectFirstPassPath(full.root, schema.root, parts); err != nil {
			return nil, err
		}
	}
	return schema, nil
}

// projectFirstPassPath copies the intervening container definitions. Several
// selected paths can share a pruned container, which is added only once.
func projectFirstPassPath(full, projected *ContainerNode, parts []string) error {
	for _, name := range parts[:len(parts)-1] {
		definition, ok := full.Get(name).(*ContainerNode)
		if !ok {
			return fmt.Errorf("first-pass path %q has non-container ancestor %q", JoinPath(parts...), name)
		}
		branch, ok := projected.Get(name).(*ContainerNode)
		if !ok {
			copyOf := *definition
			copyOf.children = make(map[string]Node)
			copyOf.order = nil
			copyOf.firstPassBranch = true
			branch = &copyOf
			projected.children[name] = branch
			projected.order = append(projected.order, name)
		}
		full, projected = definition, branch
	}
	name := parts[len(parts)-1]
	projected.children[name] = full.Get(name)
	projected.order = append(projected.order, name)
	return nil
}

// YANGSchema lowers the immutable linked process schema once per set.
// After external publication the next read lowers the joined graph.
func YANGSchema() (*Schema, error) {
	return yangSchemaCache.get(schemaFromResolved)
}

// YANGSchemaForDocumentation builds the declared tree for reference pages.
// It keeps ze:os nodes at every depth, including children that a host build
// prunes inside an already pruned parent. The result never enters the runtime
// cache. Use YANGSchema for parsing and validation.
func YANGSchemaForDocumentation() (*Schema, error) {
	resolved, err := yang.DefaultLoader()
	if err != nil {
		return nil, err
	}
	builder := schemaBuilder{includeAllOS: true}
	return builder.buildResolved(resolved)
}

// yangSchemaCache holds the plugin-free schema, built once per module set
// DefaultLoader answers. A failed build is cached too: the same module set
// cannot fail differently on a retry.
var yangSchemaCache resolvedCache[*Schema]

// resolvedCache memoizes one value built from yang.DefaultLoader's module set,
// keyed by the *yang.Resolved it was built from. DefaultLoader answers the
// same Resolved while the effective linked graph is unchanged. When external
// modules are published, the schema, validator and completer use the new set.
// A plain sync.Once froze whichever set the first caller saw. The key keeps
// the Resolved it names reachable, so a later Resolved never reuses its
// address. Safe for concurrent use; concurrent callers wait for one build.
type resolvedCache[T any] struct {
	mu    sync.Mutex
	built bool
	key   *yang.Resolved
	value T
	err   error
}

// reset forgets the cached value, so the next get builds it again.
func (c *resolvedCache[T]) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	var none T
	c.built, c.key, c.value, c.err = false, nil, none, nil
}

// get answers the value built from DefaultLoader's current module set,
// building it with build the first time that set is asked for.
func (c *resolvedCache[T]) get(build func(*yang.Resolved) (T, error)) (T, error) {
	resolved, err := yang.DefaultLoader()
	if err != nil {
		var none T
		return none, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.built && c.key == resolved {
		return c.value, c.err
	}
	c.value, c.err = build(resolved)
	c.key, c.built = resolved, true
	return c.value, c.err
}

// JoinExternalModules answers the compiled-in module set joined to the modules
// external plugins declared, or the operator error that names the plugin and
// the module the join refuses (yang.Join states each refusal). yang.Join is
// the one producer of a set that holds a module no init() registered. This
// entry answers that set to its caller alone and changes nothing for any other
// reader; PublishExternalModules makes it the set of the whole process.
//
// The set joined to is the one DefaultLoader answers. After a publish that is
// the published set, so a module the process already published is refused
// here as a held name: a caller that holds the declarations of the process's
// own plugins publishes them, and does not join them a second time.
//
// With no external module it answers the Resolved DefaultLoader shares, and
// resolves nothing: YANGSchema and YANGValidator are cached against that same
// Resolved, so a start that declares no external plugin builds nothing twice.
// With external modules the answer is a new Resolved, which schemaFromResolved
// and validatorFromResolved turn into the schema and the validator the same
// way they do for the compiled-in set, so a range, a pattern or a mandatory
// statement of an external module refuses a value as a compiled-in one does.
func JoinExternalModules(externals []yang.ExternalModule) (*yang.Resolved, error) {
	compiled, err := yang.DefaultLoader()
	if err != nil {
		return nil, fmt.Errorf("resolve YANG modules: %w", err)
	}
	return prepareExternalModules(compiled, externals)
}

// PublishExternalModules makes the compiled-in module set joined to externals
// the set every schema reader of this process is answered from, for the rest
// of the process: yang.DefaultLoader, and with it YANGSchema and YANGValidator,
// which are cached against the Resolved DefaultLoader answers and so build
// once more for the joined set. externals is the module each external plugin
// declared, in config order.
//
// It is yang.PublishExternalModules with the validator registry the daemon
// holds, and that function states the contract: a refusal of the join
// publishes nothing and comes back unchanged; the set is published at most
// once per process, a second call with the same modules does nothing and a
// second call with other modules is refused, naming the restart; with no
// external module nothing is joined or resolved.
//
// The caller MUST publish before the full config is parsed and before the
// process builds anything it keeps from the schema for its whole life (the
// plugin server, the gNMI server): a publish that comes after one of those is
// refused. Safe for concurrent use.
func PublishExternalModules(externals []yang.ExternalModule) error {
	return PublishExternalDeclarations(externals, nil)
}

// PublishExternalDeclarations checks each endpoint's explicit wants-config
// against the joined schema before publishing either the schema or its plans.
func PublishExternalDeclarations(externals []yang.ExternalModule, wants map[string][]string) error {
	return yang.PublishExternalModules(externals, func(base *yang.Resolved) (*yang.Resolved, error) {
		joined, err := prepareExternalModules(base, externals)
		if err != nil {
			return nil, err
		}
		return joined.WithProjections(wants)
	})
}

func prepareExternalModules(base *yang.Resolved, externals []yang.ExternalModule) (*yang.Resolved, error) {
	if len(externals) == 0 {
		return yang.Join(base, nil, newValidatorRegistry())
	}
	compiled, err := compiler.CompileExternal(base, externals)
	if err != nil {
		return nil, err
	}
	linked, err := yang.Join(base, compiled, newValidatorRegistry())
	if err != nil {
		return nil, err
	}
	if err := CheckYANGSchema(linked); err != nil {
		return nil, err
	}
	if conflicts := grammar.AddedPositionConflicts(yang.BuildCommandTree(base), yang.BuildCommandTree(linked)); len(conflicts) != 0 {
		finding := conflicts[0].Finding()
		return nil, opererr.New(
			"external YANG command conflict after "+finding.Command,
			finding.Message,
			"put an explicit keyword before the value in the external command model",
		)
	}
	return linked, nil
}

// newValidatorRegistry answers the registry of every custom validator the
// daemon holds: the ones RegisterValidators lists, with the completions and
// suggestions components registered from init(). The value validator is built
// with it, and the join judges an external module's ze:validate against it.
func newValidatorRegistry() *yang.ValidatorRegistry {
	reg := yang.NewValidatorRegistry()
	RegisterValidators(reg)
	reg.MergeGlobalCompletions()
	return reg
}

// RefuseUnheldRegistrations refuses set, the module set DefaultLoader
// answers, when a module compiled into ze names a ze:validate function or a
// ze:reference source this process does not hold, with the refusal
// yang.RefuseUnheldCompiledRegistrations states: a defect of the build, judged
// by the rule the join applies to an external module, against the registry the
// value validator is built with. Every error it answers is that refusal.
//
// Only a binary that links every package registering a name its modules use
// can pass it: the ze binary, through the composition root plugin/all. A test
// binary that links a module without the package registering its names holds
// a smaller set and is refused. `ze start` calls it before it parses the
// config (cmd/ze/hub refuseWronglyBuilt), so a daemon never runs such a build.
func RefuseUnheldRegistrations(set *yang.Resolved) error {
	return yang.RefuseUnheldCompiledRegistrations(set, newValidatorRegistry())
}

// YANGValidator answers the plugin-free YANG value validator, built once per
// module set (yangValidatorCache) and shared by every later call, for the
// reason YANGSchema is: the linked input is immutable.
//
// ValidateCustomSections rebuilt it on every call, and it runs on every config
// load and every editor commit: each build resolves every YANG module, so a
// commit spent its time parsing YANG, and under the race detector a one-leaf
// editor commit outran its 30 s .et budget. A failed build is cached too, for
// the same reason as yangSchemaCache. Safe for concurrent use: the validator is
// read-only once built.
func YANGValidator() (*yang.Validator, error) {
	return yangValidatorCache.get(validatorFromResolved)
}

// yangValidatorCache holds the plugin-free validator, once per module set, as
// yangSchemaCache holds the schema.
var yangValidatorCache resolvedCache[*yang.Validator]

// validatorFromResolved builds the value validator over one resolved module set.
func validatorFromResolved(loader *yang.Resolved) (*yang.Validator, error) {
	v := yang.NewValidator(loader)

	// Register custom validators and attach to validator.
	reg := newValidatorRegistry()
	v.SetRegistry(reg)

	// `ze start` refuses a build whose compiled-in modules name a registration
	// it does not hold (RefuseUnheldRegistrations, before the config is
	// parsed), so these two lines are reached only outside a daemon: a local
	// command of a wrongly built ze, or a test binary that links a module
	// without the package registering its names. They are not a refusal: such a
	// test binary judges every other leaf as ze does, and refusing would end it.
	if err := yang.CheckAllValidatorsRegistered(loader, reg); err != nil {
		slog.Error("a YANG leaf names a ze:validate function this process does not hold, "+
			"so the leaf is not validated here; ze start refuses such a build",
			"error", err, "code", diagnostic.CodeDoctorBuildRegistrationUnheld)
	}
	// A leaf whose source no component registered refuses every value at
	// commit (yang.ValidateReferences).
	if err := yang.CheckAllReferenceSourcesRegistered(loader); err != nil {
		slog.Error("a YANG leaf names a ze:reference source this process does not hold, "+
			"so the leaf refuses every value here; ze start refuses such a build",
			"error", err, "code", diagnostic.CodeDoctorBuildRegistrationUnheld)
	}

	return v, nil
}

// SchemaOf answers the config schema built over resolved, so a caller that
// holds its own module set (the editor's completer) judges values with the
// nodes of that set. The set DefaultLoader answers shares YANGSchema's cached
// build; any other set is built for this call.
func SchemaOf(resolved *yang.Resolved) (*Schema, error) {
	shipped, err := yang.DefaultLoader()
	if err != nil {
		return nil, err
	}
	if shipped == resolved {
		return YANGSchema()
	}
	return schemaFromResolved(resolved)
}

// schemaFromResolved builds the config schema over one resolved module set.
func schemaFromResolved(loader *yang.Resolved) (*Schema, error) {
	var builder schemaBuilder
	schema, err := builder.buildResolved(loader)
	if err != nil {
		return nil, err
	}
	markRelocations(schema)
	markRetiredLeaves(schema)
	markMisplacedBlocks(schema)
	builder.markOtherOSNodes(schema)
	return schema, nil
}

// CheckYANGSchema runs the config lowering checks on an explicit checked
// population. The generator uses source locations and reads no registry or
// process cache.
func CheckYANGSchema(resolved *yang.Resolved) error {
	builder := schemaBuilder{includeSource: true}
	_, err := builder.buildResolved(resolved)
	return err
}

// schemaBuilder holds the diagnostics and OS restrictions of one lowering.
// Its zero value builds for this process and reports errors by config path.
// A builder belongs to one call and is NOT safe for concurrent use.
type schemaBuilder struct {
	resolved       *yang.Resolved
	valueValidator *yang.Validator
	errors         []error
	otherOSNodes   []otherOSNode
	includeSource  bool
	includeAllOS   bool
}

func (b *schemaBuilder) buildResolved(loader *yang.Resolved) (*Schema, error) {
	if err := yang.RefuseRedefinedRoots(loader); err != nil {
		return nil, err
	}
	schema := NewSchema()

	b.resolved = loader

	// Config modules and their ordered roots produce the config tree.
	for _, module := range loader.ConfModuleNames() {
		for child := range loader.ModuleRoot(module).DefinitionChildren() {
			name := child.Node().Name
			if node := b.yangToNode(child, name); node != nil {
				schema.Define(name, node)
			}
		}
	}

	if buildErr := b.err(); buildErr != nil {
		return nil, fmt.Errorf("schema build errors: %w", buildErr)
	}

	return schema, nil
}

// ValidateSchemaAgainstCommandTree runs the strict ze:related command-tree
// check that would otherwise fail the schema build. Callers that hold both
// the resolved schema and the full operational command tree -- typically
// the hub's main process where every -cmd YANG module has been registered
// -- invoke this after schema build to surface typo and rename errors at
// startup. Unit tests that build a schema with only a subset of -cmd
// modules deliberately skip this step; otherwise every descriptor whose
// command lives in an unloaded subtree would falsely fail.
//
// Returns nil when every descriptor's static prefix matches a path in the
// supplied tree.
func ValidateSchemaAgainstCommandTree(s *Schema, tree *command.Node) error {
	if s == nil {
		return nil
	}
	if s.root == nil {
		return nil
	}
	if tree == nil {
		return nil
	}
	if len(tree.Children) == 0 {
		return nil
	}
	var builder schemaBuilder
	builder.walkNodeRelated(s.root, tree, "")
	return builder.err()
}

// walkNodeRelated validates attached tools against the live command tree.
// Recursion is bounded by the configuration schema depth.
func (b *schemaBuilder) walkNodeRelated(n Node, tree *command.Node, path string) {
	switch v := n.(type) {
	case *ContainerNode:
		b.recordRelatedErrors(ValidateRelatedAgainstCommandTree(v.Related, tree), path)
		for _, name := range v.order {
			b.walkNodeRelated(v.Get(name), tree, AppendPath(path, name))
		}
	case *ListNode:
		b.recordRelatedErrors(ValidateRelatedAgainstCommandTree(v.Related, tree), path)
		for _, name := range v.order {
			b.walkNodeRelated(v.Get(name), tree, AppendPath(path, name))
		}
	case *LeafNode:
		b.recordRelatedErrors(ValidateRelatedAgainstCommandTree(v.Related, tree), path)
	}
}

func (b *schemaBuilder) recordRelatedErrors(errs []error, path string) {
	for _, err := range errs {
		b.recordSchemaBuildError(nil, fmt.Errorf("at %s: %w", path, err))
	}
}

// yangToNode converts a YANG entry to a schema node.
func (b *schemaBuilder) yangToNode(cursor yang.Cursor, path string) Node {
	entry := cursor.Node()
	if entry == nil {
		return nil
	}

	// Skip nodes restricted to a different OS via ze:os extension.
	// The parent records the name, so the parser refuses it as a node of
	// another OS rather than as an unknown field (os_restricted.go). It also
	// keeps the node built, so LookupDeclared can answer what the schema
	// declares about it, such as its defaults.
	if requiredOS := getOSExtension(entry); !b.includeAllOS && requiredOS != "" && requiredOS != schemaOS {
		b.recordOtherOSNode(path, requiredOS, b.yangToNodeOfAnyOS(cursor, path))
		return nil
	}
	return b.yangToNodeOfAnyOS(cursor, path)
}

// yangToNodeOfAnyOS converts a non-nil YANG entry to a schema node whatever
// its own ze:os names. A child's ze:os still prunes that child, because the
// child goes through yangToNode.
func (b *schemaBuilder) yangToNodeOfAnyOS(cursor yang.Cursor, path string) Node {
	entry := cursor.Node()
	// Check for ze:syntax extension in YANG entry
	syntax := getSyntaxExtension(entry)
	// A syntax override bypasses yangToList, so it cannot carry a row codec.
	if entry.HasExtension(model.QualifiedName{Module: "ze-extensions", Local: "row-codec"}) {
		if entry.Kind != model.NodeList {
			b.recordSchemaBuildError(entry, fmt.Errorf("at %s: ze:row-codec requires a list", path))
		}
		if syntax != "" {
			b.recordSchemaBuildError(entry, fmt.Errorf("at %s: ze:row-codec cannot be combined with ze:syntax", path))
		}
	}

	// Each mark is a field of one node type, so on any other node, or under a
	// ze:syntax that builds another type, it would be dropped without a word:
	// the text would not be checked, or the list would accept an override.
	if yang.HasConfigTemplateExtension(entry) {
		b.requirePlainNode(entry, model.NodeLeaf, syntax, path, "ze:config-template requires a leaf")
		// `ze config dump` and `ze config diff` print the top-level bgp block
		// resolved. Its paths then differ from the schema's, so the mask finds
		// no template there and would print the secrets of one.
		if root, _, below := strings.Cut(path, PathSep); below {
			if root == bgpBlockRoot {
				b.recordSchemaBuildError(entry, fmt.Errorf(
					"at %s: ze:config-template is not supported below %s: the display of the resolved %s block cannot hide the secrets of a template",
					path, bgpBlockRoot, bgpBlockRoot))
			}
		}
	}
	if yang.HasNoOverrideExtension(entry) {
		b.requirePlainNode(entry, model.NodeList, syntax, path, "ze:no-override requires a list")
	}

	// ze:decorate names a display-time decorator, and Decorate is a field on
	// LeafNode ALONE. Every leaf-list syntax below builds MultiLeafNode,
	// BracketLeafListNode or ValueOrArrayNode, none of which has that field, and
	// only yangToLeaf ever calls getDecorateExtension. So a decorator written on
	// a leaf-list parses, validates, and is then dropped without a word: the web
	// render reads Decorate off a *config.LeafNode and never sees the entry.
	//
	// Refuse it rather than discard it. A silently ignored decorator is a guard
	// that fails open, and the author has no way to tell "not supported" from
	// "supported and broken" (ai/rules/evidence.md). No leaf-list carries
	// ze:decorate today, so this refuses nothing that works.
	//
	// Supporting it means teaching the render path to decorate each element and
	// giving the leaf-list node types the field. That work is
	// plan/spec-bgp-deferred-community-name-leaf.md, which wants it for the BGP
	// community leaf-list. Delete this guard when that lands.
	if decorator := getDecorateExtension(entry); decorator != "" && isLeafListNode(syntax, entry) {
		b.recordSchemaBuildError(entry, fmt.Errorf(
			"%s: ze:decorate %q on a leaf-list is not supported and would be silently dropped; "+
				"only a single-valued leaf can carry a decorator", path, decorator))
	}

	switch syntax {
	case "flex":
		return b.yangToFlex(cursor, path)
	case "freeform":
		return Freeform()
	case "inline-list":
		keyType := getKeyTypeExtension(entry)
		return b.yangToInlineListWithKey(cursor, path, keyType)
	case "multi-leaf":
		return b.yangToMultiLeaf(cursor, path)
	case "bracket":
		return b.yangToBracketLeafList(cursor, path)
	case "value-or-array":
		return b.yangToValueOrArray(cursor, path)
	}

	//exhaustive:ignore
	switch entry.Kind {
	case model.NodeLeaf:
		return b.yangToLeaf(cursor, path)
	case model.NodeLeafList:
		b.validateLeafDefaults(cursor, path)
		return b.yangToValueOrArray(cursor, path)
	case model.NodeList:
		return b.yangToList(cursor, path)
	case model.NodeContainer, model.NodeRPC, model.NodeAction:
		return b.yangToContainer(cursor, path)
	default:
		return nil
	}
}

// requirePlainNode records requirement as a build error when entry is not of
// kind, or when it declares a ze:syntax.
func (b *schemaBuilder) requirePlainNode(entry *model.Node, kind model.NodeKind, syntax, path, requirement string) {
	if entry.Kind != kind {
		b.recordSchemaBuildError(entry, fmt.Errorf("at %s: %s", path, requirement))
		return
	}
	if syntax != "" {
		b.recordSchemaBuildError(entry, fmt.Errorf("at %s: %s with no ze:syntax", path, requirement))
	}
}

// isLeafListNode reports whether yangToNode will build a multi-valued leaf node
// for this entry, from either an explicit ze:syntax or plain YANG leaf-list.
//
// It mirrors the branches in yangToNode that return MultiLeafNode,
// BracketLeafListNode or ValueOrArrayNode. Keep the two in step: a new
// multi-valued syntax added there and not named here goes back to dropping a
// ze:decorate in silence, which is the failure the caller exists to stop.
func isLeafListNode(syntax string, entry *model.Node) bool {
	switch syntax {
	case "multi-leaf", "bracket", "value-or-array":
		return true
	}
	// A plain leaf-list with no ze:syntax reaches the same node types.
	return entry.Kind == model.NodeLeafList
}

// getSyntaxExtension reads the ze:syntax extension from a YANG entry.
// Returns empty string if no syntax extension is present.
func getSyntaxExtension(entry *model.Node) string {
	for _, ext := range entry.Extensions {
		// Extension keyword is "ze:syntax" (or just "syntax" with ze prefix)
		if ext.Name.Local == "syntax" {
			return ext.Argument
		}
	}
	return ""
}

// getOrderedExtension reports whether the ze:ordered extension is present on a
// YANG entry. It marks the node as an ordered SEQUENCE rather than a set. On a
// leaf-list, duplicate values are meaningful (AS_PATH prepends, MPLS label
// stacks), so the parser preserves them instead of deduplicating. On a list or
// a flex block, an entry written under a key the node already holds is another
// entry (two ExaBGP flow routes under one name, two nameless `vpls { }`
// blocks), so the parser keeps both instead of refusing or merging the second.
func getOrderedExtension(entry *model.Node) bool {
	for _, ext := range entry.Extensions {
		if ext.Name.Local == "ordered" {
			return true
		}
	}
	return false
}

// getKeyTypeExtension reads the ze:key-type extension from a YANG entry.
// Returns "prefix" as default for inline-list nodes.
func getKeyTypeExtension(entry *model.Node) ValueType {
	for _, ext := range entry.Extensions {
		if ext.Name.Local == "key-type" {
			switch ext.Argument {
			case env.TypeString:
				return TypeString
			case "prefix":
				return TypePrefix
			case "ip":
				return TypeIP
			case "uint32":
				return TypeUint32
			}
		}
	}
	return TypePrefix // Default for route-like lists
}

// hasDisplayKeyExtension checks if a YANG entry has the ze:display-key extension.
func hasDisplayKeyExtension(entry *model.Node) bool {
	for _, ext := range entry.Extensions {
		if ext.Name.Local == "display-key" {
			return true
		}
	}
	return false
}

// getDecorateExtension reads the ze:decorate extension argument from a YANG entry.
// Returns empty string if no decorate extension is present.
func getDecorateExtension(entry *model.Node) string {
	for _, ext := range entry.Extensions {
		if ext.Name.Local == "decorate" {
			return ext.Argument
		}
	}
	return ""
}

// getOSExtension reads the ze:os extension from a YANG entry.
// Returns the required GOOS value, or empty string if no OS restriction.
func getOSExtension(entry *model.Node) string {
	for _, ext := range entry.Extensions {
		if ext.Name.Local == "os" {
			return ext.Argument
		}
	}
	return ""
}

// getBackendExtension reads every ze:backend statement on a YANG entry and
// returns the union of backend names across them, de-duplicated and in
// statement-then-argument order. Returns nil when no ze:backend is present
// (meaning unrestricted -- every registered backend is accepted).
//
// Whitespace tokenisation mirrors a YANG author writing
// `ze:backend "kernel vpp";`, where both names are valid. Tokens empty
// after trimming contribute nothing: `ze:backend "";` is identical to
// not writing the statement at all, and CANNOT reset or widen a sibling
// statement -- the union always grows (or is a no-op), never shrinks.
//
// Merging multiple statements (`ze:backend "kernel"; ze:backend "vpp";`)
// lets grouping authors add annotations without stomping a caller's existing
// one, and makes the merge rule explicit rather than "first statement wins"
// which surprises schema authors.
//
// Unlike ze:os (which prunes at schema-build time because GOOS is
// immutable), ze:backend is consulted post-parse: the active backend is
// chosen by the `backend` config leaf, not at schema-build time. The
// returned list is therefore stored on the schema Node for the walker
// in backend_gate.go.
func getBackendExtension(entry *model.Node) []string {
	return yang.GetBackendExtension(entry)
}

// hasHiddenExtension checks if a YANG entry has the ze:hidden extension with argument "true".
func hasHiddenExtension(entry *model.Node) bool {
	for _, ext := range entry.Extensions {
		if ext.Name.Local == "hidden" {
			return ext.Argument == configTrue
		}
	}
	return false
}

// hasFilterExtension reports whether a YANG list carries the ze:filter marker,
// which makes each of its entries a named route policy filter instance. The
// policy registry (internal/component/policy) discovers filter types by this
// flag alone, so a list beside them under the policy root (policy routing's
// route list) is never taken for one.
func hasFilterExtension(entry *model.Node) bool {
	for _, ext := range entry.Extensions {
		if ext.Name.Local == "filter" {
			return true
		}
	}
	return false
}

// hasListenerExtension checks if a YANG entry has the ze:listener extension.
func hasListenerExtension(entry *model.Node) bool {
	for _, ext := range entry.Extensions {
		if ext.Name.Local == "listener" {
			return true
		}
	}
	return false
}

// hasEphemeralExtension checks if a YANG entry has the ze:ephemeral extension.
func hasEphemeralExtension(entry *model.Node) bool {
	for _, ext := range entry.Extensions {
		if ext.Name.Local == "ephemeral" {
			return true
		}
	}
	return false
}

// hasReplaceWholeExtension reports whether a YANG entry carries the ze:replace-whole extension.
func hasReplaceWholeExtension(entry *model.Node) bool {
	for _, ext := range entry.Extensions {
		if ext.Name.Local == "replace-whole" {
			return true
		}
	}
	return false
}

func (b *schemaBuilder) recordSchemaBuildError(node *model.Node, err error) {
	if b.includeSource && node != nil {
		loc := node.Origin.Location
		if loc.File != "" {
			err = fmt.Errorf("%s:%d:%d: %w", loc.File, loc.Line, loc.Column, err)
		}
	}
	b.errors = append(b.errors, err)
}

func (b *schemaBuilder) err() error {
	return errors.Join(b.errors...)
}

// extractRelatedTools parses every ze:related extension on the entry into
// RelatedTool descriptors. Records errors in the build-time accumulator
// when descriptors are malformed or share an id within the node; returns
// only the descriptors that parsed successfully so the rest of the schema
// build proceeds and surfaces every problem at once.
func (b *schemaBuilder) extractRelatedTools(entry *model.Node, path string) []*RelatedTool {
	var tools []*RelatedTool
	seenIDs := make(map[string]bool)

	for _, ext := range entry.Extensions {
		if ext.Name.Local != "related" {
			continue
		}
		tool, err := ParseRelatedDescriptor(ext.Argument)
		if err != nil {
			b.recordSchemaBuildError(entry, fmt.Errorf("ze:related on %s: %w", path, err))
			continue
		}
		if seenIDs[tool.ID] {
			b.recordSchemaBuildError(entry, fmt.Errorf("ze:related on %s: duplicate id %q", path, tool.ID))
			continue
		}
		seenIDs[tool.ID] = true
		tools = append(tools, tool)
	}
	return tools
}

// yangToLeaf converts YANG leaf to LeafNode.
func (b *schemaBuilder) yangToLeaf(cursor yang.Cursor, path string) *LeafNode {
	entry := cursor.Node()
	node := b.yangValueLeaf(cursor, path)
	// RFC 7950 Section 7.3.4: "If the base type has a default value and the
	// new derived type does not specify a new default value, the base type's
	// default value is also the default value of the new derived type."
	// DefaultValues returns the leaf's own default, else its type's default,
	// and none on a mandatory leaf.
	if defaults := schemaLeafDefaults(entry); len(defaults) > 0 {
		node.Default = defaults[0]
		// RFC 7950 Section 9.1: a module may write an integer default in
		// hexadecimal or octal, and the config tree takes the decimal value.
		// A union default takes the form of the first member type that
		// accepts it (Section 9.12).
		// A default whose notation is refused keeps its text, and
		// validateLeafDefaults records the build error for it.
		if canonical, err := yang.CanonicalModuleDefault(cursor, entry.Type, defaults[0]); err == nil {
			node.Default = canonical
		}
	}
	b.validateLeafDefaults(cursor, path)
	node.Sensitive = yang.HasSensitiveExtension(entry)
	node.Bcrypt = yang.HasBcryptExtension(entry)
	node.Hidden = hasHiddenExtension(entry)
	node.Ephemeral = hasEphemeralExtension(entry)
	node.ReplaceWhole = hasReplaceWholeExtension(entry)
	if yang.HasConfigTemplateExtension(entry) {
		node.ConfigTemplate = true
		if node.Type != TypeString {
			b.recordSchemaBuildError(entry, fmt.Errorf("at %s: ze:config-template requires a string leaf", path))
		}
	}
	node.Decorate = getDecorateExtension(entry)
	node.ShortHelp = yang.GetHelpExtension(entry.Extensions) // the ze:help summary
	node.Description = entry.Description                     // the long explanation
	node.Backend = getBackendExtension(entry)
	node.Related = b.extractRelatedTools(entry, path)
	for _, ext := range entry.Extensions {
		if ext.Name.Local == "required" {
			b.recordSchemaBuildError(entry, fmt.Errorf("at %s: ze:required on a leaf is invalid (use mandatory true instead)", path))
		}
	}
	return node
}

// schemaLeafDefaults returns local defaults first and otherwise the type's
// default, when the leaf can inherit it.
func schemaLeafDefaults(entry *model.Node) []string {
	if len(entry.Defaults) != 0 {
		return entry.Defaults
	}
	switch {
	case entry.Type == nil, !entry.Type.HasDefault, entry.Mandatory == model.True:
		return nil
	}
	return []string{entry.Type.Default}
}

// enumFacts preserves the compiled enum assignment and the declared help used
// by config value refusals.
func (b *schemaBuilder) enumFacts(entry *model.Node, typ *model.Type, path string) ([]string, map[string]string) {
	names, err := yang.EnumNamesDeclaredOf(entry, typ)
	if err != nil {
		b.recordSchemaBuildError(entry, fmt.Errorf("at %s: %w", path, err))
	}
	return names, yang.EnumValueSummaries(entry)
}

// checkModuleDefault checks a value in module notation against its compiled
// type, including the exact resolved interval and compiled regex rules.
func (b *schemaBuilder) checkModuleDefault(path string, leaf yang.Cursor, typ *model.Type, def string) error {
	return b.typeValidator().ValidateDefault(path, leaf, typ, def)
}

// typeValidator serves defaults and branch selection over the same module set.
func (b *schemaBuilder) typeValidator() *yang.Validator {
	if b.valueValidator == nil {
		b.valueValidator = yang.NewValidator(b.resolved)
	}
	return b.valueValidator
}

// validateLeafDefaults records a schema build error for a default statement
// its own type refuses, and for a default placed where RFC 7950 forbids one.
// A local default and a typedef default are both checked, because the
// typedef remains subject to its own restrictions.
func (b *schemaBuilder) validateLeafDefaults(cursor yang.Cursor, path string) {
	entry := cursor.Node()
	if entry.Type == nil {
		return
	}
	// RFC 7950 Section 7.6.4: "The value of the "default" statement MUST be
	// valid according to the type specified in the leaf's "type" statement."
	// RFC 7950 Section 7.7.4 states the same for a leaf-list, and Section
	// 7.3.4: "The value of the "default" statement MUST be valid according
	// to the type specified in the "type" statement."
	for _, def := range entry.Defaults {
		if err := b.checkModuleDefault(path, cursor, entry.Type, def); err != nil {
			b.recordSchemaBuildError(entry, fmt.Errorf("at %s: default %q is not valid for type %s: %w", path, def, entry.Type.Name, err))
		}
		b.validateDefaultNotIfFeature(cursor, path, def)
	}
	if entry.Type.HasDefault {
		b.validateTypedefDefault(cursor, path)
	}
	if len(entry.Defaults) == 0 {
		return
	}
	// RFC 7950 Section 7.6.4: "The "default" statement MUST NOT be present
	// on nodes where "mandatory" is "true"."
	if entry.Mandatory == model.True {
		b.recordSchemaBuildError(entry, fmt.Errorf("at %s: default %q on a mandatory leaf is invalid (RFC 7950 Section 7.6.4)", path, entry.Defaults[0]))
	}
	// RFC 7950 Section 7.7.4: "The "default" statement MUST NOT be present
	// on nodes where "min-elements" has a value greater than or equal to
	// one."
	if entry.List != nil && entry.List.MinElements >= 1 {
		b.recordSchemaBuildError(entry, fmt.Errorf("at %s: default %q on a leaf-list with min-elements %d is invalid (RFC 7950 Section 7.7.4)", path, entry.Defaults[0], entry.List.MinElements))
	}
}

// validateTypedefDefault checks the default against its original constraints
// and, when inherited, against any further restrictions at the leaf.
func (b *schemaBuilder) validateTypedefDefault(cursor yang.Cursor, path string) {
	entry := cursor.Node()
	typ := entry.Type
	def := typ.Default
	base := typ
	if typ.TypedefDefaultBase != nil {
		base = typ.TypedefDefaultBase
	}
	// RFC 7950 Section 7.3.4: "The value of the "default" statement MUST be
	// valid according to the type specified in the "type" statement."
	if err := b.checkModuleDefault(path, cursor, base, def); err != nil {
		b.recordSchemaBuildError(entry, fmt.Errorf("at %s: typedef default %q is not valid for type %s: %w", path, def, base.Name, err))
		return
	}
	if len(entry.Defaults) > 0 {
		return
	}
	// RFC 7950 Section 7.3.4: "If the type's default value is not valid
	// according to the new restrictions specified in a derived type or leaf
	// definition, the derived type or leaf definition MUST specify a new
	// default value compatible with the restrictions."
	if base != typ {
		if err := b.checkModuleDefault(path, cursor, typ, def); err != nil {
			b.recordSchemaBuildError(entry, fmt.Errorf("at %s: inherited default %q is not valid for the restricted type %s, which must specify a new default: %w", path, def, typ.Name, err))
			return
		}
	}
	b.validateDefaultNotIfFeature(cursor, path, def)
}

// validateDefaultNotIfFeature checks the selected union member's enum or bit
// metadata. Each compiled member includes conditions inherited from typedefs.
func (b *schemaBuilder) validateDefaultNotIfFeature(cursor yang.Cursor, path, def string) {
	entry := cursor.Node()
	typ := entry.Type
	for typ != nil && typ.Kind == model.TypeUnion {
		var selected *model.Type
		for _, member := range typ.Union {
			if b.typeValidator().ValidateType(path, member, def) == nil {
				selected = member
				break
			}
		}
		typ = selected
	}
	if typ == nil {
		return
	}
	// RFC 7950 Section 7.6.4: "The definition of the default value MUST
	// NOT be marked with an "if-feature" statement."
	for _, enum := range typ.Enums {
		if enum.Name == def && enum.IfFeature {
			b.recordSchemaBuildError(entry, fmt.Errorf("at %s: default %q names enum %q, whose definition carries an if-feature (RFC 7950 Section 7.6.4)", path, def, enum.Name))
			return
		}
	}
	names := strings.Fields(def)
	for _, bit := range typ.Bits {
		if slices.Contains(names, bit.Name) && bit.IfFeature {
			b.recordSchemaBuildError(entry, fmt.Errorf("at %s: default %q names bit %q, whose definition carries an if-feature (RFC 7950 Section 7.6.4)", path, def, bit.Name))
			return
		}
	}
}

// patternsFromType returns the original XSD expressions and invert-match flags
// in their compiled table order for the configuration writer's restriction metadata.
func (b *schemaBuilder) patternsFromType(entry *model.Node, typ *model.Type, path string) ([]string, []bool) {
	switch {
	case typ == nil, len(typ.Patterns) == 0:
		return nil, nil
	}
	patterns := make([]string, 0, len(typ.Patterns))
	var inverts []bool
	for _, ref := range typ.Patterns {
		module, found := b.resolved.Module(ref.Module)
		switch {
		case !found, ref.Index < 0, ref.Index >= len(module.Patterns):
			b.recordSchemaBuildError(entry, fmt.Errorf("at %s: unknown YANG pattern %s[%d]", path, ref.Module, ref.Index))
			continue
		}
		if ref.Invert && inverts == nil {
			inverts = make([]bool, len(patterns), len(typ.Patterns))
		}
		patterns = append(patterns, module.Patterns[ref.Index].Expression)
		if inverts != nil {
			inverts = append(inverts, ref.Invert)
		}
	}
	return patterns, inverts
}

// rangeBounds preserves the exact decimal or integer spelling accepted by
// the existing config value checks and refusal formatters.
func rangeBounds(bounds []model.Interval) []NumericRange {
	if len(bounds) == 0 {
		return nil
	}
	ranges := make([]NumericRange, 0, len(bounds))
	for _, bound := range bounds {
		ranges = append(ranges, NumericRange{Min: bound.Min.String(), Max: bound.Max.String()})
	}
	return ranges
}

// unionMembersFromType builds each member's own constraints. A named union
// already mapped to a config value type uses that type's established rules.
func (b *schemaBuilder) unionMembersFromType(cursor yang.Cursor, typ *model.Type, path string) []UnionMember {
	entry := cursor.Node()
	switch {
	case typ == nil, typ.Kind != model.TypeUnion, yangTypeToValueType(typ) != TypeString:
		return nil
	}
	members := make([]UnionMember, 0, len(typ.Union))
	for _, member := range typ.Union {
		node := Leaf(yangTypeToValueType(member))
		markDecimal64(node, member)
		node.Ranges = rangeBounds(member.Ranges)
		node.Lengths = rangeBounds(member.Lengths)
		node.Patterns, node.PatternInverts = b.patternsFromType(entry, member, path)
		node.Constraint = yang.LeafConstraintMessages(cursor, member)
		node.Format = yang.LeafValueFormat(entry, member)
		if member.Kind == model.TypeEnumeration {
			node.Enums, node.EnumHelp = b.enumFacts(entry, member, path)
		}
		node.Union = b.unionMembersFromType(cursor, member, path)
		members = append(members, UnionMember{TypeName: member.Name, Leaf: node})
	}
	return members
}

// InactiveLeafName is the token prefix used by the parser to recognize
// "inactive:" annotations in config files.
const InactiveLeafName = "inactive"

// SupportsEntryActivation reports whether the editor can toggle one entry.
// An address key identifies an independently editable entry even when all
// its settings are leaves. The serializer writes inactive entries as blocks.
// Other compact positional lists require toggling the parent instead.
func (l *ListNode) SupportsEntryActivation() bool {
	if l.KeyLeaf != nil && l.KeyLeaf.address != nil {
		return true
	}
	for _, name := range l.Children() {
		switch l.Get(name).(type) {
		case *ContainerNode, *ListNode:
			return true
		}
	}
	return false
}

// yangToContainer converts YANG container to ContainerNode.
func (b *schemaBuilder) yangToContainer(cursor yang.Cursor, path string) *ContainerNode {
	entry := cursor.Node()
	children := definitionOrder(cursor)
	fields := make([]FieldDef, 0, len(children)+1)
	var cases choiceMembers
	for _, c := range children {
		childPath := AppendPath(path, c.name)
		node := b.yangToNode(c.cursor, childPath)
		if node != nil {
			fields = append(fields, Field(c.name, node))
			cases.record(c.name, c.cursor)
		}
	}
	container := Container(fields...)
	container.cases = cases

	// Check for ze:allow-unknown-fields extension
	container.AllowUnknown = hasAllowUnknownExtension(entry)

	// Check for ze:hidden and ze:ephemeral extensions
	container.Hidden = hasHiddenExtension(entry)
	container.Ephemeral = hasEphemeralExtension(entry)

	// Check for YANG presence statement — enables flag/value/block modes
	container.Presence = entry.Presence
	container.Flatten = hasFlattenExtension(entry)
	container.ReplaceWhole = hasReplaceWholeExtension(entry)
	container.ShortHelp = yang.GetHelpExtension(entry.Extensions) // the ze:help summary
	container.Description = entry.Description                     // the long explanation
	container.Backend = getBackendExtension(entry)
	container.Related = b.extractRelatedTools(entry, path)

	return container
}

// hasAllowUnknownExtension checks if a YANG entry has the ze:allow-unknown-fields extension.
func hasAllowUnknownExtension(entry *model.Node) bool {
	for _, ext := range entry.Extensions {
		if ext.Name.Local == "allow-unknown-fields" {
			return true
		}
	}
	return false
}

// yangToList converts YANG list to ListNode.
func (b *schemaBuilder) yangToList(cursor yang.Cursor, path string) *ListNode {
	entry := cursor.Node()
	// The key type and the key leaf come from the FIRST key leaf. A YANG
	// key names one leaf or several ("peer vrf interface"); the first is the
	// value an entry is written under, and the others are addressed by name
	// (list_key.go).
	key := ""
	if entry.List != nil {
		key = entry.List.Key
	}
	firstKey := ""
	if keys := strings.Fields(key); len(keys) > 0 {
		firstKey = keys[0]
	}
	keyType := TypeString
	keyEntry := cursor.Child(firstKey)
	if keyEntry.Valid() {
		keyType = yangTypeToValueType(keyEntry.Node().Type)
	}

	// The children in definition order, which is also the order a positional
	// one-line entry assigns its values in (parseListInlineEntry). Choice and
	// case nodes are flattened, as in yangToContainer.
	children := definitionOrder(cursor)
	fields := make([]FieldDef, 0, len(children)+1)
	var cases choiceMembers
	for _, c := range children {
		if c.name == key {
			continue // Key is not a child field
		}
		node := b.yangToNode(c.cursor, AppendPath(path, c.name))
		if node != nil {
			fields = append(fields, Field(c.name, node))
			cases.record(c.name, c.cursor)
		}
	}
	l := List(keyType, fields...)
	if keyEntry.Valid() {
		l.KeyLeaf = b.yangToLeaf(keyEntry, AppendPath(path, firstKey))
	}

	l.KeyName = key
	l.cases = cases
	l.Hidden = hasHiddenExtension(entry)
	l.Ephemeral = hasEphemeralExtension(entry)
	l.UserOrdered = entry.List != nil && entry.List.OrderedByUser
	l.Ordered = getOrderedExtension(entry)
	l.Listener = hasListenerExtension(entry)
	l.Filter = hasFilterExtension(entry)
	l.ReplaceWhole = hasReplaceWholeExtension(entry)
	l.NoOverride = yang.HasNoOverrideExtension(entry)
	l.ShortHelp = yang.GetHelpExtension(entry.Extensions) // the ze:help summary
	l.Description = entry.Description                     // the long explanation
	l.Backend = getBackendExtension(entry)

	// Scan children for ze:display-key extension (keyless lists only).
	if key == "" {
		for _, c := range children {
			if hasDisplayKeyExtension(c.cursor.Node()) {
				l.DisplayKey = c.name
				break
			}
		}
	}

	if entry.List != nil {
		for _, statement := range entry.List.Unique {
			if fields := strings.Fields(statement); len(fields) > 0 {
				l.Unique = append(l.Unique, fields)
			}
		}
	}

	// The schema can be inspected without linking the compact row parser.
	// Registration is checked when an operator supplies an inline row.
	for _, ext := range entry.Extensions {
		if ext.Name == (model.QualifiedName{Module: "ze-extensions", Local: "row-codec"}) {
			if strings.TrimSpace(ext.Argument) == "" {
				b.recordSchemaBuildError(entry, fmt.Errorf("at %s: ze:row-codec requires a codec name", path))
			}
			if len(strings.Fields(key)) != 1 {
				b.recordSchemaBuildError(entry, fmt.Errorf("at %s: ze:row-codec requires a single key leaf", path))
			}
			if l.RowCodec != "" {
				b.recordSchemaBuildError(entry, fmt.Errorf("at %s: multiple ze:row-codec declarations", path))
			}
			if strings.TrimSpace(ext.Argument) != "" {
				l.RowCodec = ext.Argument
			}
		}
		if ext.Name.Local == "required" {
			if ext.Argument == "" {
				b.recordSchemaBuildError(entry, fmt.Errorf("at %s: bare ze:required; is invalid (use mandatory true for leaf-level required, or ze:required \"path\" for list-level)", path))
				continue
			}
			if fields := strings.Split(ext.Argument, "/"); len(fields) > 0 && fields[0] != "" {
				l.Required = append(l.Required, fields)
			}
		}
		if ext.Name.Local == "suggest" {
			if fields := strings.Split(ext.Argument, "/"); len(fields) > 0 && fields[0] != "" {
				l.Suggest = append(l.Suggest, fields)
			}
		}
	}

	l.Related = b.extractRelatedTools(entry, path)

	return l
}

// yangToFlex converts YANG entry to FlexNode.
func (b *schemaBuilder) yangToFlex(cursor yang.Cursor, path string) *FlexNode {
	entry := cursor.Node()
	if len(entry.Children) == 0 {
		f := Flex()
		f.Backend = getBackendExtension(entry)
		f.Ordered = getOrderedExtension(entry)
		return f
	}

	children := definitionOrder(cursor)
	fields := make([]FieldDef, 0, len(children))
	for _, c := range children {
		node := b.yangToNode(c.cursor, AppendPath(path, c.name))
		if node != nil {
			fields = append(fields, Field(c.name, node))
		}
	}
	f := Flex(fields...)
	f.Backend = getBackendExtension(entry)
	f.Ordered = getOrderedExtension(entry)
	return f
}

// yangToInlineListWithKey converts YANG entry to InlineListNode with specified key type.
func (b *schemaBuilder) yangToInlineListWithKey(cursor yang.Cursor, path string, keyType ValueType) *InlineListNode {
	entry := cursor.Node()
	children := definitionOrder(cursor)
	fields := make([]FieldDef, 0, len(children))
	for _, c := range children {
		if entry.List != nil && c.name == entry.List.Key {
			continue
		}
		node := b.yangToNode(c.cursor, AppendPath(path, c.name))
		if node != nil {
			fields = append(fields, Field(c.name, node))
		}
	}

	l := InlineList(keyType, fields...)
	l.Backend = getBackendExtension(entry)
	l.Ordered = getOrderedExtension(entry)
	return l
}

// markDecimal64 makes node, a leaf or a union member of type typ, a decimal64
// number when typ is decimal64, so its range is compared as a decimal of the
// type's fraction digits rather than refused as text (ValidateLeafValue). A
// list key keeps the string type yangTypeToValueType answers. A multi-valued
// node takes this type and its fraction digits through yangValueLeaf too.
//
// RFC 7950 Section 9.3.4: "The "fraction-digits" statement, which is a
// substatement to the "type" statement, MUST be present if the type is
// "decimal64"."
func markDecimal64(node *LeafNode, typ *model.Type) {
	if typ == nil {
		return
	}
	if typ.Kind != model.TypeDecimal64 {
		return
	}
	node.Type = TypeDecimal64
	node.FractionDigits = int(typ.FractionDigits)
}

// yangTypeToValueType converts YANG type to config ValueType.
func yangTypeToValueType(t *model.Type) ValueType {
	if t == nil {
		return TypeString
	}

	// First check type name for custom types (before checking Kind)
	// This handles typedefs like zt:ipv4-address
	name := t.Name
	if isIPv4Type(name) {
		return TypeIPv4
	}
	if isIPv6Type(name) {
		return TypeIPv6
	}
	if isIPType(name) {
		return TypeIP
	}
	if isASNType(name) {
		return TypeASN
	}

	switch t.Kind {
	case model.TypeString:
		return TypeString
	case model.TypeBoolean:
		return TypeBool
	case model.TypeEmpty:
		return TypeEmpty
	case model.TypeUint8, model.TypeUint16:
		return TypeUint16
	case model.TypeUint32:
		return TypeUint32
	case model.TypeUint64:
		return TypeUint64
	case model.TypeInt8, model.TypeInt16, model.TypeInt32, model.TypeInt64:
		return TypeInt
	case model.TypeEnumeration:
		return TypeString // Enums stored as strings
	case model.TypeUnspecified, model.TypeBinary, model.TypeBits, model.TypeDecimal64,
		model.TypeIdentityref, model.TypeInstanceIdentifier, model.TypeLeafref, model.TypeUnion:
		return TypeString
	default:
		// Plugin-supplied YANG kinds are open; retain string storage for unknown kinds.
		return TypeString
	}
}

func isIPv4Type(name string) bool {
	return name == "ipv4-address" || name == "zt:ipv4-address"
}

func isIPv6Type(name string) bool {
	return name == "ipv6-address" || name == "zt:ipv6-address"
}

func isIPType(name string) bool {
	return name == "ip-address" || name == "zt:ip-address"
}

func isASNType(name string) bool {
	return asn.IsTypedef(name)
}

// LoadYANGModule loads a YANG module entry into a schema, its top level in
// definition order, and answers the schema build errors the conversion
// recorded, as schemaFromResolved does for the config schema.
// This is used by external packages to create schemas from their own YANG modules.
func LoadYANGModule(schema *Schema, resolved *yang.Resolved, module string) error {
	entry := resolved.ModuleRoot(module)
	if !entry.Valid() {
		return nil
	}
	builder := schemaBuilder{resolved: resolved}
	children := definitionOrder(entry)
	nodes := make(map[string]Node, len(children))
	for _, child := range children {
		node := builder.yangToNode(child.cursor, child.name)
		if node == nil && !projectedRootKind(child.cursor.Node().Kind) {
			continue
		}
		_, osDeclared := schema.root.otherOS[child.name]
		_, alreadyConverted := nodes[child.name]
		switch {
		case schema.Has(child.name), osDeclared, alreadyConverted:
			var message textbuf.Buffer
			message.Str("YANG module ").Quoted(module).Str(" defines config root ").Quoted(child.name).
				Str(" twice or in conflict with the existing schema")
			builder.recordSchemaBuildError(child.cursor.Node(), opererr.New(
				message.String(),
				"a config root has one definition",
				"keep one definition of the root and use augment to add children to it",
			))
		default:
			nodes[child.name] = node
		}
	}
	if err := builder.err(); err != nil {
		return err
	}
	for _, child := range children {
		if node := nodes[child.name]; node != nil {
			schema.Define(child.name, node)
		}
	}
	builder.markOtherOSNodes(schema)
	return nil
}

func projectedRootKind(kind model.NodeKind) bool {
	//exhaustive:ignore
	switch kind {
	case model.NodeContainer, model.NodeList, model.NodeLeaf, model.NodeLeafList, model.NodeRPC, model.NodeAction:
		return true
	default:
		return false
	}
}
