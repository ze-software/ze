// Design: docs/architecture/config/yang-config-design.md -- ze:validate custom validators
// Related: loader.go -- LoadConfig refuses a config this walk rejects
// Related: cli/cmd_validate.go -- `ze config validate` runs the same walk
// Related: validate_mandatory_bgp.go -- the bgp share of the mandatory check
// RFC: standards/rfc/short/rfc7950.md

package config

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ErrCustomValidation marks a LoadConfig failure a registered ze:validate
// custom validator produced. It separates "the operator wrote a value the rules
// refuse" from every other load failure, and one caller needs that separation:
// runYANGConfig (cmd/ze/hub/main.go) answers a load failure with
// RecoverConfig, which walks rollback history and REWRITES the config file on
// disk. Rewriting an operator's file because they typed a bad hostname is the
// wrong answer, so that caller declines recovery for this error.
var ErrCustomValidation = errors.New("config validation failed")

// validatedSections lists the top-level config sections the custom-validator
// walk covers. BGP is excluded because it has its own deeper path:
// PeersFromConfigTree (internal/component/bgp/config/peers.go) re-checks every
// bgp-bound validator name, and startup reaches it directly, from
// CreateReactorFromTree (internal/component/bgp/config/loader_create.go).
// infra.ValidateBGPPeers is the offline door onto the same walk, through
// validatePeersFromTree (internal/component/bgp/config/register.go); its two
// non-test callers are `ze doctor` (checkBGPPeerConfig) and `ze config
// validate` (runValidation), and neither of those is the startup path.
//
// `service` was added on 2026-09-02, and it is the one widening that carries no
// blast radius. The three defects below each gate a validator NAME, and none of
// those names appears under `service`: the only two there are `ipv4-address`
// and `ipv4-prefix`, both pure form checks over the value in hand, reading no
// registry and depending on no startup order. Before it was added, a
// `ze:validate` under `service` loaded, passed CheckAllValidatorsRegistered and
// never ran, so `ze config validate` accepted a DHCP `default-router` of
// 2001:db8::1 against `ze:validate "ipv4-address"`. The parse, install and ui
// suites carry the 22 service-bearing configs in the tree and stay green.
//
// `system` was added on 2026-09-03 with the RIR delegation-source leaf, and its
// blast radius is that one leaf. It is the ONLY `ze:validate` the resolved
// model lands under `system`: ze-system-conf.yang declares it and uses no
// grouping, and the four other conf modules that contribute to the section --
// authz, radius, tacacs and ssh -- declare none, so `system` was absent from
// ValidatorSectionCoverage().Declaring until this leaf existed. The name it
// carries, `delegation-source-url`, is a pure form check over the value in
// hand, reading no registry and depending on no startup order, so none of the
// three defects below reaches it.
//
// `rib` was added on 2026-09-08 with the fib-withhold leaf-list, and its blast
// radius is that one leaf-list. It is the ONLY `ze:validate` the resolved model
// lands under `rib`: ze-rib-conf.yang is the one module contributing to the
// section, it uses no grouping, and its six distance leaves are `uint8` with a
// `range`, which the YANG check covers and no validator name touches. So `rib`
// was absent from ValidatorSectionCoverage().Declaring until this leaf-list
// existed. The name it carries, `registered-protocol`, reads the protocol
// registry, which init() fills, so it is complete before LoadConfig runs and
// none of the three defects below reaches it. The measurement `service` had:
// six shipped configs carry a `rib {` block, and every distance written in them
// is inside its declared range, so the widening newly refuses none of them.
//
// `rsvp-te` was added on 2026-09-24 and stays in validatedSections so YANG
// range, length and pattern validation remains active across the section
// (refresh-period, refresh-multiplier, setup-priority, hold-priority,
// hop-limit) and ValidatorSectionCoverage() stays clean after sender-prefix
// and endpoint-prefix moved from `ze:validate "ipv4-prefix"` to
// `policy:address-member` (checked by the reference walk and RSVP-TE's scoped
// original-tree validator).
//
// `routing-table` was added on 2026-12-19. It is a top-level list, not a
// container, so listing its name alone would walk nothing: sectionData reads
// its entries, and ValidateTreeAllModules checks each one as routing-table[name].
// The resolved model lands two ze:validate leaves there, both from the
// `static-routes` grouping that ze-static-conf.yang also uses under `static`:
// the route key, `ip-prefix`, and the next-hop key, `ip-address`. Both are pure
// form checks over the value in hand, reading no registry and depending on no
// startup order, and they call netip.ParsePrefix and netip.ParseAddr, the calls
// the static parser makes on the same two values (parseRoute, parseNextHop in
// internal/plugins/static).
// The measurement `service` had: eleven .ci files, the plugin's smoke test and
// two guide pages wrote a `routing-table <name> {` block. Every entry had an
// `id` in its range, every route had an action, and every prefix and next hop
// parsed, so the widening newly refused none of them.
//
// `static` carries the same two leaves and is NOT added here, because nothing
// has walked its configs to measure what they would newly refuse.
//
// `network` was added on 2026-12-21 with the root itself, so no older config
// holds it and the walk newly refuses none. Its module declares no ze:validate:
// the entry checks YANG length, pattern and range on `instance`. The
// network-instance plugin's tree validator runs before this walk and reports a
// bad name or table first, in the operator's words.
//
// Two further properties of the list are known and recorded rather than fixed
// here (plan/journal/gate-excludes-part-of-its-population.md):
//
//   - Six names -- web, ssh, dns, looking-glass, mcp, managed -- are not
//     top-level sections. They sit under `environment`, which the list omits, so
//     sectionData finds nothing for them and those six iterations do nothing.
//   - Most of the top-level sections the schema derives (Validator.Sections)
//     are absent.
//
// Widening it to `bgp`, `redistribute`, and `policy` awaits measuring the
// existing shipped config population against every custom validator in those
// sections (AddressFamilyValidator now reads registry.AllFamilies(), so
// engine-builtin families are accepted when reached under `network`).
// enumeration: exempt (this is the policy of which config sections the walk checks, each admitted after its configs were measured; it lists sections, not the plugins that share six of the words)
var validatedSections = []string{
	sectionInterface, "sysctl", "fib", sectionBus, sectionWeb, "ssh", "dns",
	sectionTelemetry, sectionLookingGlass, "mcp", "managed", "vpp",
	"vpn", "pki", "l2tp", "isis", "ospf", "service", "system", "rib",
	"rsvp-te", "routing", "network",
}

// SectionValidationError is one failure the walk found, paired with the
// top-level section it was found under and with whether its leaf holds a
// sensitive value.
type SectionValidationError struct {
	Section   string
	Sensitive bool
	Err       yang.ValidationError
}

// Message renders the failure as "<section>: <path>: <reason>", prefixed with
// `external plugin "<name>": ` when an external plugin's module declared the
// failing leaf. The reason is replaced by the error type when the leaf is
// sensitive, so a refusal never prints a password or a key into a startup log.
// A missing leaf holds no value to leak, so its reason, which names the leaf
// and the command that sets it, is kept. A custom validator that declared
// RedactsSecret and withheld the input value (ValidationError.SecretRedacted)
// also keeps its reason.
//
// An enum, range, length or pattern refusal renders as its operator error
// after the section: it names the path itself and already masks a secret
// value, so its accepted values stay listed on a sensitive leaf too. Only a
// refusal that does not mask the value the walk calls sensitive is redacted.
func (e SectionValidationError) Message() string {
	var tb textbuf.Buffer
	if e.Err.ExternalEndpoint != "" {
		tb.Str("external plugin ").Quoted(e.Err.ExternalEndpoint).Str(": ")
	}
	if e.Err.HoldsOperatorError() && (e.Err.Secret() || !e.Sensitive) {
		return tb.Str(e.Section).Str(": ").Str(e.Err.Error()).String()
	}
	msg := e.Err.Message
	if e.shouldRedactMessage() {
		var redact textbuf.Buffer
		msg = redact.Str(e.Err.Type.String()).Str(" validation failed (sensitive value redacted)").String()
	} else if e.Err.Got != "" {
		if _, ok := errors.AsType[*leftOutDefinition](e.Err.Unwrap()); ok {
			var leftOut textbuf.Buffer
			msg = leftOut.Str("names ").Str(e.Err.Got).Str(": ").Str(msg).String()
		}
	}
	tb.Str(e.Section).Str(": ")
	if e.Err.Path != "" {
		tb.Str(e.Err.Path).Str(": ")
	}
	return tb.Str(msg).String()
}

func (e SectionValidationError) shouldRedactMessage() bool {
	if !e.Sensitive {
		return false
	}
	if e.Err.Type == yang.ErrTypeMissing {
		return false
	}
	return !e.Err.SecretRedacted()
}

// ValidateCustomSections first applies registered original-tree validators, then
// applies ze:validate validators and YANG cardinality, range and pattern checks
// to every section in validatedSections, and the RFC 7950 Section 7.6.5 mandatory
// check alone to every other present section (mandatoryFailures, bgpMandatoryFailures).
//
// This is the one walk. LoadConfig calls it so a daemon start and a SIGHUP
// reload apply the rules, cli.runValidation calls it so `ze config validate`
// reports them, and the SSH editor's ConfigValidator.sectionErrors calls it so
// a commit is refused before it writes what the daemon would refuse to load.
// A second walk would drift, and the drift is invisible until a
// validator runs on one path only, which is the defect this function closes.
//
// The validator is built with no plugin YANG, matching `ze config validate`
// rather than LoadConfig's own parse. That is deliberate: the guide tells an
// operator to run `ze config validate` to learn whether the daemon will refuse
// the config, and a validator built over a different module set could answer
// differently. Unknown fields are not the loss they would be elsewhere here --
// ValidateTreeAllModules never emits ErrTypeUnknown, so a node the module set
// does not describe is skipped, not rejected.
//
// An error return means a registered original-tree validator refused the config
// or the schema walk could not run. Neither is reported as "no failures found".
func ValidateCustomSections(tree *Tree) ([]SectionValidationError, error) {
	if err := validateOriginalTree(tree); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCustomValidation, err)
	}
	return validateCustomSectionsSchema(tree, nil)
}

// validateCustomSectionsSchema runs the schema, mandatory, and reference walks
// of ValidateCustomSections without running original-tree validators, so
// ValidateCustomSections (strict) and excludeInvalidServiceBlocks (start mode)
// share one walk.
func validateCustomSectionsSchema(tree *Tree, leftOut func([]string) error) ([]SectionValidationError, error) {
	validator, err := YANGValidator()
	if err != nil {
		return nil, fmt.Errorf("build YANG validator: %w", err)
	}

	var found []SectionValidationError
	for _, section := range validatedSections {
		data, written := sectionData(tree, section)
		if !written {
			continue
		}
		for _, ve := range validator.ValidateTreeAllModules(section, data) {
			if section == "network" && ve.Type == yang.ErrTypeMissing && isInstanceBGPMandatoryPath(ve.Path) {
				continue
			}
			found = append(found, SectionValidationError{Section: section, Err: ve})
		}
	}
	found = append(found, mandatoryFailures(validator, tree)...)
	found = append(found, bgpMandatoryFailures(validator, tree)...)
	snapshot := tree.ToPluginMap()
	found = append(found, referenceFailures(validator, snapshot, leftOut)...)
	if len(found) == 0 {
		// Only offline commands query plugins. The daemon checks each
		// owner when building its sections, after excluding failed owners.
		declaredStep.mu.Lock()
		queried := declaredStep.queried
		declaredStep.mu.Unlock()
		if err := validator.ValidateProjections(queried, snapshot); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrCustomValidation, err)
		}
		return nil, nil
	}

	// Sensitivity is resolved only once something has failed, so a valid config
	// never pays for a second schema build. When the schema cannot be built the
	// answer is unknown, and unknown redacts: printing a secret is the failure
	// that cannot be undone.
	redactAll := true
	var sensitiveKeys map[string]bool
	if schema, schemaErr := YANGSchema(); schemaErr == nil {
		sensitiveKeys = SensitiveKeys(schema)
		redactAll = false
	}
	for i := range found {
		found[i].Sensitive = redactAll || isSensitiveLeaf(found[i].Err.Path, sensitiveKeys)
	}
	return found, nil
}

// sectionData lowers one top-level section to the map ValidateTreeAllModules
// reads: the fields of a container, or the entries of a list (routing-table,
// routing-rule) by storage key. written is false when the config does not hold
// the section.
func sectionData(tree *Tree, section string) (data map[string]any, written bool) {
	if container := tree.GetContainer(section); container != nil {
		return container.ToMap(), true
	}
	entries := tree.GetList(section)
	if len(entries) == 0 {
		return nil, false
	}
	data = make(map[string]any, len(entries))
	for key, entry := range entries {
		data[key] = entry.ToMap()
	}
	return data, true
}

// RFC 7950 Section 9.9.3: "If "require-instance" is "true", it means that
// the instance being referred to MUST exist for the data to be valid."
//
// referenceFailures runs the require-instance check of every leafref and
// instance-identifier over the whole tree in one walk, because a reference
// may name a node in another section. Each failure is reported under the
// section holding the referring leaf. The tree is lowered with its list entry
// order (ToPluginMap), which a positional instance-identifier counts in.
func referenceFailures(validator *yang.Validator, snapshot map[string]any, leftOut func([]string) error) []SectionValidationError {
	references := validator.ValidateReferencesWithLeftOut(snapshot, leftOut)
	found := make([]SectionValidationError, 0, len(references))
	for _, ve := range references {
		section, _, _ := strings.Cut(ve.Path, "/")
		section, _, _ = strings.Cut(section, "[")
		found = append(found, SectionValidationError{Section: section, Err: ve})
	}
	return found
}

// mandatoryFailures runs the RFC 7950 Section 7.6.5 mandatory check over every
// top-level section the schema declares that the full walk above does not
// cover, bgp excepted, because bgpMandatoryFailures owns it. The set is derived
// from the compiled schema (Validator.Sections), so a section a new module adds
// is covered without an edit here.
//
// Only the mandatory check is kept. The rest of each walk, the ze:validate
// custom validators above all, is withheld for the reasons
// knownUnwalkedValidatorSections and the validatedSections comment record, and
// none of those validators produces ErrTypeMissing.
//
// RFC 7950 Section 7.6.5: "Otherwise, the leaf MUST exist if the ancestor node
// exists in the data tree." A present section is the module's top level, so a
// mandatory leaf below it, through non-presence containers only, is required.
//
// A top-level list (routing-rule) is walked entry by entry: "the leaf MUST
// exist if the ancestor node exists in the data tree", and that ancestor is
// the list entry.
//
// A section absent from the config is not walked. Read literally, the first
// bullet of Section 7.6.5 ("If no such ancestor exists in the schema tree, the
// leaf MUST exist") requires such a leaf even then, which would refuse every
// config that omits the section. libyang's LYD_VALIDATE_PRESENT ("Validate only
// modules whose data actually exist"), which FRR's nb_candidate_validate_yang
// sets, takes the same reading as this walk. The deviation is recorded against
// RFC7950-7.6.5-1 in rfc/short/rfc7950.md.
func mandatoryFailures(validator *yang.Validator, tree *Tree) []SectionValidationError {
	walked := make(map[string]bool, len(validatedSections)+1)
	for _, s := range validatedSections {
		walked[s] = true
	}
	walked[string(ConfigTypeBGP)] = true

	var found []SectionValidationError
	for _, section := range validator.Sections() {
		if walked[section] {
			continue
		}
		data, written := sectionData(tree, section)
		if !written {
			continue
		}
		for _, ve := range validator.ValidateTreeAllModules(section, data) {
			if ve.Type != yang.ErrTypeMissing {
				continue
			}
			found = append(found, SectionValidationError{Section: section, Err: ve})
		}
	}
	return found
}

// refuseInvalidCustomSections turns the walk into LoadConfig's verdict: an error
// naming every blocking failure, or nil. Each failure starts on a line of its
// own, since a value refusal spans several lines and ends with its own fix.
func refuseInvalidCustomSections(tree *Tree) error {
	found, err := ValidateCustomSections(tree)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return nil
	}
	return joinSectionRefusals(found)
}

// joinSectionRefusals answers the verdict of a walk that found failures: an
// ErrCustomValidation whose text puts each failure's Message on a line of its
// own, after the header line, never joined with "; ". found MUST hold at least
// one failure.
func joinSectionRefusals(found []SectionValidationError) error {
	refusals := make([]string, 0, len(found))
	for _, f := range found {
		refusals = append(refusals, f.Message())
	}
	return fmt.Errorf("%w:\n%s", ErrCustomValidation, textbuf.Join(refusals, "\n"))
}

// isSensitiveLeaf reports whether the last element of a validation error's path
// names a leaf the schema marks sensitive. Moved here from cli/cmd_validate.go,
// which had the only copy while it had the only walk.
//
// The separator is "/" because that is what the producer writes: walkTree
// (internal/component/config/yang/validator.go) joins each child onto its
// parent with Byte('/'), and SensitiveKeys (schema.go) keys the map on the bare
// leaf name. The copy this function replaces split on ".", so it matched no
// path the walk emits and every sensitive leaf printed its value.
func isSensitiveLeaf(path string, sensitiveKeys map[string]bool) bool {
	if _, leaf, found := strings.CutLast(path, "/"); found {
		return sensitiveKeys[leaf]
	}
	return sensitiveKeys[path]
}

// knownUnwalkedValidatorSections names every top-level section that declares a
// ze:validate and is deliberately absent from validatedSections, against what
// that absence costs and what it owes. A section in this map is a DECISION. A
// section in neither this map nor validatedSections is a DEFECT, and it is the
// defect nobody could see: an annotation that never runs is spelled exactly
// like one that does, and CheckAllValidatorsRegistered is satisfied either way,
// because it asks whether the validator function exists rather than whether the
// walk reaches it. Three of these five were found by measurement on 2026-09-02
// and had never been recorded.
// enumeration: exempt (this records a decision and its reason for each config section the walk leaves out; it lists sections, not the plugins that share three of the words)
var knownUnwalkedValidatorSections = map[string]string{
	"bgp": "Awaits measuring the 687 shipped configs against every custom " +
		"validator under bgp before widening validatedSections (AddressFamilyValidator " +
		"now reads registry.AllFamilies()).",
	"redistribute": "Awaits measuring shipped configs against redistribute custom " +
		"validators before widening validatedSections.",
	"policy": "The one exclusion with a user-visible cost: all four annotated " +
		"`policy route ... rule ... from` leaves accept a value their annotation " +
		"forbids, because the policyroute parser checks next-hop alone, so a " +
		"typo in a match prefix yields a rule that matches nothing and no " +
		"surface says so. Widening is not a measurement run: the population is " +
		"71 configs and the section holds both the BGP routing-policy tree and " +
		"policy routing.",
	"static": "Inert, and nothing is user-visible: the static parser refuses a " +
		"malformed prefix itself. Owes the measurement run service had.",
	// `control-plane-protection` dropped its only ze:validate when
	// source-prefix moved to policy:address-member (checked by
	// referenceFailures and copp's scoped tree validator), so it is no
	// longer in ValidatorSectionCoverage().Declaring.
}

// ValidatorCoverage is what the resolved model says about ze:validate: every
// top-level section that declares one, and the subset of those that no rule
// accounts for.
type ValidatorCoverage struct {
	// Declaring is every top-level section carrying a ze:validate that refuses
	// something anywhere in its subtree, in the model this binary compiled. A
	// completion-only annotation is not counted (annotationRefuses).
	Declaring map[string]bool
	// Unaccounted is the sections in Declaring that ValidateCustomSections does
	// not walk and knownUnwalkedValidatorSections does not excuse. Each one is
	// an annotation that silently does nothing.
	Unaccounted []string
}

// ValidatorSectionCoverage derives ValidatorCoverage from the resolved model.
//
// It reads the RESOLVED tree rather than the YANG source, because a ze:validate
// written inside a grouping lands wherever that grouping is used, so the source
// cannot say which section owns it. It builds the model the way
// ValidateCustomSections does, so the population it reports is the population
// that walk would cover.
//
// The answer is only as complete as the modules the calling binary LINKED. A
// build with a feature compiled out sees neither that plugin's YANG nor the
// section it declares, so a caller MUST check Declaring against what it expects
// before reading an empty Unaccounted as good news.
func ValidatorSectionCoverage() (ValidatorCoverage, error) {
	loader, err := yang.DefaultLoader()
	if err != nil {
		return ValidatorCoverage{}, fmt.Errorf("build YANG model: %w", err)
	}

	walked := make(map[string]bool, len(validatedSections))
	for _, s := range validatedSections {
		walked[s] = true
	}

	// The registry the value validator builds (validatorFromResolved), so a
	// completion-only name reads as one here too.
	reg := yang.NewValidatorRegistry()
	RegisterValidators(reg)
	reg.MergeGlobalCompletions()

	cov := ValidatorCoverage{Declaring: make(map[string]bool)}
	unaccounted := make(map[string]bool)
	for _, modName := range loader.ConfModuleNames() {
		for child := range loader.ModuleRoot(modName).Children() {
			sectionEntry := child.Node()
			section := sectionEntry.Name
			if !subtreeDeclaresValidator(sectionEntry, reg) {
				continue
			}
			cov.Declaring[section] = true
			if walked[section] {
				continue
			}
			if _, known := knownUnwalkedValidatorSections[section]; known {
				continue
			}
			unaccounted[section] = true
		}
	}

	cov.Unaccounted = make([]string, 0, len(unaccounted))
	for s := range unaccounted {
		cov.Unaccounted = append(cov.Unaccounted, s)
	}
	slices.Sort(cov.Unaccounted)
	return cov, nil
}

// KnownUnwalkedValidatorSections answers the recorded exclusions, so a test can
// check the model it read actually contains them rather than reporting a clean
// sheet over a tree it never saw.
func KnownUnwalkedValidatorSections() map[string]string {
	out := make(map[string]string, len(knownUnwalkedValidatorSections))
	maps.Copy(out, knownUnwalkedValidatorSections)
	return out
}

// subtreeDeclaresValidator reports whether entry or anything under it carries a
// ze:validate that refuses something. The recursion is over a resolved YANG
// tree, which is finite and built from modules this binary compiled in, never
// from operator input.
func subtreeDeclaresValidator(entry *model.Node, reg *yang.ValidatorRegistry) bool {
	if annotationRefuses(yang.GetValidateExtension(entry), reg) {
		return true
	}
	// Only an operation is refused here; every other kind falls through to the
	// checks below.
	//exhaustive:ignore
	switch entry.Kind {
	case model.NodeRPC, model.NodeAction:
		return false
	}
	for _, child := range entry.Children {
		if subtreeDeclaresValidator(child, reg) {
			return true
		}
	}
	return false
}

// annotationRefuses reports whether a ze:validate argument names a validator
// the walk would run. A completion-only validator (RegisterSuggestion: a
// CompleteFn and no ValidateFn) refuses nothing, so the walk has nothing to run
// for it and its section owes neither a walk nor an excuse. A name the
// registry does not hold counts as a rule: CheckAllValidatorsRegistered
// reports it, and this derivation does not read the gap as an answer.
func annotationRefuses(arg string, reg *yang.ValidatorRegistry) bool {
	if arg == "" {
		return false
	}
	for _, name := range yang.SplitValidatorNames(arg) {
		validator := reg.Get(name)
		if validator == nil {
			return true
		}
		if validator.ValidateFn != nil {
			return true
		}
	}
	return false
}
