// Design: docs/architecture/config/yang-config-design.md — config editor

package cli

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Severity constants for validation issues.
const (
	severityError   = "error"
	severityWarning = "warning"
)

// Config key constants used in validation.
const (
	keyBGP   = "bgp"
	keyPeer  = "peer"
	keyGroup = "group"
	keyName  = "name"
)

// ConfigValidationError represents a single validation error or warning.
type ConfigValidationError struct {
	Line     int    // 1-based line number (0 if unknown)
	Column   int    // 1-based column (0 if unknown)
	Message  string // Human-readable message, its fix written for the root
	Severity string // severityError or severityWarning

	// Missing marks a warning about a setting the daemon refuses a commit
	// without. It stays a warning while the operator types, because a peer is
	// written one setting at a time, and no commit goes over it, forced or not.
	Missing bool

	// Fix is the editor command that resolves the issue, nil when the issue
	// proposes none. Validation runs apart from navigation, so the issue
	// holds the command typed, never a string: Message carries it in its root
	// form at fixStart..fixEnd, and Text writes it for the operator's
	// position when the issue is shown (FrameFix).
	Fix      *FixCommand
	fixStart int
	fixEnd   int
}

// issueWithFix answers an issue whose Message is before, then fix as typed at
// the root, then after.
func issueWithFix(line int, severity, before string, fix FixCommand, after string) ConfigValidationError {
	root := FrameFix(fix, nil)
	var tb textbuf.Buffer
	tb.Str(before).Str(root).Str(after)
	return ConfigValidationError{
		Line:     line,
		Message:  tb.String(),
		Severity: severity,
		Fix:      &fix,
		fixStart: len(before),
		fixEnd:   len(before) + len(root),
	}
}

// Text answers Message with its fix written as the operator types it at
// operator, their position (FrameFix): Message itself at the root, and with
// `top` in front of the fix inside a context. Every surface that shows an
// issue to an operator at a position reads it here.
func (e ConfigValidationError) Text(operator []string) string {
	if e.Fix == nil {
		return e.Message
	}
	var tb textbuf.Buffer
	return tb.Str(e.Message[:e.fixStart]).Str(FrameFix(*e.Fix, operator)).Str(e.Message[e.fixEnd:]).String()
}

// ConfigValidationResult contains all validation errors and warnings.
type ConfigValidationResult struct {
	Errors   []ConfigValidationError
	Warnings []ConfigValidationError
}

// Refusing answers the issues that no commit goes over: every error, and every
// setting the daemon refuses a commit without (Missing).
func (r *ConfigValidationResult) Refusing() []ConfigValidationError {
	issues := slices.Clone(r.Errors)
	for i := range r.Warnings {
		if r.Warnings[i].Missing {
			issues = append(issues, r.Warnings[i])
		}
	}
	return issues
}

// HasErrors returns true if there are any errors.
func (r *ConfigValidationResult) HasErrors() bool {
	return len(r.Errors) > 0
}

// HasWarnings returns true if there are any warnings.
func (r *ConfigValidationResult) HasWarnings() bool {
	return len(r.Warnings) > 0
}

// ConfigValidator provides configuration text validation.
// Uses YANG-derived schema for parsing and validation.
type ConfigValidator struct {
	schema        *config.Schema
	yangValidator *yang.Validator
	validationCtx config.ValidationContext
}

// SetValidationContext configures the target deployment capability (daemon,
// local file, or detached) used by Validate and ValidateTransition when
// judging target-dependent checks such as looking-glass TLS.
func (v *ConfigValidator) SetValidationContext(vctx config.ValidationContext) {
	if v == nil {
		return
	}
	v.validationCtx = vctx
}

// NewConfigValidator creates a new config validator.
// Returns error if YANG schema cannot be loaded.
func NewConfigValidator() (*ConfigValidator, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, fmt.Errorf("YANG schema: %w", err)
	}

	// The value validator reads the process-wide schema DefaultLoader resolves
	// once, rather than resolving every module again for each editor.
	resolved, err := yang.DefaultLoader()
	if err != nil {
		return nil, fmt.Errorf("failed to resolve YANG: %w", err)
	}

	return &ConfigValidator{
		schema:        schema,
		yangValidator: yang.NewValidator(resolved),
	}, nil
}

// Validate runs all validation levels and returns the result.
// Detects the config format (hierarchical vs set/set-meta) and uses
// the appropriate parser. This is necessary because WorkingContent()
// returns set+meta format when a session is active.
func (v *ConfigValidator) Validate(content string) ConfigValidationResult {
	result, active, parseErr := v.validateCore(content)
	if parseErr == nil {
		editorRefused := len(result.Errors) > 0
		for _, err := range config.VerifyPluginConfig(active.tree) {
			if !editorReportsPluginVerifyError(err, editorRefused) {
				continue
			}
			result.Errors = append(result.Errors, ConfigValidationError{
				Message:  err.Error(),
				Severity: severityError,
			})
		}
		result.Errors = append(result.Errors, v.sectionErrors(active)...)
		result.Errors = append(result.Errors, v.credentialErrors(active)...)
	}
	return result
}

// activeConfig is the configuration the daemon loads from a candidate
// (activeTree), and where each of its list entries sits in that candidate.
type activeConfig struct {
	tree *config.Tree
	keys candidateKeys
}

// candidateItself answers tree read as its own candidate: a caller that hands
// the validator a tree it already holds (ValidateWithYANG) addresses every
// entry by the key the tree stores it under.
func candidateItself(tree *config.Tree) activeConfig {
	return activeConfig{tree: tree, keys: recordCandidateKeys(tree)}
}

// activeTree answers a clone of tree with every inactive node pruned: the
// configuration LoadConfig judges and the plugins receive, since
// parseTreeWithYANG prunes before either runs. validateCore builds it once per
// check, and the judges the daemon applies after pruning read it: the
// editor's YANG and peer pass, the section walk, the BGP peer resolution, and
// in Validate the plugin verifiers (ValidateTransition's verifiers read the
// previous and the candidate text parsed again, which parseTreeWithYANG prunes
// the same way). A judge handed the candidate itself judges deactivated
// entries the daemon never loads (a deactivated peer beside an active one at
// the same remote address read as a duplicate), and reads a list entry written
// beside a deactivated one under the generated key the candidate stores it
// under, which the active configuration re-keys to the key as written: a
// static hop delivered as "192.0.2.1#1" is refused as no address.
//
// That re-keying is why the answer carries the candidate's keys too: an issue
// is fixed at the editor prompt, where a typed path reaches an entry by its
// storage key (docs/architecture/config/syntax.md, "Entries written under one
// key"). The active `peer edge` beside an `inactive: peer edge` is stored as
// "edge#1"; a fix written for the active configuration's "edge" would set
// the deactivated twin.
func (v *ConfigValidator) activeTree(tree *config.Tree) activeConfig {
	if tree == nil {
		return activeConfig{}
	}
	active := tree.Clone()
	keys := recordCandidateKeys(active)
	config.PruneInactive(active, v.schema)
	return activeConfig{tree: active, keys: keys}
}

// ValidateTransition validates a candidate config with access to the previous
// config, so plugin verifiers see deleted roots as runtime reload would.
// Uses the transition-aware path instead of Validate to avoid running plugin
// verifiers twice for roots present in both configs.
func (v *ConfigValidator) ValidateTransition(previous, candidate string) ConfigValidationResult {
	result, active, _ := v.validateCore(candidate)
	if len(result.Errors) > 0 {
		return result
	}
	// The engine's peer resolution reports a bgp tree that does not resolve, so
	// the copy VerifyPluginConfigTransition relays from the bgp extractor is
	// dropped when it did (editorReportsPluginVerifyError).
	peerErrors := v.bgpPeerErrors(active)
	// A warning and no error: the commit can be the repair of the text that
	// cannot be read, and the operator then forces it.
	previousTree, unreadable := config.ParsePreviousForValidation(previous)
	if unreadable != nil {
		result.Warnings = append(result.Warnings, ConfigValidationError{Message: unreadable.Error(), Severity: severityWarning})
	}
	if err := pluginVerifyTransitionError(previousTree, candidate, len(peerErrors) > 0); err != nil {
		result.Errors = append(result.Errors, ConfigValidationError{
			Message:  err.Error(),
			Severity: severityError,
		})
	}
	result.Errors = append(result.Errors, peerErrors...)
	result.Errors = append(result.Errors, v.sectionErrors(active)...)
	result.Errors = append(result.Errors, v.credentialErrors(active)...)
	return result
}

// pluginVerifyTransitionError is config.VerifyPluginConfigContentTransition,
// with the same parsing, less what editorReportsPluginVerifyError drops. A nil
// previousTree verifies as no previous config.
func pluginVerifyTransitionError(previousTree *config.Tree, candidate string, editorRefused bool) error {
	candidateTree, err := config.ParseTreeForValidation(candidate)
	if err != nil {
		return err
	}
	var verifyErrors []error
	for _, verifyErr := range config.VerifyPluginConfigTransition(previousTree, candidateTree) {
		if editorReportsPluginVerifyError(verifyErr, editorRefused) {
			verifyErrors = append(verifyErrors, verifyErr)
		}
	}
	return config.JoinPluginConfigVerifyErrors(verifyErrors)
}

// sectionErrors runs config.ValidateCustomSections, the section walk LoadConfig
// refuses a config on: the ze:validate custom validators and the YANG checks
// over validatedSections, and the RFC 7950 Section 7.6.5 mandatory check over
// every other present section.
//
// The editor's own YANG pass covers the bgp section and ze:required, and
// reached none of this, so `commit verify` called a config valid and a
// file-mode `commit now` wrote it, and the daemon then refused to load it: a
// TACACS+ server with no key, a mandatory choice left unset. The bgp failures
// other than a missing reference are skipped (editorReportsSectionFailure).
//
// active is the candidate as activeTree prunes it, as LoadConfig prunes
// inactive nodes before it walks, so an inactive subtree is not held to rules
// the daemon never applies to it; a value refusal's fix addresses each entry
// by the key the candidate stores it under (candidateRefusal). A walk that
// cannot run refuses: a validator that cannot be built must not wave the
// config through.
func (v *ConfigValidator) sectionErrors(active activeConfig) []ConfigValidationError {
	if active.tree == nil {
		return nil
	}
	failures, err := config.ValidateCustomSections(active.tree)
	var errs []ConfigValidationError
	scopedGNMIReported := false
	scopedLGReported := false
	if err != nil {
		if coded, isCoded := errors.AsType[*config.CodedError](err); isCoded {
			if coded.Code == diagnostic.CodeConfigGNMIInvalid {
				scopedGNMIReported = true
			}
			if coded.Code == diagnostic.CodeConfigLGInvalid {
				scopedLGReported = true
			}
			errs = append(errs, ConfigValidationError{
				Message:  coded.Err.Error(),
				Severity: severityError,
			})
		} else if errors.Is(err, config.ErrCustomValidation) {
			errs = append(errs, ConfigValidationError{
				Message:  err.Error(),
				Severity: severityError,
			})
		} else {
			return []ConfigValidationError{{
				Message:  "the section checks the daemon applies at load could not run, so the commit is refused: " + err.Error(),
				Severity: severityError,
			}}
		}
	}
	for _, f := range failures {
		if !editorReportsSectionFailure(f) {
			continue
		}
		if refusal, isValue := valueRefusal(&f.Err); isValue {
			canRenderValue := !f.Sensitive
			if refusal.Secret() {
				canRenderValue = true
			}
			if canRenderValue {
				errs = append(errs, v.refusalIssue(f.Err.LineNumber, v.candidateRefusal(active, refusal)))
				continue
			}
		}
		errs = append(errs, ConfigValidationError{
			Line:     f.Err.LineNumber,
			Message:  f.Message(),
			Severity: severityError,
		})
	}
	if !scopedGNMIReported {
		if gnmiCfg, ok := config.ResolveGNMIConfig(active.tree); ok {
			for _, refusal := range gnmiCfg.Refusals() {
				errs = append(errs, ConfigValidationError{
					Message:  refusal.Error(),
					Severity: severityError,
				})
			}
		}
	}
	lgFindings := config.ValidateLGEndpoints(active.tree, v.validationCtx, !scopedLGReported)
	for i := range lgFindings {
		d := &lgFindings[i]
		if d.Severity != diagnostic.SeverityError {
			continue
		}
		errs = append(errs, ConfigValidationError{
			Message:  findingText(d),
			Severity: severityError,
		})
	}
	return errs
}

// credentialErrors answers why the daemon would not open an MCP, REST or gRPC
// listener that the active configuration enables, with what validationCtx knows of
// the target: such a listener has no credential to check, so the commit is refused
// here.
//
// It leaves a warning out. Outside a daemon the REST and gRPC check cannot see a
// user stored by `ze init`, and a warning would make every offline commit on such
// a router need `commit force`. `ze config validate` and `ze doctor` report it.
func (v *ConfigValidator) credentialErrors(active activeConfig) []ConfigValidationError {
	if active.tree == nil {
		return nil
	}
	findings := config.ValidateMCP(active.tree, v.validationCtx)
	findings = append(findings, config.ValidateAPICredential(active.tree, v.validationCtx)...)
	var errs []ConfigValidationError
	for i := range findings {
		if findings[i].Severity != diagnostic.SeverityError {
			continue
		}
		errs = append(errs, ConfigValidationError{Message: findingText(&findings[i]), Severity: severityError})
	}
	return errs
}

// findingText answers a configuration finding as the lines an operator reads:
// the problem, its reason, and the fix last.
func findingText(d *diagnostic.Diagnostic) string {
	var msg textbuf.Buffer
	msg.Str(d.Message)
	if d.Help != "" && d.Help != d.Fix {
		msg.Byte('\n').Str(d.Help)
	}
	if d.Fix != "" {
		msg.Str("\nfix: ").Str(d.Fix)
	}
	return msg.String()
}

// editorReportsSectionFailure reports whether a section failure is the
// editor's to add. A bgp failure is skipped because validateWithYANG reports it
// already, except a reference failure: validateWithYANG checks one value at a
// time, and only the whole-tree walk knows whether the instance a leafref or an
// instance-identifier names exists.
func editorReportsSectionFailure(f config.SectionValidationError) bool {
	if f.Section != string(config.ConfigTypeBGP) {
		return true
	}
	return f.Err.Type == yang.ErrTypeReference
}

// editorReportsPluginVerifyError reports whether a VerifyPluginConfig error is
// the editor's to add. A plugin extraction failure relayed from the bgp
// section's extractor is a bgp tree that does not resolve (a duplicate remote
// IP, a duplicate peer name), and validateWithYANG checks the bgp section
// itself, once for each offending peer and with its line. So when the editor's
// own pass already refused the config (editorRefused: validateWithYANG in
// Validate, the engine's peer resolution in ValidateTransition), the relayed
// copy is skipped: it repeats the first of those errors. When that pass found nothing,
// the relayed copy is the only report of a bgp tree the daemon cannot load, so
// it is added. Every other error, the `bus { }` block's own extraction
// failures included, is always added.
func editorReportsPluginVerifyError(err error, editorRefused bool) bool {
	var extractErr *config.PluginExtractionError
	if !errors.As(err, &extractErr) {
		return true
	}
	if extractErr.Section != string(config.ConfigTypeBGP) {
		return true
	}
	return !editorRefused
}

// bgpPeerErrors runs the BGP engine's own peer resolution, the gate the daemon
// applies when it loads the committed file and the one `ze config validate` and
// `ze doctor` already apply offline.
//
// The editor reached none of them. A peer the engine refuses passed `commit`
// and failed at the reload one step later, as a `commit failed:` line about a
// config already written, rather than as a blocked commit naming the peer while
// the operator still has it on the screen. Every peer-pipeline refusal is
// covered, not just the newest one.
//
// The tree is CLONED because the engine's resolution changes the tree it is
// handed (peerSettingsFromTree prunes inactive nodes in place), and the caller
// keeps reading this one. The caller hands in the active configuration, so
// that pruning finds nothing left to remove; the clone keeps any other change
// the resolution makes off the caller's tree. With the BGP engine compiled out
// the seam is nil and this reports nothing.
//
// The engine names a peer by its key in that active configuration, so its
// refusal of one peer is shown with the peer's key in the candidate
// (engineRefusalIssue).
func (v *ConfigValidator) bgpPeerErrors(active activeConfig) []ConfigValidationError {
	if active.tree == nil {
		return nil
	}
	if active.tree.GetContainer(keyBGP) == nil {
		return nil
	}
	err := infra.ValidateBGPPeers(active.tree.Clone())
	if err == nil {
		return nil
	}
	return []ConfigValidationError{engineRefusalIssue(active, err)}
}

// engineRefusalIssue answers the issue the engine's refusal err of the active
// configuration is shown as. The engine's refusal of one peer
// (infra.BGPPeerRefusal) names the peer by its key there, which at the editor
// prompt reaches a deactivated twin written under the same name. The issue
// names the peer by the key the candidate stores it under, and when the engine
// names the setting that ends the refusal its fix is the `set` of that
// setting, from the root: `set bgp [group <name>] peer <peer> <setting>
// <value>`.
//
// Three refusals are relayed in the engine's words, since nothing in them
// says which entry to address: one that is not of a peer, one of a peer the
// active configuration does not hold, and one a layer above the peer parser
// wrapped, whose words around the peer a rewrite would drop.
func engineRefusalIssue(active activeConfig, err error) ConfigValidationError {
	relayed := ConfigValidationError{Message: err.Error(), Severity: severityError}
	refusal, ofPeer := errors.AsType[*infra.BGPPeerRefusal](err)
	if !ofPeer {
		return relayed
	}
	if refusal.Error() != relayed.Message {
		return relayed
	}
	at, group, held := activePeer(active, refusal.Peer)
	if !held {
		return relayed
	}
	addressed := infra.BGPPeerRefusal{Peer: at.key, Reason: refusal.Reason}
	if len(refusal.Setting) == 0 {
		return ConfigValidationError{Message: addressed.Error(), Severity: severityError}
	}
	args := append(peerFieldPath(at.key, group, refusal.Setting), "<value>")
	fix := (FixCommand{Verb: cmdSet, Args: args}).withPlaceholders(len(args) - 1)
	return issueWithFix(0, severityError, addressed.Error()+"\nfix: ", fix, "")
}

// activePeer answers where the candidate holds the peer the active
// configuration stores under name: its address, and the storage key of its
// group, "" for a standalone peer. held is false when the active configuration
// holds no peer of that name. The engine resolves every peer of the bgp block,
// grouped or not, into one map keyed by name and refuses a name written twice
// (ResolveBGPTree), so a refusal its peer parser made names one entry.
func activePeer(active activeConfig, name string) (at entryAddress, group string, held bool) {
	bgp := active.tree.GetContainer(keyBGP)
	if bgp == nil {
		return entryAddress{}, "", false
	}
	if _, standalone := bgp.GetList(keyPeer)[name]; standalone {
		return active.keys.address(bgp, keyPeer, name), "", true
	}
	for groupName, groupTree := range bgp.GetList(keyGroup) {
		if _, member := groupTree.GetList(keyPeer)[name]; member {
			return active.keys.address(groupTree, keyPeer, name), active.keys.address(bgp, keyGroup, groupName).key, true
		}
	}
	return entryAddress{}, "", false
}

// validateCore parses content and runs the checks Validate and
// ValidateTransition share, answering the candidate's active configuration
// (activeTree), which those checks after it read, and the parse error. The
// YANG and peer pass reads the active configuration, as LoadConfig does; the
// secret checks read the whole candidate.
func (v *ConfigValidator) validateCore(content string) (ConfigValidationResult, activeConfig, error) {
	var result ConfigValidationResult

	format := config.DetectFormat(content)

	var tree *config.Tree
	var parseErr error

	switch format {
	case config.FormatSet, config.FormatSetMeta:
		sp := config.NewSetParser(v.schema)
		tree, _, parseErr = sp.ParseWithMeta(content)
		if parseErr != nil {
			result.Errors = append(result.Errors, v.parseError(parseErr))
			if tree == nil {
				return result, activeConfig{}, parseErr
			}
		}
	case config.FormatHierarchical:
		parser := config.NewParser(v.schema)
		tree, parseErr = parser.Parse(content)
		if parseErr != nil {
			result.Errors = append(result.Errors, v.parseError(parseErr))
			if tree == nil {
				return result, activeConfig{}, parseErr
			}
		}
		for _, warn := range parser.Warnings() {
			result.Warnings = append(result.Warnings, ConfigValidationError{
				Message:  warn,
				Severity: severityWarning,
			})
		}
	default:
		panic("BUG: invalid detected config format")
	}

	active := v.activeTree(tree)
	yangErrs, yangWarns := v.validateWithYANG(active, content)
	result.Errors = append(result.Errors, yangErrs...)
	result.Warnings = append(result.Warnings, yangWarns...)

	// The secret checks read the whole candidate: commit writes deactivated
	// blocks to the file too, so a placeholder there must not reach it.
	for _, msg := range config.CheckBcryptLeaves(tree, v.schema) {
		result.Warnings = append(result.Warnings, ConfigValidationError{
			Message:  msg,
			Severity: severityWarning,
		})
	}

	// Fail closed on a masked secret leaf: the display placeholder must never be
	// accepted as a real value on commit. The guard reads config.LeafHoldsSecret,
	// so it covers a ze:sensitive leaf as well as a ze:bcrypt one, and it reads
	// the secrets inside a template.
	if maskErr := config.RejectMaskedEdit(tree, v.schema); maskErr != nil {
		result.Errors = append(result.Errors, ConfigValidationError{
			Message:  maskErr.Error(),
			Severity: severityError,
		})
	}

	return result, active, parseErr
}

// parseError converts a parser error to ConfigValidationError.
func (v *ConfigValidator) parseError(err error) ConfigValidationError {
	if refusal, isValue := valueRefusal(err); isValue {
		line, _ := config.SplitLine(err)
		return v.refusalIssue(line, refusal)
	}
	msg := err.Error()

	// Extract line number from "line N: message" format
	var line int
	if strings.HasPrefix(msg, "line ") {
		parts := strings.SplitN(msg, ": ", 2)
		if len(parts) == 2 {
			if n, parseErr := strconv.Atoi(strings.TrimPrefix(parts[0], "line ")); parseErr == nil {
				line = n
				msg = parts[1]
			}
		}
	}

	return ConfigValidationError{
		Line:     line,
		Message:  msg,
		Severity: severityError,
	}
}

// refusalIssue answers the parser's refusal of a value in the candidate as an
// issue whose fix is an editor command, never the file line the parser wrote
// (a candidate is corrected at the editor prompt): `set <path> <correction>`,
// or `delete <path> <member>` for a refused member of a leaf-list, which no
// `set` replaces. The path is the one the parser named, from the root.
func (v *ConfigValidator) refusalIssue(line int, refusal *yang.ValidationError) ConfigValidationError {
	path := refusal.Segments()
	fix := correctionFix(cmdSet, nil, append(slices.Clone(path), ""), len(path), refusal)
	if holdsMembers(v.schema.LookupTokenPath(path)) {
		member := refusal.Got
		if refusal.Secret() {
			member = config.SecretDataPlaceholder
		}
		fix = FixCommand{Verb: cmdDelete, Args: append(slices.Clone(path), member)}
		if refusal.Secret() {
			fix = fix.withPlaceholders(len(path))
		}
	}
	root := FrameFix(fix, nil)
	body := refusal.WithFix(root).Error()
	before, found := strings.CutSuffix(body, root)
	if !found {
		// The operator error always ends with its fix; a body that does not
		// is shown as it is, with no command to frame.
		return ConfigValidationError{Line: line, Message: body, Severity: severityError}
	}
	return issueWithFix(line, severityError, before, fix, "")
}

// holdsMembers reports whether node is a leaf-list, whose refused value is
// one member among others.
func holdsMembers(node config.Node) bool {
	switch node.(type) {
	case *config.ValueOrArrayNode, *config.BracketLeafListNode:
		return true
	}
	return false
}

// ValidateWithYANG validates the parsed tree using YANG constraints.
// Uses recursive ValidateTree for systematic validation of all leaves.
// Group peers inherit group-level fields merged with peer-level fields.
// Returns (errors, warnings). Value errors are errors, and so is a missing
// mandatory leaf at the bgp global level. A missing mandatory leaf inside a
// peer is a warning here, so it does not block editing. Every entry is named
// by the key tree stores it under (candidateItself).
func (v *ConfigValidator) ValidateWithYANG(tree *config.Tree) ([]ConfigValidationError, []ConfigValidationError) {
	return v.validateWithYANG(candidateItself(tree), "")
}

// validateWithYANG validates the active configuration using YANG constraints.
// Its fixes address each entry by the key the candidate stores it under, the
// one a path typed in the editor reaches it by. A peer issue names the peer by
// that key too; a ze:required warning names the entry by the key as written.
// When content is provided, errors are mapped to source line numbers.
func (v *ConfigValidator) validateWithYANG(active activeConfig, content string) ([]ConfigValidationError, []ConfigValidationError) {
	tree := active.tree
	if tree == nil || v.yangValidator == nil {
		return nil, nil
	}

	lines := strings.Split(content, "\n")
	var errs, warns []ConfigValidationError

	// BGP-specific validation when bgp {} is present.
	bgp := tree.GetContainer("bgp")
	if bgp != nil {
		// Validate standalone peers (directly under bgp)
		peers := bgp.GetList(keyPeer)
		for peerAddr, peerTree := range peers {
			peer := peerRef{at: active.keys.address(bgp, keyPeer, peerAddr), keys: active.keys, tree: peerTree}
			v.validatePeer(peer, nil, bgp, lines, &errs, &warns)
		}

		// Validate group peers (bgp > group > peer) — merge group defaults with peer values
		groups := bgp.GetList(keyGroup)
		for groupName, groupTree := range groups {
			group := active.keys.address(bgp, keyGroup, groupName).key
			groupPeers := groupTree.GetList(keyPeer)
			for peerAddr, peerTree := range groupPeers {
				peer := peerRef{at: active.keys.address(groupTree, keyPeer, peerAddr), group: group, keys: active.keys, tree: peerTree}
				v.validatePeer(peer, groupTree, bgp, lines, &errs, &warns)
			}
		}

		// Check for duplicate remote > ip across all peers.
		v.checkDuplicateRemoteIPs(bgp, active.keys, lines, &errs)
		// Check for a single peer whose address a dynamic group accepts.
		v.checkPeersInRanges(bgp, active, lines, &errs)

		// Validate BGP-level fields — YANG schema defines which are mandatory.
		// ToPluginMap carries !list-key written keys for repeated ze:ordered entries.
		bgpMap := bgp.ToPluginMap()
		// Remove peer and group sub-maps to avoid re-validating (already done above).
		delete(bgpMap, keyPeer)
		delete(bgpMap, keyGroup)
		yangErrs := v.yangValidator.ValidateTree("bgp", bgpMap)
		// A missing mandatory global leaf refuses (RFC 7950 Section 7.6.5),
		// unless every session resolves it from its group or itself (the
		// owner's 2026-10-12 ruling) or, for router-id and the local ASN, the
		// section holds no peer and no group, so it does nothing (owner, 2026-10-16). Both
		// are applied by config.EverySessionCarries so the editor and
		// LoadConfig reach one verdict.
		bgpData := bgp.ToMap()
		for i := range yangErrs {
			if yangErrs[i].Type == yang.ErrTypeMissing && config.EverySessionCarries(bgpData, yangErrs[i].Path) {
				continue
			}
			field := yangLeafName(yangErrs[i].Path)
			var tb textbuf.Buffer
			errs = append(errs, ConfigValidationError{
				Line:     findFieldLineAtPath(lines, keyBGP, yangErrs[i].Path),
				Message:  tb.Str(field).Str(": ").Str(yangErrs[i].Message).String(),
				Severity: severityError,
			})
		}
	}

	// Generic ze:required enforcement for non-BGP sections.
	// BGP is handled above with group-merge inheritance awareness.
	if config.HasNonBGPRequired(v.schema) {
		// ToPluginMap carries the key a repeat was written under beside its
		// fields, which CheckRequired reads for rv.EntryKey; ToMap does not.
		treeData := tree.ToPluginMap()
		for _, rv := range config.CheckRequiredBesideBGP(v.schema, treeData) {
			// rv addresses the entry by its key in the active configuration;
			// the fix addresses it by the key the candidate stores it under,
			// and the message names it by the key the operator wrote.
			path, entry, walked := active.keys.candidatePath(v.schema, tree, rv.Path)
			entryKey := rv.EntryKey
			if walked {
				entryKey = entry.written
			}
			var tb textbuf.Buffer
			tb.Str(rv.AnchorPath).Byte(' ').Str(configtext.QuoteToken(entryKey)).Str(": missing required field \"").Str(rv.FieldPath).Str("\" (")
			fix := (FixCommand{Verb: cmdSet, Args: append(path, "<value>")}).withPlaceholders(len(path))
			issue := issueWithFix(0, severityWarning, tb.String(), fix, ")")
			issue.Missing = rv.BGPPeer // the daemon refuses the peer, in an instance too
			warns = append(warns, issue)
		}
	}

	return errs, warns
}

// peerRef is a peer the walk judges, as the editor reaches it. at is the
// peer's place in the candidate and group the storage key of its group, ""
// for a standalone peer: messages and fix commands name these, so a fix typed
// at the prompt reaches the active peer, never a deactivated twin written
// under the same name. tree is the peer's entry in the active configuration,
// and keys addresses the entries under it as the candidate holds them.
type peerRef struct {
	at    entryAddress
	group string
	keys  candidateKeys
	tree  *config.Tree
}

// validatePeer validates a single peer, optionally merging group defaults.
// When groupTree is non-nil, group-level fields are applied first, then peer-level fields override.
func (v *ConfigValidator) validatePeer(peer peerRef, groupTree, bgpTree *config.Tree, lines []string, errs, warns *[]ConfigValidationError) {
	peerTree := peer.tree
	resolved := peerTree
	if groupTree != nil {
		resolved = v.mergeGroupDefaults(peerTree, groupTree)
	}

	// Validate resolved peer data using recursive YANG tree walk.
	// ToPluginMap() preserves string leaf values and !list-key written keys for
	// repeated ze:ordered entries (such as multiple ipv4/unicast NLRI rows).
	// Mandatory-missing -> warning (don't block editing). Value errors -> error.
	peerMap := resolved.ToPluginMap()
	yangErrs := v.yangValidator.ValidateTree(peerYANGPath, peerMap)
	for i := range yangErrs {
		severity := severityError
		if yangErrs[i].Type == yang.ErrTypeMissing {
			severity = severityWarning
		}
		line := findErrorLine(lines, peer.at, yangErrs[i].Path, yangErrs[i].Type)
		ve := v.peerIssue(line, severity, peer, &yangErrs[i])
		if severity == severityWarning {
			*warns = append(*warns, ve)
		} else {
			*errs = append(*errs, ve)
		}
	}

	// Generic ze:required check: look up Required fields from the peer list schema
	// and warn if any are missing after group merge. Also check bgp-level defaults
	// (e.g., session/asn/local is typically set at bgp level, inherited by all peers).
	if peerList := v.peerListNode(); peerList != nil {
		for _, reqPath := range peerList.Required {
			if hasResolvedValue(resolved, reqPath) || hasResolvedValue(bgpTree, reqPath) {
				continue
			}
			issue := missingFieldIssue(findDeepestParentLine(lines, peer.at, reqPath, peerTree),
				peer.at.key, peer.group, reqPath)
			issue.Missing = true
			*warns = append(*warns, issue)
		}
	}
}

// peerIssue answers the issue the walk's refusal yerr of a field under peer
// is shown as, at line. A missing mandatory field names the `set` that adds it
// (missingFieldIssue). An enum, range, length or pattern refusal is the
// schema's own, passed through with the peer it was found under in its path,
// and its fix the `set` of that path (refusalIssue). Any other refusal keeps
// the peer framing formatPeerError writes.
func (v *ConfigValidator) peerIssue(line int, severity string, peer peerRef, yerr *yang.ValidationError) ConfigValidationError {
	if under, inPeer := missingUnderPeer(*yerr); inPeer {
		return missingFieldIssue(line, peer.at.key, peer.group, strings.Split(under, config.PathSep))
	}
	if yerr.HoldsOperatorError() {
		if under, inPeer := strings.CutPrefix(yerr.Path, peerYANGPath+config.PathSep); inPeer {
			field := strings.Split(under, config.PathSep)
			if peerList := v.peerListNode(); peerList != nil {
				field, _, _ = peer.keys.candidatePath(peerList, peer.tree, field)
			}
			return v.refusalIssue(line, yerr.WithPath(peerFieldPath(peer.at.key, peer.group, field)))
		}
	}
	return ConfigValidationError{Line: line, Message: formatPeerError(peer.at.key, yangLeafName(yerr.Path), *yerr), Severity: severity}
}

// candidateRefusal answers refusal, a refusal the section walk made of the
// active configuration, with its path addressing every entry by the key the
// candidate stores it under.
func (v *ConfigValidator) candidateRefusal(active activeConfig, refusal *yang.ValidationError) *yang.ValidationError {
	path := refusal.Segments()
	addressed, _, _ := active.keys.candidatePath(v.schema, active.tree, path)
	if slices.Equal(addressed, path) {
		return refusal
	}
	return refusal.WithPath(addressed)
}

// peerListNode returns the ListNode for bgp > peer from the config schema.
func (v *ConfigValidator) peerListNode() *config.ListNode {
	bgpNode := v.schema.Get("bgp")
	if bgpNode == nil {
		return nil
	}
	bgp, ok := bgpNode.(*config.ContainerNode)
	if !ok {
		return nil
	}
	peerNode := bgp.Get("peer")
	if peerNode == nil {
		return nil
	}
	list, _ := peerNode.(*config.ListNode)
	return list
}

// hasResolvedValue checks if a config tree has a non-empty value at the given path.
func hasResolvedValue(tree *config.Tree, path []string) bool {
	if tree == nil {
		return false
	}
	current := tree
	for i, key := range path {
		if i == len(path)-1 {
			val, exists := current.Get(key)
			return exists && val != ""
		}
		child := current.GetContainer(key)
		if child == nil {
			return false
		}
		current = child
	}
	return false
}

// mergeGroupDefaults creates a merged tree with group defaults applied first,
// then peer values overriding. Merges both leaf values and containers (deep merge).
// Skips "peer" and "name" sub-entries which are group structural elements.
func (v *ConfigValidator) mergeGroupDefaults(peerTree, groupTree *config.Tree) *config.Tree {
	merged := config.NewTree()

	// Copy group-level leaf values first (skip "peer" and "name" sub-entries).
	for _, key := range groupTree.Values() {
		if key == keyPeer || key == keyName {
			continue
		}
		if val, ok := groupTree.Get(key); ok {
			merged.Set(key, val)
		}
	}

	// Copy group-level containers (e.g., capability, family, rib).
	for _, name := range groupTree.ContainerNames() {
		if name == keyPeer {
			continue
		}
		if c := groupTree.GetContainer(name); c != nil {
			merged.SetContainer(name, c)
		}
	}

	// Overlay peer leaf values (these take precedence).
	for _, key := range peerTree.Values() {
		if val, ok := peerTree.Get(key); ok {
			merged.Set(key, val)
		}
	}

	// Overlay peer containers: deep merge when both group and peer have the
	// same container (e.g., group sets capability.GR, peer sets capability.hostname).
	// If only the peer has the container, it replaces any group container.
	for _, name := range peerTree.ContainerNames() {
		peerContainer := peerTree.GetContainer(name)
		if peerContainer == nil {
			continue
		}
		groupContainer := merged.GetContainer(name)
		if groupContainer == nil {
			// No group container to merge with -- just set the peer's.
			merged.SetContainer(name, peerContainer)
			continue
		}
		// Both exist -- deep merge: start with group, overlay peer values.
		mergedContainer := config.NewTree()
		// Copy group container values.
		for _, key := range groupContainer.Values() {
			if val, ok := groupContainer.Get(key); ok {
				mergedContainer.Set(key, val)
			}
		}
		for _, cname := range groupContainer.ContainerNames() {
			if c := groupContainer.GetContainer(cname); c != nil {
				mergedContainer.SetContainer(cname, c)
			}
		}
		// Overlay peer container values.
		for _, key := range peerContainer.Values() {
			if val, ok := peerContainer.Get(key); ok {
				mergedContainer.Set(key, val)
			}
		}
		for _, cname := range peerContainer.ContainerNames() {
			if c := peerContainer.GetContainer(cname); c != nil {
				mergedContainer.SetContainer(cname, c)
			}
		}
		merged.SetContainer(name, mergedContainer)
	}

	return merged
}

// yangLeafName extracts the leaf name from a YANG path (last segment).
func yangLeafName(path string) string {
	if _, leaf, found := strings.CutLast(path, config.PathSep); found {
		return leaf
	}
	return path
}

// peerYANGPath is the schema path the peer walk validates under. Every path a
// ValidationError of that walk carries starts with it, slash-separated.
const peerYANGPath = "bgp/peer"

// formatPeerError formats a YANG validation error for a peer with clear, non-redundant messaging.
//
// A missing mandatory field under the peer is missingFieldIssue, which carries
// the editor command that sets it; one outside the peer walk has no editor
// form to propose, so it is named alone.
func formatPeerError(peerAddr, field string, yerr yang.ValidationError) string {
	var tb textbuf.Buffer
	if yerr.Type == yang.ErrTypeMissing {
		return tb.Str("peer ").Str(peerAddr).Str(": missing required field \"").Str(yerr.Path).Byte('"').String()
	}
	return tb.Str("peer ").Str(peerAddr).Str(": \"").Str(field).Str("\" - ").Str(yerr.Message).String()
}

// missingUnderPeer answers the path under the peer of a missing mandatory
// field the peer walk reported, and whether it lies under the peer, where the
// editor has a command that sets it.
func missingUnderPeer(yerr yang.ValidationError) (string, bool) {
	if yerr.Type != yang.ErrTypeMissing {
		return "", false
	}
	return strings.CutPrefix(yerr.Path, peerYANGPath+config.PathSep)
}

// missingFieldIssue answers the warning for a mandatory field under a peer
// that holds no value, with the `set` that gives it one as a typed fix, so a
// hint computed before an `edit` is written for the position it is read at
// (Text): `set bgp [group <name>] peer <peer> <field> <value>` from the root.
func missingFieldIssue(line int, peerAddr, groupName string, field []string) ConfigValidationError {
	args := append(peerFieldPath(peerAddr, groupName, field), "<value>")
	var tb textbuf.Buffer
	tb.Str("peer ").Str(peerAddr).Str(": missing required field \"").Join(field, config.PathSep).Str("\" (")
	fix := (FixCommand{Verb: cmdSet, Args: args}).withPlaceholders(len(args) - 1)
	return issueWithFix(line, severityWarning, tb.String(), fix, ")")
}

// peerFieldPath answers the setting path of field under a peer, from the
// root: `bgp [group <name>] peer <peer> <field...>`.
func peerFieldPath(peerAddr, groupName string, field []string) []string {
	path := []string{keyBGP}
	if groupName != "" {
		path = append(path, keyGroup, groupName)
	}
	return append(append(path, keyPeer, peerAddr), field...)
}

// findErrorLine returns the source line for a YANG error at path.
// Missing fields highlight the peer header; value errors highlight the field
// itself: under its container first (folded or block) when path names one,
// else the first matching field line in the peer block. A field with no line
// of its own in the block, such as a value inherited from a group, highlights
// the peer header.
func findErrorLine(lines []string, peer entryAddress, path string, errType yang.ErrorType) int {
	if errType == yang.ErrTypeMissing {
		return findPeerLine(lines, peer)
	}
	container, field := yangContainerAndLeaf(path)
	if container != "" && container != keyPeer {
		if line := findFoldedFieldInPeer(lines, peer, container, field); line > 0 {
			return line
		}
		if line := findFieldInPeerContainer(lines, peer, container, field); line > 0 {
			return line
		}
	}
	if line := findFieldInPeer(lines, peer, field); line > 0 {
		return line
	}
	return findPeerLine(lines, peer)
}

// yangContainerAndLeaf splits a YANG path into its last segment, the leaf,
// and the segment before it, the node that holds the leaf. The container is
// "" for a path of one segment, which names no line a container is folded
// onto.
func yangContainerAndLeaf(path string) (container, leaf string) {
	if holder, last, found := strings.CutLast(path, config.PathSep); found {
		return yangLeafName(holder), last
	}
	return "", path
}

// findPeerLine returns the 1-based line number of the peer's own line in the
// config, or 0 when no line names it: the line of the peer.repeat-th entry
// written `peer <peer.written>`, so the active peer written after a
// deactivated twin of the same name is found on its own line, never on the
// twin's.
func findPeerLine(lines []string, peer entryAddress) int {
	seen := 0
	for i, line := range lines {
		if !namesPeer(line, peer.written) {
			continue
		}
		if seen == peer.repeat {
			return i + 1
		}
		seen++
	}
	return 0
}

// namesPeer reports whether line writes the word peer followed by the key
// written, as a block, a key-only entry, a folded `bgp peer A` and a set-form
// line each do. The key is a whole word: `peer A1` does not name peer A.
// Comments starting with `#` are ignored, and quoted keys containing spaces
// stay intact as one token.
func namesPeer(line, written string) bool {
	quoted := configtext.QuoteToken(written)
	words := scanConfigWords(line)
	for i := 0; i+1 < len(words); i++ {
		if words[i] != keyPeer {
			continue
		}
		tok := words[i+1]
		if tok == written {
			return true
		}
		if tok == quoted {
			return true
		}
		if len(tok) >= 2 && (tok[0] == '"' || tok[0] == '\'') && tok[len(tok)-1] == tok[0] {
			if tok[1:len(tok)-1] == written {
				return true
			}
		}
	}
	return false
}

// scanConfigWords splits line into words, keeping quoted strings intact as
// single tokens and stopping at any unquoted `#` comment.
func scanConfigWords(line string) []string {
	var words []string
	i := 0
	for i < len(line) {
		switch line[i] {
		case ' ', '\t', '\r', ';':
			i++
		case '#':
			return words
		case '{', '}':
			words = append(words, line[i:i+1])
			i++
		case '"', '\'':
			quote := line[i]
			start := i
			i++
			for i < len(line) {
				if line[i] == '\\' && i+1 < len(line) {
					i += 2
					continue
				}
				if line[i] == quote {
					i++
					break
				}
				i++
			}
			words = append(words, line[start:i])
		default:
			start := i
			for i < len(line) && !isWordStop(line[i]) {
				i++
			}
			words = append(words, line[start:i])
		}
	}
	return words
}

// isWordStop reports whether b ends an unquoted word in scanConfigWords.
func isWordStop(b byte) bool {
	switch b {
	case ' ', '\t', '\r', ';', '{', '}', '#':
		return true
	}
	return false
}

// findDeepestParentLine finds the source line of the deepest existing parent
// container for a missing required field. Falls back to the peer header line
// if no intermediate container exists.
//
// Stops at inline containers: a line like "asn remote 65099" shows a specific
// leaf value, so attaching an unrelated "missing: local" hint there is misleading.
// The hint goes on the parent container instead.
func findDeepestParentLine(lines []string, peer entryAddress, reqPath []string, peerTree *config.Tree) int {
	peerLine := findPeerLine(lines, peer)
	if peerLine == 0 || peerTree == nil || len(reqPath) < 2 {
		return peerLine
	}

	bestLine := peerLine
	current := peerTree
	for _, seg := range reqPath[:len(reqPath)-1] {
		child := current.GetContainer(seg)
		if child == nil {
			break
		}
		line := findFieldInPeer(lines, peer, seg)
		if line > 0 {
			trimmed := strings.TrimSpace(lines[line-1])
			if !strings.Contains(trimmed, "{") {
				break
			}
			bestLine = line
		}
		current = child
	}
	return bestLine
}

// findFieldInPeer returns the 1-based line number of a field inside the
// peer's block (findPeerLine), or 0 when the peer holds no such line. A peer
// line that opens no block (`peer A`, a key-only entry, or `bgp peer A`, its
// container folded onto it) is the whole entry: no field sits beneath it, and
// the lines after it belong to the next statement, such as `peer B {`.
func findFieldInPeer(lines []string, peer entryAddress, field string) int {
	from, to := peerBlockRange(lines, peer)
	for i := from; i < to; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, field+" ") || strings.HasPrefix(trimmed, field+";") {
			return i + 1
		}
	}
	return 0
}

// findFoldedFieldInPeer returns the 1-based line number, inside the peer's
// block, of container when the screen folded it onto its one statement and
// that statement is field: `timer receive-hold-time 2` for the container
// timer and the field receive-hold-time, as findFieldLine answers a folded
// block. It answers 0 when the block holds no such line. Both names are
// matched, so `local ip 192.0.2.9` is never the line of the ip under remote.
// A line that opens or closes a block folds nothing: `timer {` holds its
// field on a line of its own, which findFieldInPeerContainer answers.
func findFoldedFieldInPeer(lines []string, peer entryAddress, container, field string) int {
	from, to := peerBlockRange(lines, peer)
	for i := from; i < to; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if hasUnquotedBrace(trimmed) {
			continue
		}
		if !strings.HasPrefix(trimmed, container+" ") {
			continue
		}
		if line := foldedFieldLine(trimmed, container, field, i+1); line > 0 {
			return line
		}
	}
	return 0
}

// findFieldInPeerContainer returns the 1-based line number of field inside a
// named sub-container block within the peer's block, or 0 when absent.
func findFieldInPeerContainer(lines []string, peer entryAddress, container, field string) int {
	from, to := peerBlockRange(lines, peer)
	depth := 0
	for i := from; i < to; i++ {
		trimmed := strings.TrimSpace(lines[i])
		delta := braceDelta(trimmed)
		if depth == 0 {
			if strings.HasPrefix(trimmed, container+" ") && delta > 0 {
				depth = delta
			}
			continue
		}
		depth += delta
		if depth <= 0 {
			depth = 0
			continue
		}
		if depth == 1 && (strings.HasPrefix(trimmed, field+" ") || strings.HasPrefix(trimmed, field+";")) {
			return i + 1
		}
	}
	return 0
}

// peerBlockRange answers the lines inside the peer's block as the half-open
// range [from, to) of indexes into lines: from the line after the peer's own
// (findPeerLine) up to the line that closes the block. The range is empty
// for a peer no line names, and for a peer line that opens no block.
func peerBlockRange(lines []string, peer entryAddress) (from, to int) {
	header := findPeerLine(lines, peer)
	if header == 0 {
		return 0, 0
	}
	opened := strings.TrimSpace(lines[header-1])
	depth := braceDelta(opened)
	if depth <= 0 {
		return 0, 0
	}
	for i := header; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		depth += braceDelta(trimmed)
		if depth <= 0 {
			return header, i
		}
	}
	return header, len(lines)
}

// findFieldLineAtPath returns the 1-based line number of a YANG path inside a
// top-level block (such as "bgp"), matching direct children at depth 1 and
// nested sub-containers outside peer/group blocks.
func findFieldLineAtPath(lines []string, block, yangPath string) int {
	container, field := yangContainerAndLeaf(yangPath)
	if container == "" {
		return findFieldLine(lines, block, field)
	}
	if container == block {
		return findFieldLine(lines, block, field)
	}
	inBlock := false
	depth := 0
	skipping := false
	containerDepth := 0
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		delta := braceDelta(trimmed)
		if !inBlock && strings.HasPrefix(trimmed, block+" ") {
			inBlock = true
			depth = delta
			if depth <= 0 {
				return foldedFieldLine(trimmed, block, field, i+1)
			}
			continue
		}
		if !inBlock {
			continue
		}
		prevDepth := depth
		depth += delta
		if depth <= 0 {
			break
		}
		if skipping {
			if depth <= 1 {
				skipping = false
			}
			continue
		}
		if prevDepth == 1 && delta > 0 && (isBlockNamed(trimmed, keyPeer) || isBlockNamed(trimmed, keyGroup)) {
			skipping = true
			continue
		}
		if containerDepth == 0 {
			if strings.HasPrefix(trimmed, container+" ") {
				if delta > 0 {
					containerDepth = delta
					continue
				}
				if !hasUnquotedBrace(trimmed) {
					if found := foldedFieldLine(trimmed, container, field, i+1); found > 0 {
						return found
					}
				}
			}
			continue
		}
		containerDepth += delta
		if containerDepth <= 0 {
			containerDepth = 0
			continue
		}
		if containerDepth == 1 && (strings.HasPrefix(trimmed, field+" ") || strings.HasPrefix(trimmed, field+";")) {
			return i + 1
		}
	}
	return findFieldLine(lines, block, field)
}

// isBlockNamed reports whether a trimmed block header opens a statement named
// name, with or without a leading `inactive: ` marker.
func isBlockNamed(trimmed, name string) bool {
	rest := strings.TrimPrefix(trimmed, "inactive: ")
	return strings.HasPrefix(rest, name+" ")
}

// findFieldLine returns the 1-based line number of a field inside a named block.
// Only matches direct children (depth 1), not fields nested inside sub-containers.
// A block line that opens no block is the printer's folded form, which holds
// its one statement on that line (`bgp router-id 192.0.2.1`, `bgp peer A`):
// that line answers when its statement is the field, and the lines after it
// belong to the next statement, never to the block.
func findFieldLine(lines []string, block, field string) int {
	inBlock := false
	depth := 0
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		delta := braceDelta(trimmed)
		if !inBlock && strings.HasPrefix(trimmed, block+" ") {
			inBlock = true
			depth = delta
			if depth <= 0 {
				return foldedFieldLine(trimmed, block, field, i+1)
			}
			continue
		}
		if inBlock {
			depth += delta
			if depth <= 0 {
				break
			}
			// Only match at depth 1 (direct children of the block)
			if depth == 1 && (strings.HasPrefix(trimmed, field+" ") || strings.HasPrefix(trimmed, field+";")) {
				return i + 1
			}
		}
	}
	return 0
}

// braceDelta counts net `{` minus `}` outside double/single quotes and stops at
// any unquoted `#` comment.
func braceDelta(line string) int {
	delta := 0
	var quote byte
	for i := 0; i < len(line); i++ {
		if quote != 0 {
			if line[i] == '\\' {
				i++
				continue
			}
			if line[i] == quote {
				quote = 0
			}
			continue
		}
		switch line[i] {
		case '"', '\'':
			quote = line[i]
		case '#':
			return delta
		case '{':
			delta++
		case '}':
			delta--
		}
	}
	return delta
}

// hasUnquotedBrace reports whether line contains `{` or `}` outside quotes and
// before any unquoted `#` comment.
func hasUnquotedBrace(line string) bool {
	var quote byte
	for i := 0; i < len(line); i++ {
		if quote != 0 {
			if line[i] == '\\' {
				i++
				continue
			}
			if line[i] == quote {
				quote = 0
			}
			continue
		}
		switch line[i] {
		case '"', '\'':
			quote = line[i]
		case '#':
			return false
		case '{', '}':
			return true
		}
	}
	return false
}

// foldedFieldLine answers line, the 1-based number of the folded block line
// trimmed, when the one statement it carries after the block's name is field,
// and 0 otherwise.
func foldedFieldLine(trimmed, block, field string, line int) int {
	statement := strings.TrimPrefix(trimmed, block+" ")
	if strings.HasPrefix(statement, field+" ") {
		return line
	}
	if strings.HasPrefix(statement, field+";") {
		return line
	}
	return 0
}

// checkDuplicateRemoteIPs checks that no two peers share the same remote > ip value.
// Collects IPs from both standalone and grouped peers and reports duplicates as errors,
// each peer named by the key the candidate stores it under (keys).
func (v *ConfigValidator) checkDuplicateRemoteIPs(bgp *config.Tree, keys candidateKeys, lines []string, errs *[]ConfigValidationError) {
	seen := make(map[string]string) // remote IP -> first peer name

	checkPeer := func(parent *config.Tree, peerName string, peerTree *config.Tree) {
		peer := keys.address(parent, keyPeer, peerName)
		connContainer := peerTree.GetContainer("connection")
		if connContainer == nil {
			return
		}
		remoteContainer := connContainer.GetContainer("remote")
		if remoteContainer == nil {
			return
		}
		ip, ok := remoteContainer.Get("ip")
		if !ok || ip == "" {
			return
		}
		if firstPeer, exists := seen[ip]; exists {
			var tb textbuf.Buffer
			*errs = append(*errs, ConfigValidationError{
				Line:     findPeerLine(lines, peer),
				Message:  tb.Str("duplicate remote IP ").Str(ip).Str(" in peer ").Str(peer.key).Str(" (already used by peer ").Str(firstPeer).Byte(')').String(),
				Severity: severityError,
			})
			return
		}
		seen[ip] = peer.key
	}

	// Standalone peers.
	for peerName, peerTree := range bgp.GetList(keyPeer) {
		checkPeer(bgp, peerName, peerTree)
	}

	// Group peers.
	for _, groupTree := range bgp.GetList(keyGroup) {
		for peerName, peerTree := range groupTree.GetList(keyPeer) {
			checkPeer(groupTree, peerName, peerTree)
		}
	}
}

// checkPeersInRanges refuses a single peer whose address is inside a dynamic
// group's range, on the peer's line. config.BGPPeersInRanges finds them, for
// the editor and for the BGP engine; each name is the key the candidate stores
// the entry under (active.keys).
func (v *ConfigValidator) checkPeersInRanges(bgp *config.Tree, active activeConfig, lines []string, errs *[]ConfigValidationError) {
	groups := bgp.GetList(keyGroup)
	for _, found := range config.BGPPeersInRanges(bgp.ToMap(), config.PolicyLookup(active.tree)) {
		parent := bgp
		if found.PeerGroup != "" {
			parent = groups[found.PeerGroup]
			found.PeerGroup = active.keys.address(bgp, keyGroup, found.PeerGroup).key
		}
		peer := active.keys.address(parent, keyPeer, found.Peer)
		found.Peer = peer.key
		found.Group = active.keys.address(bgp, keyGroup, found.Group).key
		var tb textbuf.Buffer
		before := tb.Str(found.Problem()).Byte('\n').Str(found.Why()).Str("\nfix: ").String()
		*errs = append(*errs, issueWithFix(findPeerLine(lines, peer), severityError, before,
			FixCommand{Verb: cmdDelete, Args: found.PeerPath()}, ""))
	}
}

// ValidateSemantic validates semantic constraints on parsed tree.
// Delegates to ValidateWithYANG for YANG-based validation.
func (v *ConfigValidator) ValidateSemantic(tree *config.Tree) ([]ConfigValidationError, []ConfigValidationError) {
	return v.ValidateWithYANG(tree)
}

// validateSyntax validates only syntax using YANG-derived schema.
func (v *ConfigValidator) validateSyntax(content string) []ConfigValidationError {
	parser := config.NewParser(v.schema)
	_, err := parser.Parse(content)
	if err != nil {
		return []ConfigValidationError{v.parseError(err)}
	}
	return nil
}
