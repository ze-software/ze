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
		for _, err := range config.VerifyPluginConfig(active) {
			if !editorReportsPluginVerifyError(err, editorRefused) {
				continue
			}
			result.Errors = append(result.Errors, ConfigValidationError{
				Message:  err.Error(),
				Severity: severityError,
			})
		}
		result.Errors = append(result.Errors, v.sectionErrors(active)...)
	}
	return result
}

// activeTree answers a clone of tree with every inactive node pruned: the
// configuration LoadConfig judges and the plugins receive, since
// parseTreeWithYANG prunes before either runs. validateCore builds it once,
// and every judge the daemon applies after pruning reads it: the editor's
// YANG and peer pass, the plugin verifiers, the BGP peer resolution and the
// section walk. A judge handed the candidate itself judges deactivated entries
// the daemon never loads (a deactivated peer beside an active one at the same
// remote address read as a duplicate), and reads a list entry written beside a
// deactivated one under the generated key the candidate stores it under, which
// the active configuration re-keys to the key as written: a static hop
// delivered as "192.0.2.1#1" is refused as no address.
func (v *ConfigValidator) activeTree(tree *config.Tree) *config.Tree {
	if tree == nil {
		return nil
	}
	active := tree.Clone()
	config.PruneInactive(active, v.schema)
	return active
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
	if err := pluginVerifyTransitionError(previous, candidate, len(peerErrors) > 0); err != nil {
		result.Errors = append(result.Errors, ConfigValidationError{
			Message:  err.Error(),
			Severity: severityError,
		})
	}
	result.Errors = append(result.Errors, peerErrors...)
	result.Errors = append(result.Errors, v.sectionErrors(active)...)
	return result
}

// pluginVerifyTransitionError is config.VerifyPluginConfigContentTransition,
// with the same parsing, less what editorReportsPluginVerifyError drops.
func pluginVerifyTransitionError(previous, candidate string, editorRefused bool) error {
	candidateTree, err := config.ParseTreeForValidation(candidate)
	if err != nil {
		return err
	}
	// A previous config that does not parse verifies as no previous config,
	// as VerifyPluginConfigContentTransition treats it.
	previousTree, _ := config.ParseTreeForValidation(previous)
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
// the daemon never applies to it. A walk that cannot run refuses: a validator
// that cannot be built must not wave the config through.
func (v *ConfigValidator) sectionErrors(active *config.Tree) []ConfigValidationError {
	if active == nil {
		return nil
	}
	failures, err := config.ValidateCustomSections(active)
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
				errs = append(errs, v.refusalIssue(f.Err.LineNumber, refusal))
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
		if gnmiCfg, ok := config.ResolveGNMIConfig(active); ok {
			for _, refusal := range gnmiCfg.Refusals() {
				errs = append(errs, ConfigValidationError{
					Message:  refusal.Error(),
					Severity: severityError,
				})
			}
		}
	}
	for _, d := range config.ValidateLGEndpoints(active, v.validationCtx, !scopedLGReported) {
		if d.Severity != diagnostic.SeverityError {
			continue
		}
		var msg textbuf.Buffer
		msg.Str(d.Message)
		if d.Help != "" && d.Help != d.Fix {
			msg.Byte('\n').Str(d.Help)
		}
		if d.Fix != "" {
			msg.Str("\nfix: ").Str(d.Fix)
		}
		errs = append(errs, ConfigValidationError{
			Message:  msg.String(),
			Severity: severityError,
		})
	}
	return errs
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
// The tree is CLONED: PeersFromConfigTree prunes inactive nodes in place, and
// the caller keeps reading this tree. With the BGP engine compiled out the seam
// is nil and this reports nothing.
func (v *ConfigValidator) bgpPeerErrors(tree *config.Tree) []ConfigValidationError {
	if tree == nil || tree.GetContainer("bgp") == nil {
		return nil
	}
	err := infra.ValidateBGPPeers(tree.Clone())
	if err == nil {
		return nil
	}
	return []ConfigValidationError{{
		Message:  err.Error(),
		Severity: severityError,
	}}
}

// validateCore parses content and runs the checks Validate and
// ValidateTransition share, answering the candidate's active configuration
// (activeTree), which those checks after it read, and the parse error. The
// YANG and peer pass reads the active configuration, as LoadConfig does; the
// secret checks read the whole candidate.
func (v *ConfigValidator) validateCore(content string) (ConfigValidationResult, *config.Tree, error) {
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
				return result, nil, parseErr
			}
		}
	case config.FormatHierarchical:
		parser := config.NewParser(v.schema)
		tree, parseErr = parser.Parse(content)
		if parseErr != nil {
			result.Errors = append(result.Errors, v.parseError(parseErr))
			if tree == nil {
				return result, nil, parseErr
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
	// so it covers a ze:sensitive leaf as well as a ze:bcrypt one.
	if maskErr := config.RejectMaskedSecretLeaves(tree, v.schema); maskErr != nil {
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
// peer is a warning here, so it does not block editing.
func (v *ConfigValidator) ValidateWithYANG(tree *config.Tree) ([]ConfigValidationError, []ConfigValidationError) {
	return v.validateWithYANG(tree, "")
}

// validateWithYANG validates the parsed tree using YANG constraints.
// When content is provided, errors are mapped to source line numbers.
func (v *ConfigValidator) validateWithYANG(tree *config.Tree, content string) ([]ConfigValidationError, []ConfigValidationError) {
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
			v.validatePeer(peerAddr, "", peerTree, nil, bgp, lines, &errs, &warns)
		}

		// Validate group peers (bgp > group > peer) — merge group defaults with peer values
		groups := bgp.GetList(keyGroup)
		for groupName, groupTree := range groups {
			groupPeers := groupTree.GetList(keyPeer)
			for peerAddr, peerTree := range groupPeers {
				v.validatePeer(peerAddr, groupName, peerTree, groupTree, bgp, lines, &errs, &warns)
			}
		}

		// Check for duplicate remote > ip across all peers.
		v.checkDuplicateRemoteIPs(bgp, lines, &errs)

		// Validate BGP-level fields — YANG schema defines which are mandatory.
		bgpMap := bgp.ToMap()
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
				Line:     findFieldLine(lines, "bgp", field),
				Message:  tb.Str(field).Str(": ").Str(yangErrs[i].Message).String(),
				Severity: severityError,
			})
		}
	}

	// Generic ze:required enforcement for non-BGP sections.
	// BGP is handled above with group-merge inheritance awareness.
	if config.HasNonBGPRequired(v.schema) {
		treeData := tree.ToMap()
		delete(treeData, "bgp")
		for _, rv := range config.CheckRequired(v.schema, treeData) {
			var tb textbuf.Buffer
			tb.Str(rv.AnchorPath).Byte(' ').Str(configtext.QuoteToken(rv.EntryKey)).Str(": missing required field \"").Str(rv.FieldPath).Str("\" (")
			fix := (FixCommand{Verb: cmdSet, Args: append(slices.Clone(rv.Path), "<value>")}).withPlaceholders(len(rv.Path))
			warns = append(warns, issueWithFix(0, severityWarning, tb.String(), fix, ")"))
		}
	}

	return errs, warns
}

// validatePeer validates a single peer, optionally merging group defaults.
// When groupTree is non-nil, group-level fields are applied first, then peer-level fields override.
func (v *ConfigValidator) validatePeer(peerAddr, groupName string, peerTree, groupTree, bgpTree *config.Tree, lines []string, errs, warns *[]ConfigValidationError) {
	resolved := peerTree
	if groupTree != nil {
		resolved = v.mergeGroupDefaults(peerTree, groupTree)
	}

	// Validate resolved peer data using recursive YANG tree walk.
	// ToMap() produces string leaf values; ValidateTree converts them via YANG types.
	// Mandatory-missing -> warning (don't block editing). Value errors -> error.
	peerMap := resolved.ToMap()
	yangErrs := v.yangValidator.ValidateTree(peerYANGPath, peerMap)
	for i := range yangErrs {
		field := yangLeafName(yangErrs[i].Path)
		severity := severityError
		if yangErrs[i].Type == yang.ErrTypeMissing {
			severity = severityWarning
		}
		line := findErrorLine(lines, peerAddr, field, yangErrs[i].Type)
		ve := v.peerIssue(line, severity, peerAddr, groupName, &yangErrs[i])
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
			*warns = append(*warns, missingFieldIssue(findDeepestParentLine(lines, peerAddr, reqPath, peerTree),
				peerAddr, groupName, reqPath))
		}
	}
}

// peerIssue answers the issue the walk's refusal yerr of a field under the
// peer peerAddr (a member of groupName, or standalone when it is empty) is
// shown as, at line. A missing mandatory field names the `set` that adds it
// (missingFieldIssue). An enum, range, length or pattern refusal is the
// schema's own, passed through with the peer it was found under in its path,
// and its fix the `set` of that path (refusalIssue). Any other refusal keeps
// the peer framing formatPeerError writes.
func (v *ConfigValidator) peerIssue(line int, severity, peerAddr, groupName string, yerr *yang.ValidationError) ConfigValidationError {
	if under, inPeer := missingUnderPeer(*yerr); inPeer {
		return missingFieldIssue(line, peerAddr, groupName, strings.Split(under, config.PathSep))
	}
	if yerr.HoldsOperatorError() {
		if under, inPeer := strings.CutPrefix(yerr.Path, peerYANGPath+config.PathSep); inPeer {
			return v.refusalIssue(line, yerr.WithPath(peerFieldPath(peerAddr, groupName, strings.Split(under, config.PathSep))))
		}
	}
	return ConfigValidationError{Line: line, Message: formatPeerError(peerAddr, yangLeafName(yerr.Path), *yerr), Severity: severity}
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

// findErrorLine returns the source line for a YANG error.
// Missing fields highlight the peer header; value errors highlight the field itself.
func findErrorLine(lines []string, peerAddr, field string, errType yang.ErrorType) int {
	if errType == yang.ErrTypeMissing {
		return findPeerLine(lines, peerAddr)
	}
	if line := findFieldInPeer(lines, peerAddr, field); line > 0 {
		return line
	}
	return findPeerLine(lines, peerAddr)
}

// findPeerLine returns the 1-based line number of "peer <addr>" in the config.
func findPeerLine(lines []string, addr string) int {
	var tb textbuf.Buffer
	needle := tb.Str("peer ").Str(addr).String()
	for i, line := range lines {
		if strings.Contains(line, needle) {
			return i + 1
		}
	}
	return 0
}

// findDeepestParentLine finds the source line of the deepest existing parent
// container for a missing required field. Falls back to the peer header line
// if no intermediate container exists.
//
// Stops at inline containers: a line like "asn remote 65099" shows a specific
// leaf value, so attaching an unrelated "missing: local" hint there is misleading.
// The hint goes on the parent container instead.
func findDeepestParentLine(lines []string, peerAddr string, reqPath []string, peerTree *config.Tree) int {
	peerLine := findPeerLine(lines, peerAddr)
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
		line := findFieldInPeer(lines, peerAddr, seg)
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

// findFieldInPeer returns the 1-based line number of a field inside a peer
// block, or 0 when the peer holds no such line. A peer line that opens no
// block (`peer A`, a key-only entry, or `bgp peer A`, its container folded
// onto it) is the whole entry: no field sits beneath it, and the lines after
// it belong to the next statement, such as `peer B {`, so the scan goes on
// looking for the peer's block rather than reading them.
func findFieldInPeer(lines []string, addr, field string) int {
	var tb textbuf.Buffer
	needle := tb.Str("peer ").Str(addr).String()
	inPeer := false
	depth := 0
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !inPeer && strings.Contains(trimmed, needle) {
			inPeer = true
			depth = strings.Count(trimmed, "{") - strings.Count(trimmed, "}")
			if depth <= 0 {
				// The needle is a substring, so this line may be another
				// peer's (`peer AB`): keep looking for the peer's block.
				inPeer = false
			}
			continue
		}
		if inPeer {
			depth += strings.Count(trimmed, "{") - strings.Count(trimmed, "}")
			if depth <= 0 {
				break
			}
			if strings.HasPrefix(trimmed, field+" ") || strings.HasPrefix(trimmed, field+";") {
				return i + 1
			}
		}
	}
	return 0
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
		if !inBlock && strings.HasPrefix(trimmed, block+" ") {
			inBlock = true
			depth = strings.Count(trimmed, "{") - strings.Count(trimmed, "}")
			if depth <= 0 {
				return foldedFieldLine(trimmed, block, field, i+1)
			}
			continue
		}
		if inBlock {
			depth += strings.Count(trimmed, "{") - strings.Count(trimmed, "}")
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
// Collects IPs from both standalone and grouped peers and reports duplicates as errors.
func (v *ConfigValidator) checkDuplicateRemoteIPs(bgp *config.Tree, lines []string, errs *[]ConfigValidationError) {
	seen := make(map[string]string) // remote IP -> first peer name

	checkPeer := func(peerName string, peerTree *config.Tree) {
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
				Line:     findPeerLine(lines, peerName),
				Message:  tb.Str("duplicate remote IP ").Str(ip).Str(" in peer ").Str(peerName).Str(" (already used by peer ").Str(firstPeer).Byte(')').String(),
				Severity: severityError,
			})
			return
		}
		seen[ip] = peerName
	}

	// Standalone peers.
	for peerName, peerTree := range bgp.GetList(keyPeer) {
		checkPeer(peerName, peerTree)
	}

	// Group peers.
	for _, groupTree := range bgp.GetList(keyGroup) {
		for peerName, peerTree := range groupTree.GetList(keyPeer) {
			checkPeer(peerName, peerTree)
		}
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
